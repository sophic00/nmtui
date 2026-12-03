package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
)

func defaultListColumns(innerWidth int) []tableColumn {
	if innerWidth <= 0 {
		innerWidth = 78
	}
	switch {
	case innerWidth >= 66:
		// Overhead: 2 (gutter) + 2 (right/scroll) + 5*2 (gaps) = 14
		// Fixed cols: 1 + 9 + 4 + 14 + 3 = 31 => total non-SSID = 45
		ssidW := innerWidth - 45
		if ssidW < 14 {
			ssidW = 14
		}
		return []tableColumn{
			{Title: "", Width: 1},
			{Title: "SIGNAL", Width: 9},
			{Title: "SSID", Width: ssidW},
			{Title: "BAND", Width: 4},
			{Title: "SECURITY", Width: 14},
			{Title: "CH", Width: 3, RightAlign: true},
		}
	case innerWidth >= 48:
		// Overhead: 2 + 2 + 4*2 = 12
		// Fixed cols: 1 + 9 + 12 + 3 = 25 => total non-SSID = 37
		ssidW := innerWidth - 37
		if ssidW < 10 {
			ssidW = 10
		}
		return []tableColumn{
			{Title: "", Width: 1},
			{Title: "SIGNAL", Width: 9},
			{Title: "SSID", Width: ssidW},
			{Title: "SECURITY", Width: 12},
			{Title: "CH", Width: 3, RightAlign: true},
		}
	default:
		// Overhead: 2 + 2 + 3*2 = 10
		// Fixed cols: 1 + 4 + 8 = 13 => total non-SSID = 23
		ssidW := innerWidth - 23
		if ssidW < 8 {
			ssidW = 8
		}
		return []tableColumn{
			{Title: "", Width: 1},
			{Title: "SIG", Width: 4},
			{Title: "SSID", Width: ssidW},
			{Title: "SEC", Width: 8},
		}
	}
}

func (m *Model) syncSortColumn() {
	cols := m.table.Columns()
	target := -1
	for i, c := range cols {
		switch m.sort {
		case sortSignal:
			if c.Title == "SIGNAL" || c.Title == "SIG" {
				target = i
			}
		case sortName:
			if c.Title == "SSID" {
				target = i
			}
		case sortChannel:
			if c.Title == "CH" {
				target = i
			}
		case sortSecurity:
			if c.Title == "SECURITY" || c.Title == "SEC" {
				target = i
			}
		}
	}
	m.table.SetSortColumn(target)
}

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

	case key.Matches(msg, keys.Help):
		m.helpReturn = modeList
		m.mode = modeHelp
		return m, nil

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
				keys.SwitchTab, keys.Hidden, keys.Device, keys.Details, keys.Sort,
			) {
				return m, nil
			}
			m.table.UpdateKey(msg)
			return m, nil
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
		m.syncSortColumn()
		m.applyFilter()
		m.setInfo("sorted by " + m.sort.String())
		return m, nil

	case key.Matches(msg, keys.SavedNetwork, keys.SwitchTab):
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

	m.table.UpdateKey(msg)
	return m, nil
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
	m.rebuildListRows()

	if selectedKey != "" {
		for i, ap := range m.visible {
			if apKey(ap) == selectedKey {
				m.table.SetCursor(i)
				return
			}
		}
	}

	if cur := m.table.Cursor(); cur >= len(m.visible) {
		if len(m.visible) == 0 {
			m.table.SetCursor(0)
		} else {
			m.table.SetCursor(len(m.visible) - 1)
		}
	}
}

func (m *Model) rebuildListRows() {
	cols := m.table.Columns()
	numCols := len(cols)
	ssidWidth := 24
	for _, c := range cols {
		if c.Title == "SSID" {
			ssidWidth = c.Width
			break
		}
	}

	rows := make([]tableRow, 0, len(m.visible))
	for _, ap := range m.visible {
		name := nm.SanitizeSSID(ap.SSID)
		hidden := name == ""
		if hidden {
			name = "(hidden network)"
		}
		isSaved := !hidden && m.savedFor(ap.SSID) != nil

		statusCell := tableCell{Plain: "", Style: dimStyle}
		if ap.InUse {
			statusCell = tableCell{Plain: "●", Style: okBoldStyle}
		}

		bars := signalBars(ap.Signal)
		if bars == "" {
			bars = "    "
		}
		sigStyle := signalStyle(ap.Signal)
		pctText := fmt.Sprintf("%3d%%", ap.Signal)
		sigFullCell := tableCell{
			Plain: fmt.Sprintf("%s %s", bars, pctText),
			Spans: []textSpan{
				{Text: bars, Style: sigStyle},
				{Text: " ", Style: dimStyle},
				{Text: pctText, Style: subtleStyle},
			},
		}
		sigCompactCell := tableCell{
			Plain: bars,
			Style: sigStyle,
		}

		nameStyle := textStyle
		if ap.InUse {
			nameStyle = okBoldStyle
		} else if hidden {
			nameStyle = dimStyle
		}
		var ssidCell tableCell
		if isSaved && ssidWidth >= 6 {
			// Reserve 2 cells so the saved badge never clips off long SSIDs.
			shown := truncateCell(name, ssidWidth-2)
			ssidCell = tableCell{
				Plain: name,
				Spans: []textSpan{
					{Text: shown, Style: nameStyle},
					{Text: " ", Style: dimStyle},
					{Text: "★", Style: warnStyle},
				},
			}
		} else {
			ssidCell = tableCell{
				Plain: name,
				Style: nameStyle,
			}
		}

		band := freqBand(ap.Freq, ap.Chan)
		bandCell := tableCell{
			Plain: band,
			Style: bandStyle(band),
		}

		secLabel := nm.SecurityLabel(ap.Security)
		secCell := tableCell{
			Plain: secLabel,
			Style: securityStyle(ap.Security),
		}

		chanCell := tableCell{
			Plain: ap.Chan,
			Style: dimStyle,
		}

		var cells []tableCell
		switch numCols {
		case 6:
			cells = []tableCell{statusCell, sigFullCell, ssidCell, bandCell, secCell, chanCell}
		case 5:
			cells = []tableCell{statusCell, sigFullCell, ssidCell, secCell, chanCell}
		default:
			cells = []tableCell{statusCell, sigCompactCell, ssidCell, secCell}
		}
		rows = append(rows, tableRow{Cells: cells})
	}
	m.table.SetRows(rows)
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

// apForSaved locates a matching nearby access point for a saved profile.
func (m Model) apForSaved(c nm.SavedConnection) *nm.AccessPoint {
	target := savedDisplayName(c)
	if target == "" {
		return nil
	}
	for i := range m.aps {
		if m.aps[i].SSID == target {
			return &m.aps[i]
		}
	}
	return nil
}
