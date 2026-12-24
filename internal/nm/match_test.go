package nm

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		security, password string
		ok                 bool
	}{
		{"WPA2", "", false},
		{"WPA2", "short12", false},
		{"WPA2", "eightchr", true},
		{"WPA2", strings.Repeat("x", 63), true},
		{"WPA2", strings.Repeat("x", 64), false},
		{"WPA2", strings.Repeat("aF", 32), true}, // raw hex key
		{"WPA1 WPA2", "short", false},
		{"WPA3", "short", true}, // SAE has no minimum
		{"wpa-psk", "short", false},
		{"sae", "short", true},
		{"WEP", "abcde", true},
		{"", "", false},
	}
	for _, tt := range tests {
		if err := ValidatePassword(tt.security, tt.password); (err == nil) != tt.ok {
			t.Errorf("ValidatePassword(%q, %d chars) = %v, want ok=%v", tt.security, len(tt.password), err, tt.ok)
		}
	}
}

func TestNeedsPassword(t *testing.T) {
	for sec, want := range map[string]bool{"": false, "--": false, "OWE": false, "OWE-TM": false, "WPA2": true, "WEP": true, "WPA2 802.1X": true} {
		if got := NeedsPassword(sec); got != want {
			t.Errorf("NeedsPassword(%q) = %v, want %v", sec, got, want)
		}
	}
}

func TestOpenTwinStaysSeparate(t *testing.T) {
	aps := parseWifiList(strings.Join([]string{
		` :EE\:01:Infra:1:2412 MHz:130 Mbit/s:99::Home`,
		` :AA\:01:Infra:36:5180 MHz:130 Mbit/s:60:WPA2:Home`,
		` :AA\:02:Infra:6:2437 MHz:130 Mbit/s:40:WPA2:Home`,
	}, "\n"))
	if len(aps) != 2 {
		t.Fatalf("got %d networks, want the open and the protected one", len(aps))
	}
	if len(aps[1].Others) != 1 || aps[1].Others[0].BSSID != "AA:02" {
		t.Errorf("second access point not kept: %+v", aps[1].Others)
	}
	saved := []SavedConnection{{SSID: "Home", UUID: "u1", KeyMgmt: "wpa-psk", Resolved: true}}
	if FindSaved(saved, aps[0]) != nil || FindSaved(saved, aps[1]) == nil {
		t.Error("the saved profile should match only the protected network")
	}
	if AmbiguousBSSID(aps, aps[0]) != "EE:01" || AmbiguousBSSID(aps[1:], aps[1]) != "" {
		t.Error("only ambiguous names should be pinned to a BSSID")
	}
}

func TestModifyPasswordKeepsSecretOutOfArgs(t *testing.T) {
	r := &fakeRunner{}
	c := NewClientWithRunner(r)
	if err := c.ModifyPassword(context.Background(), "u1", `pa ss\word"1`); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(r.calls[0], " "), "word") {
		t.Errorf("password visible in arguments: %q", r.calls[0])
	}
	if want := "set " + pskProp + ` pa ss\word"1` + "\nsave persistent\nquit\n"; r.stdins[0] != want {
		t.Errorf("stdin = %q, want %q", r.stdins[0], want)
	}
	for _, bad := range []string{"", "x\nremove connection"} {
		if err := c.ModifyPassword(context.Background(), "u1", bad); err == nil {
			t.Errorf("password %q should be rejected", bad)
		}
	}
	// The editor would strip these spaces.
	if err := c.ModifyPassword(context.Background(), "u1", " spaced12 "); err != nil {
		t.Fatal(err)
	}
	if last := r.calls[len(r.calls)-1]; last[len(last)-1] != " spaced12 " {
		t.Errorf("surrounding spaces lost: %q", last)
	}
}

func TestRunReportsErrorDespiteExitZero(t *testing.T) {
	_, err := ExecRunner{Bin: "sh"}.Run(context.Background(), time.Second, "", "-c", "echo 'Error: Failed to save' >&2")
	if err == nil || err.Error() != "Error: Failed to save" {
		t.Errorf("err = %v, want the editor's error", err)
	}
}

func TestStreamDeliversLinesAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lines := make(chan struct{}, 4)
	done := make(chan error, 1)
	go func() {
		done <- ExecRunner{Bin: "sh"}.Stream(ctx, func() { lines <- struct{}{} }, "-c", "echo a; echo b; exec sleep 30")
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-lines:
		case <-time.After(5 * time.Second):
			t.Fatal("line not delivered while the command is running")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stream did not stop after cancel")
	}
	if err := NewClientWithRunner(&fakeRunner{}).Watch(ctx, func() {}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Watch without streaming = %v, want ErrUnsupported", err)
	}
}
