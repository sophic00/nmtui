package nm

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

func splitTerse(line string) []string {
	if strings.IndexByte(line, '\\') == -1 {
		return strings.Split(line, ":")
	}

	fields := make([]string, 0, 8)
	var b strings.Builder
	escaped := false

	for _, r := range line {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == ':':
			fields = append(fields, b.String())
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	if escaped {
		b.WriteRune('\\')
	}
	fields = append(fields, b.String())
	return fields
}

// parseWifiList expects fields in the order requested by ListAccessPoints:
// IN-USE,BSSID,MODE,CHAN,FREQ,RATE,SIGNAL,SECURITY,SSID. SSID is last because
// it is the only field allowed to contain unescaped colons.
func parseWifiList(out string) []AccessPoint {
	var aps []AccessPoint

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := splitTerse(line)
		if len(f) < 9 {
			continue
		}
		sig, _ := strconv.Atoi(strings.TrimSpace(f[6]))
		aps = append(aps, AccessPoint{
			InUse:    strings.TrimSpace(f[0]) == "*",
			BSSID:    strings.TrimSpace(f[1]),
			Mode:     strings.TrimSpace(f[2]),
			Chan:     strings.TrimSpace(f[3]),
			Freq:     strings.TrimSpace(f[4]),
			Rate:     strings.TrimSpace(f[5]),
			Signal:   sig,
			Security: strings.TrimSpace(f[7]),
			SSID:     strings.Join(f[8:], ":"),
		})
	}

	sort.SliceStable(aps, func(i, j int) bool {
		if aps[i].InUse != aps[j].InUse {
			return aps[i].InUse
		}
		return aps[i].Signal > aps[j].Signal
	})

	return groupAccessPoints(aps)
}

// groupAccessPoints folds access points of the same network into one entry,
// keeping the first (in use or strongest) as its representative. Open and
// protected networks sharing an SSID stay separate, so an open impostor cannot
// hide or replace the real network.
func groupAccessPoints(aps []AccessPoint) []AccessPoint {
	index := make(map[string]int, len(aps))
	grouped := make([]AccessPoint, 0, len(aps))
	for _, ap := range aps {
		if key := ap.Key(); key != "" {
			if i, ok := index[key]; ok {
				grouped[i].Others = append(grouped[i].Others, ap)
				continue
			}
			index[key] = len(grouped)
		}
		grouped = append(grouped, ap)
	}
	return grouped
}

// Key identifies the network an access point belongs to across scans. Hidden
// networks have no SSID, so their BSSID is the only stable key.
func (ap AccessPoint) Key() string {
	if ap.SSID == "" {
		return ap.BSSID
	}
	if NeedsPassword(ap.Security) {
		return ap.SSID + "\x00protected"
	}
	return ap.SSID + "\x00open"
}

func parseSavedConnections(out string) []SavedConnection {
	var conns []SavedConnection

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := splitTerse(line)
		if len(f) < 4 || f[1] != "802-11-wireless" {
			continue
		}
		conns = append(conns, SavedConnection{
			UUID:        f[0],
			Type:        f[1],
			Autoconnect: f[2],
			Name:        strings.Join(f[3:], ":"),
		})
	}
	return conns
}

type profileProps struct {
	ssid    string
	keyMgmt string
}

// parseProfileProps parses `nmcli -t -f <savedProps> connection show uuid ...`
// output into a map keyed by profile UUID. nmcli omits key-mgmt for profiles
// without security.
func parseProfileProps(out string) map[string]profileProps {
	props := make(map[string]profileProps)
	var uuid string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		f := splitTerse(line)
		if len(f) < 2 {
			continue
		}
		val := strings.Join(f[1:], ":")
		if f[0] == "connection.uuid" {
			uuid = val
			continue
		}
		p := props[uuid]
		switch f[0] {
		case "802-11-wireless.ssid":
			p.ssid = val
		case "802-11-wireless-security.key-mgmt":
			p.keyMgmt = val
		default:
			continue
		}
		props[uuid] = p
	}
	return props
}

func applyProfileProps(conns []SavedConnection, props map[string]profileProps) {
	for i := range conns {
		if p, ok := props[conns[i].UUID]; ok {
			conns[i].SSID, conns[i].KeyMgmt, conns[i].Resolved = p.ssid, p.keyMgmt, true
		}
	}
}

func parseRadioState(out string) bool {
	return strings.TrimSpace(out) == "enabled"
}

func parseGeneralStatus(out string) (state, connectivity string, wifiEnabled bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := splitTerse(line)
		state = f[0]
		if len(f) > 1 {
			connectivity = f[1]
		}
		if len(f) > 2 {
			wifiEnabled = parseRadioState(f[2])
		}
		return state, connectivity, wifiEnabled
	}
	return "", "", false
}

// parseDeviceState parses `nmcli -t -f ... device show <iface>` output into a
// WifiState. A non-Wi-Fi device is reported as an error so an invalid
// --interface value surfaces clearly instead of silently showing nothing.
func parseDeviceState(out string) (WifiState, error) {
	var st WifiState
	var devType, conName, conUUID string
	var ip4, ip6Global, ip6Local string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := splitTerse(line)
		if len(f) < 2 {
			continue
		}
		val := strings.Join(f[1:], ":")
		switch {
		case f[0] == "GENERAL.DEVICE":
			st.Device = val
		case f[0] == "GENERAL.TYPE":
			devType = val
		case f[0] == "GENERAL.CONNECTION":
			if val != "" && val != "--" {
				conName = val
			}
		case f[0] == "GENERAL.CON-UUID":
			if val != "" && val != "--" {
				conUUID = val
			}
		case f[0] == "GENERAL.METERED":
			st.Metered = strings.HasPrefix(val, "yes")
		default:
			recordDeviceIP(f[0], val, &ip4, &ip6Global, &ip6Local)
		}
	}
	if st.Device == "" {
		return WifiState{}, fmt.Errorf("device not found")
	}
	if devType != "" && devType != "wifi" {
		return WifiState{}, fmt.Errorf("%s is not a Wi-Fi device", st.Device)
	}
	st.IP = pickDeviceIP(ip4, ip6Global, ip6Local)
	if conName != "" {
		st.Active = ActiveConnection{
			Device: st.Device,
			Type:   "802-11-wireless",
			Name:   conName,
			UUID:   conUUID,
		}
	}
	return st, nil
}

func recordDeviceIP(key, val string, ip4, ip6Global, ip6Local *string) {
	if val == "" {
		return
	}
	switch {
	case strings.HasPrefix(key, "IP4.ADDRESS"):
		if *ip4 == "" {
			*ip4 = val
		}
	case strings.HasPrefix(key, "IP6.ADDRESS"):
		if strings.HasPrefix(strings.ToLower(val), "fe80:") {
			if *ip6Local == "" {
				*ip6Local = val
			}
		} else if *ip6Global == "" {
			*ip6Global = val
		}
	}
}

func pickDeviceIP(ip4, ip6Global, ip6Local string) string {
	switch {
	case ip4 != "":
		return ip4
	case ip6Global != "":
		return ip6Global
	default:
		return ip6Local
	}
}

func parseWifiDevices(out string) []string {
	var devices []string
	for _, line := range strings.Split(out, "\n") {
		f := splitTerse(strings.TrimSpace(line))
		if len(f) >= 2 && f[1] == "wifi" {
			devices = append(devices, f[0])
		}
	}
	return devices
}

// SanitizeSSID replaces control characters so untrusted SSIDs/profile names
// cannot inject terminal escape sequences or line breaks into output, and
// invisible direction marks so they cannot reorder the text around them.
func SanitizeSSID(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			b.WriteRune('?')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SecurityLabel formats an AccessPoint security string for human display.
func SecurityLabel(security string) string {
	if IsOpenSecurity(security) {
		return "open"
	}
	return security
}
