package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
	"nmtui/internal/speedtest"
)

// callLog is a Runner that records every nmcli call.
type callLog struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (c *callLog) Run(_ context.Context, _ time.Duration, stdin string, args ...string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, strings.TrimSpace(strings.Join(args, " ")+" <"+strings.TrimSpace(stdin)))
	return "", c.err
}

func (c *callLog) has(part string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Contains(strings.Join(c.calls, "\n"), part)
}

func profile(name, uuid, keyMgmt string) nm.SavedConnection {
	return nm.SavedConnection{Name: name, SSID: name, UUID: uuid, Type: "802-11-wireless", Autoconnect: "yes", KeyMgmt: keyMgmt, Resolved: true}
}

func connectedModel(t *testing.T) (Model, *callLog) {
	t.Helper()
	log := &callLog{}
	m := NewModelWithOptions(Options{Client: nm.NewClientWithRunner(log)})
	t.Cleanup(m.Shutdown)
	m.busy, m.stateLoaded = "", true
	m.status = nm.Status{WifiEnabled: true, Connectivity: "full"}
	m.wifi = nm.WifiState{Device: "wlan0", Devices: []string{"wlan0"}, Active: nm.ActiveConnection{Name: "Home", UUID: "u1"}}
	m.saved = []nm.SavedConnection{profile("Home", "u1", "wpa-psk"), profile("Cafe", "u2", "wpa-psk"), profile("Work", "u3", "wpa-eap")}
	m.width, m.height = 100, 30
	m.setAPs([]nm.AccessPoint{
		{SSID: "Home", InUse: true, Signal: 90, Security: "WPA2"},
		{SSID: "Cafe", Signal: 70, Security: "WPA2"},
		{SSID: "New", Signal: 50, Security: "WPA2"},
	})
	m.layout()
	return m, log
}

func send(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func typeKeys(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		}
		m, cmd = send(m, msg)
	}
	return m, cmd
}

// action runs a batch and returns the actionMsg it produced.
func action(t *testing.T, cmd tea.Cmd) actionMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command returned")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("expected a batch")
	}
	for _, c := range batch {
		if msg, ok := c().(actionMsg); ok {
			return msg
		}
	}
	t.Fatal("no actionMsg produced")
	return actionMsg{}
}

func TestMessagesSanitizeNetworkNames(t *testing.T) {
	const evil = "x\x1b]0;PWNED\x07\x1b[2J"
	m, _ := connectedModel(t)
	m.setAPs([]nm.AccessPoint{{SSID: evil, Signal: 50}})
	for name, show := range map[string]func(*Model){
		"warning": func(m *Model) { *m, _ = typeKeys(*m, "f") },
		"busy":    func(m *Model) { *m, _ = typeKeys(*m, "enter") },
		"info":    func(m *Model) { m.setInfo("connected to " + evil) },
		"error":   func(m *Model) { m.setErr(errors.New("connect to " + evil)) },
	} {
		c := m
		show(&c)
		view := c.View()
		if !strings.Contains(view, "PWNED") {
			t.Errorf("%s: message not shown", name)
		}
		if strings.Contains(view, "\x1b]0;") || strings.Contains(view, "\x1b[2J") {
			t.Errorf("%s: raw escape sequence from an SSID reached the terminal", name)
		}
	}
}

func TestSavedCursorFollowsProfileAcrossReload(t *testing.T) {
	m, _ := connectedModel(t)
	m, _ = typeKeys(m, "F")
	m.savedTable.SetCursor(1)
	m, _ = send(m, savedMsg{conns: []nm.SavedConnection{m.saved[1], m.saved[2], m.saved[0]}, seq: nextRequestSeq()})
	if got := m.selectedSaved(); got == nil || got.UUID != "u2" {
		t.Errorf("selection moved to %+v, want the same profile u2", got)
	}
}

func TestOnlyActiveUUIDIsConnected(t *testing.T) {
	m, _ := connectedModel(t)
	twin := profile("Home", "u9", "wpa-psk")
	if m.isSavedActive(twin) {
		t.Error("another profile for the same SSID must not show as connected")
	}
	if !m.isSavedActive(m.saved[0]) {
		t.Error("the active profile should show as connected")
	}
}

func TestInvalidPasswordsStayInPrompt(t *testing.T) {
	m, log := connectedModel(t)
	m.table.SetCursor(2)
	m, _ = typeKeys(m, "enter", "a", "b", "c", "enter")
	if m.mode != modePassword || !strings.Contains(m.View(), "8 to 63") {
		t.Errorf("a 3-character WPA password should be rejected in place (mode=%v)", m.mode)
	}

	m, _ = connectedModel(t)
	m, _ = typeKeys(m, "F", "e", "enter")
	if m.mode != modePassword || m.busy != "" {
		t.Errorf("an empty password must not be saved (mode=%v busy=%q)", m.mode, m.busy)
	}
	if len(log.calls) != 0 {
		t.Errorf("no nmcli call expected, got %q", log.calls)
	}

	// Enterprise and open profiles have no password to edit.
	m, _ = typeKeys(m, "esc")
	m.savedTable.SetCursor(2)
	if m, _ = typeKeys(m, "e"); m.mode != modeSaved || m.warnMsg == "" {
		t.Errorf("editing an 802.1X profile's password should be refused (mode=%v)", m.mode)
	}
}

func TestRejectedPasswordReopensPrompt(t *testing.T) {
	m, log := connectedModel(t)
	log.err = errors.New("Error: Connection activation failed: (7) Secrets were required, but not provided.")

	// New network: asks again for the same network.
	m.table.SetCursor(2)
	m, cmd := typeKeys(m, "enter", "wrongpass", "enter")
	m, _ = send(m, action(t, cmd))
	if m.mode != modePassword || m.pwdPurpose != pwdConnect || m.connectSSID != "New" || m.pwdNote == "" {
		t.Fatalf("rejected password should reopen the prompt: mode=%v purpose=%v ssid=%q note=%q", m.mode, m.pwdPurpose, m.connectSSID, m.pwdNote)
	}

	// Saved network: the new password replaces the stored one, then connects.
	m, _ = typeKeys(m, "esc")
	m.table.SetCursor(1)
	m, cmd = typeKeys(m, "enter")
	m, _ = send(m, action(t, cmd))
	if m.mode != modePassword || m.pwdPurpose != pwdRetrySaved || m.editConn.UUID != "u2" {
		t.Fatalf("stale saved password should prompt: mode=%v purpose=%v conn=%q", m.mode, m.pwdPurpose, m.editConn.UUID)
	}
	log.err = nil
	m, cmd = typeKeys(m, "rightpass", "enter")
	if msg := action(t, cmd); msg.err != nil {
		t.Fatal(msg.err)
	}
	if !log.has("connection edit uuid u2") || !log.has("connection up uuid u2") {
		t.Errorf("expected password update then activation, got %q", log.calls)
	}

	// Other failures just show the error.
	m.busy = ""
	m, _ = send(m, actionMsg{err: errors.New("Error: Timeout expired"), retry: &pwdRetry{ssid: "New"}})
	if m.mode == modePassword || m.errMsg == "" {
		t.Errorf("a timeout must not ask for a password (mode=%v err=%q)", m.mode, m.errMsg)
	}
}

func TestScanResultsKeptWhenWifiTurnsOn(t *testing.T) {
	m, _ := connectedModel(t)
	stale := nextRequestSeq()
	m.status.WifiEnabled = false
	m.setAPs(nil)
	on := true
	m, _ = send(m, actionMsg{info: "Wi-Fi enabled", rescan: true, radio: &on})
	if m.busy != "scanning" {
		t.Errorf("busy = %q, want the scan to be visible", m.busy)
	}
	m, _ = send(m, stateMsg{status: nm.Status{WifiEnabled: false}, seq: stale})
	m, _ = send(m, apsMsg{aps: []nm.AccessPoint{{SSID: "A", Signal: 9}}, seq: nextRequestSeq()})
	if len(m.aps) != 1 {
		t.Error("scan results arriving before the status update were dropped")
	}
}

func TestPollRefreshesListAndDoesNotPileUp(t *testing.T) {
	for _, tab := range []mode{modeList, modeSaved} {
		m, log := connectedModel(t)
		m.mode = tab
		if cmd := m.backgroundRefresh(false); cmd == nil {
			t.Fatalf("tab %v: no refresh", tab)
		} else {
			for _, c := range cmd().(tea.BatchMsg) {
				c()
			}
		}
		if !log.has("general status") || !log.has("wifi list") || !log.has("--rescan no") {
			t.Errorf("tab %v: poll should refresh state and the cached list, got %q", tab, log.calls)
		}
	}

	m, _ := connectedModel(t)
	m, _ = send(m, pollMsg{})
	if !m.pollPending {
		t.Fatal("poll should be marked in flight")
	}
	m, _ = send(m, stateMsg{status: m.status, wifi: m.wifi, seq: nextRequestSeq()})
	if m.pollPending {
		t.Error("the state reply should allow the next poll")
	}

	m.busy = "connecting to New"
	if m.backgroundRefresh(true) != nil {
		t.Error("no background refresh while an action runs")
	}
}

func TestBackgroundListErrorsAreSilent(t *testing.T) {
	m, _ := connectedModel(t)
	m, _ = send(m, apsMsg{err: errors.New("boom"), background: true, initial: true, seq: nextRequestSeq()})
	if m.errMsg != "" || len(m.aps) == 0 {
		t.Errorf("a failed background refresh should keep the list quietly: err=%q aps=%d", m.errMsg, len(m.aps))
	}
}

func TestMessagesExpireButErrorsStay(t *testing.T) {
	m, _ := connectedModel(t)
	m, cmd := typeKeys(m, "o")
	if m.info == "" || cmd == nil {
		t.Fatal("sorting should show a message with an expiry")
	}
	first := clearMsg{gen: m.msgGen}
	m, _ = typeKeys(m, "o")
	if m, _ = send(m, first); m.info == "" {
		t.Error("an old timer must not clear a newer message")
	}
	if m, _ = send(m, clearMsg{gen: m.msgGen}); m.info != "" {
		t.Error("the message should expire")
	}
	before := m
	m.setErr(errors.New("boom"))
	if _, cmd := send(before, savedMsg{err: errors.New("boom"), seq: nextRequestSeq()}); cmd != nil {
		t.Error("errors must not get an expiry timer")
	}
}

func TestSavedFilter(t *testing.T) {
	m, _ := connectedModel(t)
	m, _ = typeKeys(m, "F", "/", "c", "a", "f", "enter")
	if len(m.savedVisible) != 1 || m.selectedSaved().Name != "Cafe" {
		t.Fatalf("filter 'caf' left %+v", m.savedVisible)
	}
	if len(m.visible) != 3 {
		t.Error("the Saved filter must not affect the Nearby list")
	}
	if m, _ = typeKeys(m, "esc"); m.mode != modeSaved || len(m.savedVisible) != 3 {
		t.Errorf("first esc should clear the filter: mode=%v visible=%d", m.mode, len(m.savedVisible))
	}
	if m, _ = typeKeys(m, "esc"); m.mode != modeList {
		t.Error("second esc should go back")
	}
}

func TestEnterOnHiddenNetworkOpensPrompt(t *testing.T) {
	m, _ := connectedModel(t)
	m.setAPs([]nm.AccessPoint{{BSSID: "AA", Signal: 40, Security: "WPA2"}})
	if m, _ = typeKeys(m, "enter"); m.mode != modeHiddenSSID {
		t.Errorf("mode = %v, want the hidden network prompt", m.mode)
	}
}

func TestOpenTwinIsNotTheSavedNetwork(t *testing.T) {
	m, log := connectedModel(t)
	open := nm.AccessPoint{SSID: "Cafe", BSSID: "EE:01", Signal: 99}
	m.setAPs([]nm.AccessPoint{open, {SSID: "Cafe", BSSID: "AA:01", Signal: 40, Security: "WPA2"}})
	if m.savedFor(open) != nil {
		t.Error("an open network must not count as the saved protected one")
	}
	next, cmd := m.startConnect(open)
	defer next.(Model).actionCancel()
	action(t, cmd)
	if !log.has("wifi connect Cafe ifname wlan0 bssid EE:01") {
		t.Errorf("the chosen access point should be pinned, got %q", log.calls)
	}
}

func TestLargeSpeedtestAsksOnce(t *testing.T) {
	m, _ := connectedModel(t)
	m, _ = typeKeys(m, "s")
	if m.mode != modeConfirm || !strings.Contains(m.View(), "1.60 GB") {
		t.Fatalf("a full test should ask first and name the data use (mode=%v)", m.mode)
	}
	if m, _ = typeKeys(m, "n"); m.mode != modeList || m.speedActive {
		t.Error("declining should not start a test")
	}
	m, _ = typeKeys(m, "s", "y")
	if m.mode != modeSpeedtest || !m.speedActive {
		t.Fatal("confirming should start the test")
	}
	if m, _ = typeKeys(m, "esc", "s"); m.mode != modeSpeedtest {
		t.Error("it should only ask once per session")
	}
	_, _ = typeKeys(m, "esc")

	m, _ = connectedModel(t)
	m.wifi.Metered = true
	if m, _ = typeKeys(m, "S"); m.mode != modeConfirm || !strings.Contains(m.View(), "metered") {
		t.Error("even a quick test should ask on a metered connection")
	}
}

func TestSpeedtestNamesTheRealInterface(t *testing.T) {
	m, _ := connectedModel(t)
	m, _ = typeKeys(m, "S")
	m, _ = send(m, speedProgressMsg{runID: m.speedGen, progress: speedtest.Progress{Phase: speedtest.PhasePing, LatencyMs: 12, Interface: "tun0"}})
	if view := m.View(); !strings.Contains(view, "Traffic goes through tun0, not wlan0") || !strings.Contains(view, "12 ms") {
		t.Errorf("view should warn about the route and show the ping:\n%s", view)
	}
	m, _ = send(m, speedProgressMsg{runID: m.speedGen, progress: speedtest.Progress{Phase: speedtest.PhasePing, LatencyMs: 12, Interface: "wlan0"}})
	if strings.Contains(m.View(), "Traffic goes") {
		t.Error("no warning expected when the test uses the Wi-Fi device")
	}
}

func TestHelpScrollsOnShortTerminals(t *testing.T) {
	m, _ := connectedModel(t)
	m.width, m.height = 60, 24
	m.layout()
	m, _ = typeKeys(m, "?")
	if v := m.View(); !strings.Contains(v, "NAVIGATION") || !strings.Contains(v, "quit") || strings.Contains(v, "reload saved list") {
		t.Fatalf("help should start at the top with its key hints visible:\n%s", v)
	}
	m, _ = typeKeys(m, "G")
	if v := m.View(); !strings.Contains(v, "reload saved list") {
		t.Errorf("G should reach the last entry:\n%s", v)
	}
	end := m.modalScroll
	if m, _ = typeKeys(m, "j"); m.modalScroll != end {
		t.Error("scrolling must stop at the end")
	}
}

func TestDialogsOpenUnscrolled(t *testing.T) {
	m, _ := connectedModel(t)
	m.width, m.height = 60, 8
	m.layout()
	m, _ = typeKeys(m, "?", "G")
	if m.modalScroll == 0 {
		t.Fatal("help should be scrolled")
	}
	m, _ = typeKeys(m, "esc", "s")
	if v := m.View(); !strings.Contains(v, "Run the speed test?") {
		t.Errorf("the help scroll position leaked into the next dialog:\n%s", v)
	}
}

func TestSignalGradesAgree(t *testing.T) {
	for sig := 0; sig <= 100; sig++ {
		filled := len([]rune(strings.TrimSpace(signalBars(sig))))
		want := map[string]int{"None": 0, "Weak": 1, "Fair": 2, "Good": 3, "Excellent": 4}[signalQuality(sig)]
		if filled != want {
			t.Fatalf("signal %d: %d bars but labelled %s", sig, filled, signalQuality(sig))
		}
	}
}

func TestOtherAccessPointsAreListed(t *testing.T) {
	m, _ := connectedModel(t)
	m.width = 140
	m.setAPs([]nm.AccessPoint{{SSID: "Mesh", Signal: 80, Security: "WPA2", Chan: "44", Others: []nm.AccessPoint{{SSID: "Mesh", BSSID: "BB:02", Signal: 60, Chan: "6"}}}})
	m.layout()
	if v := m.View(); !strings.Contains(v, "2.4G ch 6 (60%)") {
		t.Errorf("inspector should list the other access point:\n%s", v)
	}
	if m, _ = typeKeys(m, "i"); !strings.Contains(m.View(), "BB:02") {
		t.Error("details should list the other access point's BSSID")
	}
}

func BenchmarkView(b *testing.B) {
	m := NewModel()
	m.stateLoaded, m.status.WifiEnabled, m.busy = true, true, ""
	for i := 0; i < 200; i++ {
		m.aps = append(m.aps, nm.AccessPoint{SSID: fmt.Sprintf("net%d", i), Signal: i % 100, Security: "WPA2", Chan: "36"})
	}
	m.width, m.height = 140, 45
	m.applyFilter()
	m.layout()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}
