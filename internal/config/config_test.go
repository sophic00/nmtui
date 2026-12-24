package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFull(t *testing.T) {
	path := writeConfig(t, `
# nmt config
interface = wlan0              # optional; auto-detected when unset
poll_interval = 2s
sort = channel                 # signal | name | channel | security

speedtest_server = https://example.com/ # trailing comment
speedtest_duration = 8s
speedtest_streams = 6
speedtest_quick = true
`)

	cfg, warnings, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if cfg.Interface != "wlan0" {
		t.Errorf("Interface = %q", cfg.Interface)
	}
	if cfg.PollEvery != 2*time.Second {
		t.Errorf("PollEvery = %v", cfg.PollEvery)
	}
	if cfg.Sort != "channel" {
		t.Errorf("Sort = %q", cfg.Sort)
	}
	if cfg.SpeedtestServer != "https://example.com" {
		t.Errorf("SpeedtestServer = %q", cfg.SpeedtestServer)
	}
	if cfg.SpeedtestDuration != 8*time.Second {
		t.Errorf("SpeedtestDuration = %v", cfg.SpeedtestDuration)
	}
	if cfg.SpeedtestStreams != 6 {
		t.Errorf("SpeedtestStreams = %d", cfg.SpeedtestStreams)
	}
	if !cfg.SpeedtestQuick {
		t.Error("SpeedtestQuick = false, want true")
	}
}

func TestLoadWarnings(t *testing.T) {
	path := writeConfig(t, `nonsense
unknown_key = 1
poll_interval = fast
sort = sideways
speedtest_server = ftp://example.com
speedtest_server = https://
speedtest_duration = soon
speedtest_streams = many
speedtest_quick = perhaps
empty =
empty_comment = # ignored
`)
	cfg, warnings, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(warnings) != 11 {
		t.Errorf("got %d warnings, want 11: %v", len(warnings), warnings)
	}
	if cfg != (Config{}) {
		t.Errorf("invalid keys should not populate config, got %+v", cfg)
	}
}

func TestLoadMissingFile(t *testing.T) {
	cfg, warnings, err := Load(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil {
		t.Fatalf("missing file should not error: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if cfg != (Config{}) {
		t.Errorf("config = %+v, want zero", cfg)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-test")
	if got := DefaultPath(); got != "/tmp/xdg-test/nmt/config" {
		t.Errorf("DefaultPath = %q, want /tmp/xdg-test/nmt/config", got)
	}
}

func TestLoadUnquotesValues(t *testing.T) {
	cfg, warnings, err := Load(writeConfig(t, "interface = \"wlan0\" # main\nsort = 'name'\n"))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Load: err=%v warnings=%v", err, warnings)
	}
	if cfg.Interface != "wlan0" || cfg.Sort != "name" {
		t.Errorf("quotes not removed: %+v", cfg)
	}
}

func TestPollIntervalHasMinimum(t *testing.T) {
	cfg, warnings, _ := Load(writeConfig(t, "poll_interval = 1ms\n"))
	if cfg.PollEvery != 0 || len(warnings) != 1 {
		t.Errorf("1ms should be refused with a warning: %v %v", cfg.PollEvery, warnings)
	}
	if d, err := ParsePollInterval("1s"); err != nil || d != time.Second {
		t.Errorf("ParsePollInterval(1s) = %v, %v", d, err)
	}
}
