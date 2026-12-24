package ui

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
)

type pollMsg time.Time

type stateMsg struct {
	status nm.Status
	wifi   nm.WifiState
	err    error
	seq    int
}

type apsMsg struct {
	aps []nm.AccessPoint
	err error
	// initial marks the startup cached-list load. The full rescan is still
	// in flight, so busy must stay set until that lands.
	initial bool
	// background marks a poll's cached list load, whose errors stay silent.
	background bool
	seq        int
}

type savedMsg struct {
	conns []nm.SavedConnection
	err   error
	seq   int
}

type actionMsg struct {
	info         string
	err          error
	rescan       bool
	refreshSaved bool
	// radio carries the new Wi-Fi radio state after a successful toggle.
	radio *bool
	// retry describes the password prompt to reopen if the password was bad.
	retry *pwdRetry
}

// pwdRetry holds what is needed to ask for a password again.
type pwdRetry struct {
	purpose  pwdPurpose
	ssid     string
	security string
	bssid    string
	conn     nm.SavedConnection
}

// netEventMsg reports a change seen by `nmcli monitor`; eventRefreshMsg
// follows once the burst of changes has settled.
type (
	netEventMsg     struct{}
	eventRefreshMsg struct{}
	clearMsg        struct{ gen int }
)

const eventSettle = 300 * time.Millisecond

// watchCmd follows NetworkManager changes for the life of the program. Polling
// carries on either way: it refreshes signal levels, which monitor omits, and
// covers for monitor when it is unavailable.
func (m Model) watchCmd() tea.Cmd {
	client, ctx, events := m.client, m.baseCtx, m.events
	return func() tea.Msg {
		_ = client.Watch(ctx, func() {
			select {
			case events <- struct{}{}:
			default: // a refresh is already due
			}
		})
		return nil
	}
}

func (m Model) listenEventsCmd() tea.Cmd {
	ctx, events := m.baseCtx, m.events
	return func() tea.Msg {
		select {
		case <-events:
			return netEventMsg{}
		case <-ctx.Done():
			return nil
		}
	}
}

// backgroundRefresh updates state and the cached network list without touching
// the busy indicator. It returns nil while an action or speed test runs.
func (m Model) backgroundRefresh(saved bool) tea.Cmd {
	if m.speedActive || (m.busy != "" && m.busy != "scanning") {
		return nil
	}
	cmds := []tea.Cmd{m.stateCmd()}
	// A running rescan is about to deliver newer results than the cache.
	if m.busy == "" && m.status.WifiEnabled {
		cmds = append(cmds, m.apsPollCmd())
	}
	if saved {
		cmds = append(cmds, m.savedCmd())
	}
	return tea.Batch(cmds...)
}

func (m Model) apsPollCmd() tea.Cmd {
	load := m.apsCachedCmd()
	return func() tea.Msg {
		msg := load().(apsMsg)
		msg.background = true
		return msg
	}
}

func (m Model) pollCmd() tea.Cmd {
	every := m.pollEvery
	if every <= 0 {
		every = 5 * time.Second
	}
	return tea.Tick(every, func(t time.Time) tea.Msg {
		return pollMsg(t)
	})
}

func (m Model) refreshCmd(rescan, refreshSaved bool) tea.Cmd {
	cmds := []tea.Cmd{m.stateCmd(), m.apsCmd(rescan)}
	if refreshSaved {
		cmds = append(cmds, m.savedCmd())
	}
	return tea.Batch(cmds...)
}

func (m Model) stateCmd() tea.Cmd {
	client, ctx, iface := m.client, m.baseCtx, m.ifaceOverride
	seq := nextRequestSeq()
	return func() tea.Msg {
		st, err := client.GetStatus(ctx)
		if err != nil {
			return stateMsg{err: err, seq: seq}
		}
		w, err := client.GetWifiState(ctx, iface)
		if err != nil {
			return stateMsg{status: st, wifi: w, err: err, seq: seq}
		}
		return stateMsg{status: st, wifi: w, seq: seq}
	}
}

func (m Model) apsCmd(rescan bool) tea.Cmd {
	client, ctx, iface := m.client, m.baseCtx, m.ifaceOverride
	seq := nextRequestSeq()
	return func() tea.Msg {
		aps, err := client.ListAccessPoints(ctx, rescan, iface)
		return apsMsg{aps: aps, err: err, seq: seq}
	}
}

// apsCachedCmd lists access points without forcing a rescan, so it returns
// NetworkManager's cached results almost instantly. Used for the initial
// paint while the full rescan runs in the background.
func (m Model) apsCachedCmd() tea.Cmd {
	client, ctx, iface := m.client, m.baseCtx, m.ifaceOverride
	seq := nextRequestSeq()
	return func() tea.Msg {
		aps, err := client.ListAccessPoints(ctx, false, iface)
		return apsMsg{aps: aps, err: err, initial: true, seq: seq}
	}
}

func (m Model) savedCmd() tea.Cmd {
	client, ctx := m.client, m.baseCtx
	seq := nextRequestSeq()
	return func() tea.Msg {
		conns, err := client.ListSaved(ctx)
		return savedMsg{conns: conns, err: err, seq: seq}
	}
}

func (m Model) toggleCmd(ctx context.Context, on bool) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		if err := client.ToggleWifi(ctx, on); err != nil {
			return actionMsg{err: err}
		}
		if on {
			return actionMsg{info: "Wi-Fi enabled", rescan: true, radio: &on}
		}
		return actionMsg{info: "Wi-Fi disabled", radio: &on}
	}
}

func (m Model) connectCmd(ctx context.Context, req nm.ConnectRequest, retry pwdRetry) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		if err := client.Connect(ctx, req); err != nil {
			return actionMsg{err: fmt.Errorf("connect to %q failed: %w", req.SSID, err), retry: &retry}
		}
		return actionMsg{info: "connected to " + req.SSID, rescan: true, refreshSaved: true}
	}
}

func (m Model) disconnectCmd(ctx context.Context, device string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		if err := client.Disconnect(ctx, device); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{info: "disconnected"}
	}
}

func (m Model) forgetCmd(ctx context.Context, id, name string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		if err := client.Forget(ctx, id); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{info: "forgot " + name, refreshSaved: true}
	}
}

// activateSavedCmd connects with a saved profile. A non-empty password
// replaces the stored one first.
func (m Model) activateSavedCmd(ctx context.Context, conn nm.SavedConnection, password, device string) tea.Cmd {
	client, name := m.client, savedDisplayName(conn)
	var retry *pwdRetry
	if conn.CanEditPassword() {
		retry = &pwdRetry{purpose: pwdRetrySaved, security: conn.KeyMgmt, conn: conn}
	}
	return func() tea.Msg {
		if password != "" {
			if err := client.ModifyPassword(ctx, conn.UUID, password); err != nil {
				return actionMsg{err: fmt.Errorf("update password for %q failed: %w", name, err), retry: retry}
			}
		}
		if err := client.ActivateConnection(ctx, conn.UUID, device); err != nil {
			return actionMsg{err: fmt.Errorf("connect to %q failed: %w", name, err), retry: retry}
		}
		return actionMsg{info: "connected to " + name, rescan: true, refreshSaved: true}
	}
}

func (m Model) autoconnectCmd(ctx context.Context, uuid, name string, enable bool) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		if err := client.SetAutoconnect(ctx, uuid, enable); err != nil {
			return actionMsg{err: err}
		}
		state := "disabled"
		if enable {
			state = "enabled"
		}
		return actionMsg{info: "autoconnect " + state + " for " + name, refreshSaved: true}
	}
}

func (m Model) modifyPasswordCmd(ctx context.Context, uuid, name, password string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		if err := client.ModifyPassword(ctx, uuid, password); err != nil {
			return actionMsg{err: fmt.Errorf("update password for %q failed: %w", name, err)}
		}
		return actionMsg{info: "password updated for " + name, refreshSaved: true}
	}
}
