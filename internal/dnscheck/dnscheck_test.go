package dnscheck

import (
	"strings"
	"testing"
)

// Trimmed from this machine's `resolvectl status` while connected.
const connected = `Global
         Protocols: -LLMNR -mDNS -DNSOverTLS DNSSEC=no/unsupported
  resolv.conf mode: stub
Fallback DNS Servers: 8.8.8.8

Link 3 (wlp4s0)
    Current Scopes: DNS
         Protocols: +DefaultRoute -LLMNR -mDNS -DNSOverTLS DNSSEC=no/unsupported
Current DNS Server: 1.1.1.1
       DNS Servers: 8.8.8.8 1.1.1.1
        DNS Domain: lan
     Default Route: yes

Link 4 (wg1)
     Default Route: no

Link 24 (wgivpn)
    Current Scopes: DNS
         Protocols: +DefaultRoute -LLMNR -mDNS -DNSOverTLS DNSSEC=no/unsupported
Current DNS Server: 10.0.254.18
       DNS Servers: 10.0.254.18
        DNS Domain: ~.
     Default Route: yes
`

func TestConnectedIsSafe(t *testing.T) {
	r := Analyze(Parse(connected))
	if !r.OK || len(r.VPN) != 1 || r.VPN[0] != "10.0.254.18" {
		t.Fatalf("%+v", r)
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], ".lan") {
		t.Fatalf("expected a .lan note, got %v", r.Notes)
	}
}

func TestLeakWithoutCatchAll(t *testing.T) {
	out := strings.Replace(connected, "DNS Domain: ~.", "DNS Domain: ivpn", 1)
	r := Analyze(Parse(out))
	if r.OK || !strings.Contains(strings.Join(r.Leaks, ";"), "wlp4s0") {
		t.Fatalf("wlp4s0 with default route must leak: %+v", r)
	}
}

func TestMultiLineServersAndIPv6(t *testing.T) {
	out := `Link 2 (eth0)
       DNS Servers: 192.168.1.1
                    fe80::1%eth0
     Default Route: yes
Link 9 (tun0)
       DNS Servers: 10.0.254.1
        DNS Domain: ~.
`
	l := Parse(out)
	if len(l) != 2 || len(l[0].Servers) != 2 || l[0].Servers[1] != "fe80::1%eth0" {
		t.Fatalf("%+v", l)
	}
	if r := Analyze(l); !r.OK {
		t.Fatalf("tun0 catch-all should be safe: %+v", r)
	}
}

func TestNoVPNDNS(t *testing.T) {
	r := Analyze(Parse("Link 24 (wgivpn)\n     Default Route: yes\n"))
	if r.OK {
		t.Fatal("VPN without DNS servers is not OK")
	}
}
