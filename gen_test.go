package main

import (
	"encoding/base64"
	"net/netip"
	"strings"
	"testing"
)

func TestComplementV4(t *testing.T) {
	allowed := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("203.0.113.10/32"),
		netip.MustParsePrefix("255.255.255.255/32"),
	}
	got := complement(allowed, true)
	want := []string{
		"0.0.0.0-9.255.255.255",
		"11.0.0.0-203.0.113.9",
		"203.0.113.11-255.255.255.254",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, r := range got {
		if s := r.lo.String() + "-" + r.hi.String(); s != want[i] {
			t.Errorf("%d: %s != %s", i, s, want[i])
		}
	}
}

func TestComplementCoversNothingAllowed(t *testing.T) {
	p := Plan{Servers: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}, AllowLAN: true}
	allowed := p.allowedPrefixes()
	for _, v4 := range []bool{true, false} {
		for _, r := range complement(allowed, v4) {
			for _, a := range allowed {
				ar := prefixRange(a)
				if a.Addr().Is4() != v4 {
					continue
				}
				if !(r.hi.Less(ar.lo) || ar.hi.Less(r.lo)) {
					t.Errorf("block range %v-%v overlaps allowed %v", r.lo, r.hi, a)
				}
			}
		}
	}
}

func TestValidation(t *testing.T) {
	bad := []string{"1.2.3.4; rm -rf ~", "$(whoami)", "a'b.com", "", "localhost"}
	for _, b := range bad {
		if validHost(b) {
			t.Errorf("accepted %q", b)
		}
	}
	for _, g := range []string{"1.2.3.4", "2001:db8::1", "vpn.example.com"} {
		if !validHost(g) {
			t.Errorf("rejected %q", g)
		}
	}
}

func TestGenerators(t *testing.T) {
	p := Plan{Servers: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}, AllowLAN: false}
	if s := GenNft(p); !strings.Contains(s, "ip daddr { 203.0.113.10 } accept") || strings.Contains(s, "192.168.0.0/16") {
		t.Error(s)
	}
	pfPlan := Plan{
		Servers:    append(p.Servers, netip.MustParsePrefix("2001:db8::1/128")),
		AllowLAN:   true,
		ExtraIfces: []string{"wg0"},
		Direct:     []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")},
		DirectFile: "/tmp/direct.txt",
	}
	pf := GenPf(pfPlan)
	for _, want := range []string{
		"pass quick on lo0 all no state",
		"pass out quick on utun23 all no state",
		"pass out quick on ipsec0 all no state",
		"pass out quick on ppp0 all no state",
		"pass out quick on tun0 all no state",
		"pass out quick on tap0 all no state",
		"pass out quick on wg0 all no state",
		"pass out quick inet to { 203.0.113.10 } no state",
		"pass out quick inet6 to { 2001:db8::1 } no state",
		"pass out quick to <vpnlock_direct> no state",
		"pass out quick inet proto udp from any port 68 to any port 67 no state",
		"pass out quick inet to 255.255.255.255 no state",
		"pass out quick inet6 to { " + strings.Join(alwaysV6, ", ") + " } no state",
		"pass out quick inet to { " + strings.Join(lanV4, ", ") + " } no state",
		"pass out quick inet6 to { " + strings.Join(lanV6, ", ") + " } no state",
	} {
		if !strings.Contains("\n"+pf, "\n"+want+"\n") {
			t.Errorf("pf: missing rule %q", want)
		}
	}
	for _, rule := range strings.Split(pf, "\n") {
		if strings.HasPrefix(rule, "pass ") && !strings.HasSuffix(rule, " no state") {
			t.Errorf("pf: stateful pass rule %q", rule)
		}
	}
	if !strings.HasSuffix(pf, "block return out quick all\n") {
		t.Error("pf: missing final block rule")
	}
	if s := GenWinOn(p); !strings.Contains(s, "'0.0.0.0-203.0.113.9','203.0.113.11-255.255.255.254'") {
		t.Error(s)
	}
}

func TestParseSubscription(t *testing.T) {
	vm := base64.StdEncoding.EncodeToString([]byte(`{"v":"2","add":"vm.example.com","port":"443"}`))
	ss := base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:pass@ss2.example.com:8388"))
	links := strings.Join([]string{
		"vless://uuid@de1.example.com:443?security=reality#DE",
		"trojan://pw@[2001:db8::5]:443#v6",
		"vmess://" + vm,
		"ss://YWVzLTI1Ni1nY206cGFzcw@ss1.example.com:8388#SS",
		"ss://" + ss + "#old",
		"hy2://pw@203.0.113.7:443?sni=x#HY",
		"tuic://u:p@tuic.example.com:443",
		"vless://uuid@127.0.0.1:1080#local",
		"garbage line",
	}, "\n")
	want := "2001:db8::5,203.0.113.7,de1.example.com,ss1.example.com,ss2.example.com,tuic.example.com,vm.example.com"
	for name, body := range map[string]string{
		"plain":  links,
		"base64": base64.StdEncoding.EncodeToString([]byte(links)),
	} {
		if got := strings.Join(parseSubscription([]byte(body)), ","); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
	clash := "proxies:\n  - {name: a, type: vless, server: nl.example.com, port: 443}\n  - name: b\n    server: 198.51.100.4\n"
	if got := strings.Join(parseSubscription([]byte(clash)), ","); got != "198.51.100.4,nl.example.com" {
		t.Errorf("clash: %s", got)
	}
	sb := `{"outbounds":[{"type":"vless","server":"sb.example.com","server_port":443},{"type":"direct"}]}`
	if got := strings.Join(parseSubscription([]byte(sb)), ","); got != "sb.example.com" {
		t.Errorf("sing-box: %s", got)
	}
}

func TestNormalizeEntry(t *testing.T) {
	ok := map[string]string{
		"1.2.3.4":                         "1.2.3.4",
		" 1.2.3.4:443 ":                   "1.2.3.4",
		"socks5://user:pass@5.6.7.8:1080": "5.6.7.8",
		"http://proxy.Example.com:3128/":  "proxy.example.com",
		"[2001:db8::1]:443":               "2001:db8::1",
		"10.1.2.3/16":                     "10.1.0.0/16",
		"vless://uuid@nl.provider.com:443?security=reality#NL": "nl.provider.com",
	}
	for in, want := range ok {
		got, err := normalizeEntry(in)
		if err != nil || got != want {
			t.Errorf("%q -> %q, %v (want %q)", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "привет", "1.2.3.4; rm -rf /", "$(id)", "localhost", "1.2.3", "300.1.1.1"} {
		if _, err := normalizeEntry(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestContainsToken(t *testing.T) {
	text := "ip daddr { 11.2.3.45, 203.0.113.10, 10.0.0.0/8 } accept"
	if containsToken(text, "1.2.3.4") || !containsToken(text, "203.0.113.10") || !containsToken(text, "10.0.0.0/8") || containsToken(text, "10.0.0.0") {
		t.Error("containsToken wrong")
	}
}

func TestWinRangesExcludeServer(t *testing.T) {
	p := Plan{Servers: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32"), netip.MustParsePrefix("198.51.100.0/24")}}
	var txt []string
	for _, r := range complement(p.allowedPrefixes(), true) {
		txt = append(txt, r.lo.String()+"-"+r.hi.String())
	}
	blocked := parseWinRanges(strings.Join(txt, "\n"))
	for _, s := range p.Servers {
		r := prefixRange(s)
		for _, b := range blocked {
			if !(r.hi.Less(b.lo) || b.hi.Less(r.lo)) {
				t.Errorf("%v blocked by %v-%v", s, b.lo, b.hi)
			}
		}
	}
	if !strings.Contains(GenNft(p), "198.51.100.0/24") {
		t.Error("subnet missing in nft")
	}
}

func TestDirectCountries(t *testing.T) {
	// Synthetic alternating hosts exercise Windows rule splitting without country data.
	d := []netip.Prefix{netip.MustParsePrefix("2001:db8::/48")}
	for i := 0; i < 6000; i++ {
		d = append(d, netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(i >> 7), byte(i << 1)}), 32))
	}
	p := Plan{Servers: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}, Direct: d, DirectFile: "/x/direct.txt"}
	nft := GenNft(p)
	if !strings.Contains(nft, "set direct4") || !strings.Contains(nft, "ip daddr @direct4 accept") || !strings.Contains(nft, "ip6 daddr @direct6 accept") {
		t.Error("nft: нет сетей стран")
	}
	if !strings.Contains(GenPf(p), `table <vpnlock_direct> persist file "/x/direct.txt"`) {
		t.Error("pf: нет таблицы")
	}
	win := GenWinOn(p)
	if n := strings.Count(win, "New-NetFirewallRule"); n < 5 {
		t.Errorf("windows: ожидаю разбивку на несколько правил, получил %d", n)
	}
	// проверка Windows-логики: сервер и сети стран не попадают в блок
	var txt []string
	for _, fam := range []bool{true, false} {
		for _, r := range complement(p.allowedPrefixes(), fam) {
			txt = append(txt, r.lo.String()+"-"+r.hi.String())
		}
	}
	if c := verifyDirect(strings.Join(txt, "\n"), d); goos() == "windows" && !c.OK {
		t.Error(c.Detail)
	}
}

func TestLinksAsEntries(t *testing.T) {
	vm := base64.StdEncoding.EncodeToString([]byte(`{"v":"2","add":"vm.example.com","port":"443"}`))
	cases := map[string]string{
		"vless://11111111-2222@nl.example.com:443?security=reality&alpn=h2,http/1.1&spx=%2F#NL@fast": "nl.example.com",
		"vmess://" + vm: "vm.example.com",
		"trojan://pass@[2001:db8::7]:443?sni=a.com#v6":       "2001:db8::7",
		"hy2://p@203.0.113.9:8443/?sni=x#HY":                 "203.0.113.9",
		"ss://YWVzLTI1Ni1nY206cGFzcw@ss.example.com:8388#SS": "ss.example.com",
	}
	for in, want := range cases {
		if got, err := normalizeEntry(in); err != nil || got != want {
			t.Errorf("%s -> %q %v, want %q", in, got, err, want)
		}
	}
	paste := "vless://u@a.example.com:443?alpn=h2,http/1.1#A\nvless://u@b.example.com:443#B, 1.2.3.4,5.6.7.8"
	if got := strings.Join(splitList(paste), " | "); got != "vless://u@a.example.com:443?alpn=h2,http/1.1#A | vless://u@b.example.com:443#B | 1.2.3.4 | 5.6.7.8" {
		t.Errorf("split: %s", got)
	}
}

func TestHostsListFormats(t *testing.T) {
	plain := "# N VPN — адреса входов\nrelay1.example.com\n203.0.113.5\n198.51.100.0/24\n"
	if got := strings.Join(parseSubscription([]byte(plain)), ","); got != "198.51.100.0/24,203.0.113.5,relay1.example.com" {
		t.Errorf("plain: %s", got)
	}
	js := `{"hosts":["relay1.example.com","cdn.example.net:443","2001:db8::9"]}`
	if got := strings.Join(parseSubscription([]byte(js)), ","); got != "2001:db8::9,cdn.example.net,relay1.example.com" {
		t.Errorf("json: %s", got)
	}
}
