package connect

import (
	"testing"

	apitypes "github.com/ivpn/desktop-app/daemon/api/types"
	service_types "github.com/ivpn/desktop-app/daemon/service/types"
	"github.com/ivpn/desktop-app/daemon/vpn"
)

func info() apitypes.ServersInfoResponse {
	base := func(cc, gw string) apitypes.ServerInfoBase {
		return apitypes.ServerInfoBase{Gateway: gw, CountryCode: cc}
	}
	wgh := func(n ...string) (r []apitypes.WireGuardServerHostInfo) {
		for _, h := range n {
			r = append(r, apitypes.WireGuardServerHostInfo{HostInfoBase: apitypes.HostInfoBase{Hostname: h}})
		}
		return
	}
	ovh := func(n ...string) (r []apitypes.OpenVPNServerHostInfo) {
		for _, h := range n {
			r = append(r, apitypes.OpenVPNServerHostInfo{HostInfoBase: apitypes.HostInfoBase{Hostname: h}})
		}
		return
	}
	return apitypes.ServersInfoResponse{
		WireguardServers: []apitypes.WireGuardServerInfo{
			{ServerInfoBase: base("US", "us-ca.wg.ivpn.net"), Hosts: wgh("us-ca1.wg.ivpn.net", "us-ca2.wg.ivpn.net")},
			{ServerInfoBase: base("US", "us-ny.wg.ivpn.net"), Hosts: wgh("us-ny1.wg.ivpn.net")},
			{ServerInfoBase: base("DE", "de.wg.ivpn.net"), Hosts: wgh("de01.wg.ivpn.net")},
		},
		OpenvpnServers: []apitypes.OpenvpnServerInfo{
			{ServerInfoBase: base("US", "us-ca.gw.ivpn.net"), Hosts: ovh("us-ca1.gw.ivpn.net", "us-ca2.gw.ivpn.net")},
			{ServerInfoBase: base("DE", "de.gw.ivpn.net"), Hosts: ovh("de01.gw.ivpn.net")},
		},
	}
}

func TestBuildPinnedHostKeepsDefaults(t *testing.T) {
	var def service_types.ConnectionParams
	def.WireGuardParameters.Port.Port = 2049
	def.WireGuardParameters.Mtu = 1380
	def.Metadata.AntiTracker.Enabled = true

	p, err := Build(def, info(), vpn.WireGuard, Target{Gateway: "us-ca", Hostname: "us-ca2.wg.ivpn.net"}, Target{})
	if err != nil {
		t.Fatal(err)
	}
	hs := p.WireGuardParameters.EntryVpnServer.Hosts
	if len(hs) != 1 || hs[0].Hostname != "us-ca2.wg.ivpn.net" {
		t.Fatalf("pinned host: %+v", hs)
	}
	if p.WireGuardParameters.Port.Port != 2049 || p.WireGuardParameters.Mtu != 1380 || !p.Metadata.AntiTracker.Enabled {
		t.Fatal("defaults not carried over")
	}
	if p.IsMultiHop() || !p.FirewallOnDuringConnection {
		t.Fatal("unexpected flags")
	}
}

func TestBuildCityAndMultihop(t *testing.T) {
	p, err := Build(service_types.ConnectionParams{}, info(), vpn.WireGuard,
		Target{Gateway: "us-ca.wg.ivpn.net"}, Target{Gateway: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.WireGuardParameters.EntryVpnServer.Hosts) != 2 {
		t.Fatal("city connect should pass all hosts")
	}
	if !p.IsMultiHop() || p.WireGuardParameters.MultihopExitServer.ExitSrvID != "de" {
		t.Fatalf("multihop: %+v", p.WireGuardParameters.MultihopExitServer)
	}
	if _, err := Build(service_types.ConnectionParams{}, info(), vpn.WireGuard,
		Target{Gateway: "us-ca"}, Target{Gateway: "us-ny"}); err == nil {
		t.Fatal("same-country multihop must be rejected")
	}
	if _, err := Build(service_types.ConnectionParams{}, info(), vpn.WireGuard,
		Target{Gateway: "us-ca", Hostname: "nope"}, Target{}); err == nil {
		t.Fatal("unknown host must be rejected")
	}
}

func TestCurrentAndSwitchProtocol(t *testing.T) {
	p, _ := Build(service_types.ConnectionParams{}, info(), vpn.WireGuard,
		Target{Gateway: "us-ca", Hostname: "us-ca1.wg.ivpn.net"}, Target{Gateway: "de"})
	e, x := Current(p, info())
	if e.Gateway != "us-ca" || e.Hostname != "us-ca1.wg.ivpn.net" || x.Gateway != "de" {
		t.Fatalf("current: %+v %+v", e, x)
	}
	q, err := SwitchProtocol(p, info(), vpn.OpenVPN)
	if err != nil {
		t.Fatal(err)
	}
	if q.VpnType != vpn.OpenVPN || len(q.OpenVpnParameters.EntryVpnServer.Hosts) != 2 ||
		q.OpenVpnParameters.MultihopExitServer.ExitSrvID != "de" {
		t.Fatalf("switch: %+v", q.OpenVpnParameters)
	}
}
