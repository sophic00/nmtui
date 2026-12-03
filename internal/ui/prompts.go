package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
)

func (m *Model) openPasswordPrompt(purpose pwdPurpose, ssid string, editConn nm.SavedConnection) tea.Cmd {
	m.mode = modePassword
	m.pwdPurpose = purpose
	m.connectSSID = ssid
	m.editConn = editConn
	m.pwdInput.EchoMode = textinput.EchoPassword
	m.pwdInput.Reset()
	return m.pwdInput.Focus()
}

func (m Model) updatePassword(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.pwdPurpose == pwdEditPassword {
			m.mode = modeSaved
		} else {
			m.mode = modeList
		}
		m.pwdPurpose = pwdConnect
		m.pwdInput.EchoMode = textinput.EchoPassword
		m.pwdInput.Reset()
		return m, nil
	case "enter":
		pw := m.pwdInput.Value()
		if m.pwdPurpose == pwdEditPassword {
			conn := m.editConn
			name := savedDisplayName(conn)
			m.mode = modeSaved
			m.pwdPurpose = pwdConnect
			m.pwdInput.EchoMode = textinput.EchoPassword
			m.pwdInput.Reset()
			m.setBusy("updating password for " + name)
			m.setInfo("")
			ctx := m.beginAction()
			return m, tea.Batch(m.modifyPasswordCmd(ctx, conn.UUID, name, pw), m.spinner.Tick)
		}
		if m.pwdPurpose == pwdHidden {
			ssid := m.connectSSID
			m.mode = modeList
			m.pwdPurpose = pwdConnect
			m.pwdInput.EchoMode = textinput.EchoPassword
			m.pwdInput.Reset()
			m.setBusy("connecting to " + ssid)
			m.setInfo("")
			ctx := m.beginAction()
			return m, tea.Batch(m.connectHiddenCmd(ctx, ssid, pw, m.targetDevice()), m.spinner.Tick)
		}
		ssid := m.connectSSID
		m.mode = modeList
		m.pwdInput.EchoMode = textinput.EchoPassword
		m.pwdInput.Reset()
		m.setBusy("connecting to " + ssid)
		m.setInfo("")
		ctx := m.beginAction()
		return m, tea.Batch(m.connectCmd(ctx, ssid, pw, m.targetDevice()), m.spinner.Tick)
	case "ctrl+r":
		if m.pwdInput.EchoMode == textinput.EchoPassword {
			m.pwdInput.EchoMode = textinput.EchoNormal
		} else {
			m.pwdInput.EchoMode = textinput.EchoPassword
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.pwdInput, cmd = m.pwdInput.Update(msg)
	return m, cmd
}

func (m Model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ret := m.confirmReturn
	if ret == 0 {
		ret = modeList
	}
	switch msg.String() {
	case "y", "Y":
		kind := m.confirm
		forget := m.pendingForget
		m.mode = ret
		m.confirmReturn = modeList
		m.confirm = confirmNone
		m.pendingForget = nm.SavedConnection{}
		switch kind {
		case confirmForget:
			id, name := forget.UUID, savedDisplayName(forget)
			m.setBusy("forgetting " + name)
			m.setInfo("")
			ctx := m.beginAction()
			return m, tea.Batch(m.forgetCmd(ctx, id, name), m.spinner.Tick)
		case confirmDisconnect:
			name := m.wifi.Active.Name
			m.setBusy("disconnecting from " + name)
			m.setInfo("")
			ctx := m.beginAction()
			return m, tea.Batch(m.disconnectCmd(ctx, m.targetDevice()), m.spinner.Tick)
		}
		return m, nil
	case "n", "N", "esc":
		m.mode = ret
		m.confirmReturn = modeList
		m.confirm = confirmNone
		m.pendingForget = nm.SavedConnection{}
		return m, nil
	}
	return m, nil
}

func (m Model) updateDetails(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "i":
		m.mode = modeList
		return m, nil
	case "q":
		m.Shutdown()
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) updateHiddenSSID(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeList
		m.hiddenInput.Reset()
		return m, nil
	case "enter":
		ssid := strings.TrimSpace(m.hiddenInput.Value())
		if ssid == "" {
			m.setWarn("enter the hidden network's SSID")
			return m, nil
		}
		m.hiddenInput.Reset()
		cmd := m.openPasswordPrompt(pwdHidden, ssid, nm.SavedConnection{})
		return m, cmd
	}
	var cmd tea.Cmd
	m.hiddenInput, cmd = m.hiddenInput.Update(msg)
	return m, cmd
}

func (m Model) modalMaxWidth(preferred int) int {
	if m.width <= 0 {
		return preferred
	}
	w := m.width - 4
	if w > preferred {
		w = preferred
	}
	if w < 24 {
		w = m.width
	}
	return w
}
