package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nmtui/internal/nm"
)

type connectRunner struct{ calls, stdins []string }

func (r *connectRunner) Run(_ context.Context, _ time.Duration, stdin string, args ...string) (string, error) {
	call := strings.Join(args, " ")
	r.calls, r.stdins = append(r.calls, call), append(r.stdins, stdin)
	switch {
	case strings.HasSuffix(call, "connection show"):
		return "u1:802-11-wireless:yes:Home\n", nil
	case strings.Contains(call, "connection.uuid"):
		return "connection.uuid:u1\n802-11-wireless.ssid:Home\n802-11-wireless-security.key-mgmt:wpa-psk\n", nil
	case strings.Contains(call, "wifi list"):
		return ` :AA\:01:Infra:36:5180 MHz:1 Mbit/s:80:WPA2:Home` + "\n" +
			` :AA\:02:Infra:36:5180 MHz:1 Mbit/s:70:WPA2:Cafe` + "\n" +
			` :AA\:03:Infra:36:5180 MHz:1 Mbit/s:60::Free` + "\n" +
			` :AA\:04:Infra:36:5180 MHz:1 Mbit/s:50:WPA2 802.1X:Corp` + "\n" +
			`*:AA\:05:Infra:36:5180 MHz:1 Mbit/s:40:WPA2:Here` + "\n", nil
	}
	return "", nil
}

func TestRunConnect(t *testing.T) {
	t.Setenv("NMT_CONFIG", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("NMT_INTERFACE", "")
	const join = "--wait 45 device wifi connect "
	tests := []struct {
		name  string
		args  []string
		stdin string
		code  int
		call  string // last nmcli call expected, "" for none
		sent  string // its stdin
	}{
		{"saved", []string{"Home"}, "", 0, "--wait 45 connection up uuid u1", ""},
		{"open", []string{"Free", "-i", "wlan1"}, "", 0, join + "Free ifname wlan1", ""},
		{"password", []string{"--password-stdin", "Cafe"}, "longenough\n", 0, "--ask " + join + "Cafe", "longenough\n"},
		{"short password", []string{"--password-stdin", "Cafe"}, "abc\n", 1, "", ""},
		{"no terminal", []string{"Cafe"}, "", 1, "", ""},
		{"enterprise", []string{"Corp"}, "", 1, "", ""},
		{"already connected", []string{"Here"}, "", 0, "", ""},
		{"unknown", []string{"Nope"}, "", 1, "", ""},
		{"hidden", []string{"--hidden", "--password-stdin", "Ghost"}, "longenough", 0, "--ask " + join + "Ghost hidden yes", "longenough\n"},
		{"no ssid", nil, "", 2, "", ""},
		{"extra argument", []string{"Home", "x"}, "", 2, "", ""},
		{"help", []string{"--help"}, "", 0, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &connectRunner{}
			var out, errBuf bytes.Buffer
			code := runConnect(tt.args, nm.NewClientWithRunner(r), strings.NewReader(tt.stdin), &out, &errBuf)
			if code != tt.code {
				t.Fatalf("exit = %d, want %d (stderr %q)", code, tt.code, errBuf.String())
			}
			acted := ""
			sent := ""
			for i, c := range r.calls {
				if strings.Contains(c, "wifi connect") || strings.Contains(c, "connection up") {
					acted, sent = c, r.stdins[i]
				}
			}
			if acted != tt.call || sent != tt.sent {
				t.Errorf("nmcli call = %q <%q, want %q <%q", acted, sent, tt.call, tt.sent)
			}
			if code == 1 && !strings.HasPrefix(errBuf.String(), "error: ") {
				t.Errorf("stderr = %q, want an error message", errBuf.String())
			}
		})
	}
}

func TestHeadlessCommandsShowConfigWarnings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("bogus = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NMT_CONFIG", path)
	var out, errBuf bytes.Buffer
	runList([]string{"--json"}, nm.NewClientWithRunner(&connectRunner{}), &out, &errBuf)
	if !strings.Contains(errBuf.String(), `unknown key "bogus"`) {
		t.Errorf("stderr = %q, want the config warning", errBuf.String())
	}
	if strings.Contains(out.String(), "bogus") {
		t.Error("warnings must not mix with JSON output")
	}
}
