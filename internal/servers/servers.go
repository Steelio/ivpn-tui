// Package servers turns the daemon's flat server list into the
// Country → City → Host tree the picker shows, and does sorting/filtering.
package servers

import (
	"sort"
	"strings"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/vpn"
)

// Host is one physical server.
type Host struct {
	Hostname string // e.g. us-ca1.wg.ivpn.net
	DnsName  string
	IP       string
	Load     float32
	ISP      string
	IPv6     bool
	City     *City
}

// ShortName is the first label of the hostname: "us-ca1".
func (h *Host) ShortName() string { return GatewayID(h.Hostname) }

// City is one IVPN location ("gateway"), e.g. us-ca.wg.ivpn.net.
type City struct {
	Gateway string
	Name    string
	Country *Country
	Hosts   []*Host
}

// ID is the protocol-independent location id: "us-ca".
func (c *City) ID() string { return GatewayID(c.Gateway) }

// Label is "Los Angeles, CA" style, as provided by the API.
func (c *City) Label() string { return c.Name }

// Country groups cities.
type Country struct {
	Code   string
	Name   string
	Cities []*City
}

func (c *Country) HostCount() (n int) {
	for _, city := range c.Cities {
		n += len(city.Hosts)
	}
	return
}

// Tree is the grouped list for one VPN protocol.
type Tree struct {
	VpnType   vpn.Type
	Countries []*Country
	byHost    map[string]*Host
	byIP      map[string]*Host
	byGateway map[string]*City
}

// GatewayID returns the first DNS label: "us-ca.wg.ivpn.net" → "us-ca".
func GatewayID(gateway string) string {
	id, _, _ := strings.Cut(gateway, ".")
	return id
}

// Build groups the servers for the given protocol.
func Build(info apitypes.ServersInfoResponse, t vpn.Type) *Tree {
	tree := &Tree{VpnType: t, byHost: map[string]*Host{}, byIP: map[string]*Host{}, byGateway: map[string]*City{}}
	countries := map[string]*Country{}

	add := func(base apitypes.ServerInfoBase, hosts []Host) {
		co := countries[base.CountryCode]
		if co == nil {
			co = &Country{Code: base.CountryCode, Name: base.Country}
			countries[base.CountryCode] = co
			tree.Countries = append(tree.Countries, co)
		}
		city := &City{Gateway: base.Gateway, Name: base.City, Country: co}
		for i := range hosts {
			h := hosts[i]
			h.City = city
			city.Hosts = append(city.Hosts, &h)
			tree.byHost[h.Hostname] = city.Hosts[len(city.Hosts)-1]
			if h.IP != "" {
				tree.byIP[h.IP] = city.Hosts[len(city.Hosts)-1]
			}
		}
		co.Cities = append(co.Cities, city)
		tree.byGateway[GatewayID(base.Gateway)] = city
	}

	if t == vpn.WireGuard {
		for _, s := range info.WireguardServers {
			hs := make([]Host, 0, len(s.Hosts))
			for _, h := range s.Hosts {
				hs = append(hs, Host{Hostname: h.Hostname, DnsName: h.DnsName, IP: h.Host, Load: h.Load, ISP: h.ISP,
					IPv6: h.IPv6.LocalIP != ""})
			}
			add(s.ServerInfoBase, hs)
		}
	} else {
		for _, s := range info.OpenvpnServers {
			hs := make([]Host, 0, len(s.Hosts))
			for _, h := range s.Hosts {
				hs = append(hs, Host{Hostname: h.Hostname, DnsName: h.DnsName, IP: h.Host, Load: h.Load, ISP: h.ISP})
			}
			add(s.ServerInfoBase, hs)
		}
	}

	sort.Slice(tree.Countries, func(i, j int) bool { return tree.Countries[i].Name < tree.Countries[j].Name })
	for _, co := range tree.Countries {
		sort.Slice(co.Cities, func(i, j int) bool { return co.Cities[i].Name < co.Cities[j].Name })
		for _, c := range co.Cities {
			sort.Slice(c.Hosts, func(i, j int) bool { return naturalLess(c.Hosts[i].Hostname, c.Hosts[j].Hostname) })
		}
	}
	return tree
}

// Host looks a host up by hostname.
// Lookups are nil-safe: a protocol's tree may not be built yet.
func (t *Tree) Host(hostname string) *Host {
	if t == nil {
		return nil
	}
	return t.byHost[hostname]
}

// HostByIP finds the host whose public address is ip.
func (t *Tree) HostByIP(ip string) *Host {
	if t == nil {
		return nil
	}
	return t.byIP[ip]
}

// City looks a city up by gateway or gateway id ("us-ca" or "us-ca.wg.ivpn.net").
func (t *Tree) City(gateway string) *City {
	if t == nil {
		return nil
	}
	return t.byGateway[GatewayID(gateway)]
}

// ---- sorting -----------------------------------------------------------------

type SortMode int

const (
	SortName SortMode = iota
	SortLatency
	SortLoad
)

func (s SortMode) String() string {
	return [...]string{"name", "latency", "load"}[s]
}

func (s SortMode) Next() SortMode { return (s + 1) % 3 }

// Pings maps hostname → round-trip ms (0 / missing = unknown).
type Pings map[string]int

func (p Pings) Of(h *Host) int { return p[h.Hostname] }

// BestPing is the lowest known ping among the city's hosts (0 if unknown).
func (p Pings) City(c *City) int {
	best := 0
	for _, h := range c.Hosts {
		if v := p[h.Hostname]; v > 0 && (best == 0 || v < best) {
			best = v
		}
	}
	return best
}

func (p Pings) Country(co *Country) int {
	best := 0
	for _, c := range co.Cities {
		if v := p.City(c); v > 0 && (best == 0 || v < best) {
			best = v
		}
	}
	return best
}

func avgLoad(hs []*Host) float32 {
	if len(hs) == 0 {
		return 0
	}
	var s float32
	for _, h := range hs {
		s += h.Load
	}
	return s / float32(len(hs))
}

// unknown pings sort last
func pingLess(a, b int) bool {
	if a == 0 {
		return false
	}
	if b == 0 {
		return true
	}
	return a < b
}

func SortCountries(cs []*Country, m SortMode, p Pings) []*Country {
	out := append([]*Country(nil), cs...)
	switch m {
	case SortLatency:
		sort.SliceStable(out, func(i, j int) bool { return pingLess(p.Country(out[i]), p.Country(out[j])) })
	case SortLoad:
		load := func(c *Country) float32 {
			var hs []*Host
			for _, city := range c.Cities {
				hs = append(hs, city.Hosts...)
			}
			return avgLoad(hs)
		}
		sort.SliceStable(out, func(i, j int) bool { return load(out[i]) < load(out[j]) })
	}
	return out
}

func SortCities(cs []*City, m SortMode, p Pings) []*City {
	out := append([]*City(nil), cs...)
	switch m {
	case SortLatency:
		sort.SliceStable(out, func(i, j int) bool { return pingLess(p.City(out[i]), p.City(out[j])) })
	case SortLoad:
		sort.SliceStable(out, func(i, j int) bool { return avgLoad(out[i].Hosts) < avgLoad(out[j].Hosts) })
	}
	return out
}

func SortHosts(hs []*Host, m SortMode, p Pings) []*Host {
	out := append([]*Host(nil), hs...)
	switch m {
	case SortLatency:
		sort.SliceStable(out, func(i, j int) bool { return pingLess(p.Of(out[i]), p.Of(out[j])) })
	case SortLoad:
		sort.SliceStable(out, func(i, j int) bool { return out[i].Load < out[j].Load })
	}
	return out
}

// Fastest returns the lowest-ping host in the city (nil when nothing pinged).
func Fastest(c *City, p Pings) *Host {
	var best *Host
	for _, h := range c.Hosts {
		if v := p.Of(h); v > 0 && (best == nil || v < p.Of(best)) {
			best = h
		}
	}
	return best
}

// ---- filtering -----------------------------------------------------------------

// Match reports whether query matches a country/city/host. Matching is
// case-insensitive substring over the names plus the country code.
func matches(q string, fields ...string) bool {
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// Filter returns a pruned copy of the tree containing only entries that
// match q, keeping parents of matching children. A country or city that
// matches keeps all of its children.
func (t *Tree) Filter(q string) []*Country {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return t.Countries
	}
	var out []*Country
	for _, co := range t.Countries {
		if matches(q, co.Name, co.Code) {
			out = append(out, co)
			continue
		}
		var cities []*City
		for _, c := range co.Cities {
			if matches(q, c.Name, c.ID()) {
				cities = append(cities, c)
				continue
			}
			var hosts []*Host
			for _, h := range c.Hosts {
				if matches(q, h.Hostname, h.ISP) {
					hosts = append(hosts, h)
				}
			}
			if len(hosts) > 0 {
				cc := *c
				cc.Hosts = hosts
				cities = append(cities, &cc)
			}
		}
		if len(cities) > 0 {
			cc := *co
			cc.Cities = cities
			out = append(out, &cc)
		}
	}
	return out
}

// naturalLess orders "us-ca2" before "us-ca10".
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		ad, bd := isDigit(a[0]), isDigit(b[0])
		if ad && bd {
			na, ra := takeNum(a)
			nb, rb := takeNum(b)
			if na != nb {
				return na < nb
			}
			a, b = ra, rb
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func takeNum(s string) (int, string) {
	n, i := 0, 0
	for i < len(s) && isDigit(s[i]) {
		n = n*10 + int(s[i]-'0')
		i++
	}
	return n, s[i:]
}
