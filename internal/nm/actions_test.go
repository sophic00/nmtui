package nm

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRunner records invocations and answers them from a scripted function.
type fakeRunner struct {
	mu     sync.Mutex
	calls  [][]string
	stdins []string
	fn     func(args []string) (string, error)
	ctxFn  func(ctx context.Context, args []string) (string, error)
}

func (f *fakeRunner) Run(ctx context.Context, _ time.Duration, stdin string, args ...string) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.stdins = append(f.stdins, stdin)
	f.mu.Unlock()
	if f.ctxFn != nil {
		return f.ctxFn(ctx, args)
	}
	if f.fn == nil {
		return "", nil
	}
	return f.fn(args)
}

func TestListSavedResolvesSSID(t *testing.T) {
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		switch strings.Join(args, " ") {
		case "-t -f UUID,TYPE,AUTOCONNECT,NAME connection show":
			return strings.Join([]string{
				"u1:802-11-wireless:yes:Home Profile",
				"u2:802-11-wireless:yes:cube",
				"u3:tun:yes:tailscale0",
				"",
			}, "\n"), nil
		case "-t -f " + savedProps + " connection show uuid u1 uuid u2":
			return strings.Join([]string{
				"connection.uuid:u1",
				"802-11-wireless.ssid:HOME\\:5G",
				"",
				"connection.uuid:u2",
				"802-11-wireless.ssid:cube",
			}, "\n"), nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	conns, err := NewClientWithRunner(runner).ListSaved(context.Background())
	if err != nil {
		t.Fatalf("ListSaved: %v", err)
	}
	if len(conns) != 2 {
		t.Fatalf("expected 2 wifi profiles, got %d: %+v", len(conns), conns)
	}
	if conns[0].Name != "Home Profile" || conns[0].SSID != "HOME:5G" {
		t.Errorf("renamed profile not resolved: %+v", conns[0])
	}
	if conns[1].SSID != "cube" {
		t.Errorf("profile SSID = %q, want cube", conns[1].SSID)
	}
	if len(runner.calls) != 2 {
		t.Errorf("expected 2 nmcli calls (batched), got %d", len(runner.calls))
	}
}

func TestListSavedSSIDLookupFallsBackAndKeepsProfile(t *testing.T) {
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch joined {
		case "-t -f UUID,TYPE,AUTOCONNECT,NAME connection show":
			return "u1:802-11-wireless:yes:cube\nu2:802-11-wireless:no:gone\n", nil
		case "-t -f " + savedProps + " connection show uuid u1":
			return "connection.uuid:u1\n802-11-wireless.ssid:cube\n", nil
		}
		return "", fmt.Errorf("boom")
	}}

	conns, err := NewClientWithRunner(runner).ListSaved(context.Background())
	if err != nil {
		t.Fatalf("ListSaved: %v", err)
	}
	if len(conns) != 2 {
		t.Fatalf("expected 2 profiles, got %d: %+v", len(conns), conns)
	}
	if conns[0].SSID != "cube" {
		t.Errorf("fallback lookup should resolve u1 SSID, got %+v", conns[0])
	}
	if conns[1].SSID != "" || conns[1].Name != "gone" {
		t.Errorf("failed SSID lookup should keep profile with empty SSID, got %+v", conns[1])
	}
}

// connectCall returns the recorded connect invocation and its stdin.
func connectCall(t *testing.T, runner *fakeRunner) ([]string, string) {
	t.Helper()
	for i, call := range runner.calls {
		if strings.Contains(strings.Join(call, " "), "device wifi connect") {
			return call, runner.stdins[i]
		}
	}
	t.Fatal("no connect call recorded")
	return nil, ""
}

func TestConnectSendsPasswordOnStdin(t *testing.T) {
	runner := &fakeRunner{}
	err := NewClientWithRunner(runner).Connect(context.Background(), ConnectRequest{SSID: "HomeNet", Password: "s3cret", Device: "wlan0"})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	call, stdin := connectCall(t, runner)
	want := []string{"--ask", "--wait", connectWait, "device", "wifi", "connect", "HomeNet", "ifname", "wlan0"}
	if !reflect.DeepEqual(call, want) {
		t.Errorf("args = %q, want %q", call, want)
	}
	if stdin != "s3cret\n" {
		t.Errorf("stdin = %q, want password followed by newline", stdin)
	}
}

func TestConnectOpenNetwork(t *testing.T) {
	runner := &fakeRunner{}
	if err := NewClientWithRunner(runner).Connect(context.Background(), ConnectRequest{SSID: "Open"}); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	call, stdin := connectCall(t, runner)
	want := []string{"--wait", connectWait, "device", "wifi", "connect", "Open"}
	if !reflect.DeepEqual(call, want) {
		t.Errorf("args = %q, want %q", call, want)
	}
	if stdin != "" {
		t.Errorf("stdin = %q, want empty for open networks", stdin)
	}
}

func TestConnectHidden(t *testing.T) {
	runner := &fakeRunner{}
	err := NewClientWithRunner(runner).Connect(context.Background(), ConnectRequest{SSID: "Secret", Password: "s3cret", Device: "wlan0", Hidden: true})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	call, stdin := connectCall(t, runner)
	want := []string{"--ask", "--wait", connectWait, "device", "wifi", "connect", "Secret", "hidden", "yes", "ifname", "wlan0"}
	if !reflect.DeepEqual(call, want) {
		t.Errorf("args = %q, want %q", call, want)
	}
	if stdin != "s3cret\n" {
		t.Errorf("stdin = %q, want password", stdin)
	}
}

func TestConnectRemovesProfileLeftByFailure(t *testing.T) {
	listCalls := 0
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasSuffix(joined, "connection show"):
			listCalls++
			if listCalls == 1 {
				return "old-uuid:802-11-wireless:yes:Other\n", nil
			}
			return "old-uuid:802-11-wireless:yes:Other\nnew-uuid:802-11-wireless:yes:HomeNet\n", nil
		case strings.Contains(joined, "device wifi connect"):
			return "", fmt.Errorf("Error: Connection activation failed")
		case joined == "connection delete new-uuid":
			return "", nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	err := NewClientWithRunner(runner).Connect(context.Background(), ConnectRequest{SSID: "HomeNet", Password: "wrong", Device: "wlan0"})
	if err == nil {
		t.Fatal("expected connect failure")
	}

	deleted := false
	for _, call := range runner.calls {
		if strings.Join(call, " ") == "connection delete new-uuid" {
			deleted = true
		}
	}
	if !deleted {
		t.Error("profile created by the failed attempt should be deleted")
	}
}

func TestConnectCanceledStillCleansUpNewProfile(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	listCalls := 0
	cleanupSawLiveCtx := false
	deleted := false

	runner := &fakeRunner{ctxFn: func(callCtx context.Context, args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasSuffix(joined, "connection show"):
			listCalls++
			if listCalls == 1 {
				return "old-uuid:802-11-wireless:yes:Other\n", nil
			}
			cleanupSawLiveCtx = callCtx.Err() == nil
			return "old-uuid:802-11-wireless:yes:Other\nnew-uuid:802-11-wireless:yes:HomeNet\n", nil
		case strings.Contains(joined, "device wifi connect"):
			cancel()
			return "", context.Canceled
		case joined == "connection delete new-uuid":
			if callCtx.Err() == nil {
				deleted = true
			}
			return "", nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	err := NewClientWithRunner(runner).Connect(ctx, ConnectRequest{SSID: "HomeNet", Password: "s3cret", Device: "wlan0"})
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if !cleanupSawLiveCtx || !deleted {
		t.Errorf("cleanup after canceled connect failed: liveCtx=%v deleted=%v", cleanupSawLiveCtx, deleted)
	}
}

func TestConnectKeepsPreexistingProfile(t *testing.T) {
	profiles := "old-uuid:802-11-wireless:yes:HomeNet\n"
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.HasSuffix(joined, "connection show"):
			return profiles, nil
		case strings.Contains(joined, "device wifi connect"):
			return "", fmt.Errorf("Error: Connection activation failed")
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	err := NewClientWithRunner(runner).Connect(context.Background(), ConnectRequest{SSID: "HomeNet", Password: "wrong", Device: "wlan0"})
	if err == nil {
		t.Fatal("expected connect failure")
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(strings.Join(call, " "), "connection delete") {
			t.Errorf("pre-existing profile must not be deleted: %q", call)
		}
	}
}

func TestGetWifiStateAutoDetectsDevice(t *testing.T) {
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		switch strings.Join(args, " ") {
		case "-t -f DEVICE,TYPE device status":
			return "eth0:ethernet\nwlan0:wifi\n", nil
		case "-t -f GENERAL.DEVICE,GENERAL.TYPE,GENERAL.STATE,GENERAL.CONNECTION,GENERAL.CON-UUID,GENERAL.METERED,IP4.ADDRESS,IP6.ADDRESS device show wlan0":
			return strings.Join([]string{
				"GENERAL.DEVICE:wlan0",
				"GENERAL.TYPE:wifi",
				"GENERAL.CONNECTION:cube",
				"GENERAL.CON-UUID:u1",
				"IP4.ADDRESS[1]:10.0.0.2/24",
			}, "\n"), nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	st, err := NewClientWithRunner(runner).GetWifiState(context.Background(), "")
	if err != nil {
		t.Fatalf("GetWifiState: %v", err)
	}
	if st.Device != "wlan0" || st.Active.Name != "cube" || st.IP != "10.0.0.2/24" {
		t.Errorf("auto-detected state wrong: %+v", st)
	}
	if len(st.Devices) != 1 || st.Devices[0] != "wlan0" {
		t.Errorf("devices = %q, want [wlan0]", st.Devices)
	}
}

func TestGetWifiStateHonorsInterface(t *testing.T) {
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "-t -f DEVICE,TYPE device status":
			return "wlan0:wifi\nwlan1:wifi\n", nil
		case strings.Contains(joined, "device show wlan1"):
			return "GENERAL.DEVICE:wlan1\nGENERAL.TYPE:wifi\n", nil
		}
		return "", fmt.Errorf("unexpected args: %q", args)
	}}

	st, err := NewClientWithRunner(runner).GetWifiState(context.Background(), "wlan1")
	if err != nil {
		t.Fatalf("GetWifiState: %v", err)
	}
	if st.Device != "wlan1" {
		t.Errorf("device = %q, want wlan1", st.Device)
	}
	if len(st.Devices) != 2 || st.Devices[1] != "wlan1" {
		t.Errorf("devices = %q, want both interfaces", st.Devices)
	}
	// The explicit interface must be the one queried.
	for _, call := range runner.calls {
		if strings.Contains(strings.Join(call, " "), "device show wlan0") {
			t.Errorf("must not query the other device: %q", call)
		}
	}
}

func TestGetWifiStateRejectsNonWifiDevice(t *testing.T) {
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		return "GENERAL.DEVICE:eth0\nGENERAL.TYPE:ethernet\n", nil
	}}
	_, err := NewClientWithRunner(runner).GetWifiState(context.Background(), "eth0")
	if err == nil || !strings.Contains(err.Error(), "not a Wi-Fi device") {
		t.Errorf("error = %v, want 'not a Wi-Fi device'", err)
	}
}

func TestSavedProfileActions(t *testing.T) {
	runner := &fakeRunner{}
	c := NewClientWithRunner(runner)

	if err := c.ActivateConnection(context.Background(), "uuid-1", "wlan0"); err != nil {
		t.Fatalf("ActivateConnection: %v", err)
	}
	if err := c.SetAutoconnect(context.Background(), "uuid-1", true); err != nil {
		t.Fatalf("SetAutoconnect(true): %v", err)
	}
	if err := c.SetAutoconnect(context.Background(), "uuid-1", false); err != nil {
		t.Fatalf("SetAutoconnect(false): %v", err)
	}
	if err := c.ModifyPassword(context.Background(), "uuid-1", "s3cret"); err != nil {
		t.Fatalf("ModifyPassword: %v", err)
	}

	want := [][]string{
		{"--wait", connectWait, "connection", "up", "uuid", "uuid-1", "ifname", "wlan0"},
		{"connection", "modify", "uuid", "uuid-1", "connection.autoconnect", "yes"},
		{"connection", "modify", "uuid", "uuid-1", "connection.autoconnect", "no"},
		{"connection", "edit", "uuid", "uuid-1"},
	}
	if len(runner.calls) != len(want) {
		t.Fatalf("got %d calls, want %d: %q", len(runner.calls), len(want), runner.calls)
	}
	for i, w := range want {
		if !reflect.DeepEqual(runner.calls[i], w) {
			t.Errorf("call %d = %q, want %q", i, runner.calls[i], w)
		}
	}
}

func TestListAccessPointsPassesInterface(t *testing.T) {
	runner := &fakeRunner{fn: func(args []string) (string, error) {
		return "", nil
	}}
	_, err := NewClientWithRunner(runner).ListAccessPoints(context.Background(), false, "wlan0")
	if err != nil {
		t.Fatalf("ListAccessPoints: %v", err)
	}
	joined := strings.Join(runner.calls[0], " ")
	if !strings.Contains(joined, "device wifi list ifname wlan0 --rescan no") {
		t.Errorf("args = %q, want ifname and --rescan no", joined)
	}
}
