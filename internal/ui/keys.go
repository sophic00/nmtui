package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
)

type keyMap struct {
	Connect      key.Binding
	Rescan       key.Binding
	Toggle       key.Binding
	Disconnect   key.Binding
	Forget       key.Binding
	Details      key.Binding
	Filter       key.Binding
	Sort         key.Binding
	Speedtest    key.Binding
	Quicktest    key.Binding
	SavedNetwork key.Binding
	Hidden       key.Binding
	Device       key.Binding
	SwitchTab    key.Binding
	Help         key.Binding
	Quit         key.Binding

	SavedConnect     key.Binding
	SavedAutoconnect key.Binding
	SavedPassword    key.Binding
	SavedForget      key.Binding
	SavedReload      key.Binding
	Back             key.Binding
}

var keys = keyMap{
	Connect:      key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect")),
	Rescan:       key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "rescan")),
	Toggle:       key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "wifi on/off")),
	Disconnect:   key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "disconnect")),
	Forget:       key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "forget")),
	Details:      key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "details")),
	Filter:       key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
	Sort:         key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sort")),
	Speedtest:    key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "speedtest")),
	Quicktest:    key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "quick test")),
	SavedNetwork: key.NewBinding(key.WithKeys("F"), key.WithHelp("F", "saved")),
	Hidden:       key.NewBinding(key.WithKeys("h"), key.WithHelp("h", "join hidden")),
	Device:       key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "switch device")),
	SwitchTab:    key.NewBinding(key.WithKeys("tab", "shift+tab"), key.WithHelp("tab", "switch tab")),
	Help:         key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	Quit:         key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),

	SavedConnect:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect")),
	SavedAutoconnect: key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "autoconnect")),
	SavedPassword:    key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "password")),
	SavedForget:      key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "forget")),
	SavedReload:      key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload")),
	Back:             key.NewBinding(key.WithKeys("esc", "F"), key.WithHelp("esc", "back")),
}

// footerBindings lists the keys that do something right now, most useful first.
// It depends only on the overall state, never on the selected row, so the bar
// does not change height while moving through the list.
func (m Model) footerBindings() []key.Binding {
	if m.mode == modeSaved {
		if len(m.saved) == 0 {
			return []key.Binding{keys.SavedReload, keys.Back}
		}
		return []key.Binding{
			keys.SavedConnect, keys.SavedAutoconnect, keys.SavedPassword,
			keys.SavedForget, keys.Back, keys.Filter, keys.SavedReload,
		}
	}

	manyDevices := len(m.wifi.Devices) > 1
	if m.stateLoaded && !m.status.WifiEnabled {
		b := []key.Binding{keys.Toggle, keys.SavedNetwork}
		if manyDevices {
			b = append(b, keys.Device)
		}
		return b
	}

	connected := m.wifi.Active.Name != ""
	b := []key.Binding{keys.Connect}
	if connected {
		b = append(b, keys.Disconnect)
	}
	b = append(b, keys.Filter, keys.Rescan, keys.SavedNetwork)
	if connected {
		b = append(b, keys.Speedtest)
	}
	if _, inspectorW := m.panelWidths(m.width); inspectorW == 0 {
		b = append(b, keys.Details)
	}
	b = append(b, keys.Sort)
	if len(m.saved) > 0 {
		b = append(b, keys.Forget)
	}
	b = append(b, keys.Hidden, keys.Toggle)
	if manyDevices {
		b = append(b, keys.Device)
	}
	return b
}

// footerLines renders bindings plus help and quit in at most maxLines lines,
// dropping the least useful bindings when they do not fit.
func footerLines(bindings []key.Binding, width, maxLines int) []string {
	render := func(b key.Binding) string {
		return keyCapStyle.Render(b.Help().Key) + " " + keyDescStyle.Render(b.Help().Desc)
	}
	for n := len(bindings); ; n-- {
		parts := make([]string, 0, n+2)
		for _, b := range bindings[:n] {
			parts = append(parts, render(b))
		}
		parts = append(parts, render(keys.Help), render(keys.Quit))
		if lines := wrapParts(parts, width); len(lines) <= maxLines || n == 0 {
			return lines
		}
	}
}

// wrapParts packs help segments into as few lines as fit within width.
func wrapParts(parts []string, width int) []string {
	sep := dimStyle.Render("  ·  ")
	if width <= 0 {
		return []string{strings.Join(parts, sep)}
	}
	lines := make([]string, 0, 2)
	cur := ""
	for _, p := range parts {
		cand := p
		if cur != "" {
			cand = cur + sep + p
		}
		if lipgloss.Width(cand) <= width {
			cur = cand
		} else {
			if cur != "" {
				lines = append(lines, cur)
			}
			cur = p
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// keyHintLine formats a compact horizontal key hint bar for modal footers.
func keyHintLine(pairs ...[2]string) string {
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, keyCapStyle.Render(p[0])+" "+keyDescStyle.Render(p[1]))
	}
	return strings.Join(parts, dimStyle.Render("  ·  "))
}
