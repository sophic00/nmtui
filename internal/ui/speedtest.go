package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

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
	m.speedSSID = m.wifi.Active.Name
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
	case "r":
		if m.speedActive {
			return m, nil
		}
		if m.wifi.Active.Name == "" {
			m.setWarn("not connected — join a network first")
			m.mode = modeList
			m.layout()
			return m, nil
		}
		cfg := m.speedCfg
		if cfg.DownloadFor <= 0 {
			cfg = speedtest.DefaultConfig()
		}
		return m, m.startSpeedtest(cfg)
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
	title := "Speed test — " + boldStyle.Render(ssid)
	sub := dimStyle.Render(fmt.Sprintf("%s  ·  %.0fs down + %.0fs up (%d streams)",
		cfg.BaseURL, cfg.DownloadFor.Seconds(), cfg.UploadFor.Seconds(), cfg.Streams))
	var body strings.Builder
	body.WriteString(title + "\n" + sub + "\n\n")

	if m.speedResult != nil {
		r := m.speedResult
		fmt.Fprintf(&body, "  ↓ %s\n", okStyle.Render(speedtest.FormatMbps(r.DownloadMbps)+" down"))
		fmt.Fprintf(&body, "  ↑ %s\n", okStyle.Render(speedtest.FormatMbps(r.UploadMbps)+" up"))
		fmt.Fprintf(&body, "  ping %.0f ms", r.LatencyMs)
		if r.JitterMs > 0 {
			fmt.Fprintf(&body, "  ·  jitter %.1f ms", r.JitterMs)
		}
		body.WriteString("\n\n" + dimStyle.Render("r: re-run  ·  esc: close"))
		return m.renderBox(body.String())
	}

	if !m.speedActive {
		if m.errMsg != "" {
			// Error is rendered below the box by View; keep panel contextual.
			body.WriteString(dimStyle.Render("test failed — see error below") + "\n\n")
			body.WriteString(dimStyle.Render("r: retry  ·  esc: close"))
			return m.renderBox(body.String())
		}
		body.WriteString(dimStyle.Render("preparing…") + "\n\n")
		body.WriteString(dimStyle.Render("esc: cancel"))
		return m.renderBox(body.String())
	}

	phase := m.speedProg.Phase
	if phase == "" {
		est := (cfg.DownloadFor + cfg.UploadFor).Seconds()
		body.WriteString(m.spinner.View() + " measuring ping…\n\n")
		body.WriteString(dimStyle.Render(fmt.Sprintf("~%.0fs total · esc: cancel", est)))
		return m.renderBox(body.String())
	}
	var expected time.Duration
	var label string
	switch phase {
	case speedtest.PhaseDownload:
		expected, label = cfg.DownloadFor, "download"
	case speedtest.PhaseUpload:
		expected, label = cfg.UploadFor, "upload"
	default:
		expected, label = cfg.DownloadFor, phase
	}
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
	line := fmt.Sprintf("%s %s  ·  %s", m.spinner.View(), label,
		boldStyle.Render(speedtest.FormatMbps(m.speedProg.InstantMbps)))
	if m.speedProg.AvgMbps > 0 {
		line += dimStyle.Render(fmt.Sprintf("  (avg %s)", speedtest.FormatMbps(m.speedProg.AvgMbps)))
	}
	body.WriteString(line + "\n")
	body.WriteString("  " + progressBar(pct, m.speedBarWidth()) + "\n")
	fmt.Fprintf(&body, "  %s\n\n", dimStyle.Render(fmt.Sprintf("%.0fs / %.0fs", m.speedProg.Elapsed.Seconds(), expected.Seconds())))
	body.WriteString(dimStyle.Render("esc: cancel"))
	return m.renderBox(body.String())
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

func progressBar(pct float64, width int) string {
	if width <= 0 {
		width = 20
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	filled := int(pct*float64(width) + 0.5)
	var b strings.Builder
	for i := 0; i < width; i++ {
		if i < filled {
			b.WriteString("█")
		} else {
			b.WriteString("░")
		}
	}
	return b.String()
}
