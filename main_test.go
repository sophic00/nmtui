package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nmtui/internal/nm"
)

type fakeRunner struct {
	fn func(args []string) (string, error)
}

func (f fakeRunner) Run(_ context.Context, _ time.Duration, _ string, args ...string) (string, error) {
	return f.fn(args)
}

func TestRunVersionAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"version"}, &out, &errBuf); code != 0 {
		t.Fatalf("version exit = %d", code)
	}
	if !strings.HasPrefix(out.String(), "nmt ") {
		t.Errorf("version output = %q", out.String())
	}

	out.Reset()
	if code := run([]string{"help"}, &out, &errBuf); code != 0 {
		t.Fatalf("help exit = %d", code)
	}
	for _, want := range []string{"status", "list", "speedtest"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help output missing %q", want)
		}
	}

	if code := run([]string{"-h"}, &out, &errBuf); code != 0 {
		t.Errorf("-h exit = %d, want 0", code)
	}
	if code := run([]string{"-v"}, &out, &errBuf); code != 0 {
		t.Errorf("-v exit = %d, want 0", code)
	}
}

func TestRunUnknownCommandAndExtraArgs(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"bogus"}, &out, &errBuf); code != 2 {
		t.Errorf("unknown command exit = %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "unknown command") {
		t.Errorf("expected unknown command message, got %q", errBuf.String())
	}

	errBuf.Reset()
	if code := run([]string{"version", "extra"}, &out, &errBuf); code != 2 {
		t.Errorf("version extra arg exit = %d, want 2", code)
	}

	errBuf.Reset()
	if code := run([]string{"-i", "wlan0", "extra"}, &out, &errBuf); code != 2 {
		t.Errorf("TUI extra arg exit = %d, want 2", code)
	}
}

func TestSubcommandHelpExitsZero(t *testing.T) {
	t.Setenv("NMT_CONFIG", filepath.Join(t.TempDir(), "missing"))
	client := nm.NewClientWithRunner(fakeRunner{})

	for _, args := range [][]string{{"--help"}} {
		var out, errBuf bytes.Buffer
		if code := runStatus(args, client, &out, &errBuf); code != 0 {
			t.Errorf("status --help exit = %d, want 0", code)
		}
		if code := runList(args, client, &out, &errBuf); code != 0 {
			t.Errorf("list --help exit = %d, want 0", code)
		}
		if code := runSpeedtest(args, &out, &errBuf); code != 0 {
			t.Errorf("speedtest --help exit = %d, want 0", code)
		}
	}
}

func TestRunStatusJSONAndText(t *testing.T) {
	t.Setenv("NMT_CONFIG", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("NMT_INTERFACE", "")

	runner := fakeRunner{fn: func(args []string) (string, error) {
		switch strings.Join(args, " ") {
		case "-t -f STATE,CONNECTIVITY,WIFI general status":
			return "connected:full:enabled\n", nil
		case "-t -f DEVICE,TYPE device status":
			return "wlan0:wifi\n", nil
		case "-t -f GENERAL.DEVICE,GENERAL.TYPE,GENERAL.STATE,GENERAL.CONNECTION,GENERAL.CON-UUID,GENERAL.METERED,IP4.ADDRESS,IP6.ADDRESS device show wlan0":
			return strings.Join([]string{
				"GENERAL.DEVICE:wlan0",
				"GENERAL.TYPE:wifi",
				"GENERAL.CONNECTION:cube",
				"IP4.ADDRESS[1]:10.0.0.2/24",
			}, "\n"), nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	client := nm.NewClientWithRunner(runner)
	var out, errBuf bytes.Buffer
	if code := runStatus([]string{"--json"}, client, &out, &errBuf); code != 0 {
		t.Fatalf("status exit = %d, stderr=%s", code, errBuf.String())
	}
	var got statusOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if !got.WifiEnabled || got.Connectivity != "full" || got.Device != "wlan0" ||
		got.Connection != "cube" || got.IP != "10.0.0.2/24" {
		t.Errorf("status output = %+v", got)
	}

	out.Reset()
	if code := runStatus(nil, client, &out, &errBuf); code != 0 {
		t.Fatalf("status text exit = %d, stderr=%s", code, errBuf.String())
	}
	for _, want := range []string{"wifi: on", "device: wlan0", "connection: cube", "ip: 10.0.0.2/24"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status text missing %q:\n%s", want, out.String())
		}
	}

	// Extra positional arg returns usage error 2.
	if code := runStatus([]string{"extra"}, client, &out, &errBuf); code != 2 {
		t.Errorf("status extra arg exit = %d, want 2", code)
	}
}

func TestRunListJSONTextAndInterfacePrecedence(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(cfgPath, []byte("interface = wlan0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NMT_CONFIG", cfgPath)
	t.Setenv("NMT_INTERFACE", "wlan1")

	var lastArgs []string
	runner := fakeRunner{fn: func(args []string) (string, error) {
		lastArgs = args
		if strings.Contains(strings.Join(args, " "), "device wifi list") {
			return `*:46\:DA\:2A\:D9\:C7\:77:Infra:36:5180 MHz:1170 Mbit/s:79:WPA2:cube` + "\n" +
				` :AA\:BB\:CC\:DD\:EE\:FF:Infra:6:2437 MHz:130 Mbit/s:50::evil` + "\x1b[31m" + `net` + "\n", nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	client := nm.NewClientWithRunner(runner)
	var out, errBuf bytes.Buffer
	if code := runList([]string{"--json"}, client, &out, &errBuf); code != 0 {
		t.Fatalf("list exit = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(strings.Join(lastArgs, " "), "ifname wlan1") {
		t.Errorf("expected NMT_INTERFACE=wlan1 to override config, got args %q", lastArgs)
	}
	var got []accessPointOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if len(got) != 2 || got[0].SSID != "cube" || got[0].Signal != 79 || !got[0].InUse {
		t.Errorf("list output = %+v", got)
	}

	out.Reset()
	if code := runList([]string{"-i", "wlan2"}, client, &out, &errBuf); code != 0 {
		t.Fatalf("list text exit = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(strings.Join(lastArgs, " "), "ifname wlan2") {
		t.Errorf("expected -i wlan2 flag to win, got args %q", lastArgs)
	}
	if strings.Contains(out.String(), "\x1b[31m") {
		t.Errorf("list text output must sanitize control chars, got %q", out.String())
	}
	if !strings.Contains(out.String(), "open") {
		t.Errorf("list text should format open security, got %q", out.String())
	}
}

func TestRunSpeedtestFlagsAndJSON(t *testing.T) {
	t.Setenv("NMT_CONFIG", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("NMT_SPEEDTEST_SERVER", "")

	mux := http.NewServeMux()
	mux.HandleFunc("/__down", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bytes") == "0" {
			return
		}
		_, _ = w.Write(make([]byte, 32*1024))
	})
	mux.HandleFunc("/__up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var out, errBuf bytes.Buffer
	// Invalid flag values must return usage error 2.
	for _, badArgs := range [][]string{
		{"--duration", "0s"},
		{"--duration", "-1s"},
		{"--streams", "0"},
		{"--server", "ftp://bad"},
		{"extra"},
	} {
		errBuf.Reset()
		if code := runSpeedtest(badArgs, &out, &errBuf); code != 2 {
			t.Errorf("runSpeedtest(%q) exit = %d, want 2 (stderr=%q)", badArgs, code, errBuf.String())
		}
	}

	out.Reset()
	errBuf.Reset()
	code := runSpeedtest([]string{"--json", "--server", srv.URL + "/", "--duration", "250ms", "--streams", "1"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("runSpeedtest exit = %d, stderr=%s", code, errBuf.String())
	}
	var got speedtestOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if got.Server != srv.URL || got.DownloadMbps <= 0 || got.UploadMbps <= 0 {
		t.Errorf("unexpected speedtest output: %+v", got)
	}
}
