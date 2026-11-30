package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/swooski/ivpn-tui/internal/daemon"
	"github.com/swooski/ivpn-tui/internal/dnscheck"
)

// ---- hide mode ------------------------------------------------------------------

func (m *Model) hidden() bool { return m.cfg.HideSensitive }

// priv masks s while hide mode is on.
func (m *Model) priv(s string) string {
	if m.hidden() && s != "" {
		return sMuted.Render("••• hidden")
	}
	return s
}

// privName stands in for a server or location name in messages and dialogs.
func (m *Model) privName(name string) string {
	if m.hidden() {
		return "the selected server"
	}
	return name
}

func (m *Model) toggleHidden() tea.Cmd {
	m.cfg.HideSensitive = !m.cfg.HideSensitive
	_ = m.cfg.Save()
	if m.cfg.HideSensitive {
		return m.flash("Hiding IPs and locations (H to show)", false)
	}
	return m.flash("Showing IPs and locations", false)
}

// ---- leak check -----------------------------------------------------------------

type geoResult struct {
	info daemon.GeoInfo
	err  error
}

type geoState struct {
	checking int // lookups still running
	v4, v6   *geoResult
	dns      *dnscheck.Result
}

func (g geoState) done() bool { return g.checking == 0 && g.v4 != nil && g.v6 != nil && g.dns != nil }

// leakCheck asks IVPN's geo-lookup API (via the daemon) which public IPv4
// and IPv6 address our traffic leaves from.
func (m *Model) leakCheck() tea.Cmd {
	c := m.client
	if c == nil {
		return m.flash("Not connected to the IVPN daemon", true)
	}
	if m.geo.checking > 0 {
		return nil
	}
	m.geo = geoState{checking: 3}
	lookup := func(v6 bool) tea.Cmd {
		return func() tea.Msg {
			info, err := c.GeoLookup(v6)
			return funcMsg(func(m *Model) tea.Cmd {
				if m.geo.checking == 0 {
					return nil // reset by a connection change meanwhile
				}
				m.geo.checking--
				r := &geoResult{info: info, err: err}
				if v6 {
					m.geo.v6 = r
				} else {
					m.geo.v4 = r
				}
				if m.geo.done() && m.leaking() {
					return m.flash("Leak check: traffic is leaving outside the VPN", true)
				}
				return nil
			})
		}
	}
	dns := func() tea.Msg {
		r := dnscheck.Check() // local only: reads systemd-resolved's routing
		return funcMsg(func(m *Model) tea.Cmd {
			if m.geo.checking == 0 {
				return nil
			}
			m.geo.checking--
			m.geo.dns = &r
			if m.geo.done() && m.leaking() {
				return m.flash("Leak check: traffic is leaving outside the VPN", true)
			}
			return nil
		})
	}
	return tea.Batch(lookup(false), lookup(true), dns)
}

// dnsLine renders the DNS part of the leak check.
func (m *Model) dnsLine() string {
	r := m.geo.dns
	vpnUp := m.isConnected() && !m.conn.connected.IsPaused
	switch {
	case r == nil:
		return m.spin.View() + sMuted.Render(" checking…")
	case !vpnUp:
		return sMuted.Render("VPN off: your normal DNS is in use")
	case r.Unknown != "":
		return sWarn.Render("can't verify: " + r.Unknown)
	case !r.OK:
		return sBad.Render("⚠ " + strings.Join(r.Leaks, "; "))
	}
	s := sGood.Render("✓ all lookups via the VPN") + sMuted.Render("  "+m.priv(strings.Join(r.VPN, ", ")))
	if len(r.Notes) > 0 && !m.hidden() {
		s += "\n" + strings.Repeat(" ", 14) + sMuted.Render(strings.Join(r.Notes, "; "))
	}
	return s
}

// leaking reports a finished check that found non-IVPN addresses while the
// VPN is up (and not paused).
func (m *Model) leaking() bool {
	if !m.isConnected() || m.conn.connected.IsPaused {
		return false
	}
	for _, r := range []*geoResult{m.geo.v4, m.geo.v6} {
		if r != nil && r.err == nil && r.info.IP != "" && !r.info.IsIvpnServer {
			return true
		}
	}
	return m.geo.dns != nil && m.geo.dns.Unknown == "" && !m.geo.dns.OK
}

// geoLine renders one lookup result for the dashboard.
func (m *Model) geoLine(r *geoResult, v6 bool) string {
	switch {
	case r == nil:
		return m.spin.View() + sMuted.Render(" checking…")
	case r.err != nil:
		if v6 {
			return sMuted.Render("no IPv6 connectivity")
		}
		return sWarn.Render("lookup failed: " + cleanErr(r.err))
	}
	where := strings.Trim(strings.Join([]string{r.info.City, r.info.Country}, ", "), ", ")
	addr := m.priv(r.info.IP + sMuted.Render("  "+where))
	vpnUp := m.isConnected() && !m.conn.connected.IsPaused
	switch {
	case r.info.IsIvpnServer:
		return addr + "  " + sGood.Render("✓ IVPN")
	case vpnUp:
		isp := ""
		if r.info.ISP != "" && !m.hidden() {
			isp = " (" + r.info.ISP + ")"
		}
		return addr + "  " + sBad.Render("⚠ not IVPN"+isp+": leak")
	default:
		return addr + "  " + sWarn.Render("your real address")
	}
}

// ---- exposure banner ------------------------------------------------------------

var sAlert = lipgloss.NewStyle().Bold(true).
	Foreground(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1A1B26"}).Background(cBad)
var sCaution = lipgloss.NewStyle().Bold(true).
	Foreground(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1A1B26"}).Background(cWarn)

// viewExposure is a full-width banner shown whenever traffic is not
// protected by the VPN, so it cannot be missed on any screen.
func (m *Model) viewExposure() string {
	if !m.daemonUp || !m.haveFW {
		return ""
	}
	paused := m.isConnected() && m.conn.connected.IsPaused
	bar := func(st lipgloss.Style, s string) string {
		return st.Width(m.width).MaxWidth(m.width).Render(" " + s)
	}
	if m.leaking() {
		return bar(sAlert, "⚠ LEAK: the leak check found traffic leaving outside the VPN (see Dashboard)")
	}
	if m.fw.IsEnabled {
		if paused {
			return bar(sCaution, "❚❚ VPN paused: the firewall blocks traffic until it resumes")
		}
		return ""
	}
	var why string
	switch {
	case paused:
		why = "the VPN is paused"
	case m.isConnected():
		return ""
	case m.isBusyConnecting():
		why = "the VPN is not connected yet"
	default:
		why = "the VPN is off"
	}
	return bar(sAlert, fmt.Sprintf("⚠ NOT PROTECTED: %s and the firewall is off. Traffic uses your real IP address.", why))
}

// ---- EAA lock -------------------------------------------------------------------

func (m *Model) lockEAA(msg string) tea.Cmd {
	if m.client != nil {
		m.client.ForgetEAA()
	}
	m.eaaSecret = ""
	return m.flash(msg, false)
}

// autoLockEAA forgets the EAA secret after the configured inactivity, so a
// TUI left open does not stay unlocked.
func (m *Model) autoLockEAA() tea.Cmd {
	mins := m.cfg.EAALockAfter()
	if mins < 0 || m.client == nil || !m.hello.ParanoidMode.IsEnabled || m.client.EAASecret() == "" {
		return nil
	}
	if m.lastActivity.IsZero() {
		m.lastActivity = time.Now()
	}
	if time.Since(m.lastActivity) < time.Duration(mins)*time.Minute {
		return nil
	}
	return m.lockEAA(fmt.Sprintf("EAA locked after %d minutes without activity", mins))
}
