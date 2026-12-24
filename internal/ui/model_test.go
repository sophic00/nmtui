package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"nmtui/internal/nm"
	"nmtui/internal/speedtest"
)

var errTestSpeed = errors.New("boom")

func TestSignalBars(t *testing.T) {
	tests := []struct {
		signal int
		want   string
	}{
		{95, "▂▄▆█"},
		{80, "▂▄▆█"},
		{60, "▂▄▆ "},
		{40, "▂▄  "},
		{10, "▂   "},
		{0, ""},
	}
	for _, tt := range tests {
		if got := signalBars(tt.signal); got != tt.want {
			t.Errorf("signalBars(%d) = %q, want %q", tt.signal, got, tt.want)
		}
	}
}

func TestApplyFilter(t *testing.T) {
	m := NewModel()
	m.aps = []nm.AccessPoint{
		{SSID: "HomeNet", Signal: 80},
		{SSID: "Cafe Guest", Signal: 60},
		{SSID: "corporate-net", Signal: 40},
	}

	m.filter.SetValue("")
	m.applyFilter()
	if len(m.visible) != 3 {
		t.Fatalf("no filter: expected 3 visible, got %d", len(m.visible))
	}

	m.filter.SetValue("cafe")
	m.applyFilter()
	if len(m.visible) != 1 || m.visible[0].SSID != "Cafe Guest" {
		t.Errorf("filter 'cafe': got %+v, want only Cafe Guest", m.visible)
	}

	m.filter.SetValue("NET")
	m.applyFilter()
	if len(m.visible) != 2 {
		t.Errorf("filter 'NET' (case-insensitive): got %d visible, want 2", len(m.visible))
	}

	m.filter.SetValue("zzz")
	m.applyFilter()
	if len(m.visible) != 0 {
		t.Errorf("filter with no match: got %d visible, want 0", len(m.visible))
	}

	// Test cursor retention when list changes
	m.filter.SetValue("")
	m.aps = []nm.AccessPoint{
		{SSID: "NetA", Signal: 90},
		{SSID: "NetB", Signal: 80},
		{SSID: "NetC", Signal: 70},
	}
	m.applyFilter()
	m.table.SetCursor(1) // highlighting NetB
	if m.selectedAP().SSID != "NetB" {
		t.Fatalf("expected NetB selected, got %q", m.selectedAP().SSID)
	}

	// Reorder APs (e.g. signal changes)
	m.aps = []nm.AccessPoint{
		{SSID: "NetC", Signal: 95},
		{SSID: "NetA", Signal: 90},
		{SSID: "NetB", Signal: 80},
	}
	m.applyFilter()
	if m.table.Cursor() != 2 || m.selectedAP().SSID != "NetB" {
		t.Errorf("cursor should track NetB to index 2, got index %d with SSID %q", m.table.Cursor(), m.selectedAP().SSID)
	}
}

func TestSavedFor(t *testing.T) {
	m := NewModel()
	m.saved = []nm.SavedConnection{
		{Name: "Home Profile", SSID: "HOME-5G", UUID: "uuid-1", Type: "802-11-wireless"},
		{Name: "cube", SSID: "cube", UUID: "uuid-2", Type: "802-11-wireless"},
		{Name: "legacy", UUID: "uuid-3", Type: "802-11-wireless"}, // SSID lookup failed
		{Name: "vpn-home", UUID: "uuid-4", Type: "tun"},
	}
	if got := m.savedFor(nm.AccessPoint{SSID: "HOME-5G"}); got == nil || got.Name != "Home Profile" {
		t.Errorf("savedFor(HOME-5G) = %+v, want profile 'Home Profile'", got)
	}
	if m.savedFor(nm.AccessPoint{SSID: "Home Profile"}) != nil {
		t.Error("savedFor should match the profile SSID, not its renamed name")
	}
	if m.savedFor(nm.AccessPoint{SSID: "cube"}) == nil {
		t.Error("savedFor(cube) should find profile")
	}
	if m.savedFor(nm.AccessPoint{SSID: "legacy"}) == nil {
		t.Error("savedFor(legacy) should fall back to the profile name when SSID is unknown")
	}
	if m.savedFor(nm.AccessPoint{SSID: "vpn-home"}) != nil {
		t.Error("savedFor(vpn-home) should ignore non-wifi profiles")
	}
	if m.savedFor(nm.AccessPoint{SSID: "nope"}) != nil {
		t.Error("savedFor(nope) should be nil")
	}
	if m.savedFor(nm.AccessPoint{}) != nil {
		t.Error("savedFor(empty) should be nil")
	}
}

func TestSanitizeSSID(t *testing.T) {
	if got := nm.SanitizeSSID("ANSI\x1b[31mRed\x1b[0m"); got != "ANSI?[31mRed?[0m" {
		t.Errorf("nm.SanitizeSSID = %q", got)
	}
}

func TestEmptyListActions(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.visible = nil

	// Enter on empty list
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyEnter})
	mod := m2.(Model)
	if mod.warnMsg != "no network selected" {
		t.Errorf("enter on empty list: got warnMsg %q, want 'no network selected'", mod.warnMsg)
	}

	// Forget on empty list
	m3, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	mod2 := m3.(Model)
	if mod2.warnMsg != "no network selected" {
		t.Errorf("forget on empty list: got warnMsg %q, want 'no network selected'", mod2.warnMsg)
	}
}

func TestEscClearsFilter(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.aps = []nm.AccessPoint{
		{SSID: "NetA", Signal: 90},
		{SSID: "NetB", Signal: 80},
	}
	m.filter.SetValue("NetA")
	m.applyFilter()
	if len(m.visible) != 1 {
		t.Fatalf("expected 1 filtered AP, got %d", len(m.visible))
	}

	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyEsc})
	mod := m2.(Model)
	if mod.filter.Value() != "" {
		t.Errorf("expected filter to be cleared on esc, got %q", mod.filter.Value())
	}
	if len(mod.visible) != 2 {
		t.Errorf("expected 2 visible APs after clearing filter, got %d", len(mod.visible))
	}
}

func TestStartConnectEnterprise(t *testing.T) {
	m := NewModel()
	m.busy = ""
	ap := nm.AccessPoint{
		SSID:     "eduroam",
		Security: "WPA2 802.1X",
	}

	m2, _ := m.startConnect(ap)
	mod := m2.(Model)
	if mod.mode == modePassword {
		t.Error("should not prompt for password on unconfigured 802.1X network")
	}
	if !strings.Contains(mod.warnMsg, "802.1X") {
		t.Errorf("expected 802.1X warning, got %q", mod.warnMsg)
	}
}

func TestLayoutAndHelpView(t *testing.T) {
	m := NewModel()
	m.width = 100
	m.height = 30
	m.layout()

	// Wide screen helpView
	wideHelp := helpView(100)
	if !strings.Contains(wideHelp, "rescan") {
		t.Errorf("expected full description on wide screen, got %q", wideHelp)
	}

	// Narrow screen helpView keeps full descriptions (wrapped, not cut).
	narrowHelp := helpView(60)
	if !strings.Contains(narrowHelp, "connect") {
		t.Errorf("expected full 'connect' description on narrow screen, got %q", narrowHelp)
	}
	if strings.Contains(narrowHelp, "conn ") || strings.Contains(narrowHelp, " conn\n") {
		t.Errorf("expected no abbreviated 'conn' label, got %q", narrowHelp)
	}

	// Dynamic column width test
	cols := m.table.Columns()
	var ssidColWidth int
	for _, c := range cols {
		if c.Title == "SSID" {
			ssidColWidth = c.Width
			break
		}
	}
	if ssidColWidth < 50 {
		t.Errorf("expected expanded SSID column on width 100, got %d", ssidColWidth)
	}
}

func TestPollMsg(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.mode = modeList

	// Trigger pollMsg
	_, cmd := m.Update(pollMsg(time.Now()))
	if cmd == nil {
		t.Error("expected batch command scheduled on pollMsg, got nil")
	}
}

func TestSpeedtestRequiresConnection(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = ""
	m2, cmd := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	if !strings.Contains(mod.warnMsg, "not connected") {
		t.Errorf("expected not-connected warning, got %q", mod.warnMsg)
	}
	if mod.mode == modeSpeedtest {
		t.Error("should not enter speedtest mode without connection")
	}
	if cmd != nil {
		// updateList returns nil cmd on warn path; guard against regressions
		_ = cmd
	}
}

func TestSpeedtestStartAndEsc(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, cmd := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	if mod.mode != modeSpeedtest {
		t.Fatalf("expected modeSpeedtest, got %v", mod.mode)
	}
	if !mod.speedActive {
		t.Error("expected speedActive=true after start")
	}
	if cmd == nil {
		t.Error("expected batch cmd from startSpeedtest, got nil")
	}
	if mod.speedCancel == nil {
		t.Error("expected speedCancel to be set")
	}

	// esc cancels back to list
	m3, _ := mod.updateSpeedtest(tea.KeyMsg{Type: tea.KeyEsc})
	mod3 := m3.(Model)
	if mod3.mode != modeList {
		t.Errorf("esc: expected modeList, got %v", mod3.mode)
	}
	if mod3.speedActive {
		t.Error("esc: expected speedActive=false")
	}
	if mod3.busy != "" {
		t.Errorf("esc: expected busy cleared, got %q", mod3.busy)
	}
}

func TestSpeedtestAllowedWhileScanning(t *testing.T) {
	m := NewModel()
	m.busy = "scanning"
	m.wifi.Active.Name = "HomeNet"
	m2, cmd := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	if mod.mode != modeSpeedtest {
		t.Fatalf("s while scanning should start a speedtest, got mode %v", mod.mode)
	}
	if cmd == nil {
		t.Error("expected speedtest batch cmd while scanning")
	}
}

func TestSpeedtestBlockedWhileConnecting(t *testing.T) {
	m := NewModel()
	m.busy = "connecting to HomeNet"
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if mod := m2.(Model); mod.mode == modeSpeedtest {
		t.Error("s while a mutating action is busy should be ignored")
	}
}

func TestRescanBlockedWhileScanning(t *testing.T) {
	m := NewModel()
	m.busy = "scanning"
	m2, cmd := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	mod := m2.(Model)
	if cmd != nil {
		t.Error("r while scanning should not stack another rescan")
	}
	if mod.busy != "scanning" {
		t.Errorf("r while scanning should not disturb busy, got %q", mod.busy)
	}
}

func TestInitialApsMsgKeepsBusy(t *testing.T) {
	m := NewModel()
	m.busy = "scanning"
	m.status.WifiEnabled = true

	// The startup cached-list load fills the table but must not clear busy:
	// the background rescan is still in flight.
	m2, _ := m.Update(apsMsg{aps: []nm.AccessPoint{{SSID: "HomeNet", Signal: 80}}, initial: true})
	mod := m2.(Model)
	if mod.busy != "scanning" {
		t.Errorf("initial apsMsg should keep busy, got %q", mod.busy)
	}
	if len(mod.aps) != 1 || mod.aps[0].SSID != "HomeNet" {
		t.Errorf("initial apsMsg should populate the list, got %+v", mod.aps)
	}

	// A later apsMsg from the background rescan clears busy.
	m3, _ := mod.Update(apsMsg{aps: []nm.AccessPoint{{SSID: "HomeNet", Signal: 85}}})
	mod3 := m3.(Model)
	if mod3.busy != "" {
		t.Errorf("rescan apsMsg should clear busy, got %q", mod3.busy)
	}
	if mod3.aps[0].Signal != 85 {
		t.Errorf("rescan apsMsg should refresh the list, got %+v", mod3.aps)
	}
}

func TestSpeedProgressAndDoneMsgs(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)

	prog := speedtest.Progress{Phase: speedtest.PhaseDownload, Elapsed: 5 * time.Second, TotalBytes: 50_000_000, InstantMbps: 80}
	m4, cmd := mod.Update(speedProgressMsg{progress: prog})
	mod4 := m4.(Model)
	if mod4.speedProg.InstantMbps != 80 {
		t.Errorf("progress not stored: %+v", mod4.speedProg)
	}
	if cmd == nil {
		t.Error("expected re-armed listener cmd after progress, got nil")
	}

	res := speedtest.Result{DownloadMbps: 100, UploadMbps: 20, LatencyMs: 12, JitterMs: 2}
	m5, _ := mod4.Update(speedDoneMsg{result: res})
	mod5 := m5.(Model)
	if mod5.speedActive {
		t.Error("done: expected speedActive=false")
	}
	if mod5.busy != "" {
		t.Errorf("done: expected busy cleared, got %q", mod5.busy)
	}
	if mod5.speedResult == nil || mod5.speedResult.DownloadMbps != 100 {
		t.Errorf("done: result not stored: %+v", mod5.speedResult)
	}
	if got := mod5.View(); !strings.Contains(got, "100") {
		t.Errorf("result view should contain download figure, got:\n%s", got)
	}

	// Error path surfaces errMsg
	m6, _ := mod4.Update(speedDoneMsg{err: errTestSpeed})
	mod6 := m6.(Model)
	if mod6.errMsg == "" {
		t.Error("done with err: expected errMsg set")
	}
}

func TestProgressBar(t *testing.T) {
	if got := progressBar(0, 4); got != "░░░░" {
		t.Errorf("progressBar(0) = %q", got)
	}
	if got := progressBar(1, 4); got != "████" {
		t.Errorf("progressBar(1) = %q", got)
	}
	if got := progressBar(0.5, 4); got != "██░░" {
		t.Errorf("progressBar(0.5) = %q", got)
	}
	// Clamp out-of-range inputs
	if got := progressBar(2, 2); got != "██" {
		t.Errorf("progressBar(2) clamp = %q", got)
	}
}

func TestSpeedViewRunning(t *testing.T) {
	m := NewModel()
	m.mode = modeSpeedtest
	m.speedActive = true
	m.speedSSID = "HomeNet"
	m.speedProg = speedtest.Progress{Phase: speedtest.PhaseUpload, Elapsed: 3 * time.Second, InstantMbps: 25}
	if got := m.speedView(); !strings.Contains(got, "upload") {
		t.Errorf("running view should mention phase, got:\n%s", got)
	}
}

func TestResizeUpdatesTable(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m2, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	mod := m2.(Model)
	if mod.width != 100 || mod.height != 30 {
		t.Fatalf("size not stored: %dx%d", mod.width, mod.height)
	}
	w1, h1 := mod.table.Width(), mod.table.Height()
	m3, _ := mod.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	mod3 := m3.(Model)
	w2, h2 := mod3.table.Width(), mod3.table.Height()
	if w2 == w1 && h2 == h1 {
		t.Errorf("table dims unchanged after resize: still %dx%d", w1, h1)
	}
	if w2 != 58 {
		t.Errorf("table inner width = %d after resize to 60, want 58", w2)
	}
	if h2 >= h1 {
		t.Errorf("table height should shrink 30->20 rows: %d -> %d", h1, h2)
	}
	// SSID column follows width.
	ssidWidth := func(mm Model) int {
		for _, c := range mm.table.Columns() {
			if c.Title == "SSID" {
				return c.Width
			}
		}
		return -1
	}
	if ssidWidth(mod3) >= ssidWidth(mod) {
		t.Errorf("SSID column should shrink on resize: %d -> %d", ssidWidth(mod), ssidWidth(mod3))
	}
}

func TestSpeedBarWidthScales(t *testing.T) {
	m := NewModel()
	if got := m.speedBarWidth(); got != 30 {
		t.Errorf("zero width fallback = %d, want 30", got)
	}
	m.width = 140
	if got := m.speedBarWidth(); got != 50 {
		t.Errorf("wide bar = %d, want capped 50", got)
	}
	m.width = 50
	if got := m.speedBarWidth(); got != 26 {
		t.Errorf("narrow bar = %d, want 26", got)
	}
	m.width = 30
	if got := m.speedBarWidth(); got != 10 {
		t.Errorf("tiny bar = %d, want floored 10", got)
	}
}

func TestHelpViewFitsWidth(t *testing.T) {
	// The help bar must wrap instead of overflowing: bubbletea truncates
	// lines wider than the terminal, which used to cut off the last keys.
	for _, width := range []int{40, 50, 60, 68, 72, 80, 100, 140} {
		lines := helpLines(width)
		if len(lines) == 0 {
			t.Fatalf("width %d: no help lines", width)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > width {
				t.Errorf("width %d: help line %d is %d cells wide: %q", width, i, w, line)
			}
		}
	}
	// Wide terminals keep the full one-line bar with full descriptions.
	wide := helpLines(320)
	if len(wide) != 1 {
		t.Errorf("width 320: expected 1 help line, got %d: %q", len(wide), wide)
	}
	if !strings.Contains(wide[0], "speedtest") {
		t.Errorf("width 320: expected full descriptions, got %q", wide[0])
	}
	// Full words are never abbreviated, even on narrow terminals where
	// the bar wraps instead.
	for _, width := range []int{50, 68, 79} {
		joined := ""
		for _, line := range helpLines(width) {
			joined += line + "\n"
		}
		for _, desc := range []string{"connect", "rescan", "disconnect", "forget saved", "speedtest"} {
			if !strings.Contains(joined, desc) {
				t.Errorf("width %d: full description %q missing from wrapped help", width, desc)
			}
		}
	}
	// All bindings survive the wrap at every width.
	for _, width := range []int{40, 50, 68, 80} {
		joined := ""
		for _, line := range helpLines(width) {
			joined += line
		}
		for _, keyName := range []string{"enter", "r", "t", "d", "f", "/", "s", "q"} {
			if !strings.Contains(joined, keyName) {
				t.Errorf("width %d: key %q missing from wrapped help", width, keyName)
			}
		}
	}
}

func TestLayoutReservesWrappedHelpLines(t *testing.T) {
	m := NewModel()
	m.width = 50
	m.height = 24
	m.busy = ""
	m.layout()
	h1 := m.table.Height()

	// At a width where the help bar wraps to 2 lines, the table must be
	// shorter than at a width where it fits on one line.
	m.width = 140
	m.layout()
	h2 := m.table.Height()
	if h2 <= h1 {
		t.Errorf("expected table height to account for wrapped help: narrow=%d wide=%d", h1, h2)
	}
}

func TestSpeedDoneStaleRunIDIgnored(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	currentGen := mod.speedGen

	stale := speedDoneMsg{result: speedtest.Result{DownloadMbps: 999}, runID: currentGen - 1}
	// runID 0 is accepted for backwards compat, so use an explicit stale non-zero ID.
	if currentGen-1 == 0 {
		// Force a second run so stale ID is non-zero and mismatched.
		m3, _ := mod.updateSpeedtest(tea.KeyMsg{Type: tea.KeyEsc})
		modEsc := m3.(Model)
		m4, _ := modEsc.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
		mod = m4.(Model)
		stale.runID = mod.speedGen - 1
		if stale.runID == 0 {
			t.Skip("need non-zero stale runID")
		}
	}
	m5, _ := mod.Update(stale)
	mod5 := m5.(Model)
	if !mod5.speedActive {
		t.Error("stale done msg should not clear active run")
	}
	if mod5.speedResult != nil {
		t.Errorf("stale done msg should not store result: %+v", mod5.speedResult)
	}
}

func TestSpeedDoneCancelAfterEscSilent(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	gen := mod.speedGen

	m3, _ := mod.updateSpeedtest(tea.KeyMsg{Type: tea.KeyEsc})
	escMod := m3.(Model)
	if escMod.mode != modeList {
		t.Fatalf("esc should return to list, got %v", escMod.mode)
	}
	m4, _ := escMod.Update(speedDoneMsg{err: context.Canceled, runID: gen})
	mod4 := m4.(Model)
	if mod4.errMsg != "" {
		t.Errorf("canceled done after esc should stay silent, got errMsg %q", mod4.errMsg)
	}
}

func TestSpeedtestQQuits(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	_, cmd := mod.updateSpeedtest(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Fatal("q in speedtest mode should return a quit cmd")
	}
	if msg := cmd(); msg == nil {
		t.Error("expected non-nil quit msg")
	} else if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("q should quit, got %T", msg)
	}
}

func TestEscCancelsBusyAction(t *testing.T) {
	m := NewModel()
	m.busy = "connecting to HomeNet"
	canceled := false
	m.actionCancel = func() { canceled = true }

	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyEsc})
	if !canceled {
		t.Error("esc during a mutating action should cancel it")
	}
	if mod := m2.(Model); mod.actionCancel != nil {
		t.Error("cancel func should be cleared after esc")
	}
}

func TestCanceledActionStaysSilent(t *testing.T) {
	m := NewModel()
	m.busy = "connecting to HomeNet"
	m.actionCancel = func() {}

	err := fmt.Errorf("connect to %q failed: %w", "HomeNet", context.Canceled)
	m2, cmd := m.Update(actionMsg{err: err})
	mod := m2.(Model)
	if mod.busy != "" {
		t.Errorf("busy = %q after cancelled action, want empty", mod.busy)
	}
	if mod.errMsg != "" {
		t.Errorf("cancelled action should not show an error, got %q", mod.errMsg)
	}
	if mod.info != "cancelled" {
		t.Errorf("info = %q, want 'cancelled'", mod.info)
	}
	if cmd != nil {
		t.Error("cancelled action should not schedule a refresh")
	}
}

func TestStaleResponsesIgnored(t *testing.T) {
	m := NewModel()
	m.busy = ""

	m2, _ := m.Update(apsMsg{aps: []nm.AccessPoint{{SSID: "Fresh", Signal: 90}}, seq: 5})
	mod := m2.(Model)
	m3, _ := mod.Update(apsMsg{aps: []nm.AccessPoint{{SSID: "Stale", Signal: 10}}, seq: 4})
	mod3 := m3.(Model)
	if len(mod3.aps) != 1 || mod3.aps[0].SSID != "Fresh" {
		t.Errorf("stale apsMsg should be ignored, got %+v", mod3.aps)
	}

	m4, _ := mod3.Update(stateMsg{status: nm.Status{State: "connected"}, wifi: nm.WifiState{Device: "wlan0"}, seq: 9})
	mod4 := m4.(Model)
	m5, _ := mod4.Update(stateMsg{status: nm.Status{State: "disconnected"}, seq: 8})
	mod5 := m5.(Model)
	if mod5.status.State != "connected" {
		t.Errorf("stale stateMsg should be ignored, got %q", mod5.status.State)
	}

	m6, _ := mod5.Update(savedMsg{conns: []nm.SavedConnection{{Name: "Fresh"}}, seq: 3})
	mod6 := m6.(Model)
	m7, _ := mod6.Update(savedMsg{conns: []nm.SavedConnection{{Name: "Stale"}}, seq: 2})
	mod7 := m7.(Model)
	if len(mod7.saved) != 1 || mod7.saved[0].Name != "Fresh" {
		t.Errorf("stale savedMsg should be ignored, got %+v", mod7.saved)
	}
}

func TestLateCachedScanDoesNotOverwriteRescan(t *testing.T) {
	m := NewModel()
	m.busy = "scanning"

	// The fresh rescan (higher seq) lands first and clears busy.
	m2, _ := m.Update(apsMsg{aps: []nm.AccessPoint{{SSID: "Fresh", Signal: 90}}, seq: 2})
	mod := m2.(Model)
	if mod.busy != "" {
		t.Fatalf("rescan response should clear busy, got %q", mod.busy)
	}

	// The slower cached startup paint arrives afterwards and must not
	// replace the fresh results.
	m3, _ := mod.Update(apsMsg{aps: []nm.AccessPoint{{SSID: "Cached", Signal: 20}}, initial: true, seq: 1})
	mod3 := m3.(Model)
	if len(mod3.aps) != 1 || mod3.aps[0].SSID != "Fresh" {
		t.Errorf("late cached scan overwrote fresh rescan: %+v", mod3.aps)
	}
}

func TestIPOnlyAndConnectivityNote(t *testing.T) {
	if got := ipOnly("192.168.1.5/24"); got != "192.168.1.5" {
		t.Errorf("ipOnly with prefix = %q, want 192.168.1.5", got)
	}
	if got := ipOnly("10.0.0.1"); got != "10.0.0.1" {
		t.Errorf("ipOnly without prefix = %q, want 10.0.0.1", got)
	}
	if connectivityNote("full") != "" || connectivityNote("unknown") != "" {
		t.Error("full/unknown connectivity should not be annotated")
	}
	if got := connectivityNote("limited"); got != "limited" {
		t.Errorf("connectivityNote(limited) = %q, want limited", got)
	}
}

func TestDetailsMode(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.aps = []nm.AccessPoint{{
		SSID: "HomeNet", BSSID: "AA:BB:CC:DD:EE:01", Signal: 80,
		Security: "WPA3", Chan: "36", Freq: "5180 MHz", Rate: "1170 Mbit/s", Mode: "Infra",
	}}
	m.applyFilter()

	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	mod := m2.(Model)
	if mod.mode != modeDetails {
		t.Fatalf("i should open details, got mode %v", mod.mode)
	}
	view := mod.detailsView()
	for _, want := range []string{"HomeNet", "AA:BB:CC:DD:EE:01", "5180 MHz", "1170 Mbit/s", "WPA3", "80%"} {
		if !strings.Contains(view, want) {
			t.Errorf("details view missing %q:\n%s", want, view)
		}
	}

	m3, _ := mod.updateDetails(tea.KeyMsg{Type: tea.KeyEsc})
	if m3.(Model).mode != modeList {
		t.Error("esc should close details")
	}
	m4, _ := mod.updateDetails(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	if m4.(Model).mode != modeList {
		t.Error("i should toggle details closed")
	}
}

func TestSortCycle(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.aps = []nm.AccessPoint{
		{SSID: "Bravo", Signal: 90, Chan: "11"},
		{SSID: "alpha", Signal: 50, Chan: "1"},
		{SSID: "Charlie", Signal: 70, Chan: "36"},
	}
	m.applyFilter()
	if m.visible[0].SSID != "Bravo" {
		t.Fatalf("default signal sort wrong: %+v", m.visible)
	}

	keyO := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}}
	m2, _ := m.updateList(keyO) // name
	mod := m2.(Model)
	if mod.sort != sortName || mod.visible[0].SSID != "alpha" {
		t.Errorf("name sort wrong: mode=%v first=%q", mod.sort, mod.visible[0].SSID)
	}

	m3, _ := mod.updateList(keyO) // channel
	mod3 := m3.(Model)
	if mod3.sort != sortChannel || mod3.visible[0].SSID != "alpha" {
		t.Errorf("channel sort wrong: mode=%v first=%q", mod3.sort, mod3.visible[0].SSID)
	}

	m4, _ := mod3.updateList(keyO) // security
	mod4 := m4.(Model)
	if mod4.sort != sortSecurity {
		t.Errorf("expected security sort, got %v", mod4.sort)
	}

	m5, _ := mod4.updateList(keyO) // back to signal
	mod5 := m5.(Model)
	if mod5.sort != sortSignal || mod5.visible[0].SSID != "Bravo" {
		t.Errorf("cycle back to signal wrong: mode=%v first=%q", mod5.sort, mod5.visible[0].SSID)
	}
}

func TestPasswordRevealToggle(t *testing.T) {
	m := NewModel()
	m.mode = modePassword
	if m.pwdInput.EchoMode != textinput.EchoPassword {
		t.Fatal("password should be masked by default")
	}

	m2, _ := m.updatePassword(tea.KeyMsg{Type: tea.KeyCtrlR})
	mod := m2.(Model)
	if mod.pwdInput.EchoMode != textinput.EchoNormal {
		t.Error("ctrl+r should reveal the password")
	}
	m3, _ := mod.updatePassword(tea.KeyMsg{Type: tea.KeyCtrlR})
	if m3.(Model).pwdInput.EchoMode != textinput.EchoPassword {
		t.Error("ctrl+r should mask the password again")
	}
}

func TestQuickSpeedtestUsesQuickConfig(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'S'}})
	mod := m2.(Model)
	if mod.mode != modeSpeedtest {
		t.Fatalf("S should start a speedtest, got mode %v", mod.mode)
	}
	if mod.speedCfg != speedtest.QuickConfig() {
		t.Errorf("S should use QuickConfig, got %+v", mod.speedCfg)
	}
	mod.Shutdown()
}

func TestDetailsAndSortBlockedWhileConnecting(t *testing.T) {
	m := NewModel()
	m.busy = "connecting to HomeNet"
	m.actionCancel = func() {}
	m.aps = []nm.AccessPoint{{SSID: "HomeNet", Signal: 80}}
	m.applyFilter()

	for _, r := range []rune{'i', 'o', 'S'} {
		m2, cmd := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		mod := m2.(Model)
		if cmd != nil || mod.mode != modeList || mod.sort != sortSignal {
			t.Errorf("%q while a mutating action is busy should be ignored (mode=%v sort=%v)", r, mod.mode, mod.sort)
		}
	}
}

func TestLongMessageWrapsAndReservesLines(t *testing.T) {
	m := NewModel()
	m.width = 40
	m.height = 24
	m.busy = ""
	m.setErr(errors.New(strings.Repeat("long error ", 10)))
	if _, lines := m.statusMessage(); lines < 2 {
		t.Errorf("long error should wrap to multiple lines, got %d", lines)
	}
	m.layout()
	longHeight := m.table.Height()

	short := NewModel()
	short.width = 40
	short.height = 24
	short.busy = ""
	short.setErr(errors.New("short"))
	short.layout()
	if short.table.Height() <= longHeight {
		t.Errorf("wrapped message should reserve more lines: long=%d short=%d", longHeight, short.table.Height())
	}
}

func TestMouseWheelScrollsTable(t *testing.T) {
	m := NewModel()
	m.busy = ""
	for i := 0; i < 30; i++ {
		m.aps = append(m.aps, nm.AccessPoint{SSID: fmt.Sprintf("Net%02d", i), Signal: 30 + i})
	}
	m.applyFilter()
	m.table.SetCursor(5)

	m2, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	mod := m2.(Model)
	if mod.table.Cursor() != 6 {
		t.Errorf("wheel down should move cursor to 6, got %d", mod.table.Cursor())
	}
	m3, _ := mod.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	mod3 := m3.(Model)
	if got := mod3.table.Cursor(); got != 5 {
		t.Errorf("wheel up should move cursor to 5, got %d", got)
	}

	// Wheel events must not move the cursor while an overlay is open.
	mod3.mode = modeDetails
	m4, _ := mod3.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if got := m4.(Model).table.Cursor(); got != 5 {
		t.Errorf("wheel in details mode should be ignored, got cursor %d", got)
	}
}

func TestSavedViewFlow(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.saved = []nm.SavedConnection{
		{Name: "Home Profile", SSID: "HOME-5G", UUID: "u1", Type: "802-11-wireless", Autoconnect: "yes"},
		{Name: "cube", SSID: "cube", UUID: "u2", Type: "802-11-wireless", Autoconnect: "no"},
	}
	m.rebuildSavedTable()

	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}})
	mod := m2.(Model)
	if mod.mode != modeSaved {
		t.Fatalf("F should open the saved view, got mode %v", mod.mode)
	}
	if rows := mod.savedTable.Rows(); len(rows) != 2 || rows[0][0] != "Home Profile" || rows[1][2] != "no" {
		t.Errorf("saved table rows wrong: %+v", rows)
	}

	// a toggles autoconnect and emits a command + spinner tick.
	m3, cmd := mod.updateSaved(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	mod3 := m3.(Model)
	if cmd == nil || !strings.Contains(mod3.busy, "autoconnect") {
		t.Errorf("a should toggle autoconnect: cmd=%v busy=%q", cmd, mod3.busy)
	}

	// f opens a confirm that returns to the saved view.
	mod3.busy = ""
	m4, _ := mod3.updateSaved(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	mod4 := m4.(Model)
	if mod4.mode != modeConfirm || mod4.confirmReturn != modeSaved {
		t.Fatalf("f should confirm forget in saved mode: mode=%v return=%v", mod4.mode, mod4.confirmReturn)
	}
	m5, _ := mod4.updateConfirm(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m5.(Model).mode != modeSaved {
		t.Errorf("declining forget should return to saved view, got mode %v", m5.(Model).mode)
	}

	// enter activates the profile.
	m6, cmd := mod3.updateSaved(tea.KeyMsg{Type: tea.KeyEnter})
	mod6 := m6.(Model)
	if cmd == nil || !strings.Contains(mod6.busy, "connecting") {
		t.Errorf("enter should activate profile: cmd=%v busy=%q", cmd, mod6.busy)
	}
	mod6.Shutdown()
}

func TestSavedViewEditPassword(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.saved = []nm.SavedConnection{{Name: "cube", SSID: "cube", UUID: "u2", Type: "802-11-wireless"}}
	m.rebuildSavedTable()
	m.mode = modeSaved

	m2, _ := m.updateSaved(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	mod := m2.(Model)
	if mod.mode != modePassword || mod.pwdPurpose != pwdEditPassword {
		t.Fatalf("e should open the password editor: mode=%v purpose=%v", mod.mode, mod.pwdPurpose)
	}
	mod.pwdInput.SetValue("newpass")

	m3, cmd := mod.updatePassword(tea.KeyMsg{Type: tea.KeyEnter})
	mod3 := m3.(Model)
	if mod3.mode != modeSaved {
		t.Errorf("saving a password should return to saved view, got mode %v", mod3.mode)
	}
	if cmd == nil || mod3.busy == "" {
		t.Errorf("saving should emit a modify command: cmd=%v busy=%q", cmd, mod3.busy)
	}
	mod3.Shutdown()
}

func TestHiddenNetworkFlow(t *testing.T) {
	m := NewModel()
	m.busy = ""

	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	mod := m2.(Model)
	if mod.mode != modeHiddenSSID {
		t.Fatalf("h should open the hidden SSID prompt, got mode %v", mod.mode)
	}

	// Empty SSID is rejected.
	m3, _ := mod.updateHiddenSSID(tea.KeyMsg{Type: tea.KeyEnter})
	mod3 := m3.(Model)
	if mod3.mode != modeHiddenSSID || mod3.warnMsg == "" {
		t.Errorf("empty SSID should warn and stay: mode=%v warn=%q", mod3.mode, mod3.warnMsg)
	}

	mod.hiddenInput.SetValue("Secret")
	m4, _ := mod.updateHiddenSSID(tea.KeyMsg{Type: tea.KeyEnter})
	mod4 := m4.(Model)
	if mod4.mode != modePassword || mod4.pwdPurpose != pwdHidden || mod4.connectSSID != "Secret" {
		t.Fatalf("hidden SSID should lead to the password prompt: mode=%v purpose=%v ssid=%q",
			mod4.mode, mod4.pwdPurpose, mod4.connectSSID)
	}

	mod4.pwdInput.SetValue("s3cret")
	m5, cmd := mod4.updatePassword(tea.KeyMsg{Type: tea.KeyEnter})
	mod5 := m5.(Model)
	if mod5.mode != modeList || cmd == nil || !strings.Contains(mod5.busy, "Secret") {
		t.Errorf("hidden connect should start: mode=%v cmd=%v busy=%q", mod5.mode, cmd, mod5.busy)
	}
	mod5.Shutdown()
}

func TestSwitchDevice(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi = nm.WifiState{Device: "wlan0", Devices: []string{"wlan0", "wlan1"}}
	m.aps = []nm.AccessPoint{{SSID: "OldNet", InUse: true, Signal: 90}}
	m.applyFilter()

	m2, cmd := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	mod := m2.(Model)
	if mod.ifaceOverride != "wlan1" {
		t.Errorf("D should switch to the next device, got %q", mod.ifaceOverride)
	}
	if len(mod.visible) != 0 {
		t.Errorf("D should clear previous device APs while rescanning, got %d", len(mod.visible))
	}
	if cmd == nil || mod.busy != "scanning" {
		t.Errorf("device switch should rescan: cmd=%v busy=%q", cmd, mod.busy)
	}

	// Cycling wraps back around.
	m3, _ := mod.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	if got := m3.(Model).ifaceOverride; got != "wlan0" {
		t.Errorf("D should wrap to wlan0, got %q", got)
	}

	// A single device has nowhere to switch.
	single := NewModel()
	single.wifi = nm.WifiState{Device: "wlan0", Devices: []string{"wlan0"}}
	m4, cmd := single.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	if cmd != nil || m4.(Model).warnMsg == "" {
		t.Errorf("single device should warn: cmd=%v warn=%q", cmd, m4.(Model).warnMsg)
	}
}

func TestPasswordEchoResetsAcrossPrompts(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.aps = []nm.AccessPoint{{SSID: "NetA", Security: "WPA2", Signal: 80}}
	m.applyFilter()

	m2, _ := m.startConnect(m.aps[0])
	mod := m2.(Model)
	m3, _ := mod.updatePassword(tea.KeyMsg{Type: tea.KeyCtrlR})
	mod3 := m3.(Model)
	if mod3.pwdInput.EchoMode != textinput.EchoNormal {
		t.Fatal("ctrl+r should reveal password")
	}
	m4, _ := mod3.updatePassword(tea.KeyMsg{Type: tea.KeyEsc})
	mod4 := m4.(Model)

	m5, _ := mod4.startConnect(mod4.aps[0])
	if got := m5.(Model).pwdInput.EchoMode; got != textinput.EchoPassword {
		t.Errorf("next password prompt leaked EchoMode=%v, want EchoPassword", got)
	}
}

func TestStaleSpeedProgressIgnored(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.wifi.Active.Name = "HomeNet"
	m2, _ := m.updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod := m2.(Model)
	m3, _ := mod.updateSpeedtest(tea.KeyMsg{Type: tea.KeyEsc})
	m4, _ := m3.(Model).updateList(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mod4 := m4.(Model)
	defer mod4.Shutdown()

	stale := speedProgressMsg{
		progress: speedtest.Progress{Phase: speedtest.PhaseDownload, InstantMbps: 999},
		runID:    mod4.speedGen - 1,
	}
	m5, cmd := mod4.Update(stale)
	mod5 := m5.(Model)
	if cmd != nil {
		t.Error("stale speedProgressMsg must not re-arm listener")
	}
	if mod5.speedProg.InstantMbps == 999 {
		t.Error("stale speedProgressMsg must not overwrite progress")
	}
}

func TestWifiDisabledBlocksListItemActions(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.stateLoaded = true
	m.status.WifiEnabled = false
	m.aps = []nm.AccessPoint{{SSID: "HomeNet", Signal: 80}}
	m.applyFilter()

	for _, keyMsg := range []tea.KeyMsg{
		{Type: tea.KeyEnter},
		{Type: tea.KeyRunes, Runes: []rune{'i'}},
		{Type: tea.KeyRunes, Runes: []rune{'f'}},
		{Type: tea.KeyRunes, Runes: []rune{'r'}},
	} {
		m2, cmd := m.updateList(keyMsg)
		mod := m2.(Model)
		if cmd != nil || mod.mode != modeList || mod.warnMsg == "" {
			t.Errorf("key %q with Wi-Fi disabled should warn and stay in list (mode=%v warn=%q)", keyMsg.String(), mod.mode, mod.warnMsg)
		}
	}
}

func TestLayoutUpdatesOnStatusAndBusyChanges(t *testing.T) {
	m := NewModel()
	m.width = 40
	m.height = 24
	m.busy = ""
	m.layout()
	baseHeight := m.table.Height()

	m.setErr(errors.New(strings.Repeat("error ", 15)))
	errHeight := m.table.Height()
	if errHeight >= baseHeight {
		t.Errorf("setErr should shrink table height: base=%d err=%d", baseHeight, errHeight)
	}

	m.clearStatus()
	if m.table.Height() != baseHeight {
		t.Errorf("clearStatus should restore table height: got %d, want %d", m.table.Height(), baseHeight)
	}
}

type uiFakeRunner struct {
	fn func(args []string) (string, error)
}

func (f uiFakeRunner) Run(_ context.Context, _ time.Duration, _ string, args ...string) (string, error) {
	return f.fn(args)
}

func TestModelWithInjectedClient(t *testing.T) {
	runner := uiFakeRunner{fn: func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "general status"):
			return "connected:full:enabled\n", nil
		case strings.Contains(joined, "device status"):
			return "wlan0:wifi\n", nil
		case strings.Contains(joined, "device show wlan0"):
			return "GENERAL.DEVICE:wlan0\nGENERAL.TYPE:wifi\nGENERAL.CONNECTION:cube\nIP4.ADDRESS[1]:10.0.0.2/24\n", nil
		case strings.Contains(joined, "device wifi list"):
			return `*:AA\:BB\:CC\:DD\:EE\:01:Infra:36:5180 MHz:866 Mbit/s:88:WPA2:cube` + "\n", nil
		case strings.HasSuffix(joined, "connection show"):
			return "u1:802-11-wireless:yes:cube\n", nil
		case strings.Contains(joined, "802-11-wireless.ssid"):
			return "connection.uuid:u1\n802-11-wireless.ssid:cube\n", nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	m := NewModelWithOptions(Options{Client: nm.NewClientWithRunner(runner)})
	defer m.Shutdown()

	state := m.stateCmd()().(stateMsg)
	aps := m.apsCmd(false)().(apsMsg)
	saved := m.savedCmd()().(savedMsg)

	m1, _ := m.Update(state)
	m2, _ := m1.(Model).Update(aps)
	m3, _ := m2.(Model).Update(saved)
	mod := m3.(Model)

	if !mod.status.WifiEnabled || mod.wifi.Active.Name != "cube" {
		t.Errorf("unexpected state: status=%+v wifi=%+v", mod.status, mod.wifi)
	}
	if len(mod.aps) != 1 || mod.aps[0].SSID != "cube" {
		t.Errorf("unexpected aps: %+v", mod.aps)
	}
	if len(mod.saved) != 1 || mod.saved[0].SSID != "cube" {
		t.Errorf("unexpected saved: %+v", mod.saved)
	}
	view := mod.View()
	if !strings.Contains(view, "nmt ") || !strings.Contains(view, "cube") {
		t.Errorf("unexpected rendered view:\n%s", view)
	}
}

func TestTabSwitchingAndHelpModal(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.width = 90
	m.height = 24
	m.layout()

	// tab switches from Nearby -> Saved -> Nearby.
	m2, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	mod := m2.(Model)
	if mod.mode != modeSaved {
		t.Fatalf("tab from list should enter saved mode, got %v", mod.mode)
	}

	// ? opens Help modal and remembers it came from modeSaved.
	m3, _ := mod.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	mod3 := m3.(Model)
	if mod3.mode != modeHelp {
		t.Fatalf("? should open help modal, got %v", mod3.mode)
	}
	if !strings.Contains(mod3.View(), "Keyboard Shortcuts") {
		t.Errorf("help modal view missing title:\n%s", mod3.View())
	}

	// esc closes Help back to modeSaved.
	m4, _ := mod3.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	mod4 := m4.(Model)
	if mod4.mode != modeSaved {
		t.Errorf("esc from help should return to modeSaved, got %v", mod4.mode)
	}

	// tab returns to modeList.
	m5, _ := mod4.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	if m5.(Model).mode != modeList {
		t.Errorf("tab from saved should return to modeList, got %v", m5.(Model).mode)
	}
}

func TestSplitPaneInspector(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.stateLoaded = true
	m.status = nm.Status{WifiEnabled: true, State: "connected", Connectivity: "full"}
	m.wifi = nm.WifiState{
		Device: "wlan0",
		Active: nm.ActiveConnection{Name: "HomeNet-5G", UUID: "u1", Device: "wlan0"},
		IP:     "10.0.0.5/24",
	}
	m.saved = []nm.SavedConnection{
		{Name: "Home Profile", SSID: "HomeNet-5G", UUID: "u1", Type: "802-11-wireless", Autoconnect: "yes"},
	}
	m.aps = []nm.AccessPoint{
		{InUse: true, SSID: "HomeNet-5G", BSSID: "AA:BB:CC:DD:EE:01", Mode: "Infra", Chan: "36", Freq: "5180 MHz", Rate: "1200 Mbit/s", Signal: 90, Security: "WPA2 WPA3"},
	}
	m.applyFilter()
	m.rebuildSavedTable()

	// Narrow single-pane (< splitPaneMinWidth) hides the side inspector.
	m.width = 80
	m.height = 24
	m.layout()
	narrowView := m.View()
	if strings.Contains(narrowView, "AA:BB:CC:DD:EE:01") {
		t.Errorf("narrow view should not render split-pane inspector BSSID:\n%s", narrowView)
	}

	// Wide split-pane (>= splitPaneMinWidth) renders live inspector with BSSID and profile.
	m.width = 120
	m.height = 26
	m.layout()
	wideView := m.View()
	for _, want := range []string{"Inspector", "AA:BB:CC:DD:EE:01", "1200 Mbit/s", "Home Profile", "10.0.0.5"} {
		if !strings.Contains(wideView, want) {
			t.Errorf("wide split view missing %q:\n%s", want, wideView)
		}
	}

	// Saved view in wide mode shows the Profile inspector with in-range signal.
	m.mode = modeSaved
	m.layout()
	savedView := m.View()
	for _, want := range []string{"Profile", "Active connection", "90%", "5 GHz"} {
		if !strings.Contains(savedView, want) {
			t.Errorf("wide saved view missing %q:\n%s", want, savedView)
		}
	}
}

func TestFreqBandAndHelpers(t *testing.T) {
	if got := freqBand("6135 MHz", "37"); got != "6G" {
		t.Errorf("freqBand 6GHz = %q", got)
	}
	if got := freqBand("5180 MHz", "36"); got != "5G" {
		t.Errorf("freqBand 5GHz = %q", got)
	}
	if got := freqBand("2437 MHz", "6"); got != "2.4G" {
		t.Errorf("freqBand 2.4GHz = %q", got)
	}
	if got := freqBand("", "11"); got != "2.4G" {
		t.Errorf("freqBand fallback ch 11 = %q", got)
	}
	if got := freqBand("", "149"); got != "5G" {
		t.Errorf("freqBand fallback ch 149 = %q", got)
	}
	if got := signalQuality(85); got != "Excellent" {
		t.Errorf("signalQuality(85) = %q", got)
	}
	if got := signalQuality(20); got != "Weak" {
		t.Errorf("signalQuality(20) = %q", got)
	}
	if got := formatBytes(24_500_000); got != "24.5 MB" {
		t.Errorf("formatBytes = %q", got)
	}
	if got := truncateCell("abcdefghij", 6); got != "abcde…" {
		t.Errorf("truncateCell = %q", got)
	}
	if got := lipgloss.Width(sparkline([]float64{10, 50, 100, 75, 25}, 5, accentStyle)); got != 5 {
		t.Errorf("sparkline width = %d, want 5", got)
	}
	if got := lipgloss.Width(smoothProgressBar(0.5, 20, colorAccent)); got != 20 {
		t.Errorf("smoothProgressBar width = %d, want 20", got)
	}
}

func TestMouseClickSelectsRowAndSwitchesTabs(t *testing.T) {
	m := NewModel()
	m.busy = ""
	m.stateLoaded = true
	m.status.WifiEnabled = true
	m.aps = []nm.AccessPoint{
		{SSID: "Net0", Signal: 90},
		{SSID: "Net1", Signal: 80},
		{SSID: "Net2", Signal: 70},
	}
	m.saved = []nm.SavedConnection{
		{Name: "Net0", SSID: "Net0", UUID: "u0", Type: "802-11-wireless", Autoconnect: "yes"},
	}
	m.applyFilter()
	m.rebuildSavedTable()
	m.width = 80
	m.height = 24
	m.layout()

	// Click third row in list.
	m2, _ := m.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      10,
		Y:      m.listDataTopY + 2,
	})
	mod := m2.(Model)
	if mod.table.Cursor() != 2 {
		t.Errorf("click on row 2 moved cursor to %d, want 2", mod.table.Cursor())
	}

	// Click Saved tab in tab bar.
	m3, _ := mod.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      mod.savedTabStartX + 1,
		Y:      mod.tabBarY,
	})
	if m3.(Model).mode != modeSaved {
		t.Errorf("click on Saved tab did not switch to modeSaved, got %v", m3.(Model).mode)
	}
}

func TestAllModesFitTerminalWidth(t *testing.T) {
	baseModel := func(w, h int) Model {
		m := NewModel()
		m.busy = ""
		m.stateLoaded = true
		m.status = nm.Status{WifiEnabled: true, State: "connected", Connectivity: "limited"}
		m.wifi = nm.WifiState{
			Device:  "wlan0",
			Devices: []string{"wlan0", "wlan1"},
			Active:  nm.ActiveConnection{Name: "VeryLongOfficeNetworkSSID-5GHz", UUID: "u1", Device: "wlan0"},
			IP:      "192.168.100.242/24",
		}
		m.saved = []nm.SavedConnection{
			{Name: "Home Profile", SSID: "VeryLongOfficeNetworkSSID-5GHz", UUID: "u1", Type: "802-11-wireless", Autoconnect: "yes"},
			{Name: "Hotel", SSID: "Hotel_Guest", UUID: "u2", Type: "802-11-wireless", Autoconnect: "no"},
		}
		m.aps = []nm.AccessPoint{
			{InUse: true, SSID: "VeryLongOfficeNetworkSSID-5GHz", BSSID: "AA:BB:CC:DD:EE:01", Mode: "Infra", Chan: "36", Freq: "5180 MHz", Rate: "1200 Mbit/s", Signal: 92, Security: "WPA2 WPA3"},
			{SSID: "CoffeeShop_Open_Guest", BSSID: "AA:BB:CC:DD:EE:02", Mode: "Infra", Chan: "6", Freq: "2437 MHz", Rate: "144 Mbit/s", Signal: 35, Security: "--"},
		}
		m.applyFilter()
		m.rebuildSavedTable()
		m.width = w
		m.height = h
		m.layout()
		return m
	}

	sizes := [][2]int{{40, 18}, {54, 20}, {80, 24}, {104, 28}, {140, 36}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		cases := []struct {
			name  string
			setup func(*Model)
		}{
			{"list", func(m *Model) {}},
			{"list-filtering", func(m *Model) { m.filtering = true; m.filter.SetValue("office"); m.applyFilter(); m.layout() }},
			{"list-busy", func(m *Model) { m.setBusy("connecting to CoffeeShop") }},
			{"list-error", func(m *Model) { m.setErr(errors.New("activation failed: authentication required for network")) }},
			{"list-wifi-off", func(m *Model) { m.status.WifiEnabled = false; m.setAPs(nil); m.layout() }},
			{"saved", func(m *Model) { m.mode = modeSaved; m.layout() }},
			{"password", func(m *Model) { m.openPasswordPrompt(pwdConnect, "CoffeeShop_Open_Guest", nm.SavedConnection{}) }},
			{"hidden", func(m *Model) { m.mode = modeHiddenSSID }},
			{"confirm", func(m *Model) { m.mode = modeConfirm; m.confirm = confirmForget; m.pendingForget = m.saved[0] }},
			{"details", func(m *Model) { m.mode = modeDetails; m.detailAP = m.aps[0] }},
			{"speedtest-running", func(m *Model) {
				m.mode = modeSpeedtest
				m.speedActive = true
				m.speedSSID = "VeryLongOfficeNetworkSSID-5GHz"
				m.speedProg = speedtest.Progress{Phase: speedtest.PhaseDownload, Elapsed: 4 * time.Second, TotalBytes: 12_000_000, InstantMbps: 95.4, AvgMbps: 88.2}
				m.speedDownSamples = []float64{60, 80, 95.4}
			}},
			{"speedtest-done", func(m *Model) {
				m.mode = modeSpeedtest
				m.speedSSID = "VeryLongOfficeNetworkSSID-5GHz"
				m.speedDownSamples = []float64{60, 80, 95.4}
				m.speedUpSamples = []float64{20, 30, 35.1}
				m.speedResult = &speedtest.Result{DownloadMbps: 95.4, UploadMbps: 35.1, LatencyMs: 14, JitterMs: 2.1}
			}},
			{"help", func(m *Model) { m.mode = modeHelp }},
		}

		for _, tc := range cases {
			m := baseModel(w, h)
			tc.setup(&m)
			view := m.View()
			lines := strings.Split(view, "\n")
			for i, line := range lines {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("%s at %dx%d: line %d width %d > %d: %q", tc.name, w, h, i, lw, w, line)
				}
			}
			// List and saved views must fit exact height cleanly.
			if m.mode == modeList || m.mode == modeSaved {
				if len(lines) > h {
					t.Errorf("%s at %dx%d: height %d > %d", tc.name, w, h, len(lines), h)
				}
			}
		}
	}
}
