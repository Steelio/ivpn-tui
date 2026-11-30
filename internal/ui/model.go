// Package ui is the Bubble Tea front-end.
package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ivpn/desktop-app/daemon/protocol/types"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/Steelio/ivpn-tui/internal/config"
	"github.com/Steelio/ivpn-tui/internal/connect"
	"github.com/Steelio/ivpn-tui/internal/daemon"
	"github.com/Steelio/ivpn-tui/internal/desktop"
	"github.com/Steelio/ivpn-tui/internal/servers"
	"github.com/Steelio/ivpn-tui/internal/textsafe"
)

// tab is one top-level screen.
type tab interface {
	title() string
	update(m *Model, msg tea.KeyMsg) tea.Cmd
	view(m *Model, w, h int) string
	hints(m *Model) []string
	capturing() bool // true while a text input owns the keyboard
}

// ---- messages ------------------------------------------------------------------

type (
	dialMsg struct {
		c   *daemon.Client
		err error
	}
	redialMsg   struct{}
	eventMsg    struct{ ev any }
	defaultsMsg struct {
		p   service_types.ConnectionParams
		err error
	}
	opDoneMsg struct {
		label    string
		err      error
		ok       string // success toast (empty = none)
		defaults bool   // refetch stored connection params afterwards
		then     tea.Cmd
	}
	tickMsg struct{}
	// funcMsg lets a background command finish its work on the UI goroutine.
	funcMsg       func(m *Model) tea.Cmd
	pingFailedMsg struct{ err error }
	toastClearMsg struct{ id int }
)

// ---- model ---------------------------------------------------------------------

type connState struct {
	state     vpn.State
	info      string
	connected *types.ConnectedResp
	lastErr   string
}

type eaaPrompt struct {
	input textinput.Model
	reply chan<- daemon.EAAReply
}

func newEAAPrompt(reply chan<- daemon.EAAReply) *eaaPrompt {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.EchoMode = textinput.EchoPassword
	ti.Placeholder = "EAA password"
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Width = 32
	ti.Focus()
	return &eaaPrompt{input: ti, reply: reply}
}

func (p *eaaPrompt) answer(r daemon.EAAReply) {
	p.input.Reset()
	p.reply <- r // buffered (1) and answered once
}

type confirmBox struct {
	prompt string
	yes    func() tea.Cmd // run only once confirmed
}

type Model struct {
	version string
	cfg     *config.Config

	client   *daemon.Client
	daemonUp bool
	dialErr  string
	backoff  time.Duration

	hello     types.HelloResp
	haveHello bool
	info      daemon.ServersInfo
	trees     map[vpn.Type]*servers.Tree

	defaults     service_types.ConnectionParams
	haveDefaults bool
	// pending holds settings saved while connected. The daemon only applies
	// them after the connection ends and keeps reporting the old ones, so we
	// overlay them locally until then (or until the next connect uses them).
	pending *service_types.ConnectionParams

	conn     connState
	fw       service_types.KillSwitchStatus
	st       types.SplitTunnelStatus
	settings types.SettingsResp
	dns      types.DnsStatus
	pings    servers.Pings
	pinging  bool
	pinged   bool

	// Enhanced App Authentication: the secret hash survives daemon redials
	// (memory only); eaa is the open password prompt, if any.
	eaaSecret    string
	eaa          *eaaPrompt
	lastActivity time.Time // last key press, for the EAA inactivity lock

	// leak check results; cleared whenever the connection changes
	geo geoState

	haveFW bool // a firewall status has arrived (avoid a false alarm at start)

	// multi-hop selection lives here until the next connect stores it
	multihop bool
	exit     connect.Target

	tabs   []tab
	active int

	width, height int
	spin          spinner.Model
	busy          string
	toast         string
	toastErr      bool
	toastID       int
	confirm       *confirmBox
	showHelp      bool
	// ownWindow: we run in a terminal window ivpn-tui opened, so changing
	// its font is ours to do (Konsole only, while running).
	ownWindow bool
}

const (
	tabDashboard = iota
	tabServers
	tabConnection
	tabFirewall
	tabPrivacy
	tabSplit
	tabAccount
	tabSettings
	tabAppearance
)

func New(version string, cfg *config.Config) *Model {
	m := &Model{
		version: version,
		cfg:     cfg,
		trees:   map[vpn.Type]*servers.Tree{},
		pings:   servers.Pings{},
		spin:    spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		backoff: time.Second,
	}
	m.applyTheme()
	m.tabs = []tab{
		newDashboard(), newServerPicker(), newConnectionTab(), newFirewallTab(),
		newPrivacyTab(), newSplitTab(), newAccountTab(), newSettingsTab(), newAppearanceTab(),
	}
	if cfg.LastTab >= 0 && cfg.LastTab < len(m.tabs) {
		m.active = cfg.LastTab
	}
	return m
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.dial(), m.spin.Tick, tick())
}

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (m *Model) dial() tea.Cmd {
	v, secret := m.version, m.eaaSecret
	return func() tea.Msg {
		c, err := daemon.Dial(v, secret)
		return dialMsg{c, err}
	}
}

func listen(c *daemon.Client) tea.Cmd {
	return func() tea.Msg { return eventMsg{<-c.Events()} }
}

func (m *Model) fetchDefaults() tea.Cmd {
	c := m.client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		p, err := c.DefaultParams()
		return defaultsMsg{p, err}
	}
}

// op runs f against the daemon in the background and reports the outcome.
func (m *Model) op(label string, f func(c *daemon.Client) error) *opBuilder {
	return &opBuilder{m: m, label: label, f: f}
}

type opBuilder struct {
	m        *Model
	label    string
	f        func(c *daemon.Client) error
	ok       string
	defaults bool
	then     tea.Cmd
}

func (b *opBuilder) okMsg(s string) *opBuilder  { b.ok = s; return b }
func (b *opBuilder) refetch() *opBuilder        { b.defaults = true; return b }
func (b *opBuilder) after(c tea.Cmd) *opBuilder { b.then = c; return b }
func (b *opBuilder) cmd() tea.Cmd {
	c := b.m.client
	if c == nil {
		return b.m.flash("Not connected to the IVPN daemon", true)
	}
	b.m.busy = b.label
	label, f, ok, d, then := b.label, b.f, b.ok, b.defaults, b.then
	return func() tea.Msg {
		return opDoneMsg{label: label, err: f(c), ok: ok, defaults: d, then: then}
	}
}

func (m *Model) flash(s string, isErr bool) tea.Cmd {
	m.toastID++
	m.toast, m.toastErr = textsafe.Clean(s), isErr // errors may carry outside text
	id := m.toastID
	d := 4 * time.Second
	if isErr {
		d = 8 * time.Second
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return toastClearMsg{id} })
}

func (m *Model) ask(prompt string, yes func() tea.Cmd) tea.Cmd {
	m.confirm = &confirmBox{prompt: prompt, yes: yes}
	return nil
}

// tree returns the grouped server list for the active protocol.
func (m *Model) tree() *servers.Tree { return m.trees[m.vpnType()] }

func (m *Model) vpnType() vpn.Type {
	if m.conn.connected != nil && m.conn.state == vpn.CONNECTED {
		return vpn.Type(m.conn.connected.VpnType)
	}
	return m.defaults.VpnType
}

func (m *Model) isConnected() bool { return m.conn.state == vpn.CONNECTED && m.conn.connected != nil }
func (m *Model) isBusyConnecting() bool {
	return m.conn.state != vpn.CONNECTED && m.conn.state != vpn.DISCONNECTED
}
func (m *Model) loggedIn() bool { return m.hello.Session.AccountID != "" }

// ---- connect / disconnect --------------------------------------------------------

// connectTo connects to entry (with the multi-hop exit when enabled).
func (m *Model) connectTo(entry connect.Target) tea.Cmd {
	if !m.loggedIn() {
		return m.flash("Log in first (Account tab, key 7)", true)
	}
	exit := connect.Target{}
	if m.multihop {
		if m.exit.IsZero() {
			return m.flash("Multi-hop is on: pick an exit server first (Servers tab, press x)", true)
		}
		exit = m.exit
	}
	t := m.vpnType()
	if m.conn.state == vpn.DISCONNECTED || m.pending != nil {
		t = m.defaults.VpnType
	}
	if t != m.vpnType() {
		entry.Hostname = "" // hostnames differ per protocol; keep the location
	}
	params, err := connect.Build(m.defaults, m.info, t, entry, exit)
	if err != nil {
		return m.flash(err.Error(), true)
	}
	name := entry.Hostname
	if name == "" {
		if c := m.trees[t].City(entry.Gateway); c != nil {
			name = c.Name
		} else {
			name = entry.Gateway
		}
	}
	do := func() tea.Cmd {
		m.pending = nil // params already include it; the daemon stores them on connect
		return m.op("Connecting to "+m.privName(name), func(c *daemon.Client) error { return c.Connect(params) }).
			refetch().cmd()
	}
	if m.isConnected() {
		return m.ask("Reconnect to "+m.privName(name)+"?\nThe current VPN connection drops while switching.", do)
	}
	return do()
}

// quickConnect reconnects with the stored params (last used server).
func (m *Model) quickConnect() tea.Cmd {
	entry, _ := connect.Current(m.defaults, m.info)
	if entry.IsZero() {
		m.active = tabServers
		return m.flash("Choose a server to connect to", false)
	}
	return m.connectTo(entry)
}

func (m *Model) toggleConnection() tea.Cmd {
	disconnect := func() tea.Cmd {
		return m.op("Disconnecting", func(c *daemon.Client) error { return c.Disconnect() }).cmd()
	}
	switch {
	case m.isConnected():
		return m.ask("Disconnect from the VPN?", disconnect)
	case m.isBusyConnecting():
		return disconnect() // nothing established yet: just cancel
	}
	return m.quickConnect()
}

// ---- update ----------------------------------------------------------------------

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tickMsg:
		return m, tea.Batch(tick(), m.autoLockEAA()) // also re-renders uptime / pause countdown

	case toastClearMsg:
		if msg.id == m.toastID {
			m.toast = ""
		}
		return m, nil

	case dialMsg:
		if msg.err != nil {
			m.daemonUp, m.dialErr = false, textsafe.Clean(msg.err.Error())
			d := m.backoff
			if m.backoff < 16*time.Second {
				m.backoff *= 2
			}
			return m, tea.Tick(d, func(time.Time) tea.Msg { return redialMsg{} })
		}
		m.client, m.daemonUp, m.dialErr, m.backoff = msg.c, true, "", time.Second
		return m, tea.Batch(listen(m.client), m.fetchDefaults())

	case pingFailedMsg:
		m.pinging, m.pinged = false, true
		if m.isConnected() {
			return m, m.flash("Latency is only measured while disconnected", false)
		}
		return m, m.flash("Ping failed: "+cleanErr(msg.err), true)

	case redialMsg:
		return m, m.dial()

	case eventMsg:
		cmd := m.handleEvent(msg.ev)
		if _, gone := msg.ev.(daemon.DaemonGoneEvent); gone {
			return m, cmd
		}
		return m, tea.Batch(cmd, listen(m.client))

	case defaultsMsg:
		if msg.err == nil && m.pending != nil && m.isConnected() {
			// daemon still reports the pre-change params, except DNS and
			// AntiTracker, which it applies live
			m.pending.ManualDNS = msg.p.ManualDNS
			m.pending.Metadata.AntiTracker = msg.p.Metadata.AntiTracker
			m.defaults = *m.pending
			return m, nil
		}
		if msg.err == nil {
			m.pending = nil
			m.defaults, m.haveDefaults = msg.p, true
			if !m.multihop && msg.p.IsMultiHop() {
				m.multihop = true
				_, m.exit = connect.Current(msg.p, m.info)
			}
		}
		return m, nil

	case opDoneMsg:
		m.busy = ""
		var cmds []tea.Cmd
		if msg.err != nil {
			cmds = append(cmds, m.flash(msg.label+" failed: "+cleanErr(msg.err), true))
		} else if msg.ok != "" {
			cmds = append(cmds, m.flash(msg.ok, false))
		}
		if msg.defaults {
			cmds = append(cmds, m.fetchDefaults())
		}
		if msg.then != nil && msg.err == nil {
			cmds = append(cmds, msg.then)
		}
		return m, tea.Batch(cmds...)

	case funcMsg:
		return m, msg(m)

	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func cleanErr(err error) string {
	s := textsafe.Clean(err.Error())
	// ivpnclient errors are often "x: y: z"; the innermost part is the useful one
	if i := strings.LastIndex(s, ": "); i > 0 && len(s)-i > 12 {
		return s[i+2:]
	}
	return s
}

func (m *Model) handleEvent(ev any) tea.Cmd {
	switch e := ev.(type) {
	case daemon.HelloEvent:
		m.hello, m.haveHello = e.HelloResp, true
		m.settings = e.DaemonSettings
	case daemon.ServersEvent:
		m.info = e.VpnServers
		m.trees[vpn.WireGuard] = servers.Build(m.info, vpn.WireGuard)
		m.trees[vpn.OpenVPN] = servers.Build(m.info, vpn.OpenVPN)
		if !m.pinged && !m.pinging && !m.cfg.NoAutoPing {
			return m.ping()
		}
	case daemon.ConnectedEvent:
		r := e.ConnectedResp
		if m.conn.connected == nil || m.conn.connected.ServerIP != r.ServerIP || m.conn.connected.IsPaused != r.IsPaused {
			m.geo = geoState{} // stale after any connection change
		}
		m.conn = connState{state: vpn.CONNECTED, connected: &r}
		m.dns = r.Dns
	case daemon.DisconnectedEvent:
		prev := m.conn.state
		m.conn = connState{state: vpn.DISCONNECTED}
		if prev != vpn.DISCONNECTED {
			m.geo = geoState{}
		}
		var refetch tea.Cmd
		if m.pending != nil {
			// the daemon stores pending params once the connection ends; until
			// we read them back, keep showing ours
			// (it does so just after this event, hence the delay)
			refetch = tea.Tick(time.Second, func(time.Time) tea.Msg {
				return funcMsg(func(m *Model) tea.Cmd { return m.fetchDefaults() })
			})
		}
		if e.Failure && !e.IsStateInfo {
			m.conn.lastErr = e.ReasonDescription
			reason := e.ReasonDescription
			if m.hidden() {
				reason = "details hidden (H to show)" // may name the server or its IP
			}
			return tea.Batch(refetch, m.flash("Disconnected: "+reason, true))
		}
		if prev == vpn.CONNECTED && !e.IsStateInfo {
			return tea.Batch(refetch, m.flash("Disconnected", false))
		}
		return refetch
	case daemon.VpnStateEvent:
		if e.StateVal == vpn.TUNNEL_HEALTH {
			return nil
		}
		if e.StateVal != vpn.CONNECTED { // CONNECTED is completed by ConnectedResp
			m.conn.state, m.conn.info = e.StateVal, e.StateAdditionalInfo
		}
	case daemon.FirewallEvent:
		m.fw, m.haveFW = e.KillSwitchStatus, true
	case daemon.SplitTunnelEvent:
		m.st = e.SplitTunnelStatus
	case daemon.SettingsEvent:
		m.settings = e.SettingsResp
	case daemon.DnsEvent:
		m.dns = e.Dns
	case daemon.PingEvent:
		m.pinging, m.pinged = false, true
		// results are keyed by host IP; store them by hostname for both protocols
		for _, r := range e.PingResults {
			if r.Ping <= 0 {
				continue
			}
			for _, t := range m.trees {
				if h := t.HostByIP(r.Host); h != nil {
					m.pings[h.Hostname] = r.Ping
				}
			}
		}
	case daemon.DelayedErrorEvent:
		return m.flash(e.ErrorMessage, true)
	case daemon.ServiceExitEvent:
		return m.flash("IVPN daemon is shutting down", true)
	case daemon.EAAPasswordEvent:
		if m.eaa != nil {
			m.eaa.answer(daemon.EAAReply{Cancel: true})
		}
		m.eaa = newEAAPrompt(e.Reply)
		m.confirm = nil
	case daemon.DaemonGoneEvent:
		if m.client != nil {
			m.eaaSecret = m.client.EAASecret()
		}
		if m.eaa != nil {
			m.eaa.answer(daemon.EAAReply{Cancel: true})
			m.eaa = nil
		}
		m.client, m.daemonUp, m.haveFW = nil, false, false
		m.dialErr = "connection to the IVPN daemon was lost"
		return tea.Tick(time.Second, func(time.Time) tea.Msg { return redialMsg{} })
	}
	return nil
}

// ping asks the daemon to ping every host; results arrive as a PingEvent.
// While connected the daemon only returns its cached results (or nothing).
func (m *Model) ping() tea.Cmd {
	if m.client == nil || m.pinging {
		return nil
	}
	m.pinging = true
	c, t := m.client, m.vpnType()
	return func() tea.Msg {
		if err := c.Ping(t); err != nil {
			return pingFailedMsg{err}
		}
		return nil
	}
}

func (m *Model) handleKey(k tea.KeyMsg) tea.Cmd {
	if k.String() == "ctrl+c" {
		return m.quit()
	}
	m.lastActivity = time.Now()
	if m.eaa != nil {
		switch k.String() {
		case "esc":
			m.eaa.answer(daemon.EAAReply{Cancel: true})
			m.eaa = nil
		case "enter":
			pw := m.eaa.input.Value()
			m.eaa.answer(daemon.EAAReply{Password: pw})
			m.eaa = nil
		default:
			var cmd tea.Cmd
			m.eaa.input, cmd = m.eaa.input.Update(k)
			return cmd
		}
		return nil
	}
	if m.confirm != nil {
		switch k.String() {
		case "y", "Y": // never enter: a double tap must not confirm a disconnect
			yes := m.confirm.yes
			m.confirm = nil
			return yes()
		case "n", "N", "esc", "q":
			m.confirm = nil
		}
		return nil
	}
	if m.showHelp {
		m.showHelp = false
		return nil
	}
	cur := m.tabs[m.active]
	if !cur.capturing() {
		switch k.String() {
		case "q":
			return m.quit()
		case "?":
			m.showHelp = true
			return nil
		case "tab":
			m.active = (m.active + 1) % len(m.tabs)
			return nil
		case "shift+tab":
			m.active = (m.active + len(m.tabs) - 1) % len(m.tabs)
			return nil
		case "c":
			return m.toggleConnection()
		case "H":
			return m.toggleHidden()
		case "L":
			if m.hello.ParanoidMode.IsEnabled {
				return m.lockEAA("EAA locked: the password is needed for the next change")
			}
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			m.active = int(k.String()[0] - '1')
			return nil
		}
	}
	return cur.update(m, k)
}

func (m *Model) quit() tea.Cmd {
	if m.eaa != nil {
		m.eaa.answer(daemon.EAAReply{Cancel: true})
	}
	m.cfg.LastTab = m.active
	_ = m.cfg.Save()
	if m.client != nil {
		m.client.Close() // VPN and firewall are left as they are
	}
	return tea.Quit
}

// ---- view ----------------------------------------------------------------------

func (m *Model) View() string {
	if m.width == 0 {
		return ""
	}
	header := m.viewTabs()
	status := m.viewStatus()
	hints := m.viewHints()
	warn := m.viewExposure()
	bodyH := m.height - lipgloss.Height(header) - lipgloss.Height(status) - lipgloss.Height(hints)
	if warn != "" {
		bodyH -= lipgloss.Height(warn)
	}
	if bodyH < 3 {
		bodyH = 3
	}

	var body string
	switch {
	case m.showHelp:
		body = m.viewHelp()
	case !m.daemonUp:
		body = m.viewDaemonDown()
	default:
		body = m.tabs[m.active].view(m, m.width, bodyH)
	}
	body = lipgloss.NewStyle().Width(m.width).Height(bodyH).MaxHeight(bodyH).Render(body)

	switch {
	case m.eaa != nil:
		box := sModal.Render(sBold.Render("Enhanced App Authentication") + "\n" +
			sMuted.Render("The daemon needs your EAA password for this action.") + "\n\n" +
			m.eaa.input.View() + "\n\n" + keyHint("enter", "unlock") + "   " + keyHint("esc", "cancel"))
		body = lipgloss.Place(m.width, bodyH, lipgloss.Center, lipgloss.Center, box)
	case m.confirm != nil:
		box := sModal.Render(sBold.Render(m.confirm.prompt) + "\n\n" +
			keyHint("y", "yes") + "   " + keyHint("n", "no"))
		body = lipgloss.Place(m.width, bodyH, lipgloss.Center, lipgloss.Center, box)
	}
	parts := []string{header, body}
	if warn != "" {
		parts = append(parts, warn)
	}
	frame := lipgloss.JoinVertical(lipgloss.Left, append(parts, status, hints)...)
	if boldText {
		frame = emboldenAll(frame)
	}
	return frame
}

// SetOwnWindow tells the UI it runs in a terminal window ivpn-tui opened.
func (m *Model) SetOwnWindow(v bool) { m.ownWindow = v }

// liveFont reports whether a font size change can be applied right now.
func (m *Model) liveFont() bool { return m.ownWindow && desktop.InKonsole() }

// applyTheme rebuilds the styles after an appearance setting changes.
func (m *Model) applyTheme() {
	applyTheme(m.cfg)
	m.spin.Style = lipgloss.NewStyle().Foreground(cAccent)
}

func (m *Model) viewTabs() string {
	brand := sBrand.Render("IVPN")
	// longest labels that fit: "1 Dashboard", then "Dashboard", then "1"
	// (with the active tab still named)
	styles := []func(i int, t tab) string{
		func(i int, t tab) string { return fmt.Sprintf("%d %s", i+1, t.title()) },
		func(i int, t tab) string { return t.title() },
		func(i int, t tab) string {
			if i == m.active {
				return fmt.Sprintf("%d %s", i+1, t.title())
			}
			return fmt.Sprintf("%d", i+1)
		},
	}
	var line string
	for _, label := range styles {
		parts := []string{brand, " "}
		for i, t := range m.tabs {
			if i == m.active {
				parts = append(parts, sTabActive.Render(label(i, t)))
			} else {
				parts = append(parts, sTab.Render(label(i, t)))
			}
		}
		line = lipgloss.JoinHorizontal(lipgloss.Top, parts...)
		if lipgloss.Width(line) <= m.width {
			break
		}
	}
	return lipgloss.NewStyle().Width(m.width).MaxWidth(m.width).Render(line) + "\n" +
		sMuted.Render(strings.Repeat("─", m.width))
}

func (m *Model) stateBadge() string {
	switch {
	case !m.daemonUp:
		return sBad.Render("● daemon offline")
	case m.isConnected() && m.conn.connected.IsPaused:
		return sWarn.Render("❚❚ PAUSED")
	case m.isConnected():
		return sGood.Render("● CONNECTED")
	case m.isBusyConnecting():
		return sWarn.Render(m.spin.View() + " " + strings.ToUpper(m.conn.state.String()))
	default:
		return sBad.Render("○ DISCONNECTED")
	}
}

func (m *Model) viewStatus() string {
	left := []string{m.stateBadge()}
	if m.isConnected() {
		if loc := m.connectedLabel(); loc != "" {
			left = append(left, m.priv(loc))
		}
		left = append(left, protoName(vpn.Type(m.conn.connected.VpnType)))
	}
	if m.fw.IsEnabled {
		fw := "FW"
		if m.fw.IsPersistent {
			fw = "FW always-on"
		}
		left = append(left, sGood.Render("🛡 "+fw))
	} else if m.daemonUp {
		left = append(left, sMuted.Render("FW off"))
	}
	if m.defaults.Metadata.AntiTracker.Enabled {
		left = append(left, sGood.Render("AntiTracker"))
	}
	if m.st.IsEnabled {
		left = append(left, sMuted.Render("split"))
	}
	if m.hello.ParanoidMode.IsEnabled {
		left = append(left, sGood.Render("EAA"))
	}
	if m.hidden() {
		left = append(left, sWarn.Render("◌ hidden"))
	}
	l := " " + strings.Join(left, sMuted.Render("  ·  "))

	right := ""
	switch {
	case m.toast != "" && m.toastErr:
		right = sToastErr.Render("✖ " + m.toast)
	case m.toast != "":
		right = sToastOK.Render("✔ " + m.toast)
	case m.busy != "":
		right = m.spin.View() + " " + m.busy + "…"
	}
	gap := m.width - lipgloss.Width(l) - lipgloss.Width(right) - 1
	if gap < 1 {
		// toast wins over badges on narrow terminals
		if right != "" {
			return sStatusBar.Width(m.width).MaxWidth(m.width).Render(" " + right)
		}
		gap = 1
	}
	return sStatusBar.Width(m.width).MaxWidth(m.width).Render(l + strings.Repeat(" ", gap) + right + " ")
}

func (m *Model) viewHints() string {
	var hs []string
	if m.confirm == nil && m.eaa == nil && !m.showHelp {
		if m.daemonUp {
			hs = m.tabs[m.active].hints(m)
		}
		if !m.tabs[m.active].capturing() {
			hs = append(hs, keyHint("c", connectVerb(m)), keyHint("tab", "next"), keyHint("?", "help"), keyHint("q", "quit"))
		}
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(" " + strings.Join(hs, "  "))
}

func connectVerb(m *Model) string {
	if m.isConnected() || m.isBusyConnecting() {
		return "disconnect"
	}
	return "connect"
}

func (m *Model) viewDaemonDown() string {
	msg := sBad.Render("Cannot reach the IVPN daemon") + "\n\n" +
		sMuted.Render(m.dialErr) + "\n\n" +
		sText.Render("Is the service running?  ") + sKey.Render("sudo systemctl start ivpn-service") + "\n\n" +
		m.spin.View() + sMuted.Render(" retrying automatically…")
	return lipgloss.Place(m.width, 12, lipgloss.Center, lipgloss.Center, sCard.BorderForeground(cBad).Render(msg))
}

func (m *Model) viewHelp() string {
	row := func(k, d string) string { return fmt.Sprintf("  %-14s %s", sKey.Render(k), d) }
	lines := []string{
		sTitle.Render("Global"),
		row("1-9, tab", "switch screen"),
		row("c", "connect to last server / disconnect"),
		row("H", "hide IPs and locations on screen (for screen sharing)"),
		row("L", "lock: forget the EAA password now"),
		row("?", "this help"),
		row("q, ctrl+c", "quit (VPN and firewall stay as they are)"),
		"",
		sTitle.Render("Servers"),
		row("←→ / h l", "move between country, city and server"),
		row("enter", "connect (city = best server, or the exact server)"),
		row("/", "filter, e.g. \"los\" or \"us-ca2\""),
		row("f / F", "favorite / show favorites only"),
		row("s", "sort by name, latency, load"),
		row("p", "ping all servers"),
		row("x", "multi-hop: pick exit server instead of entry"),
		row(".", "jump to the current server"),
		"",
		sTitle.Render("Settings screens"),
		row("↑↓ / j k", "move"),
		row("enter, space", "toggle or edit"),
		row("← →", "cycle choices"),
		"",
		sTitle.Render("Color picker (Appearance)"),
		row("arrows", "pick a swatch or adjust a slider (shift = faster)"),
		row("# / t", "type a color / back to the theme's color"),
		"",
		sMuted.Render("press any key to close"),
	}
	return lipgloss.Place(m.width, len(lines)+4, lipgloss.Center, lipgloss.Top,
		sCard.BorderForeground(cAccent).Render(strings.Join(lines, "\n")))
}

// ---- helpers shared by tabs ------------------------------------------------------

func protoName(t vpn.Type) string {
	if t == vpn.WireGuard {
		return "WireGuard"
	}
	return "OpenVPN"
}

// connectedHost resolves the server we are connected to (entry hop).
func (m *Model) connectedHost() *servers.Host {
	if !m.isConnected() {
		return nil
	}
	t := m.trees[vpn.Type(m.conn.connected.VpnType)]
	if t == nil {
		return nil
	}
	return t.HostByIP(m.conn.connected.ServerIP)
}

func (m *Model) connectedLabel() string {
	h := m.connectedHost()
	if h == nil {
		return ""
	}
	s := h.City.Name
	if m.conn.connected.ExitHostname != "" {
		if t := m.trees[vpn.Type(m.conn.connected.VpnType)]; t != nil {
			if x := t.Host(m.conn.connected.ExitHostname); x != nil {
				s += " → " + x.City.Name
			}
		}
	}
	return s
}
