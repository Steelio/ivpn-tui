package servers

import (
	"testing"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	"github.com/ivpn/desktop-app/daemon/vpn"
)

func wg(cc, country, city, gw string, hosts ...string) apitypes.WireGuardServerInfo {
	s := apitypes.WireGuardServerInfo{ServerInfoBase: apitypes.ServerInfoBase{
		Gateway: gw, CountryCode: cc, Country: country, City: city}}
	for i, h := range hosts {
		s.Hosts = append(s.Hosts, apitypes.WireGuardServerHostInfo{
			HostInfoBase: apitypes.HostInfoBase{Hostname: h, Load: float32(10 * (len(hosts) - i))}})
	}
	return s
}

func fixture() apitypes.ServersInfoResponse {
	return apitypes.ServersInfoResponse{WireguardServers: []apitypes.WireGuardServerInfo{
		wg("US", "United States", "New York, NY", "us-ny.wg.ivpn.net", "us-ny1.wg.ivpn.net"),
		wg("US", "United States", "Los Angeles, CA", "us-ca.wg.ivpn.net",
			"us-ca10.wg.ivpn.net", "us-ca2.wg.ivpn.net", "us-ca1.wg.ivpn.net"),
		wg("DE", "Germany", "Frankfurt", "de-fra.wg.ivpn.net", "de1.wg.ivpn.net"),
	}}
}

func TestBuildGroupsAndSorts(t *testing.T) {
	tr := Build(fixture(), vpn.WireGuard)
	if len(tr.Countries) != 2 || tr.Countries[0].Name != "Germany" {
		t.Fatalf("countries not grouped/sorted: %+v", tr.Countries)
	}
	us := tr.Countries[1]
	if us.Cities[0].Name != "Los Angeles, CA" || us.HostCount() != 4 {
		t.Fatalf("cities wrong: %v", us.Cities[0].Name)
	}
	la := us.Cities[0]
	got := []string{la.Hosts[0].ShortName(), la.Hosts[1].ShortName(), la.Hosts[2].ShortName()}
	if got[0] != "us-ca1" || got[1] != "us-ca2" || got[2] != "us-ca10" {
		t.Fatalf("natural sort failed: %v", got)
	}
	if tr.City("us-ca") != la || tr.City("us-ca.gw.ivpn.net") != la {
		t.Fatal("gateway lookup should be protocol independent")
	}
	if h := tr.Host("us-ca2.wg.ivpn.net"); h == nil || h.City != la || h.City.Country != us {
		t.Fatal("host back-links broken")
	}
}

func TestFilter(t *testing.T) {
	tr := Build(fixture(), vpn.WireGuard)
	// city match keeps all hosts
	res := tr.Filter("los")
	if len(res) != 1 || len(res[0].Cities) != 1 || len(res[0].Cities[0].Hosts) != 3 {
		t.Fatalf("city filter: %+v", res)
	}
	// host match prunes siblings and does not mutate the tree
	res = tr.Filter("us-ca10")
	if len(res) != 1 || len(res[0].Cities[0].Hosts) != 1 {
		t.Fatalf("host filter: %+v", res)
	}
	if len(tr.City("us-ca").Hosts) != 3 {
		t.Fatal("filter mutated tree")
	}
	// country code match
	if res = tr.Filter("de"); len(res) != 1 || res[0].Code != "DE" {
		t.Fatalf("code filter: %+v", res)
	}
	if res = tr.Filter("zzz"); len(res) != 0 {
		t.Fatal("expected no match")
	}
}

func TestSortingAndFastest(t *testing.T) {
	tr := Build(fixture(), vpn.WireGuard)
	la := tr.City("us-ca")
	p := Pings{"us-ca2.wg.ivpn.net": 40, "us-ca10.wg.ivpn.net": 12}
	if f := Fastest(la, p); f == nil || f.ShortName() != "us-ca10" {
		t.Fatalf("fastest: %v", f)
	}
	hs := SortHosts(la.Hosts, SortLatency, p)
	if hs[0].ShortName() != "us-ca10" || hs[2].ShortName() != "us-ca1" { // unknown last
		t.Fatalf("latency sort: %v %v", hs[0].ShortName(), hs[2].ShortName())
	}
	hs = SortHosts(la.Hosts, SortLoad, p)
	if hs[0].Load > hs[1].Load {
		t.Fatal("load sort")
	}
	cs := SortCountries(tr.Countries, SortLatency, p)
	if cs[0].Code != "US" {
		t.Fatal("country latency sort should put pinged country first")
	}
}
