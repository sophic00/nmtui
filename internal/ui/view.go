package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
)

func (m *Model) setBusy(s string) {
	if m.busy == s {
		return
	}
	m.busy = s
	m.layout()
}

func (m *Model) clearStatus() {
	m.stateErr = false
	if m.info == "" && m.warnMsg == "" && m.errMsg == "" {
		return
	}
	m.info = ""
	m.warnMsg = ""
	m.errMsg = ""
	m.layout()
}

func (m *Model) setInfo(s string) {
	m.stateErr = false
	if m.info == s && m.warnMsg == "" && m.errMsg == "" {
		return
	}
	m.info = s
	m.warnMsg = ""
	m.errMsg = ""
	m.layout()
}

func (m *Model) setWarn(s string) {
	m.stateErr = false
	if m.warnMsg == s && m.info == "" && m.errMsg == "" {
		return
	}
	m.warnMsg = s
	m.info = ""
	m.errMsg = ""
	m.layout()
}

func (m *Model) setErr(err error) {
	m.stateErr = false
	msg := err.Error()
	if m.errMsg == msg && m.info == "" && m.warnMsg == "" {
		return
	}
	m.errMsg = msg
	m.info = ""
	m.warnMsg = ""
	m.layout()
}

func (m *Model) layout() {
	if m.width == 0 {
		return
	}

	ssidWidth := m.width - 42
	if ssidWidth < 16 {
		ssidWidth = 16
	} else if ssidWidth > 64 {
		ssidWidth = 64
	}

	cols := []table.Column{
		{Title: "", Width: 2},
		{Title: "SIGNAL", Width: 6},
		{Title: "SSID", Width: ssidWidth},
		{Title: "SECURITY", Width: 16},
		{Title: "CHAN", Width: 4},
	}
	m.table.SetColumns(cols)
	m.table.SetWidth(m.width)

	// Reserved lines: header (1) + blank (1) + blank before help (1) + help lines.
	reserved := 3 + len(m.helpLines())
	if m.filtering {
		reserved += 2
	}
	_, statusLines := m.statusMessage()
	if statusLines > 0 {
		reserved += 1 + statusLines
	}
	if m.busy != "" && m.mode != modeSpeedtest {
		if statusLines == 0 {
			reserved += 2
		} else {
			reserved++
		}
	}

	h := m.height - reserved
	if h < 3 {
		h = 3
	}
	m.table.SetHeight(h)

	// Three columns with Padding(0, 1) add 6 cells of padding.
	nameW, ssidW := 24, 28
	if m.width > nameW+12+6+12 {
		ssidW = m.width - nameW - 12 - 6
	} else if m.width > 42 {
		nameW = 16
		ssidW = max(12, m.width-nameW-12-6)
	}
	m.savedTable.SetColumns([]table.Column{
		{Title: "NAME", Width: nameW},
		{Title: "SSID", Width: ssidW},
		{Title: "AUTOCONNECT", Width: 12},
	})
	m.savedTable.SetWidth(m.width)
	m.savedTable.SetHeight(h)
}

// helpLines returns the help bar for the current mode.
func (m Model) helpLines() []string {
	if m.mode == modeSaved {
		return savedHelpLines(m.width)
	}
	return helpLines(m.width)
}

// statusMessage returns the current status line wrapped to the terminal
// width, along with the number of lines it occupies.
func (m Model) statusMessage() (string, int) {
	var msg, prefix string
	var style lipgloss.Style
	switch {
	case m.errMsg != "":
		msg, prefix, style = m.errMsg, "✗ ", errStyle
	case m.warnMsg != "":
		msg, prefix, style = m.warnMsg, "! ", warnStyle
	case m.info != "":
		msg, prefix, style = m.info, "✓ ", okStyle
	default:
		return "", 0
	}
	text := prefix + msg
	if m.width > 0 {
		text = lipgloss.NewStyle().Width(m.width).Render(text)
	}
	return style.Render(text), strings.Count(text, "\n") + 1
}

func (m Model) renderBox(content string) string {
	style := boxStyle
	if m.width > 0 {
		style = style.MaxWidth(m.width)
	}
	return style.Render(content)
}

func (m Model) View() string {
	var b strings.Builder

	wifiTxt := offStyle.Render("off")
	if m.status.WifiEnabled {
		wifiTxt = onStyle.Render("on")
	}
	header := titleStyle.Render("nmt") +
		"  " + dimStyle.Render("Wi-Fi:") + " " + wifiTxt
	if m.wifi.Device != "" {
		header += "  " + dimStyle.Render("iface:") + " " + m.wifi.Device
	}
	if m.wifi.Active.Name != "" {
		conn := nm.SanitizeSSID(m.wifi.Active.Name)
		if m.wifi.IP != "" {
			conn += " (" + ipOnly(m.wifi.IP) + ")"
		}
		header += "  " + dimStyle.Render("connected:") + " " + okStyle.Render(conn)
		if c := connectivityNote(m.status.Connectivity); c != "" {
			header += "  " + dimStyle.Render("· "+c)
		}
	}
	b.WriteString(header + "\n\n")

	switch m.mode {
	case modePassword:
		title := "Password for " + boldStyle.Render(nm.SanitizeSSID(m.connectSSID))
		switch m.pwdPurpose {
		case pwdEditPassword:
			title = "New password for " + boldStyle.Render(nm.SanitizeSSID(savedDisplayName(m.editConn)))
		case pwdHidden:
			title = "Password for hidden network " + boldStyle.Render(nm.SanitizeSSID(m.connectSSID))
		}
		reveal := "show"
		if m.pwdInput.EchoMode == textinput.EchoNormal {
			reveal = "hide"
		}
		action := "connect"
		if m.pwdPurpose == pwdEditPassword {
			action = "save"
		}
		body := title +
			"\n\n" + m.pwdInput.View() +
			"\n\n" + dimStyle.Render("ctrl+r: "+reveal+"  ·  enter: "+action+"  ·  esc: cancel")
		if m.pwdPurpose == pwdHidden {
			body += "\n" + dimStyle.Render("leave empty for an open network")
		}
		b.WriteString(m.renderBox(body))

	case modeHiddenSSID:
		body := "Hidden network\n\n" + m.hiddenInput.View() +
			"\n\n" + dimStyle.Render("enter: continue  ·  esc: cancel")
		b.WriteString(m.renderBox(body))

	case modeConfirm:
		var q string
		switch m.confirm {
		case confirmForget:
			q = "Forget saved network " + boldStyle.Render(nm.SanitizeSSID(savedDisplayName(m.pendingForget))) + "?"
		case confirmDisconnect:
			q = "Disconnect from " + boldStyle.Render(nm.SanitizeSSID(m.wifi.Active.Name)) + "?"
		default:
			q = "Are you sure?"
		}
		body := q + "\n\n" + dimStyle.Render("y: yes  ·  n/esc: no")
		b.WriteString(m.renderBox(body))

	case modeSpeedtest:
		b.WriteString(m.speedView())

	case modeDetails:
		b.WriteString(m.detailsView())

	case modeSaved:
		if len(m.saved) == 0 {
			b.WriteString(dimStyle.Render("no saved Wi-Fi profiles"))
		} else {
			b.WriteString(m.savedTable.View())
		}

	default:
		switch {
		case m.stateLoaded && !m.status.WifiEnabled:
			b.WriteString(dimStyle.Render("Wi-Fi is disabled — press t to enable"))
		case len(m.visible) == 0:
			if m.busy == "scanning" {
				b.WriteString(dimStyle.Render("scanning for networks…"))
			} else {
				b.WriteString(dimStyle.Render("no networks found — press r to scan"))
			}
		default:
			b.WriteString(m.table.View())
		}
		if m.filtering {
			b.WriteString("\n\n" + m.filter.View())
		}
	}

	msg, _ := m.statusMessage()
	if msg != "" {
		b.WriteString("\n\n" + msg)
	}
	if m.busy != "" && m.mode != modeSpeedtest {
		if msg == "" {
			b.WriteString("\n")
		}
		b.WriteString("\n" + m.spinner.View() + " " + m.busy + "...")
	}

	if m.mode == modeList || m.mode == modeSaved {
		b.WriteString("\n\n" + strings.Join(m.helpLines(), "\n"))
	}
	return b.String()
}

func (m Model) detailsView() string {
	ap := m.detailAP
	name := nm.SanitizeSSID(ap.SSID)
	if name == "" {
		name = "(hidden network)"
	}
	var body strings.Builder
	body.WriteString(boldStyle.Render(name) + "\n\n")
	fields := [][2]string{
		{"signal", fmt.Sprintf("%s  %d%%", signalBars(ap.Signal), ap.Signal)},
		{"security", nm.SecurityLabel(ap.Security)},
		{"bssid", ap.BSSID},
		{"channel", ap.Chan},
		{"frequency", ap.Freq},
		{"rate", ap.Rate},
		{"mode", ap.Mode},
	}
	for _, f := range fields {
		if strings.TrimSpace(f[1]) == "" {
			continue
		}
		fmt.Fprintf(&body, "%s  %s\n", dimStyle.Render(fmt.Sprintf("%-9s", f[0])), f[1])
	}
	body.WriteString("\n" + dimStyle.Render("esc: close"))
	return m.renderBox(body.String())
}

func signalBars(signal int) string {
	switch {
	case signal >= 80:
		return "▂▄▆█"
	case signal >= 55:
		return "▂▄▆ "
	case signal >= 30:
		return "▂▄  "
	case signal > 0:
		return "▂   "
	default:
		return ""
	}
}

func onOffWord(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// ipOnly drops the CIDR suffix nmcli reports (192.168.1.5/24).
func ipOnly(ip string) string {
	if i := strings.IndexByte(ip, '/'); i != -1 {
		return ip[:i]
	}
	return ip
}

// connectivityNote labels degraded connectivity; "full" is the norm and
// needs no note.
func connectivityNote(connectivity string) string {
	switch connectivity {
	case "", "full", "unknown":
		return ""
	default:
		return connectivity
	}
}
