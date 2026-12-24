package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
)

const splitPaneMinWidth = 104

// Busy, info, warning and error texts often contain SSIDs or profile names, so
// all of them are sanitized here.

func (m *Model) setBusy(s string) {
	s = nm.SanitizeSSID(s)
	if m.busy == s {
		return
	}
	m.busy = s
	m.layout()
}

func (m *Model) clearStatus() {
	m.msgGen++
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
	s = nm.SanitizeSSID(s)
	m.msgGen++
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
	s = nm.SanitizeSSID(s)
	m.msgGen++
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
	msg := nm.SanitizeSSID(strings.Join(strings.Fields(err.Error()), " "))
	m.msgGen++
	if m.errMsg == msg && m.info == "" && m.warnMsg == "" {
		return
	}
	m.errMsg = msg
	m.info = ""
	m.warnMsg = ""
	m.layout()
}

func (m Model) isMutatingBusy() bool {
	return m.busy != "" && m.busy != "scanning" && m.mode != modeSpeedtest
}

func (m Model) panelWidths(totalWidth int) (listPanelW, inspectorW int) {
	if totalWidth < splitPaneMinWidth {
		return totalWidth, 0
	}
	inspectorW = totalWidth * 36 / 100
	if inspectorW < 34 {
		inspectorW = 34
	}
	if inspectorW > 44 {
		inspectorW = 44
	}
	listPanelW = totalWidth - inspectorW - 1
	return listPanelW, inspectorW
}

func (m *Model) layout() {
	if m.width == 0 {
		return
	}

	listPanelW, inspectorW := m.panelWidths(m.width)
	innerW := listPanelW - 2
	if innerW < 16 {
		innerW = 16
	}

	m.table.SetColumns(defaultListColumns(innerW))
	m.table.SetWidth(innerW)
	m.syncSortColumn()
	m.rebuildListRows()

	m.savedTable.SetColumns(defaultSavedColumns(innerW))
	m.savedTable.SetWidth(innerW)
	m.rebuildSavedTable()

	if inspectorW > 0 {
		m.listPanelRightX = listPanelW
	} else {
		m.listPanelRightX = 0
	}

	// Fixed vertical chrome for list/saved views:
	//   header (2) + tabBar (1) + panel borders (2) + footer rule (1) + helpLines
	reserved := 6 + len(m.helpLines())
	if m.filterBarVisible() {
		reserved++
	}
	_, statusLines := m.statusMessage()
	if statusLines > 0 {
		reserved += statusLines
	}
	if m.isMutatingBusy() {
		reserved++
	}

	h := m.height - reserved
	if h < 3 {
		h = 3
	}
	m.table.SetHeight(h)
	m.savedTable.SetHeight(h)

	// Record mouse hit-testing coordinates.
	m.tabBarY = 2
	if m.filterBarVisible() {
		m.listDataTopY = 7 // header(2) + tab(1) + filter(1) + panelTop(1) + colHeader(1) + colRule(1)
	} else {
		m.listDataTopY = 6 // header(2) + tab(1) + panelTop(1) + colHeader(1) + colRule(1)
	}
	m.syncTabBounds()

	filterW := m.width - 36
	if filterW < 12 {
		filterW = 12
	}
	m.filter.Width = filterW
	m.savedFilter.Width = filterW
}

func (m *Model) syncTabBounds() {
	nearbyLabel := m.nearbyTabText()
	savedLabel := m.savedTabText()
	nearbyW := lipgloss.Width(tabActiveStyle.Render(nearbyLabel))
	savedW := lipgloss.Width(tabActiveStyle.Render(savedLabel))
	m.nearbyTabEndX = nearbyW
	m.savedTabStartX = nearbyW + 1
	m.savedTabEndX = m.savedTabStartX + savedW
}

func (m Model) nearbyTabText() string {
	if len(m.aps) > 0 {
		if len(m.visible) != len(m.aps) {
			return fmt.Sprintf("Nearby %d/%d", len(m.visible), len(m.aps))
		}
		return fmt.Sprintf("Nearby (%d)", len(m.aps))
	}
	return "Nearby"
}

func (m Model) savedTabText() string {
	if len(m.saved) > 0 {
		if len(m.savedVisible) != len(m.saved) {
			return fmt.Sprintf("Saved %d/%d", len(m.savedVisible), len(m.saved))
		}
		return fmt.Sprintf("Saved (%d)", len(m.saved))
	}
	return "Saved"
}

// helpLines returns the help bar for the current mode.
func (m Model) helpLines() []string {
	maxLines := 2
	if m.height > 0 && m.height < 18 {
		maxLines = 1
	}
	return footerLines(m.footerBindings(), m.width, maxLines)
}

// statusMessage returns the current status banner wrapped to the terminal
// width, along with the number of lines it occupies.
func (m Model) statusMessage() (string, int) {
	var msg, prefix string
	var prefixStyle, msgStyle lipgloss.Style
	switch {
	case m.errMsg != "":
		msg, prefix, prefixStyle, msgStyle = m.errMsg, "✗ ", errBold, errStyle
	case m.warnMsg != "":
		msg, prefix, prefixStyle, msgStyle = m.warnMsg, "! ", warnBold, warnStyle
	case m.info != "":
		msg, prefix, prefixStyle, msgStyle = m.info, "✓ ", okBoldStyle, okStyle
	default:
		return "", 0
	}
	raw := prefix + msg
	if m.width > 0 {
		raw = lipgloss.NewStyle().Width(m.width).Render(raw)
	}
	rawLines := strings.Split(raw, "\n")
	// Never let a long message push the rest of the UI off a short terminal.
	maxLines := 6
	if m.height > 0 && m.height < 20 {
		maxLines = 3
	}
	if len(rawLines) > maxLines {
		rawLines = rawLines[:maxLines]
		rawLines[maxLines-1] = truncateCell(strings.TrimRight(rawLines[maxLines-1], " ")+strings.Repeat(" ", m.width), m.width)
	}
	for i, l := range rawLines {
		if i == 0 && strings.HasPrefix(l, prefix) {
			rawLines[i] = prefixStyle.Render(prefix) + msgStyle.Render(strings.TrimPrefix(l, prefix))
		} else {
			rawLines[i] = msgStyle.Render(l)
		}
	}
	return strings.Join(rawLines, "\n"), len(rawLines)
}

func (m Model) renderWidth() int {
	if m.width > 0 {
		return m.width
	}
	return 80
}

func (m Model) View() string {
	width := m.renderWidth()
	var sections []string

	sections = append(sections, m.headerView(width))

	// Centered modal modes keep the top telemetry header visible and frame the
	// dialog cleanly inside the workspace canvas.
	if m.isModalMode() {
		var modal string
		switch m.mode {
		case modePassword:
			modal = m.passwordModalView()
		case modeHiddenSSID:
			modal = m.hiddenModalView()
		case modeConfirm:
			modal = m.confirmModalView()
		case modeSpeedtest:
			modal = m.speedView()
		case modeDetails:
			modal = m.detailsView()
		case modeHelp:
			modal = m.helpModalView()
		}

		msg, msgLines := m.statusMessage()
		modalH := strings.Count(modal, "\n") + 1
		if m.height > 0 {
			availH := m.height - 2 - msgLines // header takes 2 lines
			if availH > modalH {
				modal = lipgloss.Place(width, availH, lipgloss.Center, lipgloss.Center, modal)
			} else if width > 0 {
				modal = lipgloss.PlaceHorizontal(width, lipgloss.Center, modal)
			}
		}
		sections = append(sections, modal)
		if msg != "" {
			sections = append(sections, msg)
		}
		return strings.Join(sections, "\n")
	}

	// Tab bar + live filter/sort chips.
	sections = append(sections, m.tabBarView(width))

	// Optional inline filter bar directly above the list.
	if m.filterBarVisible() {
		sections = append(sections, m.filterBarView(width))
	}

	// Main workspace (single-pane or split-pane with live Inspector).
	sections = append(sections, m.workspaceView(width))

	// Status toast and mutating busy action banner.
	if msg, _ := m.statusMessage(); msg != "" {
		sections = append(sections, msg)
	}
	if m.isMutatingBusy() {
		sections = append(sections, m.busyBannerView(width))
	}

	// Footer keybinding bar.
	sections = append(sections, renderSubtleRule(width))
	sections = append(sections, strings.Join(m.helpLines(), "\n"))

	return strings.Join(sections, "\n")
}

// modalChrome counts the lines around a compact modal's content: two borders, a
// rule and the key hints. Tall terminals get three more lines of padding.
const modalChrome = 4

// modalLines returns how many content lines a compact modal can show, or 0 when
// the terminal height is unknown.
func (m Model) modalLines() int {
	if m.height <= 0 {
		return 0
	}
	_, msgLines := m.statusMessage()
	return max(1, m.height-2-msgLines-modalChrome) // the header takes 2 lines
}

// modal renders a dialog that always fits the terminal height. When space is
// tight it first gives up blank lines and padding, then shows a scrollable
// window of the content. The key hints stay visible throughout.
func (m Model) modal(title, content string, width int, border lipgloss.TerminalColor, hints ...[2]string) string {
	ruleW := width - 6
	content = strings.Trim(content, "\n")
	lines := strings.Split(content, "\n")
	avail := m.modalLines()
	if avail == 0 || len(lines)+3 <= avail {
		body := content + "\n\n" + renderSubtleRule(ruleW) + "\n" + keyHintLine(hints...)
		return renderModal(title, body, width, border, true)
	}

	if len(lines) > avail {
		dense := make([]string, 0, len(lines))
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				dense = append(dense, l)
			}
		}
		if len(dense) <= avail {
			lines = dense
		} else {
			start := min(m.modalScroll, len(lines)-avail)
			scroll := [2]string{"↑/↓", fmt.Sprintf("%d%%", start*100/(len(lines)-avail))}
			if ruleW >= 42 {
				scroll[1] = "scroll " + scroll[1]
			}
			hints = append([][2]string{hints[0], scroll}, hints[1:]...)
			lines = lines[start : start+avail]
		}
	}
	body := strings.Join(lines, "\n") + "\n" + renderSubtleRule(ruleW) + "\n" + keyHintLine(hints...)
	return renderModal(title, body, width, border, false)
}

func (m Model) isModalMode() bool {
	switch m.mode {
	case modePassword, modeHiddenSSID, modeConfirm, modeSpeedtest, modeDetails, modeHelp:
		return true
	default:
		return false
	}
}

func (m Model) headerView(width int) string {
	// Brand pill contains "nmt " with balanced horizontal padding.
	brand := brandStyle.Render(" nmt ")

	radio := offStyle.Render("○ OFF")
	if m.status.WifiEnabled {
		radio = onStyle.Render("● ON")
	}

	// Right-aligned passive scanning indicator (prevents table jitter on rescan).
	right := ""
	if m.busy == "scanning" {
		right = m.spinner.View() + " " + accentStyle.Render("scanning…")
	} else if len(m.wifi.Devices) > 1 && width >= 78 {
		right = dimStyle.Render("D: switch iface")
	}

	left := brand + "  " + radio
	rightW := lipgloss.Width(right)
	budget := width - rightW
	if rightW > 0 {
		budget -= 2 // minimum gap between left and right
	}

	// Add interface chip if room permits.
	if m.wifi.Device != "" {
		devLabel := m.wifi.Device
		if len(m.wifi.Devices) > 1 {
			idx := deviceIndex(m.wifi.Devices, m.wifi.Device)
			if idx > 0 {
				devLabel = fmt.Sprintf("%s %d/%d", m.wifi.Device, idx, len(m.wifi.Devices))
			}
		}
		chip := chipStyle.Render(devLabel)
		if lipgloss.Width(left)+2+lipgloss.Width(chip) <= budget {
			left += "  " + chip
		}
	}

	// Add active connection telemetry if room permits.
	sep := dimStyle.Render("│")
	if m.wifi.Active.Name != "" {
		rem := budget - lipgloss.Width(left) - 4 // "  │  "
		if rem >= 6 {
			connName := nm.SanitizeSSID(m.wifi.Active.Name)
			ipPart := ""
			if m.wifi.IP != "" {
				ipPart = " " + dimStyle.Render(ipOnly(m.wifi.IP))
			}
			notePart := ""
			if c := connectivityNote(m.status.Connectivity); c != "" {
				notePart = " " + warnStyle.Render("· "+c)
			}

			extraW := lipgloss.Width(ipPart) + lipgloss.Width(notePart)
			if lipgloss.Width(connName)+2+extraW <= rem {
				left += "  " + sep + "  " + okBoldStyle.Render("● ") + okStyle.Render(connName) + ipPart + notePart
			} else if lipgloss.Width(connName)+2 <= rem {
				left += "  " + sep + "  " + okBoldStyle.Render("● ") + okStyle.Render(connName)
			} else {
				left += "  " + sep + "  " + okBoldStyle.Render("● ") + okStyle.Render(truncateCell(connName, rem-2))
			}
		}
	} else if m.stateLoaded && m.status.WifiEnabled {
		notConn := "  " + sep + "  " + dimStyle.Render("not connected")
		if lipgloss.Width(left)+lipgloss.Width(notConn) <= budget {
			left += notConn
		}
	}

	// Compose single-line header strictly within width.
	leftW := lipgloss.Width(left)
	var line string
	if right != "" && leftW+2+rightW <= width {
		gap := width - leftW - rightW
		line = left + strings.Repeat(" ", gap) + right
	} else if leftW > width {
		line = lipgloss.NewStyle().MaxWidth(width).Render(left)
	} else {
		line = left
	}

	return line + "\n" + renderRule(width)
}

func (m Model) tabBarView(width int) string {
	nearbyLabel := m.nearbyTabText()
	savedLabel := m.savedTabText()

	var nearbyTab, savedTab string
	if m.mode == modeSaved {
		nearbyTab = tabInactiveStyle.Render(nearbyLabel)
		savedTab = tabActiveStyle.Render(savedLabel)
	} else {
		nearbyTab = tabActiveStyle.Render(nearbyLabel)
		savedTab = tabInactiveStyle.Render(savedLabel)
	}
	left := nearbyTab + " " + savedTab

	var rightParts []string
	if m.mode == modeList {
		if !m.filtering && m.filter.Value() != "" {
			q := truncateCell(m.filter.Value(), 16)
			rightParts = append(rightParts, chipAccentStyle.Render("/"+q+" ×"))
		}
		rightParts = append(rightParts, chipStyle.Render("sort: "+m.sort.String()))
	} else if m.mode == modeSaved {
		if q := m.savedFilter.Value(); !m.filtering && q != "" {
			rightParts = append(rightParts, chipAccentStyle.Render("/"+truncateCell(nm.SanitizeSSID(q), 16)+" ×"))
		}
		rightParts = append(rightParts, chipStyle.Render("tab: nearby"))
	}

	leftW := lipgloss.Width(left)
	var right string
	for i := 0; i < len(rightParts); i++ {
		cand := strings.Join(rightParts[i:], " ")
		if leftW+2+lipgloss.Width(cand) <= width {
			right = cand
			break
		}
	}

	if right != "" {
		gap := width - leftW - lipgloss.Width(right)
		return left + strings.Repeat(" ", gap) + right
	}
	if leftW > width {
		return lipgloss.NewStyle().MaxWidth(width).Render(left)
	}
	return left
}

func (m Model) filterBarView(width int) string {
	matchTxt := fmt.Sprintf("%d/%d", len(m.visible), len(m.aps))
	if m.mode == modeSaved {
		matchTxt = fmt.Sprintf("%d/%d", len(m.savedVisible), len(m.saved))
	}
	hint := dimStyle.Render(matchTxt + "  ·  enter keep · esc clear")
	hintW := lipgloss.Width(hint)

	inp := *m.activeFilter()
	// Reserve space for "▌ " (2) + prompt "/ " (2) + cursor (1) + gap (2) + hintW.
	avail := width - hintW - 8
	if avail < 10 {
		hint = dimStyle.Render(matchTxt)
		hintW = lipgloss.Width(hint)
		avail = width - hintW - 8
	}
	if avail < 6 {
		avail = 6
	}
	inp.Width = avail

	left := accentBold.Render("▌") + " " + inp.View()
	leftW := lipgloss.Width(left)
	if leftW+2+hintW <= width {
		return left + strings.Repeat(" ", width-leftW-hintW) + hint
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(left)
}

func (m Model) workspaceView(width int) string {
	listPanelW, inspectorW := m.panelWidths(width)
	panelH := m.table.Height() + 2
	if m.mode == modeSaved {
		panelH = m.savedTable.Height() + 2
	}
	if panelH < 5 {
		panelH = 5
	}

	var leftPanel, rightPanel string
	if m.mode == modeSaved {
		leftPanel = m.savedPanelView(listPanelW, panelH)
		if inspectorW > 0 {
			rightPanel = m.inspectorSavedView(inspectorW, panelH)
		}
	} else {
		leftPanel = m.listPanelView(listPanelW, panelH)
		if inspectorW > 0 {
			rightPanel = m.inspectorAPView(inspectorW, panelH)
		}
	}

	if inspectorW > 0 {
		return lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, " ", rightPanel)
	}
	return leftPanel
}

func (m Model) listPanelView(width, height int) string {
	innerW := width - 2
	innerH := height - 2

	title := accentBold.Render("Nearby Networks")
	meta := ""
	if len(m.visible) > 0 {
		meta = dimStyle.Render(fmt.Sprintf("%d / %d", m.table.Cursor()+1, len(m.visible)))
	}

	var body string
	switch {
	case m.stateLoaded && !m.status.WifiEnabled:
		body = m.centeredEmpty(innerW, innerH,
			offStyle.Render("○ Wi-Fi is disabled"),
			keyHintLine([2]string{"t", "enable Wi-Fi"}),
		)
	case len(m.visible) == 0:
		switch {
		case m.filter.Value() != "":
			body = m.centeredEmpty(innerW, innerH,
				subtleStyle.Render(fmt.Sprintf("No networks match %q", truncateCell(m.filter.Value(), innerW-22))),
				keyHintLine([2]string{"esc", "clear filter"}),
			)
		case m.busy == "scanning":
			body = m.centeredEmpty(innerW, innerH,
				m.spinner.View()+" "+subtleStyle.Render("Scanning for nearby networks…"),
				"",
			)
		default:
			body = m.centeredEmpty(innerW, innerH,
				subtleStyle.Render("No networks found"),
				keyHintLine([2]string{"r", "rescan"}, [2]string{"h", "hidden network"}),
			)
		}
	default:
		tbl := m.table
		if tbl.Width() <= 0 {
			tbl.SetWidth(innerW)
		}
		body = tbl.View()
	}

	return renderPanel(title, meta, body, width, height, colorBorderFocus)
}

func (m Model) savedPanelView(width, height int) string {
	innerW := width - 2
	innerH := height - 2

	title := accentBold.Render("Saved Profiles")
	meta := ""
	if len(m.savedVisible) > 0 {
		meta = dimStyle.Render(fmt.Sprintf("%d / %d", m.savedTable.Cursor()+1, len(m.savedVisible)))
	}

	var body string
	if len(m.saved) == 0 {
		body = m.centeredEmpty(innerW, innerH,
			subtleStyle.Render("No saved Wi-Fi profiles"),
			keyHintLine([2]string{"r", "reload"}, [2]string{"esc", "back to nearby"}),
		)
	} else if len(m.savedVisible) == 0 {
		body = m.centeredEmpty(innerW, innerH,
			subtleStyle.Render(fmt.Sprintf("No profiles match %q", truncateCell(m.savedFilter.Value(), innerW-22))),
			keyHintLine([2]string{"esc", "clear filter"}),
		)
	} else {
		tbl := m.savedTable
		if tbl.Width() <= 0 {
			tbl.SetWidth(innerW)
		}
		body = tbl.View()
	}

	return renderPanel(title, meta, body, width, height, colorBorderFocus)
}

func (m Model) centeredEmpty(width, height int, primary, secondary string) string {
	content := primary
	if secondary != "" {
		content += "\n\n" + secondary
	}
	if width <= 0 || height <= 0 {
		return content
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) busyBannerView(width int) string {
	left := m.spinner.View() + " " + accentBold.Render(m.busy+"…")
	right := dimStyle.Render("esc: cancel")
	leftW := lipgloss.Width(left)
	rightW := lipgloss.Width(right)
	if leftW+2+rightW <= width {
		return left + strings.Repeat(" ", width-leftW-rightW) + right
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(left)
}

func deviceIndex(devices []string, cur string) int {
	for i, d := range devices {
		if d == cur {
			return i + 1
		}
	}
	return 0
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
