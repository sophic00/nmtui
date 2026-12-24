package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
)

func defaultSavedColumns(innerWidth int) []tableColumn {
	if innerWidth <= 0 {
		innerWidth = 78
	}
	if innerWidth >= 58 {
		// Overhead: 2 (gutter) + 2 (right/scroll) + 3*2 (gaps) = 10
		// Fixed cols: AUTO (11) + STATUS (14) = 25 => avail for NAME+SSID = innerWidth - 35
		avail := innerWidth - 35
		if avail < 16 {
			avail = 16
		}
		nameW := avail * 45 / 100
		if nameW < 10 {
			nameW = 10
		}
		if nameW > 30 {
			nameW = 30
		}
		ssidW := avail - nameW
		if ssidW < 10 {
			ssidW = 10
		}
		return []tableColumn{
			{Title: "NAME", Width: nameW},
			{Title: "SSID", Width: ssidW},
			{Title: "AUTOCONNECT", Width: 11},
			{Title: "STATUS", Width: 14},
		}
	}
	// Compact 3-column layout: NAME, SSID, AUTO
	// Overhead: 2 + 2 + 2*2 = 8; fixed AUTO = 6 => avail = innerWidth - 14
	avail := innerWidth - 14
	if avail < 14 {
		avail = 14
	}
	nameW := avail / 2
	ssidW := avail - nameW
	return []tableColumn{
		{Title: "NAME", Width: nameW},
		{Title: "SSID", Width: ssidW},
		{Title: "AUTO", Width: 6},
	}
}

func (m Model) updateSaved(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		return m.updateFilter(msg)
	}

	// While a mutating action is in flight, esc cancels it and other actions
	// are blocked; navigation still works.
	if m.busy != "" && m.busy != "scanning" {
		switch {
		case msg.String() == "esc":
			if m.actionCancel != nil {
				m.actionCancel()
				m.actionCancel = nil
			}
			return m, nil
		case key.Matches(msg,
			keys.SavedConnect, keys.SavedAutoconnect, keys.SavedPassword,
			keys.SavedForget, keys.SavedReload, keys.SavedNetwork, keys.SwitchTab,
		):
			return m, nil
		}
	}

	switch {
	case key.Matches(msg, keys.Filter):
		return m, m.startFiltering()

	case msg.String() == "esc" && m.clearFilter():
		return m, nil

	case key.Matches(msg, keys.Back, keys.SwitchTab):
		m.mode = modeList
		m.layout()
		return m, nil

	case key.Matches(msg, keys.Help):
		m.helpReturn = modeSaved
		m.mode = modeHelp
		return m, nil

	case key.Matches(msg, keys.Quit):
		m.Shutdown()
		return m, tea.Quit

	case key.Matches(msg, keys.SavedReload):
		m.setBusy("loading saved networks")
		return m, tea.Batch(m.savedCmd(), m.spinner.Tick)

	case key.Matches(msg, keys.SavedConnect):
		conn := m.selectedSaved()
		if conn == nil {
			m.setWarn("no saved network selected")
			return m, nil
		}
		if m.stateLoaded && !m.status.WifiEnabled {
			m.setWarn("Wi-Fi is disabled — enable it from the Nearby tab with t")
			return m, nil
		}
		m.setBusy("connecting to " + savedDisplayName(*conn))
		m.setInfo("")
		ctx := m.beginAction()
		return m, tea.Batch(m.activateSavedCmd(ctx, *conn, "", m.ifaceOverride), m.spinner.Tick)

	case key.Matches(msg, keys.SavedAutoconnect):
		conn := m.selectedSaved()
		if conn == nil {
			m.setWarn("no saved network selected")
			return m, nil
		}
		name := savedDisplayName(*conn)
		enable := conn.Autoconnect != "yes"
		m.setBusy("updating autoconnect for " + name)
		m.setInfo("")
		ctx := m.beginAction()
		return m, tea.Batch(m.autoconnectCmd(ctx, conn.UUID, name, enable), m.spinner.Tick)

	case key.Matches(msg, keys.SavedPassword):
		conn := m.selectedSaved()
		if conn == nil {
			m.setWarn("no saved network selected")
			return m, nil
		}
		if !conn.CanEditPassword() {
			m.setWarn("this profile has no Wi-Fi password to change")
			return m, nil
		}
		cmd := m.openPasswordPrompt(pwdEditPassword, "", *conn)
		return m, cmd

	case key.Matches(msg, keys.SavedForget):
		conn := m.selectedSaved()
		if conn == nil {
			m.setWarn("no saved network selected")
			return m, nil
		}
		m.mode = modeConfirm
		m.confirm = confirmForget
		m.confirmReturn = modeSaved
		m.pendingForget = *conn
		return m, nil
	}

	m.savedTable.UpdateKey(msg)
	return m, nil
}

func (m Model) selectedSaved() *nm.SavedConnection {
	i := m.savedTable.Cursor()
	if i >= 0 && i < len(m.savedVisible) {
		return &m.savedVisible[i]
	}
	return nil
}

func savedDisplayName(c nm.SavedConnection) string {
	if c.SSID != "" {
		return c.SSID
	}
	return c.Name
}

func (m Model) isSavedActive(c nm.SavedConnection) bool {
	if c.UUID != "" && m.wifi.Active.UUID != "" {
		return c.UUID == m.wifi.Active.UUID
	}
	if m.wifi.Active.Name != "" && (c.Name == m.wifi.Active.Name || (c.SSID != "" && c.SSID == m.wifi.Active.Name)) {
		return true
	}
	return false
}

func (m *Model) rebuildSavedTable() {
	// Reloads can reorder profiles, so the cursor follows the selected profile
	// rather than its row number.
	var selected string
	if conn := m.selectedSaved(); conn != nil {
		selected = conn.UUID
	}
	q := strings.ToLower(strings.TrimSpace(m.savedFilter.Value()))
	visible := make([]nm.SavedConnection, 0, len(m.saved))
	cursor := -1
	for _, c := range m.saved {
		if q != "" && !strings.Contains(strings.ToLower(c.Name), q) && !strings.Contains(strings.ToLower(c.SSID), q) {
			continue
		}
		if selected != "" && c.UUID == selected {
			cursor = len(visible)
		}
		visible = append(visible, c)
	}
	m.savedVisible = visible

	numCols := len(m.savedTable.Columns())
	rows := make([]tableRow, 0, len(visible))
	for _, c := range visible {
		name := nm.SanitizeSSID(c.Name)
		ssid := nm.SanitizeSSID(c.SSID)
		ssidStyle := subtleStyle
		if ssid == "" {
			ssid = "(unknown)"
			ssidStyle = dimStyle
		}

		active := m.isSavedActive(c)
		ap := m.apForSaved(c)

		nameStyle := textStyle
		if active {
			nameStyle = okBoldStyle
		}

		auto := "yes"
		autoCell := tableCell{
			Plain: "yes",
			Spans: []textSpan{
				{Text: "● ", Style: okStyle},
				{Text: "yes", Style: okStyle},
			},
		}
		if c.Autoconnect != "yes" {
			auto = "no"
			autoCell = tableCell{
				Plain: auto,
				Spans: []textSpan{
					{Text: "○ ", Style: dimStyle},
					{Text: "no", Style: dimStyle},
				},
			}
		}

		var statusCell tableCell
		switch {
		case active:
			statusCell = tableCell{
				Plain: "connected",
				Spans: []textSpan{
					{Text: "● ", Style: okBoldStyle},
					{Text: "connected", Style: okStyle},
				},
			}
		case ap != nil:
			statusCell = tableCell{
				Plain: "in range",
				Spans: []textSpan{
					{Text: "● ", Style: accentStyle},
					{Text: "in range", Style: accentStyle},
				},
			}
		default:
			statusCell = tableCell{
				Plain: "out of range",
				Spans: []textSpan{
					{Text: "○ ", Style: dimStyle},
					{Text: "out of range", Style: dimStyle},
				},
			}
		}

		cells := []tableCell{
			{Plain: name, Style: nameStyle},
			{Plain: ssid, Style: ssidStyle},
			autoCell,
		}
		if numCols >= 4 {
			cells = append(cells, statusCell)
		}
		rows = append(rows, tableRow{Cells: cells})
	}
	m.savedTable.SetRows(rows)
	if cursor >= 0 {
		m.savedTable.SetCursor(cursor)
	}
}
