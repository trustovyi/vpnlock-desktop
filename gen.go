package main

import (
	"fmt"
	"net/netip"
	"strings"
)

const nftTable = "vpnlock"

func join(a []netip.Prefix) string {
	s := make([]string, len(a))
	for i, x := range a {
		s[i] = fmtPrefix(x)
	}
	return strings.Join(s, ", ")
}

// ---------------- Linux: nftables ----------------

// GenNft — атомарный скрипт для `nft -f -`: удаляет старую таблицу и создаёт новую.
func GenNft(p Plan) string {
	var b strings.Builder
	// трюк: создать пустую таблицу и удалить — чтобы delete не падал, если таблицы нет
	fmt.Fprintf(&b, "table inet %s\ndelete table inet %s\n", nftTable, nftTable)
	fmt.Fprintf(&b, "table inet %s {\n", nftTable)
	for _, fam := range []struct {
		name, typ string
		v4        bool
	}{{"direct4", "ipv4_addr", true}, {"direct6", "ipv6_addr", false}} {
		if d := filter(p.Direct, fam.v4); len(d) > 0 {
			fmt.Fprintf(&b, "  set %s {\n    type %s; flags interval; auto-merge;\n    elements = { %s }\n  }\n", fam.name, fam.typ, join(d))
		}
	}
	b.WriteString("  chain output {\n")
	b.WriteString("    type filter hook output priority -10; policy accept;\n")
	b.WriteString("    oifname \"lo\" accept\n")
	for _, pat := range append(append([]string{}, linuxIfacePatterns...), p.ExtraIfces...) {
		fmt.Fprintf(&b, "    oifname %q accept\n", pat)
	}
	if v := p.v4(); len(v) > 0 {
		fmt.Fprintf(&b, "    ip daddr { %s } accept\n", join(v))
	}
	if v := p.v6(); len(v) > 0 {
		fmt.Fprintf(&b, "    ip6 daddr { %s } accept\n", join(v))
	}
	if len(filter(p.Direct, true)) > 0 {
		b.WriteString("    ip daddr @direct4 accept\n")
	}
	if len(filter(p.Direct, false)) > 0 {
		b.WriteString("    ip6 daddr @direct6 accept\n")
	}
	b.WriteString("    udp sport 68 udp dport 67 accept\n")
	b.WriteString("    ip daddr 255.255.255.255 accept\n")
	fmt.Fprintf(&b, "    ip6 daddr { %s } accept\n", strings.Join(alwaysV6, ", "))
	if p.AllowLAN {
		fmt.Fprintf(&b, "    ip daddr { %s } accept\n", strings.Join(lanV4, ", "))
		fmt.Fprintf(&b, "    ip6 daddr { %s } accept\n", strings.Join(lanV6, ", "))
	}
	b.WriteString("    counter reject with icmpx type admin-prohibited\n")
	b.WriteString("  }\n}\n")
	return b.String()
}

func GenNftOff() string {
	return fmt.Sprintf("table inet %s\ndelete table inet %s\n", nftTable, nftTable)
}

// ---------------- macOS: pf (anchor com.apple/vpnlock) ----------------

const pfAnchor = "com.apple/vpnlock"

func macIfaces(extra []string) []string {
	var out []string
	add := func(prefix string, n int) {
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf("%s%d", prefix, i))
		}
	}
	add("utun", 24)
	add("ipsec", 8)
	add("ppp", 4)
	add("tun", 8)
	add("tap", 8)
	return append(out, extra...)
}

const pfDirectTable = "vpnlock_direct"

func GenPf(p Plan) string {
	var b strings.Builder
	if len(p.Direct) > 0 {
		fmt.Fprintf(&b, "table <%s> persist file %q\n", pfDirectTable, p.DirectFile)
	}
	// Loopback needs to pass in both directions without relying on PF state.
	b.WriteString("pass quick on lo0 all no state\n")
	for _, i := range macIfaces(p.ExtraIfces) {
		fmt.Fprintf(&b, "pass out quick on %s all no state\n", i)
	}
	if v := p.v4(); len(v) > 0 {
		fmt.Fprintf(&b, "pass out quick inet to { %s } no state\n", join(v))
	}
	if v := p.v6(); len(v) > 0 {
		fmt.Fprintf(&b, "pass out quick inet6 to { %s } no state\n", join(v))
	}
	if len(p.Direct) > 0 {
		fmt.Fprintf(&b, "pass out quick to <%s> no state\n", pfDirectTable)
	}
	b.WriteString("pass out quick inet proto udp from any port 68 to any port 67 no state\n")
	b.WriteString("pass out quick inet to 255.255.255.255 no state\n")
	fmt.Fprintf(&b, "pass out quick inet6 to { %s } no state\n", strings.Join(alwaysV6, ", "))
	if p.AllowLAN {
		fmt.Fprintf(&b, "pass out quick inet to { %s } no state\n", strings.Join(lanV4, ", "))
		fmt.Fprintf(&b, "pass out quick inet6 to { %s } no state\n", strings.Join(lanV6, ", "))
	}
	b.WriteString("block return out quick all\n")
	return b.String()
}

// ---------------- Windows: Брандмауэр Windows ----------------
// Блокирующие правила в Windows сильнее разрешающих, поэтому делаем
// «запретить на физических адаптерах всё, КРОМЕ сервера VPN и локалки».
// Туннельные адаптеры (WireGuard/Wintun/TAP) не физические — через них трафик идёт.

const winGroup = "VPNLock"

func fmtRanges(rs []ipRange) string {
	s := make([]string, len(rs))
	for i, r := range rs {
		if r.lo == r.hi {
			s[i] = "'" + r.lo.String() + "'"
		} else {
			s[i] = "'" + r.lo.String() + "-" + r.hi.String() + "'"
		}
	}
	return strings.Join(s, ",")
}

func GenWinOn(p Plan) string {
	allowed := p.allowedPrefixes()
	v4 := complement(allowed, true)
	v6 := complement(allowed, false)
	var b strings.Builder
	b.WriteString("$ErrorActionPreference = 'Stop'\n")
	b.WriteString("$off = Get-NetFirewallProfile | Where-Object { -not $_.Enabled } | ForEach-Object { $_.Name }\n")
	b.WriteString("if ($off) { Write-Error (\"Брандмауэр Windows выключен для профилей: \" + ($off -join ', ') + \". Включите его.\") }\n")
	b.WriteString("$phys = @(Get-NetAdapter -Physical | ForEach-Object { $_.Name })\n")
	b.WriteString("if ($phys.Count -eq 0) { Write-Error 'Не найдено физических сетевых адаптеров' }\n")
	fmt.Fprintf(&b, "Get-NetFirewallRule -Group '%s' -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n", winGroup)
	// по 1000 диапазонов на правило — у брандмауэра Windows есть предел на размер одного правила
	for _, fam := range []struct {
		name string
		rs   []ipRange
	}{{"IPv4", v4}, {"IPv6", v6}} {
		for i := 0; i < len(fam.rs); i += 1000 {
			j := i + 1000
			if j > len(fam.rs) {
				j = len(fam.rs)
			}
			fmt.Fprintf(&b, "New-NetFirewallRule -DisplayName 'VPNLock: block %s outside VPN #%d' -Group '%s' -Direction Outbound -Action Block -InterfaceAlias $phys -RemoteAddress @(%s) | Out-Null\n", fam.name, i/1000+1, winGroup, fmtRanges(fam.rs[i:j]))
		}
	}
	return b.String()
}

func GenWinOff() string {
	return fmt.Sprintf("Get-NetFirewallRule -Group '%s' -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n", winGroup)
}

func GenWinActive() string {
	return fmt.Sprintf("if (Get-NetFirewallRule -Group '%s' -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }\n", winGroup)
}
