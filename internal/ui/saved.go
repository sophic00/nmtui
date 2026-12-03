package ui

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
)

func (m Model) updateSaved(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
			keys.SavedForget, keys.SavedReload, keys.SavedNetwork,
		):
			return m, nil
		}
	}

	switch {
	case key.Matches(msg, keys.Back):
		m.mode = modeList
		m.layout()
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
		name := savedDisplayName(*conn)
		m.setBusy("connecting to " + name)
		m.setInfo("")
		ctx := m.beginAction()
		return m, tea.Batch(m.activateSavedCmd(ctx, conn.UUID, name, m.ifaceOverride), m.spinner.Tick)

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

	// Block single-letter scroll aliases that could be confused with actions.
	switch msg.String() {
	case "b", "u", "d", "f":
		return m, nil
	}
	var cmd tea.Cmd
	m.savedTable, cmd = m.savedTable.Update(msg)
	return m, cmd
}

func (m Model) selectedSaved() *nm.SavedConnection {
	i := m.savedTable.Cursor()
	if i >= 0 && i < len(m.saved) {
		return &m.saved[i]
	}
	return nil
}

func savedDisplayName(c nm.SavedConnection) string {
	if c.SSID != "" {
		return c.SSID
	}
	return c.Name
}

func (m *Model) rebuildSavedTable() {
	rows := make([]table.Row, 0, len(m.saved))
	for _, c := range m.saved {
		name := nm.SanitizeSSID(c.Name)
		ssid := nm.SanitizeSSID(c.SSID)
		if ssid == "" {
			ssid = "(unknown)"
		}
		auto := "yes"
		if c.Autoconnect != "yes" {
			auto = "no"
		}
		rows = append(rows, table.Row{name, ssid, auto})
	}
	m.savedTable.SetRows(rows)
	if cur := m.savedTable.Cursor(); cur >= len(rows) && len(rows) > 0 {
		m.savedTable.SetCursor(len(rows) - 1)
	}
}
