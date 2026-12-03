package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
)

// Adaptive color palette tuned for both dark and light terminal themes.
var (
	colorAccent  = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}
	colorSuccess = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	colorWarn    = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	colorDanger  = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	colorPurple  = lipgloss.AdaptiveColor{Light: "#6D28D9", Dark: "#A78BFA"}

	colorText   = lipgloss.AdaptiveColor{Light: "#0F172A", Dark: "#F1F5F9"}
	colorSubtle = lipgloss.AdaptiveColor{Light: "#475569", Dark: "#94A3B8"}
	colorMuted  = lipgloss.AdaptiveColor{Light: "#64748B", Dark: "#64748B"}

	colorBorder      = lipgloss.AdaptiveColor{Light: "#CBD5E1", Dark: "#334155"}
	colorBorderFocus = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}
	colorRule        = lipgloss.AdaptiveColor{Light: "#E2E8F0", Dark: "#1E293B"}

	colorSelectBg  = lipgloss.AdaptiveColor{Light: "#E0F2FE", Dark: "#1E293B"}
	colorBrandBg   = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}
	colorBrandFg   = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#0B1120"}
	colorChipBg    = lipgloss.AdaptiveColor{Light: "#F1F5F9", Dark: "#1E293B"}
	colorTabActive = lipgloss.AdaptiveColor{Light: "#E0F2FE", Dark: "#172554"}
)

var (
	brandStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBrandFg).
			Background(colorBrandBg)

	accentStyle = lipgloss.NewStyle().Foreground(colorAccent)
	accentBold  = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	okStyle     = lipgloss.NewStyle().Foreground(colorSuccess)
	okBoldStyle = lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	warnStyle   = lipgloss.NewStyle().Foreground(colorWarn)
	warnBold    = lipgloss.NewStyle().Foreground(colorWarn).Bold(true)
	errStyle    = lipgloss.NewStyle().Foreground(colorDanger)
	errBold     = lipgloss.NewStyle().Foreground(colorDanger).Bold(true)
	purpleStyle = lipgloss.NewStyle().Foreground(colorPurple)

	textStyle   = lipgloss.NewStyle().Foreground(colorText)
	boldStyle   = lipgloss.NewStyle().Foreground(colorText).Bold(true)
	subtleStyle = lipgloss.NewStyle().Foreground(colorSubtle)
	dimStyle    = lipgloss.NewStyle().Foreground(colorMuted)

	onStyle  = lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	offStyle = lipgloss.NewStyle().Foreground(colorDanger).Bold(true)

	chipStyle = lipgloss.NewStyle().
			Foreground(colorSubtle).
			Background(colorChipBg).
			Padding(0, 1)

	chipAccentStyle = lipgloss.NewStyle().
			Foreground(colorAccent).
			Background(colorChipBg).
			Padding(0, 1)

	tabActiveStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAccent).
			Background(colorTabActive).
			Padding(0, 1)

	tabInactiveStyle = lipgloss.NewStyle().
				Foreground(colorSubtle).
				Padding(0, 1)

	keyCapStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAccent)

	keyDescStyle = lipgloss.NewStyle().
			Foreground(colorSubtle)

	sectionTitleStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorSubtle)

	rowSelectedBg = lipgloss.NewStyle().Background(colorSelectBg)

	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	boxStyle   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("8")).
			Padding(1, 2)
)

// signalBars returns a 4-cell ascending bar meter for signal strength (0-100).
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

func signalStyle(signal int) lipgloss.Style {
	switch {
	case signal >= 75:
		return okStyle
	case signal >= 50:
		return accentStyle
	case signal >= 30:
		return warnStyle
	case signal > 0:
		return errStyle
	default:
		return dimStyle
	}
}

func signalQuality(signal int) string {
	switch {
	case signal >= 80:
		return "Excellent"
	case signal >= 60:
		return "Good"
	case signal >= 40:
		return "Fair"
	case signal > 0:
		return "Weak"
	default:
		return "None"
	}
}

// signalGauge renders a horizontal bar meter for the inspector and details views.
func signalGauge(signal, width int) string {
	if width <= 0 {
		width = 16
	}
	if signal < 0 {
		signal = 0
	}
	if signal > 100 {
		signal = 100
	}
	filled := int(math.Round(float64(signal) / 100.0 * float64(width)))
	if signal > 0 && filled == 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	bar := signalStyle(signal).Render(strings.Repeat("█", filled)) +
		dimStyle.Render(strings.Repeat("░", width-filled))
	return bar
}

func securityStyle(security string) lipgloss.Style {
	if nm.IsOpenSecurity(security) {
		return warnStyle
	}
	upper := strings.ToUpper(security)
	if strings.Contains(upper, "WPA3") || strings.Contains(upper, "SAE") || strings.Contains(upper, "802.1X") {
		return purpleStyle
	}
	return subtleStyle
}

// freqBand derives a compact band tag ("6G", "5G", "2.4G") from nmcli's
// frequency string (e.g. "5180 MHz") or falls back to the channel number.
func freqBand(freq, ch string) string {
	fields := strings.Fields(freq)
	if len(fields) > 0 {
		if mhz, err := strconv.Atoi(fields[0]); err == nil && mhz > 0 {
			switch {
			case mhz >= 5925:
				return "6G"
			case mhz >= 4900:
				return "5G"
			case mhz >= 2400:
				return "2.4G"
			}
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(ch)); err == nil && n > 0 {
		if n <= 14 {
			return "2.4G"
		}
		return "5G"
	}
	return ""
}

func freqBandLong(freq, ch string) string {
	switch freqBand(freq, ch) {
	case "6G":
		return "6 GHz"
	case "5G":
		return "5 GHz"
	case "2.4G":
		return "2.4 GHz"
	default:
		return ""
	}
}

func bandStyle(band string) lipgloss.Style {
	switch band {
	case "6G":
		return purpleStyle
	case "5G":
		return accentStyle
	default:
		return dimStyle
	}
}

// truncateCell truncates a plain string to fit within maxWidth terminal cells,
// appending an ellipsis when content is trimmed.
func truncateCell(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	target := maxWidth - 1
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > target {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
}

// padCell pads a plain string with spaces to exact cell width, truncating if needed.
func padCell(s string, width int, rightAlign bool) string {
	if width <= 0 {
		return ""
	}
	s = truncateCell(s, width)
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	pad := strings.Repeat(" ", width-w)
	if rightAlign {
		return pad + s
	}
	return s + pad
}

// renderRule draws a horizontal hairline of the given width.
func renderRule(width int) string {
	if width <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(colorBorder).Render(strings.Repeat("─", width))
}

// renderSubtleRule draws a low-contrast interior divider rule.
func renderSubtleRule(width int) string {
	if width <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(colorRule).Render(strings.Repeat("─", width))
}

// renderPanel frames body in a rounded border of exact outer dimensions width x height,
// embedding title (left) and meta (right) cleanly inside the top border.
func renderPanel(title, meta, body string, width, height int, borderColor lipgloss.TerminalColor) string {
	if width < 4 {
		width = 4
	}
	if height < 3 {
		height = 3
	}
	innerW := width - 2
	innerH := height - 2
	bStyle := lipgloss.NewStyle().Foreground(borderColor)

	topLine := buildBorderTop(title, meta, innerW, bStyle)
	bottomLine := bStyle.Render("╰" + strings.Repeat("─", innerW) + "╯")

	rawLines := strings.Split(body, "\n")
	var out strings.Builder
	out.WriteString(topLine)
	out.WriteByte('\n')

	vBar := bStyle.Render("│")
	clip := lipgloss.NewStyle().MaxWidth(innerW)

	for i := 0; i < innerH; i++ {
		line := ""
		if i < len(rawLines) {
			line = rawLines[i]
		}
		if lipgloss.Width(line) > innerW {
			line = clip.Render(line)
		}
		pad := innerW - lipgloss.Width(line)
		if pad < 0 {
			pad = 0
		}
		out.WriteString(vBar)
		out.WriteString(line)
		if pad > 0 {
			out.WriteString(strings.Repeat(" ", pad))
		}
		out.WriteString(vBar)
		out.WriteByte('\n')
	}
	out.WriteString(bottomLine)
	return out.String()
}

func buildBorderTop(title, meta string, innerW int, bStyle lipgloss.Style) string {
	if innerW <= 0 {
		return bStyle.Render("╭╮")
	}

	var leftPart, rightPart string
	if title != "" {
		// Reserve space for "─ " + title + " "
		maxTitle := innerW - 3
		if maxTitle < 1 {
			maxTitle = 1
		}
		t := title
		if lipgloss.Width(t) > maxTitle {
			t = lipgloss.NewStyle().MaxWidth(maxTitle).Render(t)
		}
		leftPart = bStyle.Render("─") + " " + t + " "
	}
	if meta != "" {
		candRight := " " + meta + " " + bStyle.Render("─")
		if lipgloss.Width(leftPart)+lipgloss.Width(candRight)+1 <= innerW {
			rightPart = candRight
		}
	}

	fill := innerW - lipgloss.Width(leftPart) - lipgloss.Width(rightPart)
	if fill < 0 {
		// Drop right meta first if tight.
		rightPart = ""
		fill = innerW - lipgloss.Width(leftPart)
	}
	if fill < 0 {
		return bStyle.Render("╭" + strings.Repeat("─", innerW) + "╮")
	}
	return bStyle.Render("╭") + leftPart + bStyle.Render(strings.Repeat("─", fill)) + rightPart + bStyle.Render("╮")
}

// renderModal renders a compact auto-height modal card with an embedded title
// and clean interior padding, clamped to maxWidth.
func renderModal(title, body string, maxWidth int, borderColor lipgloss.TerminalColor) string {
	if maxWidth <= 0 {
		maxWidth = 64
	}
	if maxWidth < 20 {
		maxWidth = 20
	}
	// Determine natural body width while respecting maxWidth.
	// Inner padding: 2 cells left + 2 cells right + 2 border cells = 6.
	maxContentW := maxWidth - 6
	if maxContentW < 10 {
		maxContentW = 10
	}

	rawLines := strings.Split(body, "\n")
	contentW := lipgloss.Width(title) + 4
	for _, l := range rawLines {
		if w := lipgloss.Width(l); w > contentW {
			contentW = w
		}
	}
	if contentW > maxContentW {
		contentW = maxContentW
	}
	if contentW < 28 && maxContentW >= 28 {
		contentW = 28
	}

	panelW := contentW + 6
	if panelW > maxWidth {
		panelW = maxWidth
		contentW = panelW - 6
	}

	// Add 1 blank top & bottom padding row and 2-space side padding.
	var padded []string
	padded = append(padded, "")
	for _, l := range rawLines {
		padded = append(padded, "  "+l)
	}
	padded = append(padded, "")

	styledTitle := boldStyle.Render(title)
	return renderPanel(styledTitle, "", strings.Join(padded, "\n"), panelW, len(padded)+2, borderColor)
}

// smoothProgressBar renders a fractional 8-step Unicode progress bar with accent styling.
func smoothProgressBar(pct float64, width int, barColor lipgloss.TerminalColor) string {
	if width <= 0 {
		width = 20
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	partials := []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}
	totalSteps := pct * float64(width) * 8
	full := int(totalSteps) / 8
	rem := int(math.Round(totalSteps)) % 8
	if full >= width {
		full = width
		rem = 0
	}

	fillStyle := lipgloss.NewStyle().Foreground(barColor)
	var b strings.Builder
	if full > 0 {
		b.WriteString(fillStyle.Render(strings.Repeat("█", full)))
	}
	used := full
	if used < width && rem > 0 {
		b.WriteString(fillStyle.Render(string(partials[rem])))
		used++
	}
	if used < width {
		b.WriteString(dimStyle.Render(strings.Repeat("░", width-used)))
	}
	return b.String()
}

// sparkline renders recent float samples as a compact block-height waveform.
func sparkline(samples []float64, width int, style lipgloss.Style) string {
	if len(samples) == 0 || width <= 0 {
		return ""
	}
	bars := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	// Take the most recent `width` samples (or downsample if more).
	data := samples
	if len(data) > width {
		// Bucket-average into `width` slots so the full test history stays visible.
		down := make([]float64, width)
		for i := 0; i < width; i++ {
			start := i * len(data) / width
			end := (i + 1) * len(data) / width
			if end <= start {
				end = start + 1
			}
			var sum float64
			for j := start; j < end && j < len(data); j++ {
				sum += data[j]
			}
			down[i] = sum / float64(end-start)
		}
		data = down
	}

	maxVal := 0.0
	for _, v := range data {
		if v > maxVal {
			maxVal = v
		}
	}
	var b strings.Builder
	for _, v := range data {
		idx := 0
		if maxVal > 0 && v > 0 {
			idx = int(math.Round((v / maxVal) * float64(len(bars)-1)))
			if idx < 0 {
				idx = 0
			}
			if idx >= len(bars) {
				idx = len(bars) - 1
			}
		}
		b.WriteRune(bars[idx])
	}
	return style.Render(b.String())
}

// formatBytes renders a byte count in human-readable form for speedtest progress.
func formatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const (
		kb = 1000
		mb = 1000 * kb
		gb = 1000 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
