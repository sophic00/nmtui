package nm

import (
	"context"
	"errors"
	"strings"
	"sync"
)

const (
	// savedSSIDWorkers bounds how many per-profile lookups run in parallel
	// when a batched lookup fails and falls back to individual calls.
	savedSSIDWorkers = 8
	// savedSSIDBatchSize caps UUIDs per `connection show` call to keep argv compact.
	savedSSIDBatchSize = 50

	savedProps = "connection.uuid,802-11-wireless.ssid,802-11-wireless-security.key-mgmt"
	pskProp    = "802-11-wireless-security.psk"
)

func (c *Client) GetStatus(ctx context.Context) (Status, error) {
	genOut, err := c.run(ctx, defaultTimeout, "-t", "-f", "STATE,CONNECTIVITY,WIFI", "general", "status")
	if err != nil {
		return Status{}, err
	}
	state, connectivity, wifiEnabled := parseGeneralStatus(genOut)
	return Status{
		WifiEnabled:  wifiEnabled,
		State:        state,
		Connectivity: connectivity,
	}, nil
}

// GetWifiState returns the state of iface. When iface is empty the first
// Wi-Fi device reported by NetworkManager is used.
func (c *Client) GetWifiState(ctx context.Context, iface string) (WifiState, error) {
	out, err := c.run(ctx, defaultTimeout, "-t", "-f", "DEVICE,TYPE", "device", "status")
	if err != nil {
		return WifiState{}, err
	}
	devices := parseWifiDevices(out)
	if iface == "" && len(devices) > 0 {
		iface = devices[0]
	}
	if iface == "" {
		return WifiState{Devices: devices}, nil
	}

	out, err = c.run(ctx, defaultTimeout, "-t", "-f",
		"GENERAL.DEVICE,GENERAL.TYPE,GENERAL.STATE,GENERAL.CONNECTION,GENERAL.CON-UUID,GENERAL.METERED,IP4.ADDRESS,IP6.ADDRESS",
		"device", "show", iface)
	if err != nil {
		return WifiState{Devices: devices}, err
	}
	st, err := parseDeviceState(out)
	if err != nil {
		return WifiState{Devices: devices}, err
	}
	st.Devices = devices
	return st, nil
}

func (c *Client) ListAccessPoints(ctx context.Context, rescan bool, iface string) ([]AccessPoint, error) {
	rescanFlag := "no"
	timeout := defaultTimeout
	if rescan {
		rescanFlag = "yes"
		timeout = scanTimeout
	}
	args := []string{
		"-t", "-f", "IN-USE,BSSID,MODE,CHAN,FREQ,RATE,SIGNAL,SECURITY,SSID",
		"device", "wifi", "list",
	}
	if iface != "" {
		args = append(args, "ifname", iface)
	}
	args = append(args, "--rescan", rescanFlag)

	out, err := c.run(ctx, timeout, args...)
	if err != nil {
		return nil, err
	}
	return parseWifiList(out), nil
}

func (c *Client) ListSaved(ctx context.Context) ([]SavedConnection, error) {
	conns, err := c.listProfiles(ctx)
	if err != nil {
		return nil, err
	}
	c.resolveSavedSSIDs(ctx, conns)
	return conns, nil
}

// listProfiles lists saved connections without resolving their SSIDs.
func (c *Client) listProfiles(ctx context.Context) ([]SavedConnection, error) {
	out, err := c.run(ctx, defaultTimeout, "-t", "-f", "UUID,TYPE,AUTOCONNECT,NAME", "connection", "show")
	if err != nil {
		return nil, err
	}
	return parseSavedConnections(out), nil
}

// removeNewProfiles deletes profiles named after ssid that appeared since the
// snapshot, i.e. ones a failed connect attempt left behind. Pre-existing
// profiles are never touched.
func (c *Client) removeNewProfiles(ctx context.Context, ssid string, before []SavedConnection) {
	after, err := c.listProfiles(ctx)
	if err != nil {
		return
	}
	known := make(map[string]bool, len(before))
	for _, conn := range before {
		known[conn.UUID] = true
	}
	for _, conn := range after {
		if known[conn.UUID] || conn.Name != ssid {
			continue
		}
		_, _ = c.run(ctx, defaultTimeout, "connection", "delete", conn.UUID)
	}
}

// resolveSavedSSIDs fills in each profile's wireless SSID and security.
// Profile names can be renamed independently of the SSID, so the SSID property
// is the only reliable way to match a saved profile against a scanned access
// point.
func (c *Client) resolveSavedSSIDs(ctx context.Context, conns []SavedConnection) {
	for start := 0; start < len(conns); start += savedSSIDBatchSize {
		end := start + savedSSIDBatchSize
		if end > len(conns) {
			end = len(conns)
		}
		chunk := conns[start:end]
		args := make([]string, 0, 5+2*len(chunk))
		args = append(args, "-t", "-f", savedProps, "connection", "show")
		for _, conn := range chunk {
			args = append(args, "uuid", conn.UUID)
		}
		out, err := c.run(ctx, defaultTimeout, args...)
		if err != nil {
			c.resolveSavedSSIDsIndividual(ctx, chunk)
			continue
		}
		applyProfileProps(chunk, parseProfileProps(out))
	}
}

func (c *Client) resolveSavedSSIDsIndividual(ctx context.Context, conns []SavedConnection) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, savedSSIDWorkers)
	for i := range conns {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			out, err := c.run(ctx, defaultTimeout,
				"-t", "-f", savedProps, "connection", "show", "uuid", conns[i].UUID)
			if err != nil {
				return
			}
			applyProfileProps(conns[i:i+1], parseProfileProps(out))
		}(i)
	}
	wg.Wait()
}

func (c *Client) ToggleWifi(ctx context.Context, enable bool) error {
	state := "off"
	if enable {
		state = "on"
	}
	_, err := c.run(ctx, defaultTimeout, "radio", "wifi", state)
	return err
}

// ConnectRequest describes a network to join without an existing profile.
type ConnectRequest struct {
	SSID     string
	Password string
	Device   string
	// BSSID restricts the connection to one access point. Leave it empty
	// unless the SSID alone is ambiguous (see AmbiguousBSSID).
	BSSID string
	// Hidden is set for networks that do not broadcast their SSID.
	Hidden bool
}

// Connect joins a network, creating a profile for it.
func (c *Client) Connect(ctx context.Context, req ConnectRequest) error {
	// Snapshot saved profiles before connecting so a failed attempt can
	// remove only the profile nmcli created, never a pre-existing one.
	before, beforeErr := c.listProfiles(ctx)

	var args []string
	stdin := ""
	if req.Password != "" {
		args = append(args, "--ask")
		stdin = req.Password + "\n"
	}
	args = append(args, "--wait", connectWait, "device", "wifi", "connect", req.SSID)
	if req.Hidden {
		args = append(args, "hidden", "yes")
	}
	if req.Device != "" {
		args = append(args, "ifname", req.Device)
	}
	if req.BSSID != "" {
		args = append(args, "bssid", req.BSSID)
	}

	_, err := c.runWithStdin(ctx, connectTimeout, stdin, args...)
	if err != nil && beforeErr == nil {
		// Use a fresh non-canceled context so a user-canceled connect still
		// deletes any half-created NetworkManager profile.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultTimeout)
		defer cancel()
		c.removeNewProfiles(cleanupCtx, req.SSID, before)
	}
	return err
}

func (c *Client) Disconnect(ctx context.Context, device string) error {
	_, err := c.run(ctx, defaultTimeout, "device", "disconnect", device)
	return err
}

// ActivateConnection brings up a saved profile by UUID.
func (c *Client) ActivateConnection(ctx context.Context, uuid, device string) error {
	args := []string{"--wait", connectWait, "connection", "up", "uuid", uuid}
	if device != "" {
		args = append(args, "ifname", device)
	}
	_, err := c.run(ctx, connectTimeout, args...)
	return err
}

func (c *Client) SetAutoconnect(ctx context.Context, uuid string, enabled bool) error {
	value := "no"
	if enabled {
		value = "yes"
	}
	_, err := c.run(ctx, defaultTimeout, "connection", "modify", "uuid", uuid, "connection.autoconnect", value)
	return err
}

// ModifyPassword replaces the stored WPA password for a profile. The password
// goes through the nmcli editor's stdin so it never shows up in the process
// list. The editor strips surrounding whitespace, so the rare password that
// starts or ends with a space is passed as an argument instead.
func (c *Client) ModifyPassword(ctx context.Context, uuid, password string) error {
	if password == "" {
		return errors.New("password must not be empty")
	}
	if strings.ContainsAny(password, "\r\n") {
		// A line break would be read as another editor command.
		return errors.New("password must not contain line breaks")
	}
	if strings.TrimSpace(password) != password {
		_, err := c.run(ctx, defaultTimeout, "connection", "modify", "uuid", uuid, pskProp, password)
		return err
	}
	script := "set " + pskProp + " " + password + "\nsave persistent\nquit\n"
	_, err := c.runWithStdin(ctx, defaultTimeout, script, "connection", "edit", "uuid", uuid)
	return err
}

func (c *Client) Forget(ctx context.Context, id string) error {
	_, err := c.run(ctx, defaultTimeout, "connection", "delete", id)
	return err
}
