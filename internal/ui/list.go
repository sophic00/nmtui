package ui

import (
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
)

func (m Model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		switch msg.String() {
		case "esc":
			m.filtering = false
			m.filter.Blur()
			m.filter.SetValue("")
			m.applyFilter()
			m.layout()
			return m, nil
		case "enter":
			m.filtering = false
			m.filter.Blur()
			m.layout()
			return m, nil
		}
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.applyFilter()
		m.layout()
		return m, cmd
	}

	// While a mutating action is in flight, esc cancels it instead of
	// clearing status messages.
	if msg.String() == "esc" && m.busy != "" && m.busy != "scanning" {
		if m.actionCancel != nil {
			m.actionCancel()
			m.actionCancel = nil
		}
		return m, nil
	}

	switch {
	case msg.String() == "esc":
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.applyFilter()
			m.layout()
			return m, nil
		}
		m.clearStatus()
		return m, nil

	case key.Matches(msg, keys.Quit):
		m.Shutdown()
		return m, tea.Quit

	case key.Matches(msg, keys.Filter):
		m.filtering = true
		m.layout()
		return m, m.filter.Focus()
	}

	if m.busy != "" {
		if m.busy == "scanning" {
			// A scan is a passive refresh, not a mutating action: keep the
			// UI usable and only prevent stacking another rescan on top.
			if key.Matches(msg, keys.Rescan) {
				return m, nil
			}
		} else {
			// A mutating action is in flight. Allow scrolling the table
			// while busy, but block mutating actions.
			if key.Matches(msg,
				keys.Rescan, keys.Toggle, keys.Disconnect, keys.Forget,
				keys.Speedtest, keys.Quicktest, keys.Connect, keys.SavedNetwork,
				keys.Hidden, keys.Device,
			) {
				return m, nil
			}
			var cmd tea.Cmd
			m.table, cmd = m.table.Update(msg)
			return m, cmd
		}
	}

	switch {
	case key.Matches(msg, keys.Rescan):
		if m.stateLoaded && !m.status.WifiEnabled {
			m.setWarn("Wi-Fi is disabled — press t to enable")
			return m, nil
		}
		m.setBusy("scanning")
		m.setInfo("")
		return m, tea.Batch(m.apsCmd(true), m.spinner.Tick)

	case key.Matches(msg, keys.Toggle):
		on := !m.status.WifiEnabled
		m.setBusy("turning Wi-Fi " + onOffWord(on))
		ctx := m.beginAction()
		return m, tea.Batch(m.toggleCmd(ctx, on), m.spinner.Tick)

	case key.Matches(msg, keys.Disconnect):
		if m.wifi.Active.Name == "" {
			m.setWarn("no active connection")
			return m, nil
		}
		m.mode = modeConfirm
		m.confirm = confirmDisconnect
		return m, nil

	case key.Matches(msg, keys.Forget):
		if m.stateLoaded && !m.status.WifiEnabled {
			m.setWarn("Wi-Fi is disabled — press t to enable")
			return m, nil
		}
		if len(m.visible) == 0 {
			m.setWarn("no network selected")
			return m, nil
		}
		ap := m.selectedAP()
		if ap.SSID == "" {
			m.setWarn("cannot forget: hidden network has no SSID")
			return m, nil
		}
		conn := m.savedFor(ap.SSID)
		if conn == nil {
			m.setWarn("no saved profile for " + ap.SSID)
			return m, nil
		}
		m.mode = modeConfirm
		m.confirm = confirmForget
		m.confirmReturn = modeList
		m.pendingForget = *conn
		return m, nil

	case key.Matches(msg, keys.Connect):
		if m.stateLoaded && !m.status.WifiEnabled {
			m.setWarn("Wi-Fi is disabled — press t to enable")
			return m, nil
		}
		if len(m.visible) == 0 {
			m.setWarn("no network selected")
			return m, nil
		}
		return m.startConnect(m.selectedAP())

	case key.Matches(msg, keys.Details):
		if m.stateLoaded && !m.status.WifiEnabled {
			m.setWarn("Wi-Fi is disabled — press t to enable")
			return m, nil
		}
		if len(m.visible) == 0 {
			m.setWarn("no network selected")
			return m, nil
		}
		m.detailAP = m.selectedAP()
		m.mode = modeDetails
		return m, nil

	case key.Matches(msg, keys.Sort):
		m.sort = (m.sort + 1) % (sortSecurity + 1)
		m.applyFilter()
		m.setInfo("sorted by " + m.sort.String())
		return m, nil

	case key.Matches(msg, keys.SavedNetwork):
		m.mode = modeSaved
		m.rebuildSavedTable()
		m.layout()
		return m, nil

	case key.Matches(msg, keys.Hidden):
		if m.stateLoaded && !m.status.WifiEnabled {
			m.setWarn("Wi-Fi is disabled — press t to enable")
			return m, nil
		}
		m.mode = modeHiddenSSID
		m.hiddenInput.Reset()
		return m, m.hiddenInput.Focus()

	case key.Matches(msg, keys.Device):
		devices := m.wifi.Devices
		if len(devices) < 2 {
			m.setWarn("no other Wi-Fi device available")
			return m, nil
		}
		cur := m.ifaceOverride
		if cur == "" {
			cur = m.wifi.Device
		}
		next := devices[0]
		for i, d := range devices {
			if d == cur {
				next = devices[(i+1)%len(devices)]
				break
			}
		}
		if next == cur {
			m.setWarn("no other Wi-Fi device available")
			return m, nil
		}
		m.ifaceOverride = next
		m.setAPs(nil)
		m.setBusy("scanning")
		m.setInfo("using " + next)
		return m, tea.Batch(m.stateCmd(), m.apsCachedCmd(), m.apsCmd(true), m.spinner.Tick)

	case key.Matches(msg, keys.Speedtest, keys.Quicktest):
		if m.wifi.Active.Name == "" {
			m.setWarn("not connected — join a network first")
			return m, nil
		}
		quick := key.Matches(msg, keys.Quicktest) || m.defaultQuick
		cfg := m.speedFull
		if quick {
			cfg = m.speedQuick
		}
		return m, m.startSpeedtest(cfg)
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m Model) startConnect(ap nm.AccessPoint) (tea.Model, tea.Cmd) {
	if ap.SSID == "" {
		m.setWarn("cannot connect: hidden network")
		return m, nil
	}
	if ap.InUse {
		m.setWarn("already connected to " + ap.SSID)
		return m, nil
	}
	dev := m.targetDevice()
	if m.savedFor(ap.SSID) != nil || nm.IsOpenSecurity(ap.Security) {
		m.setBusy("connecting to " + ap.SSID)
		m.setInfo("")
		ctx := m.beginAction()
		return m, tea.Batch(m.connectCmd(ctx, ap.SSID, "", dev), m.spinner.Tick)
	}
	if strings.Contains(ap.Security, "802.1X") {
		m.setWarn("802.1X enterprise network requires a pre-configured profile")
		return m, nil
	}
	cmd := m.openPasswordPrompt(pwdConnect, ap.SSID, nm.SavedConnection{})
	return m, cmd
}

func (m Model) targetDevice() string {
	if m.ifaceOverride != "" {
		return m.ifaceOverride
	}
	return m.wifi.Device
}

func (m *Model) setAPs(aps []nm.AccessPoint) {
	m.aps = aps
	m.applyFilter()
}

func (m *Model) applyFilter() {
	var selectedKey string
	if cur := m.table.Cursor(); cur >= 0 && cur < len(m.visible) {
		selectedKey = apKey(m.visible[cur])
	}

	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	m.visible = make([]nm.AccessPoint, 0, len(m.aps))
	for _, ap := range m.aps {
		if q == "" || strings.Contains(strings.ToLower(ap.SSID), q) {
			m.visible = append(m.visible, ap)
		}
	}
	sortAPs(m.visible, m.sort)

	rows := make([]table.Row, 0, len(m.visible))
	for _, ap := range m.visible {
		name := nm.SanitizeSSID(ap.SSID)
		if name == "" {
			name = "(hidden network)"
		}
		marker := ""
		if ap.InUse {
			marker = "*"
		}
		rows = append(rows, table.Row{
			marker,
			signalBars(ap.Signal),
			name,
			nm.SecurityLabel(ap.Security),
			ap.Chan,
		})
	}
	m.table.SetRows(rows)

	if selectedKey != "" {
		for i, ap := range m.visible {
			if apKey(ap) == selectedKey {
				m.table.SetCursor(i)
				return
			}
		}
	}

	if cur := m.table.Cursor(); cur >= len(rows) {
		if len(rows) == 0 {
			m.table.SetCursor(0)
		} else {
			m.table.SetCursor(len(rows) - 1)
		}
	}
}

// apKey identifies an access point across list updates. Hidden networks have
// no SSID, so their BSSID is the only stable key.
func apKey(ap nm.AccessPoint) string {
	if ap.SSID != "" {
		return ap.SSID
	}
	return ap.BSSID
}

// sortAPs orders access points for display, keeping the active connection(s)
// first regardless of the chosen sort mode.
func sortAPs(aps []nm.AccessPoint, mode sortMode) {
	sort.SliceStable(aps, func(i, j int) bool {
		if aps[i].InUse != aps[j].InUse {
			return aps[i].InUse
		}
		switch mode {
		case sortName:
			ni, nj := strings.ToLower(aps[i].SSID), strings.ToLower(aps[j].SSID)
			if ni != nj {
				return ni < nj
			}
		case sortChannel:
			ci, cj := channelNumber(aps[i].Chan), channelNumber(aps[j].Chan)
			if ci != cj {
				return ci < cj
			}
		case sortSecurity:
			si, sj := nm.SecurityLabel(aps[i].Security), nm.SecurityLabel(aps[j].Security)
			if si != sj {
				return si < sj
			}
		}
		return aps[i].Signal > aps[j].Signal
	})
}

func channelNumber(ch string) int {
	n, err := strconv.Atoi(strings.TrimSpace(ch))
	if err != nil {
		return 1 << 30
	}
	return n
}

func (m Model) selectedAP() nm.AccessPoint {
	i := m.table.Cursor()
	if i >= 0 && i < len(m.visible) {
		return m.visible[i]
	}
	return nm.AccessPoint{}
}

func (m Model) savedFor(ssid string) *nm.SavedConnection {
	if ssid == "" {
		return nil
	}
	for i := range m.saved {
		conn := &m.saved[i]
		if conn.Type != "" && conn.Type != "802-11-wireless" {
			continue
		}
		// Match on the profile's SSID: users can rename profiles, so the
		// profile Name is not a reliable key.
		if conn.SSID == ssid {
			return conn
		}
		// Fall back to the profile name when the SSID lookup failed.
		if conn.SSID == "" && conn.Name == ssid {
			return conn
		}
	}
	return nil
}
