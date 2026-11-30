package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/swooski/ivpn-tui/internal/connect"
	"github.com/swooski/ivpn-tui/internal/daemon"
	"github.com/swooski/ivpn-tui/internal/servers"
)

// serverPicker is a Miller-columns browser: Country → City → Server.
type serverPicker struct {
	col       int    // 0 country, 1 city, 2 server
	cur       [3]int // cursor per column
	filter    textinput.Model
	filtering bool
	favOnly   bool
	pickExit  bool // multi-hop: Enter chooses the exit location
	jumped    bool // initial jump to current server done
}

func newServerPicker() *serverPicker {
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.Placeholder = "country, city or server"
	ti.Cursor.SetMode(cursor.CursorStatic)
	return &serverPicker{filter: ti}
}

func (p *serverPicker) title() string   { return "Servers" }
func (p *serverPicker) capturing() bool { return p.filtering }

func (p *serverPicker) hints(m *Model) []string {
	if p.filtering {
		return []string{keyHint("type", "filter"), keyHint("enter", "done"), keyHint("esc", "clear")}
	}
	h := []string{keyHint("←→", "column"), keyHint("enter", "connect"), keyHint("/", "filter"),
		keyHint("f", "fav"), keyHint("s", "sort:"+servers.SortMode(m.cfg.SortMode).String()), keyHint("p", "ping")}
	if m.multihop {
		h = append(h, keyHint("x", "entry/exit"))
	}
	return h
}

// ---- data for the three columns --------------------------------------------------

func (p *serverPicker) isFavCity(m *Model, c *servers.City) bool { return m.cfg.IsFavorite(c.ID()) }
func (p *serverPicker) isFavHost(m *Model, h *servers.Host) bool { return m.cfg.IsFavorite(h.Hostname) }

func (p *serverPicker) countries(m *Model) []*servers.Country {
	t := m.tree()
	if t == nil {
		return nil
	}
	list := t.Filter(p.filter.Value())
	if p.favOnly {
		var out []*servers.Country
		for _, co := range list {
			cc := *co
			cc.Cities = nil
			for _, c := range co.Cities {
				if p.isFavCity(m, c) {
					cc.Cities = append(cc.Cities, c)
					continue
				}
				var hs []*servers.Host
				for _, h := range c.Hosts {
					if p.isFavHost(m, h) {
						hs = append(hs, h)
					}
				}
				if len(hs) > 0 {
					c2 := *c
					c2.Hosts = hs
					cc.Cities = append(cc.Cities, &c2)
				}
			}
			if len(cc.Cities) > 0 {
				out = append(out, &cc)
			}
		}
		list = out
	}
	list = servers.SortCountries(list, servers.SortMode(m.cfg.SortMode), m.pings)
	// countries holding favorites first
	sort.SliceStable(list, func(i, j int) bool { return p.countryHasFav(m, list[i]) && !p.countryHasFav(m, list[j]) })
	return list
}

func (p *serverPicker) countryHasFav(m *Model, co *servers.Country) bool {
	for _, c := range co.Cities {
		if p.isFavCity(m, c) {
			return true
		}
		for _, h := range c.Hosts {
			if p.isFavHost(m, h) {
				return true
			}
		}
	}
	return false
}

func (p *serverPicker) cities(m *Model, cs []*servers.Country) []*servers.City {
	if len(cs) == 0 {
		return nil
	}
	co := cs[clampIdx(p.cur[0], len(cs))]
	list := servers.SortCities(co.Cities, servers.SortMode(m.cfg.SortMode), m.pings)
	sort.SliceStable(list, func(i, j int) bool { return p.isFavCity(m, list[i]) && !p.isFavCity(m, list[j]) })
	return list
}

// hosts returns nil as the first element: the "best server in city" row.
func (p *serverPicker) hosts(m *Model, cs []*servers.City) []*servers.Host {
	if len(cs) == 0 {
		return nil
	}
	c := cs[clampIdx(p.cur[1], len(cs))]
	list := servers.SortHosts(c.Hosts, servers.SortMode(m.cfg.SortMode), m.pings)
	sort.SliceStable(list, func(i, j int) bool { return p.isFavHost(m, list[i]) && !p.isFavHost(m, list[j]) })
	return append([]*servers.Host{nil}, list...)
}

func clampIdx(i, n int) int {
	if n == 0 || i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

func (p *serverPicker) lists(m *Model) ([]*servers.Country, []*servers.City, []*servers.Host) {
	cs := p.countries(m)
	p.cur[0] = clampIdx(p.cur[0], len(cs))
	ci := p.cities(m, cs)
	p.cur[1] = clampIdx(p.cur[1], len(ci))
	hs := p.hosts(m, ci)
	p.cur[2] = clampIdx(p.cur[2], len(hs))
	return cs, ci, hs
}

// jumpTo positions the cursors on a location/host.
func (p *serverPicker) jumpTo(m *Model, gateway, hostname string) bool {
	p.filter.SetValue("")
	p.favOnly = false
	cs := p.countries(m)
	for i, co := range cs {
		for _, c := range co.Cities {
			if c.ID() != servers.GatewayID(gateway) {
				continue
			}
			p.cur[0] = i
			ci := p.cities(m, cs)
			for j, c2 := range ci {
				if c2 == c {
					p.cur[1] = j
				}
			}
			p.cur[2], p.col = 0, 1
			if hostname != "" {
				for k, h := range p.hosts(m, ci) {
					if h != nil && h.Hostname == hostname {
						p.cur[2], p.col = k, 2
					}
				}
			}
			return true
		}
	}
	return false
}

func (p *serverPicker) jumpToCurrent(m *Model) {
	if h := m.connectedHost(); h != nil {
		p.jumpTo(m, h.City.Gateway, h.Hostname)
		return
	}
	entry, _ := connect.Current(m.defaults, m.info)
	if !entry.IsZero() {
		p.jumpTo(m, entry.Gateway, entry.Hostname)
	}
}

// ---- keys ----------------------------------------------------------------------

func (p *serverPicker) update(m *Model, k tea.KeyMsg) tea.Cmd {
	if m.tree() == nil {
		return nil
	}
	if p.filtering {
		switch k.String() {
		case "esc":
			p.filter.SetValue("")
			p.filtering = false
			p.filter.Blur()
		case "enter", "down", "up":
			p.filtering = false
			p.filter.Blur()
		default:
			old := p.filter.Value()
			var cmd tea.Cmd
			p.filter, cmd = p.filter.Update(k)
			if p.filter.Value() != old {
				p.autoDescend(m)
			}
			return cmd
		}
		return nil
	}

	cs, ci, hs := p.lists(m)
	switch k.String() {
	case "/":
		p.filtering = true
		p.filter.Focus()
	case "esc":
		if p.filter.Value() != "" {
			p.filter.SetValue("")
		} else if p.pickExit {
			p.pickExit = false
		}
	case "up", "k":
		if p.cur[p.col] > 0 {
			p.cur[p.col]--
			p.resetChildren()
		}
	case "down", "j":
		n := []int{len(cs), len(ci), len(hs)}[p.col]
		if p.cur[p.col] < n-1 {
			p.cur[p.col]++
			p.resetChildren()
		}
	case "pgup":
		p.cur[p.col] = max(0, p.cur[p.col]-10)
		p.resetChildren()
	case "pgdown":
		n := []int{len(cs), len(ci), len(hs)}[p.col]
		p.cur[p.col] = clampIdx(p.cur[p.col]+10, n)
		p.resetChildren()
	case "home", "g":
		p.cur[p.col] = 0
		p.resetChildren()
	case "end", "G":
		n := []int{len(cs), len(ci), len(hs)}[p.col]
		p.cur[p.col] = clampIdx(n-1, n)
		p.resetChildren()
	case "left", "h", "backspace":
		if p.col > 0 {
			p.col--
		}
	case "right", "l":
		if p.col < 2 {
			p.col++
		}
	case "enter":
		return p.choose(m, ci, hs)
	case "f":
		return p.toggleFav(m, ci, hs)
	case "F":
		p.favOnly = !p.favOnly
		p.cur = [3]int{}
		p.col = 0
	case "s":
		m.cfg.SortMode = int(servers.SortMode(m.cfg.SortMode).Next())
		p.cur = [3]int{}
	case "p":
		m.pinged = false
		return tea.Batch(m.ping(), m.flash("Measuring latency…", false))
	case "r":
		return m.op("Refreshing server list", func(c *daemon.Client) error { return c.RefreshServers() }).
			okMsg("Server list updated").cmd()
	case "x":
		if !m.multihop {
			return m.flash("Turn on multi-hop on the Connection screen first", true)
		}
		p.pickExit = !p.pickExit
	case ".":
		p.jumpToCurrent(m)
	}
	return nil
}

func (p *serverPicker) resetChildren() {
	for i := p.col + 1; i < 3; i++ {
		p.cur[i] = 0
	}
}

// autoDescend moves focus to the most specific column that a filter narrows
// down to, so "los" lands on Los Angeles and "us-ca2" on the server itself.
func (p *serverPicker) autoDescend(m *Model) {
	p.cur = [3]int{}
	cs, ci, hs := p.lists(m)
	q := strings.ToLower(p.filter.Value())
	switch {
	case q == "":
		p.col = 0
	case len(cs) == 1 && len(ci) == 1 && len(hs) == 2 && strings.Contains(strings.ToLower(hs[1].Hostname), q):
		p.col, p.cur[2] = 2, 1
	case len(cs) == 1 && len(ci) >= 1:
		p.col = 1
	default:
		p.col = 0
	}
}

func (p *serverPicker) choose(m *Model, ci []*servers.City, hs []*servers.Host) tea.Cmd {
	if p.col == 0 {
		p.col = 1
		return nil
	}
	if len(ci) == 0 {
		return nil
	}
	city := ci[p.cur[1]]
	target := connect.Target{Gateway: city.Gateway}
	if p.col == 2 && p.cur[2] > 0 && p.cur[2] < len(hs) {
		target.Hostname = hs[p.cur[2]].Hostname
	}

	if p.pickExit {
		entry, _ := connect.Current(m.defaults, m.info)
		if t := m.tree(); t != nil && !entry.IsZero() {
			if ec := t.City(entry.Gateway); ec != nil && ec.Country.Code == city.Country.Code {
				return m.flash("Exit must be in a different country than the entry ("+ec.Country.Name+")", true)
			}
		}
		m.exit = target
		p.pickExit = false
		msg := "Exit set to " + m.privName(city.Name)
		if m.isConnected() {
			return tea.Batch(m.flash(msg, false), m.reconnectWithExit())
		}
		return m.flash(msg+". Now choose an entry server", false)
	}
	return m.connectTo(target)
}

// reconnectWithExit keeps the current entry and applies the new exit.
func (m *Model) reconnectWithExit() tea.Cmd {
	if h := m.connectedHost(); h != nil {
		return m.connectTo(connect.Target{Gateway: h.City.Gateway, Hostname: h.Hostname})
	}
	return m.quickConnect()
}

func (p *serverPicker) toggleFav(m *Model, ci []*servers.City, hs []*servers.Host) tea.Cmd {
	var id, name string
	switch {
	case p.col == 2 && p.cur[2] > 0 && p.cur[2] < len(hs):
		id, name = hs[p.cur[2]].Hostname, hs[p.cur[2]].ShortName()
	case p.col >= 1 && len(ci) > 0:
		id, name = ci[p.cur[1]].ID(), ci[p.cur[1]].Name
	default:
		return m.flash("Favorites are cities or servers", false)
	}
	on := m.cfg.ToggleFavorite(id)
	_ = m.cfg.Save()
	if on {
		return m.flash("★ "+m.privName(name)+" added to favorites", false)
	}
	return m.flash(m.privName(name)+" removed from favorites", false)
}

// ---- view ----------------------------------------------------------------------

func pingStr(ms int) string {
	switch {
	case ms <= 0:
		return sMuted.Render("   –  ")
	case ms < 60:
		return sGood.Render(fmt.Sprintf("%4dms", ms))
	case ms < 150:
		return sWarn.Render(fmt.Sprintf("%4dms", ms))
	default:
		return sBad.Render(fmt.Sprintf("%4dms", ms))
	}
}

func loadBar(load float32) string {
	n := int(load/20 + 0.5)
	if n > 5 {
		n = 5
	}
	bar := strings.Repeat("▮", n) + strings.Repeat("▯", 5-n)
	s := fmt.Sprintf("%s %3.0f%%", bar, load)
	switch {
	case load < 50:
		return sGood.Render(s)
	case load < 80:
		return sWarn.Render(s)
	default:
		return sBad.Render(s)
	}
}

// item renders one column entry: left text, right-aligned meta.
func item(w int, selected, focused, current bool, left, right string) string {
	marker := "  "
	if current {
		marker = sGood.Render("▶ ")
	}
	gap := w - 2 - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		left = truncate(left, w-3-lipgloss.Width(right))
		gap = 1
	}
	s := marker + left + strings.Repeat(" ", gap) + right
	if selected {
		st := lipgloss.NewStyle().Width(w).Bold(true)
		if focused {
			st = sSelected.Width(w)
		} else {
			st = st.Background(cSubtle)
		}
		return st.Render(s)
	}
	return lipgloss.NewStyle().Width(w).MaxWidth(w).Render(s)
}

func truncate(s string, w int) string {
	if w <= 1 {
		return "…"
	}
	r := []rune(lipgloss.NewStyle().Render(s))
	if lipgloss.Width(s) <= w {
		return s
	}
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// column renders a titled, scrolled list.
func column(title string, w, h int, items []string, cur int, focused bool) string {
	tstyle := sMuted.Bold(true)
	if focused {
		tstyle = sTitle
	}
	head := tstyle.Render(truncate(title, w))
	avail := h - 2
	start := 0
	if len(items) > avail && avail > 0 {
		start = cur - avail/2
		if start < 0 {
			start = 0
		}
		if start > len(items)-avail {
			start = len(items) - avail
		}
		items = items[start : start+avail]
	}
	body := strings.Join(items, "\n")
	if len(items) == 0 {
		body = sMuted.Render("  (nothing here)")
	}
	return lipgloss.NewStyle().Width(w).Height(h).MaxHeight(h).Render(head + "\n" + body)
}

func (p *serverPicker) view(m *Model, w, h int) string {
	t := m.tree()
	if t == nil {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.spin.View()+" loading server list…")
	}
	if !p.jumped && m.haveDefaults && !m.hidden() {
		p.jumped = true
		p.jumpToCurrent(m)
	}
	cs, ci, hs := p.lists(m)

	// what is "current" (connected or next)
	var curHost string
	var curCity string
	if hh := m.connectedHost(); hh != nil {
		curHost, curCity = hh.Hostname, hh.City.ID()
	} else if e, _ := connect.Current(m.defaults, m.info); !e.IsZero() {
		curHost, curCity = e.Hostname, servers.GatewayID(e.Gateway)
	}
	exitCity := ""
	if m.multihop && !m.exit.IsZero() {
		exitCity = servers.GatewayID(m.exit.Gateway)
	}
	if m.hidden() { // don't mark where we are
		curHost, curCity, exitCity = "", "", ""
	}

	// header line
	mode := sMuted.Render(protoName(m.vpnType()))
	if m.multihop {
		entryName, exitName := "?", sWarn.Render("not set")
		if c := t.City(curCity); c != nil {
			entryName = c.Name
		}
		if c := t.City(exitCity); c != nil {
			exitName = c.Name
		}
		e, x := "Entry "+entryName, "Exit "+exitName
		if p.pickExit {
			x = sSelected.Render(" choosing EXIT ") + " " + exitName
		} else {
			e = sSelected.Render(" choosing ENTRY ")
		}
		mode += sMuted.Render("  ·  multi-hop: ") + e + sMuted.Render(" → ") + x
	}
	var filterLine string
	if p.filtering || p.filter.Value() != "" {
		filterLine = p.filter.View()
	} else {
		filterLine = sMuted.Render("press / to search")
	}
	if p.favOnly {
		filterLine += "  " + sFav.Render("★ favorites only")
	}
	if m.pinging {
		filterLine += "  " + m.spin.View() + sMuted.Render(" pinging")
	}
	header := lipgloss.NewStyle().Padding(0, 2).Render(mode + "\n" + filterLine)
	bodyH := h - lipgloss.Height(header) - 1

	narrow := w < 90
	cw, ciw := 24, 30
	hw := w - cw - ciw - 8
	if hw < 30 {
		hw = 30
	}
	if narrow {
		cw, ciw, hw = w-4, w-4, w-4
	}

	// countries column
	cItems := make([]string, len(cs))
	for i, co := range cs {
		star := "  "
		if p.countryHasFav(m, co) {
			star = sFav.Render("★ ")
		}
		left := star + sMuted.Render(co.Code) + " " + co.Name
		right := pingStr(m.pings.Country(co))
		cur := false
		for _, c := range co.Cities {
			if c.ID() == curCity {
				cur = true
			}
		}
		cItems[i] = item(cw, i == p.cur[0], p.col == 0, cur, left, right)
	}

	// cities column
	ciItems := make([]string, len(ci))
	for i, c := range ci {
		star := "  "
		if p.isFavCity(m, c) {
			star = sFav.Render("★ ")
		}
		left := star + c.Name
		if c.ID() == exitCity {
			left += sAccentTag(" exit")
		}
		right := sMuted.Render(fmt.Sprintf("%d ", len(c.Hosts))) + pingStr(m.pings.City(c))
		ciItems[i] = item(ciw, i == p.cur[1], p.col == 1, c.ID() == curCity, left, right)
	}

	// hosts column
	hItems := make([]string, len(hs))
	var city *servers.City
	if len(ci) > 0 {
		city = ci[p.cur[1]]
	}
	for i, hh := range hs {
		if hh == nil {
			label := "◎ Best server"
			if city != nil {
				if f := servers.Fastest(city, m.pings); f != nil {
					label += sMuted.Render(" (" + f.ShortName() + ")")
				}
			}
			hItems[i] = item(hw, i == p.cur[2], p.col == 2, false, label, "")
			continue
		}
		star := "  "
		if p.isFavHost(m, hh) {
			star = sFav.Render("★ ")
		}
		left := star + hh.ShortName()
		if hh.IPv6 {
			left += sMuted.Render(" v6")
		}
		right := loadBar(hh.Load) + " " + pingStr(m.pings.Of(hh))
		if hw >= 56 && hh.ISP != "" {
			right = sMuted.Render(truncate(hh.ISP, 14)) + "  " + right
		}
		hItems[i] = item(hw, i == p.cur[2], p.col == 2, hh.Hostname == curHost, left, right)
	}

	sep := sMuted.Render(strings.Repeat("│\n", max(bodyH-1, 1)) + "│")
	countryTitle := fmt.Sprintf("Countries (%d)", len(cs))
	cityTitle, hostTitle := "Cities", "Servers"
	if len(cs) > 0 {
		cityTitle = cs[p.cur[0]].Name
	}
	if city != nil {
		hostTitle = city.Name
	}

	var body string
	if narrow {
		// one column at a time with a breadcrumb
		crumbs := []string{"Countries"}
		if p.col >= 1 {
			crumbs = append(crumbs, cityTitle)
		}
		if p.col >= 2 {
			crumbs = append(crumbs, hostTitle)
		}
		title := strings.Join(crumbs, " › ")
		var col string
		switch p.col {
		case 0:
			col = column(title, cw, bodyH, cItems, p.cur[0], true)
		case 1:
			col = column(title, cw, bodyH, ciItems, p.cur[1], true)
		default:
			col = column(title, cw, bodyH, hItems, p.cur[2], true)
		}
		body = lipgloss.NewStyle().Padding(0, 2).Render(col)
	} else {
		body = lipgloss.NewStyle().Padding(0, 1).Render(lipgloss.JoinHorizontal(lipgloss.Top,
			column(countryTitle, cw, bodyH, cItems, p.cur[0], p.col == 0), " ", sep, " ",
			column(cityTitle, ciw, bodyH, ciItems, p.cur[1], p.col == 1), " ", sep, " ",
			column(hostTitle, hw, bodyH, hItems, p.cur[2], p.col == 2),
		))
	}
	return header + "\n\n" + body
}

func sAccentTag(s string) string {
	return lipgloss.NewStyle().Foreground(cAccent).Render(s)
}
