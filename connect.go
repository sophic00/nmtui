package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unsafe"

	"nmtui/internal/nm"
)

var errNoTerminal = errors.New("a password is needed: run in a terminal or use --password-stdin")

// runConnect joins a network without the TUI. Saved profiles are reused, open
// networks need nothing, and anything else asks for a password.
func runConnect(args []string, client *nm.Client, stdin io.Reader, stdout, stderr io.Writer) int {
	iface := resolveInterface(loadHeadlessConfig(stderr))

	fs := flag.NewFlagSet("connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&iface, "i", iface, "Wi-Fi interface")
	fs.StringVar(&iface, "interface", iface, "Wi-Fi interface")
	hidden := fs.Bool("hidden", false, "the network does not broadcast its name")
	pwStdin := fs.Bool("password-stdin", false, "read the password from standard input")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: nmt connect [flags] <ssid>")
		fs.PrintDefaults()
	}

	// Accept flags on either side of the SSID.
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ssid := fs.Arg(0)
	if ssid == "" {
		fs.Usage()
		return 2
	}
	if code, ok := parseFlags(fs, fs.Args()[1:], stderr); !ok {
		return code
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	askPassword := func(prompt string) (string, error) {
		if *pwStdin {
			return readLine(stdin)
		}
		return promptPassword(ctx, stdin, stderr, prompt)
	}
	msg, err := connect(ctx, client, ssid, iface, *hidden, *pwStdin, askPassword)
	if err != nil {
		fmt.Fprintln(stderr, "error:", nm.SanitizeSSID(strings.TrimPrefix(err.Error(), "Error: ")))
		return 1
	}
	fmt.Fprintln(stdout, msg)
	return 0
}

func connect(ctx context.Context, client *nm.Client, ssid, iface string, hidden, havePassword bool, askPassword func(string) (string, error)) (string, error) {
	name := nm.SanitizeSSID(ssid)
	done := "connected to " + name

	saved, err := client.ListSaved(ctx)
	if err != nil {
		return "", err
	}
	var aps []nm.AccessPoint
	if !hidden {
		if aps, err = findNetwork(ctx, client, ssid, iface); err != nil {
			return "", err
		}
		for _, ap := range aps {
			if ap.InUse {
				return "already connected to " + name, nil
			}
		}
	}

	// Pick the profile and access point: a saved match wins, then a protected
	// network over an open one with the same name.
	var profile *nm.SavedConnection
	var ap nm.AccessPoint
	for _, cand := range aps {
		if p := nm.FindSaved(saved, cand); p != nil {
			profile, ap = p, cand
			break
		}
		if ap.SSID == "" || (nm.NeedsPassword(cand.Security) && !nm.NeedsPassword(ap.Security)) {
			ap = cand
		}
	}
	if len(aps) == 0 {
		// Hidden or not in the scan results: only the name is left to go by.
		for i := range saved {
			if saved[i].MatchesSSID(ssid) {
				profile = &saved[i]
				break
			}
		}
	}

	if profile != nil {
		if havePassword {
			pw, err := askPassword("")
			if err != nil {
				return "", err
			}
			if err := nm.ValidatePassword(profile.KeyMgmt, pw); err != nil {
				return "", err
			}
			if !profile.CanEditPassword() {
				return "", fmt.Errorf("the saved profile for %s does not use a Wi-Fi password", name)
			}
			if err := client.ModifyPassword(ctx, profile.UUID, pw); err != nil {
				return "", err
			}
		}
		return done, client.ActivateConnection(ctx, profile.UUID, iface)
	}

	req := nm.ConnectRequest{SSID: ssid, Device: iface, Hidden: hidden}
	switch {
	case hidden:
		if req.Password, err = askPassword("Password (empty for an open network): "); err != nil {
			return "", err
		}
	case ap.SSID == "":
		return "", fmt.Errorf("no network named %s found (use --hidden if it does not broadcast its name)", name)
	case nm.IsEnterprise(ap.Security):
		return "", fmt.Errorf("%s uses 802.1X and needs a pre-configured profile", name)
	case nm.NeedsPassword(ap.Security):
		if req.Password, err = askPassword("Password for " + name + ": "); err != nil {
			return "", err
		}
		if err := nm.ValidatePassword(ap.Security, req.Password); err != nil {
			return "", err
		}
	}
	req.BSSID = nm.AmbiguousBSSID(aps, ap)
	return done, client.Connect(ctx, req)
}

// findNetwork returns the networks named ssid, rescanning once if needed.
func findNetwork(ctx context.Context, client *nm.Client, ssid, iface string) ([]nm.AccessPoint, error) {
	for _, rescan := range []bool{false, true} {
		all, err := client.ListAccessPoints(ctx, rescan, iface)
		if err != nil {
			return nil, err
		}
		var found []nm.AccessPoint
		for _, ap := range all {
			if ap.SSID == ssid {
				found = append(found, ap)
			}
		}
		if len(found) > 0 {
			return found, nil
		}
	}
	return nil, nil
}

func readLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// promptPassword reads a line from the terminal with echo turned off, and
// turns it back on even when interrupted.
func promptPassword(ctx context.Context, stdin io.Reader, stderr io.Writer, prompt string) (string, error) {
	f, ok := stdin.(*os.File)
	if !ok {
		return "", errNoTerminal
	}
	var old syscall.Termios
	if err := termios(f, syscall.TCGETS, &old); err != nil {
		return "", errNoTerminal
	}
	silent := old
	silent.Lflag &^= syscall.ECHO
	if err := termios(f, syscall.TCSETS, &silent); err != nil {
		return "", err
	}
	defer func() {
		_ = termios(f, syscall.TCSETS, &old)
		fmt.Fprintln(stderr)
	}()

	fmt.Fprint(stderr, prompt)
	type result struct {
		line string
		err  error
	}
	read := make(chan result, 1)
	go func() {
		line, err := readLine(f)
		read <- result{line, err}
	}()
	select {
	case r := <-read:
		return r.line, r.err
	case <-ctx.Done():
		return "", errors.New("cancelled")
	}
}

func termios(f *os.File, req uintptr, t *syscall.Termios) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(unsafe.Pointer(t))); errno != 0 {
		return errno
	}
	return nil
}
