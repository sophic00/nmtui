// Package config loads the optional key=value configuration file.
package config

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds user-tunable settings. Zero values mean "not set" so callers
// can apply their own defaults.
type Config struct {
	Interface         string
	PollEvery         time.Duration
	Sort              string
	SpeedtestServer   string
	SpeedtestDuration time.Duration
	SpeedtestStreams  int
	SpeedtestQuick    bool
}

// DefaultPath returns $XDG_CONFIG_HOME/nmt/config, falling back to
// ~/.config/nmt/config.
func DefaultPath() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "nmt", "config")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "nmt", "config")
}

// ValidateServerURL validates a speedtest base URL (http or https with host)
// and returns it without trailing slashes.
func ValidateServerURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid server URL %q", raw)
	}
	return strings.TrimRight(raw, "/"), nil
}

// minPollEvery is the shortest accepted poll interval. Every poll starts a few
// nmcli processes, so anything faster only burns CPU.
const minPollEvery = time.Second

// ParsePollInterval parses and range-checks a poll interval.
func ParsePollInterval(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid poll_interval %q", raw)
	}
	if d < minPollEvery {
		return 0, fmt.Errorf("poll_interval %q is too short (minimum %s)", raw, minPollEvery)
	}
	return d, nil
}

// unquote removes one pair of matching surrounding quotes.
func unquote(s string) string {
	if n := len(s); n >= 2 && (s[0] == '"' || s[0] == '\'') && s[n-1] == s[0] {
		return s[1 : n-1]
	}
	return s
}

// IsValidSort reports whether s is a supported sort mode name.
func IsValidSort(s string) bool {
	switch s {
	case "signal", "name", "channel", "security":
		return true
	default:
		return false
	}
}

// stripComment removes an unquoted inline # comment from line.
func stripComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '#' {
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

// Load reads path. A missing file is not an error. Unknown keys and invalid
// values produce warnings and are ignored.
func Load(path string) (Config, []string, error) {
	var cfg Config
	if path == "" {
		return cfg, nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil, nil
		}
		return cfg, nil, err
	}
	defer f.Close()

	var warnings []string
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := stripComment(strings.TrimSpace(sc.Text()))
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s:%d: expected key = value", path, lineNo))
			continue
		}
		key = strings.TrimSpace(key)
		value = unquote(strings.TrimSpace(value))
		if value == "" {
			warnings = append(warnings, fmt.Sprintf("%s:%d: %s has no value", path, lineNo, key))
			continue
		}
		switch key {
		case "interface":
			cfg.Interface = value
		case "poll_interval":
			d, err := ParsePollInterval(value)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s:%d: %v", path, lineNo, err))
				continue
			}
			cfg.PollEvery = d
		case "sort":
			if IsValidSort(value) {
				cfg.Sort = value
			} else {
				warnings = append(warnings, fmt.Sprintf("%s:%d: invalid sort %q", path, lineNo, value))
			}
		case "speedtest_server":
			server, err := ValidateServerURL(value)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s:%d: invalid speedtest_server %q", path, lineNo, value))
				continue
			}
			cfg.SpeedtestServer = server
		case "speedtest_duration":
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				warnings = append(warnings, fmt.Sprintf("%s:%d: invalid speedtest_duration %q", path, lineNo, value))
				continue
			}
			cfg.SpeedtestDuration = d
		case "speedtest_streams":
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 {
				warnings = append(warnings, fmt.Sprintf("%s:%d: invalid speedtest_streams %q", path, lineNo, value))
				continue
			}
			cfg.SpeedtestStreams = n
		case "speedtest_quick":
			b, err := strconv.ParseBool(value)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s:%d: invalid speedtest_quick %q", path, lineNo, value))
				continue
			}
			cfg.SpeedtestQuick = b
		default:
			warnings = append(warnings, fmt.Sprintf("%s:%d: unknown key %q", path, lineNo, key))
		}
	}
	if err := sc.Err(); err != nil {
		return cfg, warnings, err
	}
	return cfg, warnings, nil
}
