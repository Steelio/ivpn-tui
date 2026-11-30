// Package tray is the background tray icon: status at a glance and quick
// actions, without a terminal. The full UI opens in a terminal on demand.
package tray

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"fyne.io/systray"

	"github.com/ivpn/desktop-app/daemon/protocol/types"
	"github.com/ivpn/desktop-app/daemon/vpn"

	"github.com/Steelio/ivpn-tui/internal/config"
	"github.com/Steelio/ivpn-tui/internal/connect"
	"github.com/Steelio/ivpn-tui/internal/daemon"
	"github.com/Steelio/ivpn-tui/internal/desktop"
	"github.com/Steelio/ivpn-tui/internal/dnscheck"
	"github.com/Steelio/ivpn-tui/internal/instance"
	"github.com/Steelio/ivpn-tui/internal/servers"
)

const maxFavorites = 10

// Run starts the tray and blocks until it quits.
func Run(version string) error {
	release, err := instance.Acquire(instance.Tray)
	if errors.Is(err, instance.ErrRunning) {
		desktop.NewNotifier().Notify("IVPN tray is already running", "Look for the shield icon in the system tray.", false)
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	t := &tray{
		version: version,
		cfg:     config.Load(),
		trees:   map[vpn.Type]*servers.Tree{},
		work:    make(chan func(), 64),
		notify:  desktop.NewNotifier(),
		backoff: time.Second,
	}
	systray.Run(t.onReady, func() {})
	return nil
}

type tray struct {
	version string
	cfg     *config.Config
	notify  *desktop.Notifier

	// owned by the loop goroutine
	client    *daemon.Client
	up        bool
	backoff   time.Duration
	eaaSecret string
	hello     types.HelloResp
	haveHello bool
	info      daemon.ServersInfo
	trees     map[vpn.Type]*servers.Tree
	state     vpn.State
	connected *types.ConnectedResp
	fw        types.KillSwitchStatusResp
	haveFW    bool
	busy      string
	lastIcon  iconState
	iconSet   bool
	activity  time.Time
	dialedAt  time.Time // state reports right after (re)connecting are not news

	work chan func() // runs on the loop goroutine

	m menu
}

type menu struct {
	status, detail                *systray.MenuItem
	connect                       *systray.MenuItem
	disconnect, disconnectYes     *systray.MenuItem
	pause, pause5, pause60        *systray.MenuItem
	resume                        *systray.MenuItem
	favorites                     *systray.MenuItem
	favSlots                      []*systray.MenuItem
	favTargets                    []connect.Target
	firewall, leak, openTUI, quit *systray.MenuItem
}

// do posts f to the loop goroutine.
func (t *tray) do(f func()) { t.work <- f }

// on wires a menu item's clicks to f on the loop goroutine.
func (t *tray) on(item *systray.MenuItem, f func()) {
	go func() {
		for range item.ClickedCh {
			t.do(func() { t.activity = time.Now(); f() })
		}
	}()
}

func (t *tray) onReady() {
	systray.SetTitle("IVPN")
	m := &t.m
	m.status = systray.AddMenuItem("Starting…", "")
	m.status.Disable()
	m.detail = systray.AddMenuItem("", "")
	m.detail.Disable()
	m.detail.Hide()
	systray.AddSeparator()
	m.connect = systray.AddMenuItem("Connect", "Connect to your last server")
	m.disconnect = systray.AddMenuItem("Disconnect", "")
	m.disconnectYes = m.disconnect.AddSubMenuItem("Yes, disconnect", "Turn the VPN off")
	m.pause = systray.AddMenuItem("Pause", "Turn the VPN off for a while")
	m.pause5 = m.pause.AddSubMenuItem("Pause for 5 minutes", "")
	m.pause60 = m.pause.AddSubMenuItem("Pause for 1 hour", "")
	m.resume = systray.AddMenuItem("Resume", "Turn the VPN back on")
	m.favorites = systray.AddMenuItem("Favorites", "Connect to a favorite server")
	for i := 0; i < maxFavorites; i++ {
		item := m.favorites.AddSubMenuItem("", "")
		item.Hide()
		i := i
		t.on(item, func() { t.connectFavorite(i) })
		m.favSlots = append(m.favSlots, item)
	}
	systray.AddSeparator()
	m.firewall = systray.AddMenuItemCheckbox("Firewall", "Block all traffic outside the VPN", false)
	m.leak = systray.AddMenuItem("Run leak check", "Check which IP and DNS the internet sees")
	systray.AddSeparator()
	m.openTUI = systray.AddMenuItem("Open ivpn-tui", "Open the full app in a terminal")
	m.quit = systray.AddMenuItem("Quit tray", "Close this icon (the VPN stays as it is)")

	t.on(m.connect, func() { t.connectTo(nil) })
	t.on(m.disconnectYes, t.disconnect)
	t.on(m.pause5, func() { t.pauseFor(5 * time.Minute) })
	t.on(m.pause60, func() { t.pauseFor(time.Hour) })
	t.on(m.resume, func() { t.pauseFor(0) })
	t.on(m.firewall, t.toggleFirewall)
	t.on(m.leak, t.leakCheck)
	t.on(m.openTUI, t.openTUI)
	t.on(m.quit, func() { systray.Quit() })
	systray.SetOnTapped(func() { t.do(func() { t.activity = time.Now(); t.openTUI() }) })

	go t.loop()
	t.do(t.dial)
}

func (t *tray) loop() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case f := <-t.work:
			f()
			t.render()
		case <-tick.C:
			t.cfg = config.Load() // pick up hide mode / favorites changed in the TUI
			t.autoLockEAA()
			t.render()
		}
	}
}

// ---- daemon ------------------------------------------------------------------------

func (t *tray) dial() {
	v, secret := t.version, t.eaaSecret
	go func() {
		c, err := daemon.Dial(v+"-tray", secret)
		t.do(func() {
			if err != nil {
				t.up = false
				d := t.backoff
				if t.backoff < 16*time.Second {
					t.backoff *= 2
				}
				time.AfterFunc(d, func() { t.do(t.dial) })
				return
			}
			t.client, t.up, t.backoff, t.dialedAt = c, true, time.Second, time.Now()
			go func() {
				for ev := range c.Events() {
					ev := ev
					t.do(func() { t.handle(ev) })
					if _, gone := ev.(daemon.DaemonGoneEvent); gone {
						return
					}
				}
			}()
		})
	}()
}

func (t *tray) handle(ev any) {
	switch e := ev.(type) {
	case daemon.HelloEvent:
		t.hello, t.haveHello = e.HelloResp, true
	case daemon.ServersEvent:
		t.info = e.VpnServers
		t.trees[vpn.WireGuard] = servers.Build(t.info, vpn.WireGuard)
		t.trees[vpn.OpenVPN] = servers.Build(t.info, vpn.OpenVPN)
	case daemon.ConnectedEvent:
		r := e.ConnectedResp
		was := t.isConnected()
		t.state, t.connected = vpn.CONNECTED, &r
		if !was && !r.IsPaused && !t.settling() {
			t.notify.Notify("VPN connected", t.priv(t.locationOf(&r)), false)
		}
	case daemon.DisconnectedEvent:
		was := t.isConnected()
		t.state, t.connected = vpn.DISCONNECTED, nil
		if e.IsStateInfo || t.settling() || (!was && !e.Failure) {
			return
		}
		body := ""
		if e.Failure && e.ReasonDescription != "" {
			body = t.priv(e.ReasonDescription) + ". "
		}
		if t.haveFW && !t.fw.IsEnabled {
			body += "Your traffic is NOT protected: the firewall is off."
		} else {
			body += "The firewall is blocking traffic until you reconnect."
		}
		t.notify.Notify("VPN disconnected", body, t.haveFW && !t.fw.IsEnabled)
	case daemon.VpnStateEvent:
		if e.StateVal != vpn.CONNECTED && e.StateVal != vpn.TUNNEL_HEALTH {
			t.state = e.StateVal
		}
	case daemon.FirewallEvent:
		t.fw, t.haveFW = e.KillSwitchStatusResp, true
	case daemon.DelayedErrorEvent:
		t.notify.Notify("IVPN", e.ErrorMessage, false)
	case daemon.EAAPasswordEvent:
		go func() {
			pw, ok, err := desktop.AskPassword("IVPN: Enhanced App Authentication", "Enter your EAA password to allow this action:")
			if errors.Is(err, desktop.ErrNoDialog) {
				t.notify.Notify("EAA password needed", "Open ivpn-tui to enter it.", false)
			}
			e.Reply <- daemon.EAAReply{Password: pw, Cancel: !ok}
		}()
	case daemon.DaemonGoneEvent:
		if t.client != nil {
			t.eaaSecret = t.client.EAASecret()
		}
		t.client, t.up, t.haveFW, t.connected, t.state = nil, false, false, nil, vpn.DISCONNECTED
		time.AfterFunc(time.Second, func() { t.do(t.dial) })
	}
}

// settling is true just after (re)connecting to the daemon, while it
// reports the current state: that must not trigger notifications.
func (t *tray) settling() bool { return time.Since(t.dialedAt) < 3*time.Second }

func (t *tray) isConnected() bool { return t.state == vpn.CONNECTED && t.connected != nil }
func (t *tray) paused() bool      { return t.isConnected() && t.connected.IsPaused }
func (t *tray) busyConnecting() bool {
	return t.state != vpn.CONNECTED && t.state != vpn.DISCONNECTED
}

func (t *tray) priv(s string) string {
	if t.cfg.HideSensitive {
		return "details hidden"
	}
	return s
}

func (t *tray) locationOf(r *types.ConnectedResp) string {
	tr := t.trees[vpn.Type(r.VpnType)]
	h := tr.HostByIP(r.ServerIP)
	if h == nil {
		return r.ServerIP
	}
	s := h.City.Name + ", " + h.City.Country.Name
	if x := tr.Host(r.ExitHostname); x != nil {
		s += " → " + x.City.Name
	}
	return s
}

// op runs f against the daemon in the background and reports failures.
func (t *tray) op(label string, f func(c *daemon.Client) error) {
	c := t.client
	if c == nil {
		t.notify.Notify("IVPN daemon not running", "Start it with: sudo systemctl start ivpn-service", false)
		return
	}
	t.busy = label
	go func() {
		err := f(c)
		t.do(func() {
			t.busy = ""
			if err != nil && !errors.Is(err, daemon.ErrEAACancelled) {
				t.notify.Notify(label+" failed", err.Error(), false)
			}
		})
	}()
}

// ---- actions ---------------------------------------------------------------------

// connectTo connects to target, or to the stored last server when nil.
// The stored multi-hop exit is kept.
func (t *tray) connectTo(target *connect.Target) {
	if t.haveHello && t.hello.Session.AccountID == "" {
		t.notify.Notify("Not logged in", "Open ivpn-tui and log in first.", false)
		return
	}
	info := t.info
	trees := map[vpn.Type]*servers.Tree{vpn.WireGuard: t.trees[vpn.WireGuard], vpn.OpenVPN: t.trees[vpn.OpenVPN]}
	t.op("Connect", func(c *daemon.Client) error {
		p, err := c.DefaultParams()
		if err != nil {
			return err
		}
		entry, exit := connect.Current(p, info)
		if target != nil {
			entry = *target
			// a favorite host only exists in one protocol; keep its location otherwise
			if entry.Hostname != "" && trees[p.VpnType].Host(entry.Hostname) == nil {
				entry.Hostname = ""
			}
		}
		if entry.IsZero() {
			return fmt.Errorf("no server chosen yet: pick one in ivpn-tui")
		}
		params, err := connect.Build(p, info, p.VpnType, entry, exit)
		if err != nil {
			return err
		}
		return c.Connect(params)
	})
}

func (t *tray) connectFavorite(i int) {
	if i < len(t.m.favTargets) {
		target := t.m.favTargets[i]
		t.connectTo(&target)
	}
}

func (t *tray) disconnect() {
	t.op("Disconnect", func(c *daemon.Client) error { return c.Disconnect() })
}

func (t *tray) pauseFor(d time.Duration) {
	label := "Resume"
	if d > 0 {
		label = "Pause"
	}
	t.op(label, func(c *daemon.Client) error { return c.Pause(d) })
}

func (t *tray) toggleFirewall() {
	on := !t.fw.IsEnabled
	if !on && t.fw.IsPersistent {
		t.notify.Notify("Firewall is always-on", "Change that in ivpn-tui (Firewall screen).", false)
		return
	}
	t.op("Firewall", func(c *daemon.Client) error { return c.SetFirewall(on) })
}

func (t *tray) leakCheck() {
	c := t.client
	if c == nil {
		return
	}
	vpnUp := t.isConnected() && !t.paused()
	hide := t.cfg.HideSensitive
	t.busy = "Leak check"
	go func() {
		v4, err4 := c.GeoLookup(false)
		v6, err6 := c.GeoLookup(true)
		dns := dnscheck.Check()
		var lines []string
		leak := false
		addr := func(g daemon.GeoInfo) string {
			if hide {
				return "hidden"
			}
			return strings.Trim(g.IP+" ("+g.City+", "+g.Country+")", " (),")
		}
		switch {
		case err4 != nil:
			lines = append(lines, "IPv4: lookup failed")
		case v4.IsIvpnServer:
			lines = append(lines, "IPv4: "+addr(v4)+" ✓ IVPN")
		default:
			leak = leak || vpnUp
			lines = append(lines, "IPv4: "+addr(v4)+" — not IVPN")
		}
		switch {
		case err6 != nil:
			lines = append(lines, "IPv6: no connectivity")
		case v6.IsIvpnServer:
			lines = append(lines, "IPv6: "+addr(v6)+" ✓ IVPN")
		default:
			leak = leak || vpnUp
			lines = append(lines, "IPv6: "+addr(v6)+" — not IVPN")
		}
		switch {
		case !vpnUp:
			lines = append(lines, "DNS: VPN off")
		case dns.Unknown != "":
			lines = append(lines, "DNS: can't verify")
		case dns.OK:
			lines = append(lines, "DNS: all lookups via the VPN ✓")
		default:
			leak = true
			lines = append(lines, "DNS: "+strings.Join(dns.Leaks, "; "))
		}
		summary := "Leak check: no leaks"
		switch {
		case leak:
			summary = "Leak check: LEAK FOUND"
		case !vpnUp:
			summary = "Leak check: VPN is off"
		}
		t.do(func() {
			t.busy = ""
			t.notify.Notify(summary, strings.Join(lines, "\n"), leak)
		})
	}()
}

func (t *tray) openTUI() {
	if instance.Running(instance.TUI) {
		t.notify.Notify("ivpn-tui is already open", "Switch to its terminal window.", false)
		return
	}
	exe, err := desktop.Executable()
	if err == nil {
		err = desktop.OpenInTerminal(config.Load().FontSize, exe, desktop.OwnWindowFlag)
	}
	if err != nil {
		t.notify.Notify("Can't open ivpn-tui", err.Error(), false)
	}
}

func (t *tray) autoLockEAA() {
	mins := t.cfg.EAALockAfter()
	c := t.client
	if mins < 0 || c == nil || !t.hello.ParanoidMode.IsEnabled || c.EAASecret() == "" {
		return
	}
	if t.activity.IsZero() {
		t.activity = time.Now()
	}
	if time.Since(t.activity) >= time.Duration(mins)*time.Minute {
		c.ForgetEAA()
		t.eaaSecret = ""
	}
}

// ---- rendering ---------------------------------------------------------------------

func show(item *systray.MenuItem, on bool) {
	if on {
		item.Show()
	} else {
		item.Hide()
	}
}

func enable(item *systray.MenuItem, on bool) {
	if on {
		item.Enable()
	} else {
		item.Disable()
	}
}

func (t *tray) render() {
	m := &t.m
	var icon iconState
	var status, detail string
	unprotected := t.haveFW && !t.fw.IsEnabled

	switch {
	case !t.up:
		icon, status, detail = iconOffline, "IVPN daemon not running", "sudo systemctl start ivpn-service"
	case t.paused():
		icon, status = iconBusy, "❚❚ Paused"
		if until, err := time.Parse(time.RFC3339, t.connected.PausedTill); err == nil {
			status += fmt.Sprintf(" · resumes in %s", time.Until(until).Round(time.Minute))
		}
		if unprotected {
			icon, detail = iconUnprotected, "NOT protected: firewall is off"
		}
	case t.isConnected():
		icon, status = iconConnected, "● Connected · "+t.priv(t.locationOf(t.connected))
		detail = protoName(vpn.Type(t.connected.VpnType))
		if t.fw.IsEnabled {
			detail += " · firewall on"
		}
	case t.busyConnecting():
		icon, status = iconBusy, "Connecting…"
	case unprotected:
		icon, status, detail = iconUnprotected, "⚠ NOT PROTECTED", "VPN and firewall are off"
	default:
		icon, status, detail = iconBlocked, "○ Disconnected", "Firewall is blocking traffic"
	}
	if t.busy != "" {
		detail = t.busy + "…"
	}
	if !t.iconSet || icon != t.lastIcon {
		systray.SetIcon(renderIcon(icon))
		t.lastIcon, t.iconSet = icon, true
	}
	m.status.SetTitle(status)
	m.detail.SetTitle(detail)
	show(m.detail, detail != "")
	tip := "IVPN: " + status
	if detail != "" {
		tip += "\n" + detail
	}
	systray.SetTooltip(tip)

	up := t.up
	conn := t.isConnected() || t.busyConnecting()
	show(m.connect, up && !conn)
	show(m.disconnect, up && conn)
	show(m.pause, up && t.isConnected() && !t.paused())
	show(m.resume, up && t.paused())
	enable(m.leak, up)

	// firewall checkbox
	if t.fw.IsEnabled {
		m.firewall.Check()
	} else {
		m.firewall.Uncheck()
	}
	fwTitle := "Firewall"
	if t.fw.IsPersistent {
		fwTitle = "Firewall (always-on)"
	}
	m.firewall.SetTitle(fwTitle)
	enable(m.firewall, up && !(t.fw.IsEnabled && t.fw.IsPersistent))

	t.renderFavorites(up)
}

func (t *tray) renderFavorites(up bool) {
	m := &t.m
	m.favTargets = m.favTargets[:0]
	label := "Favorites"
	if t.isConnected() {
		label = "Favorites (reconnects)"
	}
	m.favorites.SetTitle(label)
	i := 0
	for _, id := range t.cfg.Favorites {
		if i >= maxFavorites {
			break
		}
		name, target, ok := t.resolveFavorite(id)
		if !ok {
			continue
		}
		m.favSlots[i].SetTitle(t.privFav(name, i))
		m.favSlots[i].Show()
		m.favTargets = append(m.favTargets, target)
		i++
	}
	for ; i < maxFavorites; i++ {
		m.favSlots[i].Hide()
	}
	show(m.favorites, up && len(m.favTargets) > 0)
}

func (t *tray) privFav(name string, i int) string {
	if t.cfg.HideSensitive {
		return fmt.Sprintf("Favorite %d", i+1)
	}
	return name
}

// resolveFavorite turns a favorite id (location id or hostname) into a target.
func (t *tray) resolveFavorite(id string) (string, connect.Target, bool) {
	for _, tr := range []*servers.Tree{t.trees[vpn.WireGuard], t.trees[vpn.OpenVPN]} {
		if h := tr.Host(id); h != nil {
			return h.City.Name + " (" + h.ShortName() + ")", connect.Target{Gateway: h.City.Gateway, Hostname: h.Hostname}, true
		}
		if c := tr.City(id); c != nil {
			return c.Name + ", " + c.Country.Name, connect.Target{Gateway: c.Gateway}, true
		}
	}
	return "", connect.Target{}, false
}

func protoName(t vpn.Type) string {
	if t == vpn.WireGuard {
		return "WireGuard"
	}
	return "OpenVPN"
}
