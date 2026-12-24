package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
	"nmtui/internal/speedtest"
)

func (m Model) inspectorAPView(width, height int) string {
	innerW := width - 2
	contentW := innerW - 2 // 1-space side padding inside panel
	if contentW < 16 {
		contentW = 16
	}

	if m.stateLoaded && !m.status.WifiEnabled {
		body := m.centeredEmpty(contentW, height-2,
			offStyle.Render("○ Wi-Fi off"),
			dimStyle.Render("Press t to enable radio"),
		)
		return renderPanel(subtleStyle.Render("Inspector"), "", body, width, height, colorBorder)
	}

	if len(m.visible) == 0 {
		msg := "Select a network to inspect"
		if m.busy == "scanning" {
			msg = "Scanning nearby channels…"
		}
		body := m.centeredEmpty(contentW, height-2, dimStyle.Render(msg), "")
		return renderPanel(subtleStyle.Render("Inspector"), "", body, width, height, colorBorder)
	}

	ap := m.selectedAP()
	name := nm.SanitizeSSID(ap.SSID)
	hidden := name == ""
	if hidden {
		name = "(hidden network)"
	}
	saved := m.savedFor(ap)

	var lines []string
	if hidden {
		lines = append(lines, dimStyle.Render(truncateCell(name, contentW)))
	} else if ap.InUse {
		lines = append(lines, okBoldStyle.Render(truncateCell(name, contentW)))
	} else {
		lines = append(lines, boldStyle.Render(truncateCell(name, contentW)))
	}

	// Status badges row.
	var badges []string
	if ap.InUse {
		badges = append(badges, okStyle.Render("● Connected"))
	} else {
		badges = append(badges, dimStyle.Render("○ Nearby"))
	}
	if saved != nil {
		badges = append(badges, warnStyle.Render("★ Saved"))
	}
	if nm.IsOpenSecurity(ap.Security) {
		badges = append(badges, warnStyle.Render("Open"))
	}
	lines = append(lines, strings.Join(badges, dimStyle.Render("  ·  ")))
	lines = append(lines, "")

	// Signal meter block.
	gaugeW := contentW - 14
	if gaugeW < 8 {
		gaugeW = 8
	}
	if gaugeW > 20 {
		gaugeW = 20
	}
	sigLine := fmt.Sprintf("%s %s %s",
		signalGauge(ap.Signal, gaugeW),
		boldStyle.Render(fmt.Sprintf("%d%%", ap.Signal)),
		signalStyle(ap.Signal).Render(signalQuality(ap.Signal)),
	)
	lines = append(lines, sigLine)
	lines = append(lines, "")

	// Radio & link metadata.
	bandVal := freqBandLong(ap.Freq, ap.Chan)
	if bandVal != "" && ap.Freq != "" {
		bandVal += " (" + ap.Freq + ")"
	} else if bandVal == "" {
		bandVal = ap.Freq
	}
	linkFields := [][2]string{
		{"Security", nm.SecurityLabel(ap.Security)},
		{"Band", bandVal},
		{"Channel", ap.Chan},
		{"Rate", ap.Rate},
		{"BSSID", ap.BSSID},
		{"Mode", ap.Mode},
	}
	for _, f := range linkFields {
		if strings.TrimSpace(f[1]) == "" {
			continue
		}
		lines = append(lines, renderKV(f[0], f[1], 10, contentW))
	}

	if len(ap.Others) > 0 {
		lines = append(lines, renderKV("Also on", otherAPsSummary(ap), 10, contentW))
	}

	// Saved profile & active session details.
	var extraLines []string
	if saved != nil {
		autoWord := "off"
		if saved.Autoconnect == "yes" {
			autoWord = "on"
		}
		extraLines = append(extraLines, renderKV("Profile", nm.SanitizeSSID(saved.Name)+" (auto: "+autoWord+")", 10, contentW))
	}
	if ap.InUse {
		if m.wifi.IP != "" {
			extraLines = append(extraLines, renderKV("IP", ipOnly(m.wifi.IP), 10, contentW))
		}
		if c := connectivityNote(m.status.Connectivity); c != "" {
			extraLines = append(extraLines, dimStyle.Render(padCell("Status", 10, false))+" "+warnStyle.Render(c))
		}
		if m.speedLastResult != nil && m.speedLastSSID == m.wifi.Active.Name {
			r := m.speedLastResult
			speedTxt := fmt.Sprintf("↓ %s  ↑ %s",
				speedtest.FormatMbps(r.DownloadMbps),
				speedtest.FormatMbps(r.UploadMbps),
			)
			extraLines = append(extraLines, renderKV("Speed", speedTxt, 10, contentW))
			if m.speedOffRoute(r.Interface) {
				extraLines = append(extraLines, renderKV("", "measured via "+r.Interface, 10, contentW))
			}
		}
	}
	if len(extraLines) > 0 {
		lines = append(lines, "")
		lines = append(lines, extraLines...)
	}

	// Contextual action hint pinned near bottom when vertical space allows.
	var hint string
	switch {
	case ap.InUse:
		hint = keyHintLine([2]string{"d", "disconnect"}, [2]string{"s", "speedtest"})
	case hidden:
		hint = keyHintLine([2]string{"h", "join hidden"})
	case saved != nil:
		hint = keyHintLine([2]string{"enter", "connect"}, [2]string{"f", "forget"})
	case nm.IsEnterprise(ap.Security):
		hint = warnStyle.Render("802.1X requires saved profile")
	default:
		hint = keyHintLine([2]string{"enter", "connect"}, [2]string{"i", "details"})
	}

	body := padInspectorBody(lines, hint, contentW, height-2)
	return renderPanel(subtleStyle.Render("Inspector"), "", body, width, height, colorBorder)
}

func (m Model) inspectorSavedView(width, height int) string {
	innerW := width - 2
	contentW := innerW - 2
	if contentW < 16 {
		contentW = 16
	}

	conn := m.selectedSaved()
	if conn == nil {
		body := m.centeredEmpty(contentW, height-2,
			dimStyle.Render("No saved profile selected"),
			"",
		)
		return renderPanel(subtleStyle.Render("Profile"), "", body, width, height, colorBorder)
	}

	name := nm.SanitizeSSID(conn.Name)
	ssid := nm.SanitizeSSID(conn.SSID)
	if ssid == "" {
		ssid = "(unknown)"
	}
	active := m.isSavedActive(*conn)
	ap := m.apForSaved(*conn)

	var lines []string
	if active {
		lines = append(lines, okBoldStyle.Render(truncateCell(name, contentW)))
	} else {
		lines = append(lines, boldStyle.Render(truncateCell(name, contentW)))
	}

	switch {
	case active:
		lines = append(lines, okStyle.Render("● Active connection"))
	case ap != nil:
		lines = append(lines, accentStyle.Render("● In range"))
	default:
		lines = append(lines, dimStyle.Render("○ Out of range"))
	}
	lines = append(lines, "")

	if ap != nil {
		gaugeW := contentW - 14
		if gaugeW < 8 {
			gaugeW = 8
		}
		if gaugeW > 20 {
			gaugeW = 20
		}
		lines = append(lines, fmt.Sprintf("%s %s %s",
			signalGauge(ap.Signal, gaugeW),
			boldStyle.Render(fmt.Sprintf("%d%%", ap.Signal)),
			signalStyle(ap.Signal).Render(signalQuality(ap.Signal)),
		))
		lines = append(lines, "")
	}

	lines = append(lines, renderKV("SSID", ssid, 10, contentW))
	autoTxt := dimStyle.Render("disabled")
	if conn.Autoconnect == "yes" {
		autoTxt = okStyle.Render("enabled")
	}
	lines = append(lines, dimStyle.Render(padCell("Auto", 10, false))+" "+autoTxt)
	if conn.UUID != "" {
		lines = append(lines, renderKV("UUID", conn.UUID, 10, contentW))
	}
	if ap != nil {
		lines = append(lines, "")
		lines = append(lines, renderKV("Security", nm.SecurityLabel(ap.Security), 10, contentW))
		if b := freqBandLong(ap.Freq, ap.Chan); b != "" {
			lines = append(lines, renderKV("Band", b, 10, contentW))
		}
		if ap.Chan != "" {
			lines = append(lines, renderKV("Channel", ap.Chan, 10, contentW))
		}
	}

	hint := keyHintLine([2]string{"enter", "connect"}, [2]string{"a", "auto"}, [2]string{"e", "pass"})
	body := padInspectorBody(lines, hint, contentW, height-2)
	return renderPanel(subtleStyle.Render("Profile"), "", body, width, height, colorBorder)
}

func padInspectorBody(lines []string, hint string, contentW, innerH int) string {
	// Reserve 2 rows at bottom for divider + hint if enough height.
	showHint := hint != "" && innerH >= len(lines)+3
	var out []string
	for _, l := range lines {
		out = append(out, " "+l)
	}
	if showHint {
		for len(out) < innerH-2 {
			out = append(out, "")
		}
		out = append(out, " "+renderSubtleRule(contentW))
		out = append(out, " "+hint)
	}
	return strings.Join(out, "\n")
}

// otherAPsSummary lists where else a network is available, e.g.
// "2.4G ch 6 (70%), 5G ch 44 (55%)".
func otherAPsSummary(ap nm.AccessPoint) string {
	parts := make([]string, 0, len(ap.Others))
	for _, o := range ap.Others {
		parts = append(parts, fmt.Sprintf("%s ch %s (%d%%)", freqBand(o.Freq, o.Chan), o.Chan, o.Signal))
	}
	return strings.Join(parts, ", ")
}

func renderKV(label, value string, labelW, maxW int) string {
	valW := maxW - labelW - 1
	if valW < 4 {
		valW = 4
	}
	return dimStyle.Render(padCell(label, labelW, false)) + " " + textStyle.Render(truncateCell(value, valW))
}

func (m Model) detailsView() string {
	return m.modal("Network Details", m.detailsContent(), m.modalMaxWidth(60), colorBorderFocus,
		[2]string{"esc", "close"}, [2]string{"q", "quit"})
}

func (m Model) detailsContent() string {
	ap := m.detailAP
	name := nm.SanitizeSSID(ap.SSID)
	hidden := name == ""
	if hidden {
		name = "(hidden network)"
	}
	modalW := m.modalMaxWidth(60)
	contentW := modalW - 6

	var body strings.Builder
	if ap.InUse {
		body.WriteString(okBoldStyle.Render(truncateCell(name, contentW)))
	} else if hidden {
		body.WriteString(dimStyle.Render(truncateCell(name, contentW)))
	} else {
		body.WriteString(boldStyle.Render(truncateCell(name, contentW)))
	}

	var badges []string
	if ap.InUse {
		badges = append(badges, okStyle.Render("● Connected"))
	}
	if saved := m.savedFor(ap); saved != nil {
		badges = append(badges, warnStyle.Render("★ Saved profile"))
	}
	if band := freqBandLong(ap.Freq, ap.Chan); band != "" {
		badges = append(badges, bandStyle(freqBand(ap.Freq, ap.Chan)).Render(band))
	}
	if len(badges) > 0 {
		body.WriteString("\n" + strings.Join(badges, dimStyle.Render("  ·  ")))
	}
	body.WriteString("\n\n")

	gaugeW := contentW - 22
	if gaugeW < 10 {
		gaugeW = 10
	}
	if gaugeW > 24 {
		gaugeW = 24
	}
	sigSummary := fmt.Sprintf("%s  %s  %d%% (%s)",
		signalStyle(ap.Signal).Render(signalBars(ap.Signal)),
		signalGauge(ap.Signal, gaugeW),
		ap.Signal,
		signalQuality(ap.Signal),
	)
	body.WriteString(sigSummary + "\n\n")

	fields := [][2]string{
		{"security", nm.SecurityLabel(ap.Security)},
		{"bssid", ap.BSSID},
		{"channel", ap.Chan},
		{"frequency", ap.Freq},
		{"rate", ap.Rate},
		{"mode", ap.Mode},
	}
	if ap.InUse && m.wifi.IP != "" {
		fields = append(fields, [2]string{"ip", ipOnly(m.wifi.IP)})
	}
	if saved := m.savedFor(ap); saved != nil {
		auto := "no"
		if saved.Autoconnect == "yes" {
			auto = "yes"
		}
		fields = append(fields, [2]string{"profile", nm.SanitizeSSID(saved.Name) + " (autoconnect: " + auto + ")"})
	}
	for _, f := range fields {
		if strings.TrimSpace(f[1]) == "" {
			continue
		}
		fmt.Fprintf(&body, "%s  %s\n", dimStyle.Render(padCell(f[0], 10, false)), textStyle.Render(truncateCell(f[1], contentW-12)))
	}

	if len(ap.Others) > 0 {
		body.WriteString("\n" + sectionTitleStyle.Render("OTHER ACCESS POINTS") + "\n")
		for _, o := range ap.Others {
			line := fmt.Sprintf("%3d%%  %-4s  ch %-3s  %s", o.Signal, freqBand(o.Freq, o.Chan), o.Chan, o.BSSID)
			body.WriteString(textStyle.Render(truncateCell(line, contentW)) + "\n")
		}
	}
	return strings.Trim(body.String(), "\n")
}

func (m Model) helpModalView() string {
	return m.modal("Keyboard Shortcuts", m.helpContent(), m.modalMaxWidth(76), colorBorderFocus,
		[2]string{"esc", "close"}, [2]string{"q", "quit"})
}

func (m Model) helpContent() string {
	modalW := m.modalMaxWidth(76)
	contentW := modalW - 6

	type helpGroup struct {
		title string
		items [][2]string
	}
	groups := []helpGroup{
		{
			title: "NAVIGATION",
			items: [][2]string{
				{"↑/k  ↓/j", "move selection"},
				{"g / G", "jump to top / bottom"},
				{"tab / F", "switch Nearby / Saved"},
				{"ctrl+u/d", "half page up / down"},
				{"/", "filter current tab"},
				{"o", "cycle sort order"},
				{"esc", "clear filter / cancel"},
			},
		},
		{
			title: "WI-FI ACTIONS",
			items: [][2]string{
				{"enter", "connect to network"},
				{"d", "disconnect active"},
				{"f", "forget saved profile"},
				{"r", "rescan networks"},
				{"t", "toggle Wi-Fi radio"},
				{"h", "join hidden SSID"},
				{"D", "switch Wi-Fi device"},
			},
		},
		{
			title: "INSPECT & TOOLS",
			items: [][2]string{
				{"i", "network details"},
				{"s", "full speed test"},
				{"S", "quick speed test"},
				{"?", "toggle this help"},
				{"q / ctrl+c", "quit"},
			},
		},
		{
			title: "SAVED PROFILES",
			items: [][2]string{
				{"enter", "connect profile"},
				{"a", "toggle autoconnect"},
				{"e", "change password"},
				{"f", "forget profile"},
				{"r", "reload saved list"},
			},
		},
	}

	renderGroup := func(g helpGroup, colW int) string {
		var sb strings.Builder
		sb.WriteString(sectionTitleStyle.Render(g.title) + "\n")
		for _, it := range g.items {
			k := keyCapStyle.Render(padCell(it[0], 11, false))
			v := keyDescStyle.Render(truncateCell(it[1], colW-12))
			sb.WriteString(k + " " + v + "\n")
		}
		return strings.TrimRight(sb.String(), "\n")
	}

	var body strings.Builder
	if contentW >= 62 {
		colW := (contentW - 4) / 2
		leftTop := lipgloss.NewStyle().Width(colW).Render(renderGroup(groups[0], colW))
		rightTop := lipgloss.NewStyle().Width(colW).Render(renderGroup(groups[1], colW))
		leftBot := lipgloss.NewStyle().Width(colW).Render(renderGroup(groups[2], colW))
		rightBot := lipgloss.NewStyle().Width(colW).Render(renderGroup(groups[3], colW))
		body.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftTop, "    ", rightTop))
		body.WriteString("\n\n")
		body.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftBot, "    ", rightBot))
	} else {
		for i, g := range groups {
			if i > 0 {
				body.WriteString("\n\n")
			}
			body.WriteString(renderGroup(g, contentW))
		}
	}

	return body.String()
}
