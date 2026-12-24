package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const tableColGap = 2

type tableColumn struct {
	Title      string
	Width      int
	RightAlign bool
}

type textSpan struct {
	Text  string
	Style lipgloss.Style
}

type tableCell struct {
	Plain string
	Spans []textSpan
	Style lipgloss.Style
}

type tableRow struct {
	Cells []tableCell
}

// scrollTable is an ANSI-safe, multi-span scrollable list/table renderer with
// seamless full-width row highlight, active-sort indicator, and vertical scrollbar.
type scrollTable struct {
	cols    []tableColumn
	rows    []tableRow
	cursor  int
	offset  int
	width   int
	height  int
	sortCol int // -1 disables active sort header indicator
}

func newScrollTable(cols []tableColumn, height int) scrollTable {
	return scrollTable{
		cols:    cols,
		height:  height,
		sortCol: -1,
	}
}

func (t *scrollTable) Columns() []tableColumn { return t.cols }
func (t *scrollTable) SetColumns(cols []tableColumn) {
	t.cols = cols
}

func (t *scrollTable) SetSortColumn(col int) { t.sortCol = col }

func (t *scrollTable) SetRows(rows []tableRow) {
	t.rows = rows
	t.clampCursor()
}

// Rows returns the plain text matrix for inspection and testing.
func (t scrollTable) Rows() [][]string {
	out := make([][]string, len(t.rows))
	for i, r := range t.rows {
		row := make([]string, len(r.Cells))
		for j, c := range r.Cells {
			row[j] = c.Plain
		}
		out[i] = row
	}
	return out
}

func (t scrollTable) Cursor() int { return t.cursor }
func (t scrollTable) Offset() int { return t.offset }
func (t scrollTable) Width() int  { return t.width }
func (t scrollTable) Height() int { return t.height }

func (t *scrollTable) SetWidth(w int) {
	if w < 0 {
		w = 0
	}
	t.width = w
}

func (t *scrollTable) SetHeight(h int) {
	if h < 3 {
		h = 3
	}
	t.height = h
	t.clampCursor()
}

func (t *scrollTable) SetCursor(n int) {
	t.cursor = n
	t.clampCursor()
}

func (t *scrollTable) MoveUp(n int) {
	t.cursor -= n
	t.clampCursor()
}

func (t *scrollTable) MoveDown(n int) {
	t.cursor += n
	t.clampCursor()
}

func (t *scrollTable) GotoTop() {
	t.cursor = 0
	t.clampCursor()
}

func (t *scrollTable) GotoBottom() {
	t.cursor = len(t.rows) - 1
	t.clampCursor()
}

func (t *scrollTable) PageUp() {
	step := t.dataHeight()
	if step < 1 {
		step = 1
	}
	t.MoveUp(step)
}

func (t *scrollTable) PageDown() {
	step := t.dataHeight()
	if step < 1 {
		step = 1
	}
	t.MoveDown(step)
}

func (t *scrollTable) HalfPageUp() {
	step := t.dataHeight() / 2
	if step < 1 {
		step = 1
	}
	t.MoveUp(step)
}

func (t *scrollTable) HalfPageDown() {
	step := t.dataHeight() / 2
	if step < 1 {
		step = 1
	}
	t.MoveDown(step)
}

func (t scrollTable) dataHeight() int {
	h := t.height - 2 // header + divider
	if h < 1 {
		return 1
	}
	return h
}

func (t *scrollTable) clampCursor() {
	if len(t.rows) == 0 {
		t.cursor = 0
		t.offset = 0
		return
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
	if t.cursor >= len(t.rows) {
		t.cursor = len(t.rows) - 1
	}
	vis := t.dataHeight()
	if t.cursor < t.offset {
		t.offset = t.cursor
	}
	if t.cursor >= t.offset+vis {
		t.offset = t.cursor - vis + 1
	}
	maxOffset := len(t.rows) - vis
	if maxOffset < 0 {
		maxOffset = 0
	}
	if t.offset > maxOffset {
		t.offset = maxOffset
	}
	if t.offset < 0 {
		t.offset = 0
	}
}

// UpdateKey handles standard list navigation keys. Single-letter scroll
// aliases (b/u/d/f) are intentionally omitted so they never conflict with
// app actions like disconnect or forget.
func (t *scrollTable) UpdateKey(msg tea.KeyMsg) {
	switch msg.String() {
	case "up", "k":
		t.MoveUp(1)
	case "down", "j":
		t.MoveDown(1)
	case "home", "g":
		t.GotoTop()
	case "end", "G":
		t.GotoBottom()
	case "pgup":
		t.PageUp()
	case "pgdown":
		t.PageDown()
	case "ctrl+u":
		t.HalfPageUp()
	case "ctrl+d":
		t.HalfPageDown()
	}
}

func (t scrollTable) View() string {
	w := t.width
	if w <= 0 {
		w = t.naturalWidth()
	}
	vis := t.dataHeight()
	showScrollbar := len(t.rows) > vis
	thumbStart, thumbEnd := t.scrollbarBounds(vis)

	var b strings.Builder
	b.WriteString(t.renderHeader(w))
	b.WriteByte('\n')
	if w > 2 {
		b.WriteString(" " + renderSubtleRule(w-2) + " ")
	} else {
		b.WriteString(renderSubtleRule(w))
	}

	end := t.offset + vis
	for slot := 0; slot < vis; slot++ {
		b.WriteByte('\n')
		idx := t.offset + slot
		var scrollGlyph string
		if showScrollbar {
			if slot >= thumbStart && slot < thumbEnd {
				scrollGlyph = accentStyle.Render("┃")
			} else {
				scrollGlyph = lipgloss.NewStyle().Foreground(colorRule).Render("│")
			}
		} else {
			scrollGlyph = " "
		}

		if idx >= len(t.rows) || idx >= end {
			if w > 1 {
				b.WriteString(strings.Repeat(" ", w-1))
			}
			b.WriteString(scrollGlyph)
			continue
		}
		b.WriteString(t.renderRow(t.rows[idx], idx == t.cursor, w, scrollGlyph))
	}
	return b.String()
}

func (t scrollTable) naturalWidth() int {
	w := 4 // left gutter (2) + right margin/scrollbar (2)
	for i, c := range t.cols {
		if i > 0 {
			w += tableColGap
		}
		w += c.Width
	}
	if w < 20 {
		return 20
	}
	return w
}

func (t scrollTable) scrollbarBounds(vis int) (start, end int) {
	total := len(t.rows)
	if total <= vis || vis <= 0 {
		return 0, 0
	}
	thumbSize := (vis * vis) / total
	if thumbSize < 1 {
		thumbSize = 1
	}
	if thumbSize > vis {
		thumbSize = vis
	}
	maxOffset := total - vis
	if maxOffset <= 0 {
		return 0, thumbSize
	}
	start = (t.offset * (vis - thumbSize)) / maxOffset
	if start+thumbSize > vis {
		start = vis - thumbSize
	}
	return start, start + thumbSize
}

func (t scrollTable) renderHeader(totalWidth int) string {
	var b strings.Builder
	used := 2
	b.WriteString("  ") // aligns with left indicator gutter

	hdrStyle := lipgloss.NewStyle().Foreground(colorMuted).Bold(true)
	gap := strings.Repeat(" ", tableColGap)

	for i, col := range t.cols {
		if i > 0 {
			b.WriteString(gap)
			used += tableColGap
		}
		title := col.Title
		if i == t.sortCol && title != "" {
			if lipgloss.Width(title)+2 <= col.Width {
				padded := padCell(title, col.Width-2, col.RightAlign)
				if col.RightAlign {
					b.WriteString(accentStyle.Render("▾") + " " + accentBold.Render(padded))
				} else {
					raw := truncateCell(title, col.Width-2)
					rem := col.Width - lipgloss.Width(raw) - 2
					b.WriteString(accentBold.Render(raw) + " " + accentStyle.Render("▾"))
					if rem > 0 {
						b.WriteString(strings.Repeat(" ", rem))
					}
				}
				used += col.Width
				continue
			}
		}
		b.WriteString(hdrStyle.Render(padCell(title, col.Width, col.RightAlign)))
		used += col.Width
	}
	if totalWidth > used {
		b.WriteString(strings.Repeat(" ", totalWidth-used))
	}
	return b.String()
}

func (t scrollTable) renderRow(row tableRow, selected bool, totalWidth int, scrollGlyph string) string {
	var b strings.Builder
	contentWidth := totalWidth - 1 // reserve rightmost cell for scrollbar
	if contentWidth < 2 {
		contentWidth = 2
	}

	var gapStr string
	if selected {
		b.WriteString(accentBold.Background(colorSelectBg).Render("▌"))
		b.WriteString(rowSelectedBg.Render(" "))
		gapStr = rowSelectedBg.Render(strings.Repeat(" ", tableColGap))
	} else {
		b.WriteString("  ")
		gapStr = strings.Repeat(" ", tableColGap)
	}
	used := 2

	for i, col := range t.cols {
		if i > 0 {
			if used+tableColGap > contentWidth {
				break
			}
			b.WriteString(gapStr)
			used += tableColGap
		}
		colW := col.Width
		if used+colW > contentWidth {
			colW = contentWidth - used
		}
		if colW <= 0 {
			break
		}
		var cell tableCell
		if i < len(row.Cells) {
			cell = row.Cells[i]
		}
		b.WriteString(renderTableCell(cell, colW, col.RightAlign, selected))
		used += colW
	}

	if rem := contentWidth - used; rem > 0 {
		if selected {
			b.WriteString(rowSelectedBg.Render(strings.Repeat(" ", rem)))
		} else {
			b.WriteString(strings.Repeat(" ", rem))
		}
	}
	b.WriteString(scrollGlyph)
	return b.String()
}

// onSelectedRow adapts a style to the highlight background. Muted text would be
// too faint there, so it moves up one step.
func onSelectedRow(st lipgloss.Style) lipgloss.Style {
	if st.GetForeground() == colorMuted {
		st = st.Foreground(colorSubtle)
	}
	return st.Background(colorSelectBg)
}

func renderTableCell(cell tableCell, width int, rightAlign, selected bool) string {
	if width <= 0 {
		return ""
	}
	if len(cell.Spans) == 0 {
		padded := padCell(cell.Plain, width, rightAlign)
		st := cell.Style
		if selected {
			st = onSelectedRow(st)
		}
		return st.Render(padded)
	}

	// Calculate total visual width of spans and clip cleanly if overflowing.
	spans := clipSpans(cell.Spans, width)
	spanW := 0
	for _, sp := range spans {
		spanW += lipgloss.Width(sp.Text)
	}
	pad := width - spanW
	if pad < 0 {
		pad = 0
	}

	var padStr string
	if pad > 0 {
		if selected {
			padStr = rowSelectedBg.Render(strings.Repeat(" ", pad))
		} else {
			padStr = strings.Repeat(" ", pad)
		}
	}

	var b strings.Builder
	if rightAlign && pad > 0 {
		b.WriteString(padStr)
	}
	for _, sp := range spans {
		st := sp.Style
		if selected {
			st = onSelectedRow(st)
		}
		b.WriteString(st.Render(sp.Text))
	}
	if !rightAlign && pad > 0 {
		b.WriteString(padStr)
	}
	return b.String()
}

func clipSpans(spans []textSpan, maxWidth int) []textSpan {
	total := 0
	for _, sp := range spans {
		total += lipgloss.Width(sp.Text)
	}
	if total <= maxWidth {
		return spans
	}
	out := make([]textSpan, 0, len(spans))
	rem := maxWidth
	for _, sp := range spans {
		if rem <= 0 {
			break
		}
		w := lipgloss.Width(sp.Text)
		if w <= rem {
			out = append(out, sp)
			rem -= w
			continue
		}
		out = append(out, textSpan{
			Text:  truncateCell(sp.Text, rem),
			Style: sp.Style,
		})
		break
	}
	return out
}
