package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
)

func (m *Model) openPasswordPrompt(purpose pwdPurpose, ssid string, editConn nm.SavedConnection) tea.Cmd {
	m.pwdReturn = modeList
	if m.mode == modeSaved {
		m.pwdReturn = modeSaved
	}
	m.mode = modePassword
	m.pwdPurpose = purpose
	m.connectSSID = ssid
	m.editConn = editConn
	m.resetPasswordInput()
	return m.pwdInput.Focus()
}

func (m *Model) resetPasswordInput() {
	m.pwdNote = ""
	m.pwdInput.EchoMode = textinput.EchoPassword
	m.pwdInput.Reset()
}

func (m *Model) openHiddenPrompt() tea.Cmd {
	m.mode = modeHiddenSSID
	m.hiddenInput.Reset()
	return m.hiddenInput.Focus()
}

func (m Model) updatePassword(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = m.pwdReturn
		m.pwdPurpose = pwdConnect
		m.resetPasswordInput()
		m.layout()
		return m, nil
	case "enter":
		return m.submitPassword()
	case "ctrl+r":
		if m.pwdInput.EchoMode == textinput.EchoPassword {
			m.pwdInput.EchoMode = textinput.EchoNormal
		} else {
			m.pwdInput.EchoMode = textinput.EchoPassword
		}
		return m, nil
	}
	m.pwdNote = ""
	var cmd tea.Cmd
	m.pwdInput, cmd = m.pwdInput.Update(msg)
	return m, cmd
}

func (m Model) submitPassword() (tea.Model, tea.Cmd) {
	pw, purpose, conn := m.pwdInput.Value(), m.pwdPurpose, m.editConn

	security := m.connectSec
	if purpose == pwdEditPassword || purpose == pwdRetrySaved {
		security = conn.KeyMgmt
	}
	// A hidden network's security is unknown, and it may be open.
	if purpose != pwdHidden {
		if err := nm.ValidatePassword(security, pw); err != nil {
			m.pwdNote = err.Error()
			return m, nil
		}
	}

	m.mode = m.pwdReturn
	m.pwdPurpose = pwdConnect
	m.resetPasswordInput()
	m.setInfo("")

	var cmd tea.Cmd
	switch purpose {
	case pwdEditPassword:
		name := savedDisplayName(conn)
		m.setBusy("updating password for " + name)
		cmd = m.modifyPasswordCmd(m.beginAction(), conn.UUID, name, pw)
	case pwdRetrySaved:
		m.setBusy("connecting to " + savedDisplayName(conn))
		cmd = m.activateSavedCmd(m.beginAction(), conn, pw, m.ifaceOverride)
	default:
		m.setBusy("connecting to " + m.connectSSID)
		req := nm.ConnectRequest{SSID: m.connectSSID, Password: pw, Device: m.targetDevice(), Hidden: purpose == pwdHidden}
		if !req.Hidden {
			req.BSSID = m.connectBSSID
		}
		retry := pwdRetry{purpose: purpose, ssid: m.connectSSID, security: security, bssid: req.BSSID}
		cmd = m.connectCmd(m.beginAction(), req, retry)
	}
	return m, tea.Batch(cmd, m.spinner.Tick)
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
		case confirmSpeedtest:
			m.speedAcked = true
			return m, m.startSpeedtest(m.speedPending)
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

// scrollModal moves the help/details window, staying within its content.
func (m *Model) scrollModal(delta int) {
	content := m.helpContent
	if m.mode == modeDetails {
		content = m.detailsContent
	}
	limit := 0
	if avail := m.modalLines(); avail > 0 {
		limit = max(0, strings.Count(content(), "\n")+1-avail)
	}
	m.modalScroll = min(max(m.modalScroll+delta, 0), limit)
}

// handleModalScroll applies a scroll key and reports whether it was one.
func (m *Model) handleModalScroll(key string) bool {
	page := max(1, m.modalLines()-1)
	switch key {
	case "up", "k":
		m.scrollModal(-1)
	case "down", "j":
		m.scrollModal(1)
	case "pgup", "ctrl+u":
		m.scrollModal(-page)
	case "pgdown", "ctrl+d", " ":
		m.scrollModal(page)
	case "home", "g":
		m.scrollModal(-1 << 20)
	case "end", "G":
		m.scrollModal(1 << 20)
	default:
		return false
	}
	return true
}

func (m Model) updateDetails(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.handleModalScroll(msg.String()) {
		return m, nil
	}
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

func (m Model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.handleModalScroll(msg.String()) {
		return m, nil
	}
	switch msg.String() {
	case "esc", "?":
		ret := m.helpReturn
		if ret != modeSaved {
			ret = modeList
		}
		m.mode = ret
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

func (m Model) passwordModalView() string {
	modalW := m.modalMaxWidth(58)
	inputW := modalW - 12
	if inputW < 14 {
		inputW = 14
	}
	inp := m.pwdInput
	inp.Width = inputW

	panelTitle := "Connect"
	targetLabel := nm.SanitizeSSID(m.connectSSID)
	action := "connect"
	switch m.pwdPurpose {
	case pwdEditPassword:
		panelTitle = "Update Password"
		targetLabel = nm.SanitizeSSID(savedDisplayName(m.editConn))
		action = "save"
	case pwdRetrySaved:
		targetLabel = nm.SanitizeSSID(savedDisplayName(m.editConn))
	case pwdHidden:
		panelTitle = "Hidden Network · 2/2"
		targetLabel = nm.SanitizeSSID(m.connectSSID)
	}

	reveal := "show"
	visTag := dimStyle.Render("masked")
	if m.pwdInput.EchoMode == textinput.EchoNormal {
		reveal = "hide"
		visTag = warnStyle.Render("visible")
	}

	var body strings.Builder
	body.WriteString(dimStyle.Render("Network  ") + boldStyle.Render(truncateCell(targetLabel, modalW-18)) + "\n")
	body.WriteString(dimStyle.Render("Echo     ") + visTag + "\n\n")
	body.WriteString(inp.View() + "\n")
	if m.pwdNote != "" {
		body.WriteString(warnStyle.Render("! "+m.pwdNote) + "\n")
	}
	if m.pwdPurpose == pwdHidden {
		body.WriteString("\n" + dimStyle.Render("Leave empty to connect to an open network."))
	}
	return m.modal(panelTitle, body.String(), modalW, colorBorderFocus,
		[2]string{"ctrl+r", reveal}, [2]string{"enter", action}, [2]string{"esc", "cancel"})
}

func (m Model) hiddenModalView() string {
	modalW := m.modalMaxWidth(56)
	inputW := modalW - 12
	if inputW < 14 {
		inputW = 14
	}
	inp := m.hiddenInput
	inp.Width = inputW

	var body strings.Builder
	body.WriteString(subtleStyle.Render("Enter the SSID of the hidden network to join.") + "\n\n")
	body.WriteString(inp.View())
	return m.modal("Hidden Network · 1/2", body.String(), modalW, colorBorderFocus,
		[2]string{"enter", "continue"}, [2]string{"esc", "cancel"})
}

func (m Model) confirmModalView() string {
	modalW := m.modalMaxWidth(56)
	var title, question, note string
	var borderColor lipgloss.TerminalColor = colorWarn

	switch m.confirm {
	case confirmForget:
		title = "Forget Network"
		borderColor = colorDanger
		target := nm.SanitizeSSID(savedDisplayName(m.pendingForget))
		question = errBold.Render("!") + "  Forget saved profile " + boldStyle.Render(truncateCell(target, modalW-28)) + "?"
		note = "Saved credentials and autoconnect settings will be removed."
	case confirmDisconnect:
		title = "Disconnect"
		borderColor = colorWarn
		target := nm.SanitizeSSID(m.wifi.Active.Name)
		question = warnBold.Render("!") + "  Disconnect from " + boldStyle.Render(truncateCell(target, modalW-24)) + "?"
		if dev := m.targetDevice(); dev != "" {
			note = "The active Wi-Fi connection on " + dev + " will be closed."
		} else {
			note = "The active Wi-Fi connection will be closed."
		}
	case confirmSpeedtest:
		title = "Speed Test"
		question = warnBold.Render("!") + "  Run the speed test?"
		note = "It can use an unlimited amount of data."
		if n := m.speedPending.MaxTransfer(); n > 0 {
			note = "It can use up to " + formatBytes(n) + " of data on a fast connection."
		}
		if m.wifi.Metered {
			note += " This connection is marked as metered."
		}
	default:
		title = "Confirm"
		question = "Are you sure?"
	}

	var body strings.Builder
	body.WriteString(question + "\n")
	if note != "" {
		wrappedNote := lipgloss.NewStyle().Width(modalW - 6).Foreground(colorMuted).Render(note)
		body.WriteString("\n" + wrappedNote + "\n")
	}
	return m.modal(title, body.String(), modalW, borderColor,
		[2]string{"y", "confirm"}, [2]string{"n / esc", "cancel"})
}
