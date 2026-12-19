package main

import (
	"net/netip"
	"regexp"
	"strings"
	"testing"
)

// Все адреса в тестах вымышленные: только 192.0.2.x и 2001:db8::.

func testPrefixes(t *testing.T, ss ...string) []netip.Prefix {
	t.Helper()
	out := make([]netip.Prefix, 0, len(ss))
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func testWinPlan(t *testing.T, allowLAN bool) Plan {
	t.Helper()
	return Plan{
		Servers: testPrefixes(t,
			"192.0.2.10/32",
			"192.0.2.160/28",
			"2001:db8::10/128",
			"2001:db8:abcd::/48",
		),
		Direct: testPrefixes(t,
			"192.0.2.64/26",
			"192.0.2.200/32",
			"2001:db8:100::/48",
		),
		AllowLAN:   allowLAN,
		ExtraIfces: []string{"'; Remove-Item -Recurse C:\\; '"},
		DirectFile: "'; Write-Error pwned; '",
	}
}

func containsPrefix(all []netip.Prefix, p netip.Prefix) bool {
	want := p.Masked()
	for _, x := range all {
		if x.Masked() == want {
			return true
		}
	}
	return false
}

func rangesOverlapPrefix(rs []ipRange, p netip.Prefix) bool {
	r := prefixRange(p)
	for _, x := range rs {
		if !(r.hi.Less(x.lo) || x.hi.Less(r.lo)) {
			return true
		}
	}
	return false
}

func addrInRanges(rs []ipRange, a string) bool {
	x := netip.MustParseAddr(a)
	for _, r := range rs {
		if !x.Less(r.lo) && !r.hi.Less(x) {
			return true
		}
	}
	return false
}

func TestWindowsPlanAllowedPrefixes(t *testing.T) {
	p := testWinPlan(t, false)
	allowed := p.allowedPrefixes()

	for _, want := range append(append([]netip.Prefix{}, p.Servers...), p.Direct...) {
		if !containsPrefix(allowed, want) {
			t.Errorf("allowedPrefixes не содержит %s", want)
		}
	}
	for _, s := range append(append([]string{}, alwaysV4...), alwaysV6...) {
		if !containsPrefix(allowed, netip.MustParsePrefix(s)) {
			t.Errorf("allowedPrefixes не содержит обязательный %s", s)
		}
	}
	always := append(append([]string{}, alwaysV4...), alwaysV6...)
	for _, s := range append(append([]string{}, lanV4...), lanV6...) {
		if containsPrefix(allowed, netip.MustParsePrefix(s)) && !containsPrefix(testPrefixes(t, always...), netip.MustParsePrefix(s)) {
			t.Errorf("без AllowLAN в allowedPrefixes попал %s", s)
		}
	}

	p.AllowLAN = true
	allowed = p.allowedPrefixes()
	for _, s := range append(append([]string{}, lanV4...), lanV6...) {
		if !containsPrefix(allowed, netip.MustParsePrefix(s)) {
			t.Errorf("с AllowLAN в allowedPrefixes нет %s", s)
		}
	}
}

func TestWindowsComplementExactV4AndCoverage(t *testing.T) {
	p := Plan{
		Servers: testPrefixes(t, "192.0.2.10/32"),
		Direct:  testPrefixes(t, "192.0.2.128/26"),
	}
	allowed := p.allowedPrefixes()
	rs := complement(allowed, true)

	// 192.0.2.10 и 192.0.2.128/26 (192.0.2.128-191) и бродкаст исключены.
	// Всё остальное IPv4 — три диапазона без дыр и наложений.
	want := []ipRange{
		{netip.MustParseAddr("0.0.0.0"), netip.MustParseAddr("192.0.2.9")},
		{netip.MustParseAddr("192.0.2.11"), netip.MustParseAddr("192.0.2.127")},
		{netip.MustParseAddr("192.0.2.192"), netip.MustParseAddr("255.255.255.254")},
	}
	if len(rs) != len(want) {
		t.Fatalf("получено %d диапазонов, ожидалось %d: %+v", len(rs), len(want), rs)
	}
	for i := range want {
		if rs[i] != want[i] {
			t.Errorf("диапазон %d = %+v, ожидался %+v", i, rs[i], want[i])
		}
	}

	for _, x := range []string{"192.0.2.10", "192.0.2.128", "192.0.2.191", "255.255.255.255"} {
		if addrInRanges(rs, x) {
			t.Errorf("разрешённый адрес %s попал в блокируемые диапазоны", x)
		}
	}
	for _, x := range []string{"192.0.2.9", "192.0.2.11", "192.0.2.127", "192.0.2.192"} {
		if !addrInRanges(rs, x) {
			t.Errorf("адрес %s вне allow не попал в блокируемые диапазоны", x)
		}
	}

	// Для плана с IPv6 и LAN проверяем, что allow не пересекается с блоком,
	// а адреса вне allow — блокируются.
	p2 := testWinPlan(t, true)
	allowed2 := p2.allowedPrefixes()
	v4 := complement(allowed2, true)
	v6 := complement(allowed2, false)
	for _, pref := range allowed2 {
		if pref.Addr().Is4() {
			if rangesOverlapPrefix(v4, pref) {
				t.Errorf("IPv4 allow %s пересекается с блокировкой", pref)
			}
		} else if rangesOverlapPrefix(v6, pref) {
			t.Errorf("IPv6 allow %s пересекается с блокировкой", pref)
		}
	}
	for _, x := range []string{"192.0.2.10", "192.0.2.100", "192.0.2.200"} {
		if addrInRanges(v4, x) {
			t.Errorf("IPv4 allow %s заблокирован", x)
		}
	}
	for _, x := range []string{"192.0.2.9", "192.0.2.201", "192.0.2.254"} {
		if !addrInRanges(v4, x) {
			t.Errorf("IPv4 %s вне allow не заблокирован", x)
		}
	}
	linkLocal := netip.MustParsePrefix(alwaysV6[0]).Addr().Next().String()
	for _, x := range []string{"2001:db8::10", "2001:db8:abcd::1", "2001:db8:100::1", linkLocal} {
		if addrInRanges(v6, x) {
			t.Errorf("IPv6 allow %s заблокирован", x)
		}
	}
	for _, x := range []string{"2001:db8::11", "2001:db8:200::1", "2001:db8:ffff::1"} {
		if !addrInRanges(v6, x) {
			t.Errorf("IPv6 %s вне allow не заблокирован", x)
		}
	}
	// Без LAN приватные сети тоже должны блокироваться.
	p3 := testWinPlan(t, false)
	v4noLAN := complement(p3.allowedPrefixes(), true)
	lanAddr := netip.MustParsePrefix(lanV4[0]).Addr().Next().String()
	if !addrInRanges(v4noLAN, lanAddr) {
		t.Errorf("без AllowLAN адрес %s не заблокирован", lanAddr)
	}
}

type scriptRange struct {
	family string
	lo, hi netip.Addr
	raw    string
}

var remoteAddressRe = regexp.MustCompile(`-RemoteAddress @\(([^)]*)\)`)
var quotedRe = regexp.MustCompile(`'([^']*)'`)

func parseScriptRanges(t *testing.T, script string) []scriptRange {
	t.Helper()
	lines := strings.Split(script, "\n")
	var out []scriptRange
	for _, line := range lines {
		if !strings.Contains(line, "New-NetFirewallRule") {
			continue
		}
		m := remoteAddressRe.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("New-NetFirewallRule без -RemoteAddress: %s", line)
		}
		family := "IPv4"
		if strings.Contains(line, " block IPv6 ") {
			family = "IPv6"
		}
		for _, q := range quotedRe.FindAllStringSubmatch(m[1], -1) {
			raw := q[1]
			loS, hiS, ok := strings.Cut(raw, "-")
			if !ok {
				loS, hiS = raw, raw
			}
			lo, err := netip.ParseAddr(loS)
			if err != nil {
				t.Fatalf("плохой адрес %q в %q: %v", loS, raw, err)
			}
			hi, err := netip.ParseAddr(hiS)
			if err != nil {
				t.Fatalf("плохой адрес %q в %q: %v", hiS, raw, err)
			}
			out = append(out, scriptRange{family: family, lo: lo, hi: hi, raw: raw})
		}
	}
	return out
}

func TestWindowsGenOnScriptRules(t *testing.T) {
	p := testWinPlan(t, false)
	script := GenWinOn(p)

	for _, want := range []string{
		"$ErrorActionPreference = 'Stop'",
		"Get-NetFirewallProfile",
		"Get-NetAdapter -Physical",
		"-Direction Outbound",
		"-Action Block",
		"-Group 'VPNLock'",
		"-InterfaceAlias $phys",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("в скрипте нет %q", want)
		}
	}
	if strings.Contains(script, "Remove-Item") || strings.Contains(script, "pwned") {
		t.Error("посторонние строки из Plan попали в PowerShell-скрипт")
	}

	remove := strings.Index(script, "Get-NetFirewallRule -Group 'VPNLock' -ErrorAction SilentlyContinue | Remove-NetFirewallRule")
	create := strings.Index(script, "New-NetFirewallRule")
	adapters := strings.Index(script, "Get-NetAdapter -Physical")
	if remove < 0 || create < 0 || adapters < 0 {
		t.Fatalf("не найдены ключевые шаги скрипта: remove=%d adapters=%d create=%d", remove, adapters, create)
	}
	if !(adapters < remove) {
		t.Error("проверка физических адаптеров должна идти до удаления старых правил")
	}
	if !(remove < create) {
		t.Error("старые правила VPNLock должны удаляться до создания новых")
	}
	if strings.Count(script, "Remove-NetFirewallRule") != 1 {
		t.Errorf("Remove-NetFirewallRule должен встречаться один раз, встретился %d", strings.Count(script, "Remove-NetFirewallRule"))
	}

	rs := parseScriptRanges(t, script)
	if len(rs) == 0 {
		t.Fatal("в скрипте нет диапазонов RemoteAddress")
	}
	families := map[string]int{}
	seen := map[string]bool{}
	displayNames := map[string]bool{}
	for _, r := range rs {
		families[r.family]++
		if r.family == "IPv4" && (!r.lo.Is4() || !r.hi.Is4()) {
			t.Errorf("в IPv4-правиле не IPv4 диапазон: %s", r.raw)
		}
		if r.family == "IPv6" && (r.lo.Is4() || r.hi.Is4()) {
			t.Errorf("в IPv6-правиле не IPv6 диапазон: %s", r.raw)
		}
		if r.hi.Less(r.lo) {
			t.Errorf("перевёрнутый диапазон: %s", r.raw)
		}
		if seen[r.family+"|"+r.raw] {
			t.Errorf("дубликат диапазона: %s %s", r.family, r.raw)
		}
		seen[r.family+"|"+r.raw] = true
	}
	if families["IPv4"] == 0 || families["IPv6"] == 0 {
		t.Errorf("должны быть правила и для IPv4, и для IPv6: %v", families)
	}
	for _, line := range strings.Split(script, "\n") {
		if !strings.Contains(line, "New-NetFirewallRule") {
			continue
		}
		m := regexp.MustCompile(`-DisplayName '([^']*)'`).FindStringSubmatch(line)
		if m == nil {
			t.Errorf("у правила нет DisplayName: %s", line)
			continue
		}
		if displayNames[m[1]] {
			t.Errorf("повторяющееся DisplayName: %s", m[1])
		}
		displayNames[m[1]] = true
		if strings.Contains(line, "-Action Allow") {
			t.Errorf("в on-скрипте не должно быть Allow-правил: %s", line)
		}
	}

	// Проверяем, что в RemoteAddress попал именно complement(allowed), без allow-адресов.
	allowed := p.allowedPrefixes()
	var v4rs, v6rs []ipRange
	for _, r := range rs {
		ir := ipRange{r.lo, r.hi}
		if r.lo.Is4() {
			v4rs = append(v4rs, ir)
		} else {
			v6rs = append(v6rs, ir)
		}
	}
	for _, pref := range allowed {
		if pref.Addr().Is4() {
			if rangesOverlapPrefix(v4rs, pref) {
				t.Errorf("IPv4 allow %s попал в RemoteAddress", pref)
			}
		} else if rangesOverlapPrefix(v6rs, pref) {
			t.Errorf("IPv6 allow %s попал в RemoteAddress", pref)
		}
	}
	// Адреса вне allow должны блокироваться.
	for _, x := range []string{"192.0.2.9", "192.0.2.128", "192.0.2.176", "192.0.2.201", "192.0.2.254"} {
		if !addrInRanges(v4rs, x) {
			t.Errorf("IPv4 %s вне allow отсутствует в блокирующих диапазонах", x)
		}
	}
	for _, x := range []string{"2001:db8::11", "2001:db8:200::1", "2001:db8:ffff::1"} {
		if !addrInRanges(v6rs, x) {
			t.Errorf("IPv6 %s вне allow отсутствует в блокирующих диапазонах", x)
		}
	}

	// Скрипт детерминирован: повторная генерация не добавляет дублей.
	if second := GenWinOn(p); second != script {
		t.Error("повторная генерация GenWinOn дала другой скрипт")
	}
}

func TestWindowsGenOnAllowLAN(t *testing.T) {
	without := parseScriptRanges(t, GenWinOn(testWinPlan(t, false)))
	with := parseScriptRanges(t, GenWinOn(testWinPlan(t, true)))
	if !containsPrefix(testWinPlan(t, true).allowedPrefixes(), netip.MustParsePrefix(lanV4[0])) {
		t.Fatal("тестовый план с AllowLAN не содержит LAN-сеть")
	}
	// Без AllowLAN LAN-адреса блокируются, с AllowLAN — вырезаны из блока.
	var lanSamples []string
	for _, s := range lanV4 {
		lanSamples = append(lanSamples, netip.MustParsePrefix(s).Addr().Next().String())
	}
	for _, x := range lanSamples {
		var rsNoLAN, rsLAN []ipRange
		for _, r := range without {
			if r.lo.Is4() {
				rsNoLAN = append(rsNoLAN, ipRange{r.lo, r.hi})
			}
		}
		for _, r := range with {
			if r.lo.Is4() {
				rsLAN = append(rsLAN, ipRange{r.lo, r.hi})
			}
		}
		if !addrInRanges(rsNoLAN, x) {
			t.Errorf("без AllowLAN %s должен блокироваться", x)
		}
		if addrInRanges(rsLAN, x) {
			t.Errorf("с AllowLAN %s не должен блокироваться", x)
		}
	}
	// IPv6 link-local/multicast разрешены и без AllowLAN, а ULA fc00::/7 — только с ним.
	var v6NoLAN, v6LAN []ipRange
	for _, r := range without {
		if !r.lo.Is4() {
			v6NoLAN = append(v6NoLAN, ipRange{r.lo, r.hi})
		}
	}
	for _, r := range with {
		if !r.lo.Is4() {
			v6LAN = append(v6LAN, ipRange{r.lo, r.hi})
		}
	}
	linkLocal := netip.MustParsePrefix(alwaysV6[0]).Addr().Next().String()
	if addrInRanges(v6NoLAN, linkLocal) || addrInRanges(v6LAN, linkLocal) {
		t.Errorf("%s не должен блокироваться", linkLocal)
	}
	var ulaSample string
	for _, s := range lanV6 {
		p := netip.MustParsePrefix(s)
		if p.Addr().Is6() && !p.Addr().IsLinkLocalUnicast() {
			ulaSample = p.Addr().Next().String()
			break
		}
	}
	if ulaSample == "" {
		t.Fatal("в lanV6 не найдена ULA-сеть")
	}
	if !addrInRanges(v6NoLAN, ulaSample) {
		t.Errorf("без AllowLAN %s должен блокироваться", ulaSample)
	}
	if addrInRanges(v6LAN, ulaSample) {
		t.Errorf("с AllowLAN %s не должен блокироваться", ulaSample)
	}
}

func TestWindowsGenOffAndActive(t *testing.T) {
	off := GenWinOff()
	if !strings.Contains(off, "Get-NetFirewallRule -Group 'VPNLock'") ||
		!strings.Contains(off, "Remove-NetFirewallRule") ||
		!strings.Contains(off, "-ErrorAction SilentlyContinue") {
		t.Errorf("GenWinOff не удаляет все правила группы VPNLock: %q", off)
	}
	if strings.Contains(off, "New-NetFirewallRule") || strings.Contains(off, "-Action Allow") {
		t.Errorf("GenWinOff не должен создавать правила: %q", off)
	}
	if strings.Count(off, "Remove-NetFirewallRule") != 1 {
		t.Errorf("GenWinOff должен выполнять одно удаление: %q", off)
	}

	active := GenWinActive()
	if !strings.Contains(active, "Get-NetFirewallRule -Group 'VPNLock'") || !strings.Contains(active, "exit 1") {
		t.Errorf("GenWinActive некорректна: %q", active)
	}
}

func TestWindowsVerifyDirectChecksAllPrefixes(t *testing.T) {
	direct := testPrefixes(t,
		"192.0.2.0/28",
		"192.0.2.16/28",
		"192.0.2.32/28",
		"192.0.2.48/28",
	)
	// Блокируем именно вторую сеть (не первую, не среднюю по индексу и не последнюю).
	bad := "192.0.2.16-192.0.2.31\n"
	c := verifyDirectWindows(bad, direct)
	if c.OK {
		t.Fatal("verifyDirectWindows не заметил заблокированную сеть 192.0.2.16/28")
	}
	if !strings.Contains(c.Detail, "192.0.2.16/28") {
		t.Errorf("неожиданная деталь ошибки: %q", c.Detail)
	}

	// Сгенерированный скрипт on не должен блокировать direct-сети.
	p := testWinPlan(t, false)
	var lines []string
	for _, r := range parseScriptRanges(t, GenWinOn(p)) {
		raw := r.raw
		if !strings.Contains(raw, "-") {
			raw = raw + "-" + raw
		}
		lines = append(lines, raw)
	}
	if c := verifyDirectWindows(strings.Join(lines, "\n"), p.Direct); !c.OK {
		t.Fatalf("verifyDirectWindows забраковал корректный скрипт: %s", c.Detail)
	}
}

func TestWindowsParseWinRangesIPv4IPv6(t *testing.T) {
	text := "192.0.2.0-192.0.2.9\n2001:db8::1-2001:db8::ff\n" // документационные диапазоны RFC 5737/3849
	rs := parseWinRanges(text)
	if len(rs) != 2 {
		t.Fatalf("ожидалось 2 диапазона, получено %d: %+v", len(rs), rs)
	}
	if rs[0].lo != netip.MustParseAddr("192.0.2.0") || rs[0].hi != netip.MustParseAddr("192.0.2.9") {
		t.Errorf("неверный IPv4-диапазон: %+v", rs[0])
	}
	if rs[1].lo != netip.MustParseAddr("2001:db8::1") || rs[1].hi != netip.MustParseAddr("2001:db8::ff") {
		t.Errorf("неверный IPv6-диапазон: %+v", rs[1])
	}
}
