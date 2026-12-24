package ui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"nmtui/internal/nm"
	"nmtui/internal/speedtest"
)

type mode int

const (
	modeList mode = iota
	modePassword
	modeConfirm
	modeSpeedtest
	modeDetails
	modeSaved
	modeHiddenSSID
	modeHelp
)

type pwdPurpose int

const (
	pwdConnect pwdPurpose = iota
	pwdEditPassword
	pwdHidden
	// pwdRetrySaved replaces a rejected saved password, then connects.
	pwdRetrySaved
)

type sortMode int

const (
	sortSignal sortMode = iota
	sortName
	sortChannel
	sortSecurity
)

func (s sortMode) String() string {
	switch s {
	case sortName:
		return "name"
	case sortChannel:
		return "channel"
	case sortSecurity:
		return "security"
	default:
		return "signal"
	}
}

type confirmKind int

const (
	confirmNone confirmKind = iota
	confirmForget
	confirmDisconnect
	confirmSpeedtest
)

type Model struct {
	aps     []nm.AccessPoint
	visible []nm.AccessPoint
	saved   []nm.SavedConnection
	// savedVisible is saved after the Saved tab's filter; the table and its
	// cursor index into it.
	savedVisible []nm.SavedConnection
	status       nm.Status
	wifi         nm.WifiState

	client       *nm.Client
	baseCtx      context.Context
	baseCancel   context.CancelFunc
	actionCancel context.CancelFunc

	// applied tracks the newest request sequence applied per async stream, so
	// responses from superseded requests cannot clobber newer state.
	stateApplied int
	apsApplied   int
	savedApplied int
	stateLoaded  bool
	stateErr     bool
	// pollPending is set while a poll's state request is in flight, so slow
	// nmcli calls cannot pile up.
	pollPending bool
	// events receives a value when NetworkManager reports a change.
	events chan struct{}

	table       scrollTable
	savedTable  scrollTable
	spinner     spinner.Model
	pwdInput    textinput.Model
	hiddenInput textinput.Model
	filter      textinput.Model
	savedFilter textinput.Model

	mode          mode
	confirm       confirmKind
	confirmReturn mode
	helpReturn    mode
	pwdPurpose    pwdPurpose
	busy          string
	info          string
	warnMsg       string
	errMsg        string
	msgGen        int // bumped on every message change; expires old timers
	modalScroll   int
	filtering     bool
	connectSSID   string
	connectSec    string
	connectBSSID  string
	pwdReturn     mode
	pwdNote       string
	editConn      nm.SavedConnection
	detailAP      nm.AccessPoint
	sort          sortMode
	pendingForget nm.SavedConnection
	ifaceOverride string
	width         int
	height        int

	// Layout coordinates for mouse click hit-testing.
	tabBarY         int
	nearbyTabEndX   int
	savedTabStartX  int
	savedTabEndX    int
	listDataTopY    int
	listPanelRightX int

	speedResult      *speedtest.Result
	speedLastResult  *speedtest.Result
	speedLastSSID    string
	speedCfg         speedtest.Config
	speedFull        speedtest.Config
	speedQuick       speedtest.Config
	speedProg        speedtest.Progress
	speedDownSamples []float64
	speedUpSamples   []float64
	speedDownLast    float64
	speedActive      bool
	speedSSID        string
	speedDevice      string
	speedIface       string  // interface the running test really uses
	speedPing        float64 // latency of the running test, in ms
	speedAcked       bool    // the user accepted the data usage once
	speedPending     speedtest.Config
	speedCh          chan speedtest.Progress
	speedCtx         context.Context
	speedCancel      context.CancelFunc
	speedGen         int

	pollEvery    time.Duration
	defaultQuick bool
}

// Options tune the model at construction. Zero values fall back to defaults.
type Options struct {
	Client         *nm.Client
	Device         string
	PollEvery      time.Duration
	Sort           string
	SpeedtestFull  speedtest.Config
	SpeedtestQuick speedtest.Config
	DefaultQuick   bool
	Warnings       []string
}

func NewModelWithOptions(opts Options) Model {
	if opts.PollEvery <= 0 {
		opts.PollEvery = 5 * time.Second
	}
	if opts.SpeedtestFull.DownloadFor <= 0 {
		opts.SpeedtestFull = speedtest.DefaultConfig()
	}
	if opts.SpeedtestQuick.DownloadFor <= 0 {
		opts.SpeedtestQuick = speedtest.QuickConfig()
	}
	client := opts.Client
	if client == nil {
		client = nm.NewClient()
	}

	t := newScrollTable(defaultListColumns(78), 10)
	saved := newScrollTable(defaultSavedColumns(78), 10)

	sp := spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(accentStyle),
	)

	pwd := textinput.New()
	pwd.EchoMode = textinput.EchoPassword
	pwd.Placeholder = "enter passphrase"
	pwd.Prompt = "▸ "
	pwd.PromptStyle = accentBold
	pwd.TextStyle = textStyle
	pwd.PlaceholderStyle = dimStyle
	pwd.Cursor.Style = accentStyle
	pwd.Width = 36

	hidden := textinput.New()
	hidden.Placeholder = "network name (SSID)"
	hidden.Prompt = "▸ "
	hidden.PromptStyle = accentBold
	hidden.TextStyle = textStyle
	hidden.PlaceholderStyle = dimStyle
	hidden.Cursor.Style = accentStyle
	hidden.Width = 36

	newFilter := func(placeholder string) textinput.Model {
		f := textinput.New()
		f.Placeholder = placeholder
		f.Prompt = "/ "
		f.PromptStyle = accentBold
		f.TextStyle = textStyle
		f.PlaceholderStyle = dimStyle
		f.Cursor.Style = accentStyle
		return f
	}

	ctx, cancel := context.WithCancel(context.Background())

	m := Model{
		ifaceOverride: opts.Device,
		client:        client,
		baseCtx:       ctx,
		baseCancel:    cancel,
		table:         t,
		savedTable:    saved,
		spinner:       sp,
		pwdInput:      pwd,
		hiddenInput:   hidden,
		filter:        newFilter("filter networks by SSID…"),
		savedFilter:   newFilter("filter profiles by name or SSID…"),
		events:        make(chan struct{}, 1),
		busy:          "scanning",
		sort:          parseSortMode(opts.Sort),
		pollEvery:     opts.PollEvery,
		speedFull:     opts.SpeedtestFull,
		speedQuick:    opts.SpeedtestQuick,
		defaultQuick:  opts.DefaultQuick,
		warnMsg:       nm.SanitizeSSID(strings.Join(opts.Warnings, " · ")),
	}
	m.syncSortColumn()
	return m
}

func parseSortMode(s string) sortMode {
	switch s {
	case "name":
		return sortName
	case "channel":
		return sortChannel
	case "security":
		return sortSecurity
	default:
		return sortSignal
	}
}

// requestSeq numbers asynchronous nmcli requests across the program so stale
// responses (e.g. a cached scan arriving after a fresh rescan) are dropped
// instead of overwriting newer state.
var requestSeq atomic.Int64

func nextRequestSeq() int { return int(requestSeq.Add(1)) }

func (m Model) Init() tea.Cmd {
	// Paint the list from NetworkManager's cached scan results immediately,
	// then refresh it with a full rescan in the background so the UI is
	// interactive right away instead of waiting out the scan.
	return tea.Batch(
		m.stateCmd(),
		m.savedCmd(),
		m.apsCachedCmd(),
		m.apsCmd(true),
		m.spinner.Tick,
		m.pollCmd(),
		m.watchCmd(),
		m.listenEventsCmd(),
	)
}

// beginAction returns a context for a mutating nmcli call and records its
// cancel func so esc or quit can interrupt the operation.
func (m *Model) beginAction() context.Context {
	if m.actionCancel != nil {
		m.actionCancel()
	}
	base := m.baseCtx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	m.actionCancel = cancel
	return ctx
}

// Shutdown cancels every background operation started by the model.
func (m *Model) Shutdown() {
	if m.speedCancel != nil {
		m.speedCancel()
		m.speedCancel = nil
	}
	if m.actionCancel != nil {
		m.actionCancel()
		m.actionCancel = nil
	}
	if m.baseCancel != nil {
		m.baseCancel()
		m.baseCancel = nil
	}
}

// messageTTL is how long info and warning messages stay up. Errors remain
// until dismissed or replaced.
const messageTTL = 6 * time.Second

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	after := next.(Model)
	if after.mode != m.mode {
		after.modalScroll = 0 // every dialog opens at the top
	}
	if after.msgGen == m.msgGen || after.errMsg != "" || (after.info == "" && after.warnMsg == "") {
		return after, cmd
	}
	gen := after.msgGen
	expire := tea.Tick(messageTTL, func(time.Time) tea.Msg { return clearMsg{gen: gen} })
	return after, tea.Batch(cmd, expire)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil

	case spinner.TickMsg:
		if m.busy != "" {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil

	case pollMsg:
		if m.pollPending {
			return m, m.pollCmd()
		}
		refresh := m.backgroundRefresh(false)
		m.pollPending = refresh != nil
		return m, tea.Batch(m.pollCmd(), refresh)

	case netEventMsg:
		// Changes arrive in bursts; wait for them to settle, then refresh once.
		return m, tea.Tick(eventSettle, func(time.Time) tea.Msg { return eventRefreshMsg{} })

	case eventRefreshMsg:
		return m, tea.Batch(m.listenEventsCmd(), m.backgroundRefresh(true))

	case clearMsg:
		if msg.gen == m.msgGen {
			m.clearStatus()
		}
		return m, nil

	case stateMsg:
		m.pollPending = false
		if msg.seq != 0 && msg.seq <= m.stateApplied {
			return m, nil
		}
		m.stateApplied = msg.seq
		m.stateLoaded = true
		if msg.err != nil {
			if len(msg.wifi.Devices) > 0 {
				m.wifi.Devices = msg.wifi.Devices
			}
			m.setErr(msg.err)
			m.stateErr = true
		} else {
			if m.stateErr {
				m.clearStatus()
			}
			m.status = msg.status
			m.wifi = msg.wifi
			if !m.status.WifiEnabled {
				m.setAPs(nil)
			}
			// The key bar depends on the state, so its height may change too.
			m.layout()
		}
		return m, nil

	case apsMsg:
		if msg.seq != 0 && msg.seq <= m.apsApplied {
			return m, nil
		}
		m.apsApplied = msg.seq
		if msg.err != nil && msg.background {
			return m, nil // the state request reports the problem
		}
		if msg.err != nil {
			showErr := !m.stateLoaded || m.status.WifiEnabled
			if showErr && !strings.Contains(msg.err.Error(), "No Wi-Fi device found") {
				m.setErr(msg.err)
			}
		} else if !m.stateLoaded || m.status.WifiEnabled {
			m.setAPs(msg.aps)
			m.rebuildSavedTable()
			m.syncTabBounds()
			if m.mode == modeDetails {
				for _, ap := range m.aps {
					if ap.Key() == m.detailAP.Key() {
						m.detailAP = ap
						break
					}
				}
			}
		}
		// The initial cached load must not clear busy: the background
		// rescan that started alongside it is still running.
		if !msg.initial && m.busy == "scanning" {
			m.setBusy("")
		}
		return m, nil

	case savedMsg:
		if msg.seq != 0 && msg.seq <= m.savedApplied {
			return m, nil
		}
		m.savedApplied = msg.seq
		if m.busy == "loading saved networks" {
			m.setBusy("")
		}
		if msg.err != nil {
			m.setErr(msg.err)
		} else {
			m.saved = msg.conns
			m.applyFilter()
			m.layout()
		}
		return m, nil

	case actionMsg:
		m.actionCancel = nil
		m.setBusy("")
		if msg.err != nil {
			if errors.Is(msg.err, context.Canceled) {
				m.setInfo("cancelled")
				return m, nil
			}
			if r := msg.retry; r != nil && nm.IsAuthFailure(msg.err) && !m.filtering &&
				(m.mode == modeList || m.mode == modeSaved) {
				m.connectSec, m.connectBSSID = r.security, r.bssid
				focus := m.openPasswordPrompt(r.purpose, r.ssid, r.conn)
				m.pwdNote = "The password was not accepted. Try again."
				return m, tea.Batch(focus, m.refreshCmd(false, true))
			}
			m.setErr(msg.err)
		} else {
			m.setInfo(msg.info)
		}
		if msg.radio != nil {
			// Apply the new radio state right away and drop older status
			// replies, so scan results arriving first are not discarded.
			m.status.WifiEnabled = *msg.radio
			m.stateApplied = nextRequestSeq()
			if !*msg.radio {
				m.setAPs(nil)
			}
			m.layout()
		}
		refresh := m.refreshCmd(msg.rescan, msg.refreshSaved)
		if msg.rescan {
			m.setBusy("scanning")
			return m, tea.Batch(refresh, m.spinner.Tick)
		}
		return m, refresh

	case speedProgressMsg:
		if msg.runID != 0 && msg.runID != m.speedGen {
			return m, nil
		}
		m.speedProg = msg.progress
		if msg.progress.Phase == speedtest.PhasePing {
			m.speedPing = msg.progress.LatencyMs
			m.speedIface = msg.progress.Interface
		}
		m.recordSpeedSample(msg.progress)
		if m.speedActive && m.speedCh != nil && m.speedCtx != nil {
			return m, listenSpeedCmd(m.speedCtx, m.speedCh, m.speedGen)
		}
		return m, nil

	case speedDoneMsg:
		// Drop stale results from a previous run (e.g. esc then quick re-run).
		if msg.runID != 0 && msg.runID != m.speedGen {
			return m, nil
		}
		m.speedActive = false
		m.setBusy("")
		if m.speedCancel != nil {
			m.speedCancel()
			m.speedCancel = nil
		}
		m.speedCtx = nil
		if msg.err != nil {
			// User cancelled via esc: mode already back to list, stay silent.
			if errors.Is(msg.err, context.Canceled) && m.mode != modeSpeedtest {
				return m, nil
			}
			m.setErr(msg.err)
			return m, nil
		}
		resCopy := msg.result
		m.speedResult = &resCopy
		m.speedLastResult = &resCopy
		m.speedLastSSID = m.speedSSID
		m.setInfo("")
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		m.Shutdown()
		m.speedCtx = nil
		m.speedActive = false
		return m, tea.Quit
	}

	switch m.mode {
	case modePassword:
		return m.updatePassword(msg)
	case modeConfirm:
		return m.updateConfirm(msg)
	case modeSpeedtest:
		return m.updateSpeedtest(msg)
	case modeDetails:
		return m.updateDetails(msg)
	case modeSaved:
		return m.updateSaved(msg)
	case modeHiddenSSID:
		return m.updateHiddenSSID(msg)
	case modeHelp:
		return m.updateHelp(msg)
	default:
		return m.updateList(msg)
	}
}

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	switch m.mode {
	case modeList:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.table.MoveUp(1)
		case tea.MouseButtonWheelDown:
			m.table.MoveDown(1)
		case tea.MouseButtonLeft:
			if m.handleTabClick(msg.X, msg.Y) {
				return m, nil
			}
			if m.listPanelRightX == 0 || msg.X < m.listPanelRightX {
				if row := msg.Y - m.listDataTopY; row >= 0 && row < m.table.dataHeight() {
					idx := m.table.Offset() + row
					if idx >= 0 && idx < len(m.visible) {
						m.table.SetCursor(idx)
					}
				}
			}
		}
	case modeSaved:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.savedTable.MoveUp(1)
		case tea.MouseButtonWheelDown:
			m.savedTable.MoveDown(1)
		case tea.MouseButtonLeft:
			if m.handleTabClick(msg.X, msg.Y) {
				return m, nil
			}
			if m.listPanelRightX == 0 || msg.X < m.listPanelRightX {
				if row := msg.Y - m.listDataTopY; row >= 0 && row < m.savedTable.dataHeight() {
					idx := m.savedTable.Offset() + row
					if idx >= 0 && idx < len(m.savedVisible) {
						m.savedTable.SetCursor(idx)
					}
				}
			}
		}
	case modeHelp, modeDetails:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollModal(-1)
		case tea.MouseButtonWheelDown:
			m.scrollModal(1)
		}
	}
	return m, nil
}

func (m *Model) handleTabClick(x, y int) bool {
	if y != m.tabBarY || m.tabBarY <= 0 {
		return false
	}
	// Do not switch tabs while a mutating action is running.
	if m.busy != "" && m.busy != "scanning" {
		return false
	}
	if x >= 0 && x < m.nearbyTabEndX {
		if m.mode != modeList {
			m.stopFiltering()
			m.mode = modeList
			m.layout()
		}
		return true
	}
	if x >= m.savedTabStartX && x < m.savedTabEndX {
		if m.mode != modeSaved {
			m.stopFiltering()
			m.mode = modeSaved
			m.rebuildSavedTable()
			m.layout()
		}
		return true
	}
	return false
}
