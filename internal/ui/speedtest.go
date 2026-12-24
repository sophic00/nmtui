package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
	"nmtui/internal/speedtest"
)

type speedProgressMsg struct {
	progress speedtest.Progress
	runID    int
}

type speedDoneMsg struct {
	result speedtest.Result
	err    error
	runID  int
}

// speedConfirmBytes is the data usage above which a test asks first.
const speedConfirmBytes = 1_000_000_000

// requestSpeedtest starts a test, first asking once per session when it could
// use a lot of data or the connection is metered.
func (m *Model) requestSpeedtest(cfg speedtest.Config) tea.Cmd {
	limit := cfg.MaxTransfer()
	if !m.speedAcked && (m.wifi.Metered || limit == 0 || limit > speedConfirmBytes) {
		m.speedPending = cfg
		m.confirmReturn = m.mode
		m.confirm = confirmSpeedtest
		m.mode = modeConfirm
		return nil
	}
	return m.startSpeedtest(cfg)
}

// speedOffRoute reports whether a test ran over something other than the
// managed Wi-Fi device, such as Ethernet or a VPN.
func (m Model) speedOffRoute(iface string) bool {
	return iface != "" && m.speedDevice != "" && iface != m.speedDevice
}

// startSpeedtest enters speedtest mode and launches the time-based
// download/upload run plus a progress listener. Caller must have checked
// connection state and busy flag.
func (m *Model) startSpeedtest(cfg speedtest.Config) tea.Cmd {
	if cfg.DownloadFor <= 0 || cfg.UploadFor <= 0 {
		cfg = speedtest.DefaultConfig()
	}
	if m.speedCancel != nil {
		m.speedCancel()
		m.speedCancel = nil
	}
	base := m.baseCtx
	if base == nil {
		base = context.Background()
	}
	// Phase windows plus ping and worker grace.
	ctx, cancel := context.WithTimeout(base, cfg.DownloadFor+cfg.UploadFor+30*time.Second)
	m.speedCtx = ctx
	m.speedCancel = cancel
	m.speedGen++
	runID := m.speedGen
	m.mode = modeSpeedtest
	m.speedActive = true
	m.speedResult = nil
	m.speedCfg = cfg
	m.speedProg = speedtest.Progress{}
	m.speedDownSamples = nil
	m.speedUpSamples = nil
	m.speedDownLast = 0
	m.speedSSID = m.wifi.Active.Name
	m.speedDevice = m.wifi.Device
	m.speedIface = ""
	m.speedPing = 0
	m.speedCh = make(chan speedtest.Progress, 32)
	m.setBusy("speed testing")
	m.setInfo("")
	ch := m.speedCh

	runCmd := func() tea.Msg {
		res, err := speedtest.Run(ctx, cfg, func(p speedtest.Progress) {
			// Drop ticks if the UI is behind rather than blocking workers.
			select {
			case ch <- p:
			case <-ctx.Done():
			default:
			}
		})
		return speedDoneMsg{result: res, err: err, runID: runID}
	}
	return tea.Batch(runCmd, listenSpeedCmd(ctx, ch, runID), m.spinner.Tick)
}

func (m *Model) recordSpeedSample(p speedtest.Progress) {
	val := p.InstantMbps
	if val <= 0 {
		val = p.AvgMbps
	}
	switch p.Phase {
	case speedtest.PhaseDownload:
		if val > 0 {
			m.speedDownSamples = append(m.speedDownSamples, val)
		}
		if p.AvgMbps > 0 {
			m.speedDownLast = p.AvgMbps
		} else if p.InstantMbps > 0 {
			m.speedDownLast = p.InstantMbps
		}
	case speedtest.PhaseUpload:
		if val > 0 {
			m.speedUpSamples = append(m.speedUpSamples, val)
		}
	}
}

func listenSpeedCmd(ctx context.Context, ch chan speedtest.Progress, runID int) tea.Cmd {
	return func() tea.Msg {
		select {
		case p, ok := <-ch:
			if !ok {
				return nil
			}
			return speedProgressMsg{progress: p, runID: runID}
		case <-ctx.Done():
			return nil
		}
	}
}

func (m Model) updateSpeedtest(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.speedCancel != nil {
			m.speedCancel()
			m.speedCancel = nil
		}
		m.speedCtx = nil
		m.speedActive = false
		m.setBusy("")
		m.mode = modeList
		m.layout()
		return m, nil
	case "q":
		m.Shutdown()
		m.speedCtx = nil
		m.speedActive = false
		return m, tea.Quit
	case "r", "s", "S":
		if m.speedActive {
			return m, nil
		}
		if m.wifi.Active.Name == "" {
			m.setWarn("not connected — join a network first")
			m.mode = modeList
			m.layout()
			return m, nil
		}
		var cfg speedtest.Config
		switch msg.String() {
		case "S":
			cfg = m.speedQuick
		case "s":
			cfg = m.speedFull
		default:
			cfg = m.speedCfg
		}
		if cfg.DownloadFor <= 0 {
			cfg = speedtest.DefaultConfig()
		}
		return m, m.requestSpeedtest(cfg)
	}
	return m, nil
}

func (m Model) speedView() string {
	ssid := nm.SanitizeSSID(m.speedSSID)
	if ssid == "" {
		ssid = nm.SanitizeSSID(m.wifi.Active.Name)
	}
	if ssid == "" {
		ssid = "(unknown)"
	}
	cfg := m.speedCfg
	if cfg.DownloadFor <= 0 {
		cfg = speedtest.DefaultConfig()
	}

	modalW := m.modalMaxWidth(72)
	contentW := modalW - 6

	serverHost := strings.TrimPrefix(strings.TrimPrefix(cfg.BaseURL, "https://"), "http://")
	meta := fmt.Sprintf("%s  ·  %.0fs↓ %.0fs↑  ·  %d streams",
		serverHost, cfg.DownloadFor.Seconds(), cfg.UploadFor.Seconds(), cfg.Streams)

	var body strings.Builder
	body.WriteString(okBoldStyle.Render("● ") + boldStyle.Render(truncateCell(ssid, contentW-2)) + "\n")
	body.WriteString(dimStyle.Render(truncateCell(meta, contentW)) + "\n")
	if m.speedOffRoute(m.speedIface) {
		body.WriteString(warnStyle.Render(truncateCell("! Traffic goes through "+m.speedIface+", not "+m.speedDevice, contentW)) + "\n")
	}
	body.WriteString(renderSubtleRule(contentW) + "\n\n")

	cancel := [2]string{"esc", "cancel"}
	pingLine := okStyle.Render("✓ ") + subtleStyle.Render(padCell("ping", 9, false)) + " " +
		okBoldStyle.Render(fmt.Sprintf("%.0f ms", m.speedPing)) + "\n"

	if m.speedResult != nil {
		body.WriteString(m.renderSpeedResult(m.speedResult, contentW))
		return m.modal("Speed Test", body.String(), modalW, colorSuccess,
			[2]string{"r", "re-run"}, [2]string{"S", "quick"}, [2]string{"esc", "close"})
	}

	if !m.speedActive {
		if m.errMsg != "" {
			body.WriteString(errStyle.Render("✗ Speed test failed — see error below"))
			return m.modal("Speed Test", body.String(), modalW, colorDanger, [2]string{"r", "retry"}, [2]string{"esc", "close"})
		}
		body.WriteString(dimStyle.Render("Preparing test…"))
		return m.modal("Speed Test", body.String(), modalW, colorBorderFocus, cancel)
	}

	phase := m.speedProg.Phase
	switch phase {
	case "":
		est := (cfg.DownloadFor + cfg.UploadFor).Seconds()
		body.WriteString(m.spinner.View() + " " + accentBold.Render(padCell("ping", 9, false)) + " " + subtleStyle.Render("measuring latency…") + "\n")
		body.WriteString(dimStyle.Render("○ download  pending") + "\n")
		body.WriteString(dimStyle.Render("○ upload    pending") + "\n\n")
		body.WriteString(dimStyle.Render(fmt.Sprintf("Estimated duration ~%.0fs", est)))

	case speedtest.PhasePing:
		body.WriteString(pingLine)
		body.WriteString(dimStyle.Render("○ download  pending") + "\n")
		body.WriteString(dimStyle.Render("○ upload    pending"))

	case speedtest.PhaseDownload:
		body.WriteString(pingLine)
		body.WriteString(m.renderActivePhase("download", cfg.DownloadFor, colorAccent, m.speedDownSamples, contentW))
		body.WriteString("\n" + dimStyle.Render("○ upload    pending"))

	default: // PhaseUpload or fallback
		body.WriteString(pingLine)
		downTxt := dimStyle.Render("complete")
		if m.speedDownLast > 0 {
			downTxt = okBoldStyle.Render(speedtest.FormatMbps(m.speedDownLast))
		}
		body.WriteString(okStyle.Render("✓ ") + subtleStyle.Render(padCell("download", 9, false)) + " " + downTxt + "\n")
		label := "upload"
		expected := cfg.UploadFor
		if phase != speedtest.PhaseUpload {
			label = phase
			expected = cfg.DownloadFor
		}
		body.WriteString(m.renderActivePhase(label, expected, colorPurple, m.speedUpSamples, contentW))
	}
	return m.modal("Speed Test", body.String(), modalW, colorBorderFocus, cancel)
}

func (m Model) renderActivePhase(label string, expected time.Duration, barColor lipgloss.TerminalColor, samples []float64, contentW int) string {
	pct := 0.0
	if expected > 0 {
		pct = float64(m.speedProg.Elapsed) / float64(expected)
		if pct < 0 {
			pct = 0
		}
		if pct > 1 {
			pct = 1
		}
	}

	speedStr := boldStyle.Render(speedtest.FormatMbps(m.speedProg.InstantMbps))
	var extras []string
	if m.speedProg.AvgMbps > 0 {
		extras = append(extras, "avg "+speedtest.FormatMbps(m.speedProg.AvgMbps))
	}
	if m.speedProg.TotalBytes > 0 {
		extras = append(extras, formatBytes(m.speedProg.TotalBytes))
	}
	extraStr := ""
	if len(extras) > 0 {
		extraStr = "  " + dimStyle.Render(strings.Join(extras, " · "))
	}

	barW := m.speedBarWidth()
	if maxBar := contentW - 18; barW > maxBar {
		barW = maxBar
	}
	if barW < 10 {
		barW = 10
	}

	timeLabel := fmt.Sprintf("%.1fs / %.0fs", m.speedProg.Elapsed.Seconds(), expected.Seconds())

	var sb strings.Builder
	sb.WriteString(m.spinner.View() + " " + accentBold.Render(padCell(strings.ToLower(label), 9, false)) + " " + speedStr + extraStr + "\n")
	sb.WriteString("  " + smoothProgressBar(pct, barW, barColor) + "  " + dimStyle.Render(timeLabel))
	if len(samples) > 0 {
		sparkW := barW
		if sparkW > 36 {
			sparkW = 36
		}
		sb.WriteString("\n  " + sparkline(samples, sparkW, lipgloss.NewStyle().Foreground(barColor)))
	}
	return sb.String()
}

func (m Model) renderSpeedResult(r *speedtest.Result, contentW int) string {
	if contentW >= 54 {
		cardW := (contentW - 2) / 3
		if cardW < 16 {
			cardW = 16
		}
		downSub := dimStyle.Render("throughput")
		if len(m.speedDownSamples) > 0 {
			downSub = sparkline(m.speedDownSamples, cardW-4, accentStyle)
		}
		upSub := dimStyle.Render("throughput")
		if len(m.speedUpSamples) > 0 {
			upSub = sparkline(m.speedUpSamples, cardW-4, purpleStyle)
		}
		latSub := dimStyle.Render("min RTT")
		if r.JitterMs > 0 {
			latSub = dimStyle.Render(fmt.Sprintf("jitter %.1f ms", r.JitterMs))
		}

		c1 := renderMetricCard("↓ DOWNLOAD", okBoldStyle.Render(speedtest.FormatMbps(r.DownloadMbps)), downSub, cardW)
		c2 := renderMetricCard("↑ UPLOAD", accentBold.Render(speedtest.FormatMbps(r.UploadMbps)), upSub, cardW)
		c3 := renderMetricCard("◈ LATENCY", boldStyle.Render(fmt.Sprintf("%.0f ms", r.LatencyMs)), latSub, cardW)
		row := lipgloss.JoinHorizontal(lipgloss.Top, c1, " ", c2, " ", c3)
		return lipgloss.PlaceHorizontal(contentW, lipgloss.Center, row)
	}

	// Compact vertical layout for narrow terminals.
	var sb strings.Builder
	fmt.Fprintf(&sb, "  %s  %s\n", okStyle.Render("↓ Down"), okBoldStyle.Render(speedtest.FormatMbps(r.DownloadMbps)))
	fmt.Fprintf(&sb, "  %s  %s\n", accentStyle.Render("↑ Up  "), accentBold.Render(speedtest.FormatMbps(r.UploadMbps)))
	fmt.Fprintf(&sb, "  %s  %s", subtleStyle.Render("◈ Ping"), boldStyle.Render(fmt.Sprintf("%.0f ms", r.LatencyMs)))
	if r.JitterMs > 0 {
		fmt.Fprintf(&sb, "  %s", dimStyle.Render(fmt.Sprintf("· jitter %.1f ms", r.JitterMs)))
	}
	return sb.String()
}

func renderMetricCard(label, value, sub string, width int) string {
	innerW := width - 2
	if innerW < 10 {
		innerW = 10
	}
	bStyle := lipgloss.NewStyle().Foreground(colorBorder)
	body := strings.Join([]string{
		" " + dimStyle.Render(truncateCell(label, innerW-2)),
		" " + value,
		" " + sub,
	}, "\n")
	top := bStyle.Render("╭" + strings.Repeat("─", innerW) + "╮")
	bot := bStyle.Render("╰" + strings.Repeat("─", innerW) + "╯")
	vBar := bStyle.Render("│")
	clip := lipgloss.NewStyle().MaxWidth(innerW)

	lines := strings.Split(body, "\n")
	var out strings.Builder
	out.WriteString(top)
	for _, line := range lines {
		out.WriteByte('\n')
		if lipgloss.Width(line) > innerW {
			line = clip.Render(line)
		}
		pad := innerW - lipgloss.Width(line)
		if pad < 0 {
			pad = 0
		}
		out.WriteString(vBar + line + strings.Repeat(" ", pad) + vBar)
	}
	out.WriteByte('\n')
	out.WriteString(bot)
	return out.String()
}

func (m Model) speedBarWidth() int {
	// Scale the progress bar with terminal width so the panel visibly
	// adapts on resize; fall back to 30 before the first WindowSizeMsg.
	if m.width <= 0 {
		return 30
	}
	w := m.width - 24
	if w < 10 {
		return 10
	}
	if w > 50 {
		return 50
	}
	return w
}
