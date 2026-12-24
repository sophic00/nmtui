package ui

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// activeFilter returns the filter input of the current tab.
func (m *Model) activeFilter() *textinput.Model {
	if m.mode == modeSaved {
		return &m.savedFilter
	}
	return &m.filter
}

// filterBarVisible reports whether the filter input takes up a line.
func (m Model) filterBarVisible() bool {
	return m.filtering && (m.mode == modeList || m.mode == modeSaved)
}

func (m *Model) startFiltering() tea.Cmd {
	m.filtering = true
	m.layout()
	return m.activeFilter().Focus()
}

// stopFiltering closes the filter input and keeps its text applied.
func (m *Model) stopFiltering() {
	m.filtering = false
	m.filter.Blur()
	m.savedFilter.Blur()
}

func (m *Model) refilter() {
	if m.mode == modeSaved {
		m.rebuildSavedTable()
	} else {
		m.applyFilter()
	}
	m.layout()
}

// clearFilter empties the current tab's filter; false if it was empty already.
func (m *Model) clearFilter() bool {
	f := m.activeFilter()
	if f.Value() == "" {
		return false
	}
	f.SetValue("")
	m.refilter()
	return true
}

func (m Model) updateFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.stopFiltering()
		m.clearFilter()
		m.layout()
		return m, nil
	case "enter":
		m.stopFiltering()
		m.layout()
		return m, nil
	}
	f := m.activeFilter()
	var cmd tea.Cmd
	*f, cmd = f.Update(msg)
	m.refilter()
	return m, cmd
}
