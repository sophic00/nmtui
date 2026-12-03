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
	Forget:       key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "forget saved")),
	Details:      key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "details")),
	Filter:       key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
	Sort:         key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sort")),
	Speedtest:    key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "speedtest")),
	Quicktest:    key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "quick test")),
	SavedNetwork: key.NewBinding(key.WithKeys("F"), key.WithHelp("F", "saved networks")),
	Hidden:       key.NewBinding(key.WithKeys("h"), key.WithHelp("h", "hidden network")),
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

var mainBindings = []key.Binding{
	keys.Connect, keys.Rescan, keys.Toggle, keys.Disconnect,
	keys.Forget, keys.Details, keys.Filter, keys.Sort,
	keys.Speedtest, keys.Quicktest, keys.SavedNetwork, keys.Hidden,
	keys.Device, keys.Help, keys.Quit,
}

var savedBindings = []key.Binding{
	keys.SavedConnect, keys.SavedAutoconnect, keys.SavedPassword,
	keys.SavedForget, keys.SavedReload, keys.Help, keys.Quit, keys.Back,
}

// bindingLines renders key/description pairs with crisp visual hierarchy.
// Wrapping to terminal width guarantees no binding is truncated on narrow screens.
func bindingLines(bindings []key.Binding, width int) []string {
	parts := make([]string, 0, len(bindings))
	for _, b := range bindings {
		h := b.Help()
		parts = append(parts, keyCapStyle.Render(h.Key)+" "+keyDescStyle.Render(h.Desc))
	}
	return wrapParts(parts, width)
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

func helpLines(width int) []string {
	return bindingLines(mainBindings, width)
}

func savedHelpLines(width int) []string {
	return bindingLines(savedBindings, width)
}

func helpView(width int) string {
	return strings.Join(helpLines(width), "\n")
}

// keyHintLine formats a compact horizontal key hint bar for modal footers.
func keyHintLine(pairs ...[2]string) string {
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, keyCapStyle.Render(p[0])+" "+keyDescStyle.Render(p[1]))
	}
	return strings.Join(parts, dimStyle.Render("  ·  "))
}
