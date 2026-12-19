package main

import (
	"net/netip"
	"sort"
)

// Plan — всё, что нужно генераторам правил.
type Plan struct {
	GeoVersion string
	Servers    []netip.Prefix // IP/подсети VPN- и прокси-серверов: к ним можно ходить через обычную сеть
	AllowLAN   bool           // разрешить локальную сеть (роутер, принтер, NAS)
	ExtraIfces []string       // доп. имена/шаблоны VPN-интерфейсов (Linux/macOS)
	Direct     []netip.Prefix // сети стран «напрямую» (Россия и т.д.)
	DirectFile string         // macOS: файл с этими сетями для таблицы pf
}

func (p Plan) v4() []netip.Prefix { return filter(p.Servers, true) }
func (p Plan) v6() []netip.Prefix { return filter(p.Servers, false) }

func filter(a []netip.Prefix, v4 bool) []netip.Prefix {
	var out []netip.Prefix
	for _, x := range a {
		if x.Addr().Is4() == v4 {
			out = append(out, x)
		}
	}
	return out
}

// fmtPrefix: одиночный адрес — без /32, подсеть — как есть (так их печатают nft и pf).
func fmtPrefix(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.Masked().String()
}

func singlePrefix(a netip.Addr) netip.Prefix {
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen())
}

var (
	lanV4 = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "224.0.0.0/4"}
	lanV6 = []string{"fe80::/10", "fc00::/7", "ff00::/8"}
	// broadcast нужен для DHCP всегда, иначе можно потерять IP в локалке
	alwaysV4 = []string{"255.255.255.255/32"}
	// IPv6 link-local и multicast в пределах сегмента: без них не работает поиск соседей (NDP),
	// и IPv6 не работает вообще — даже до VPN-сервера. В интернет через них ничего не уходит.
	alwaysV6 = []string{"fe80::/10", "ff02::/16"}
)

// Шаблоны имён туннельных интерфейсов разных VPN-клиентов.
var linuxIfacePatterns = []string{
	"tun*", "tap*", "wg*", "ppp*", "ipsec*", "nord*", "proton*", "amn*",
	"sing*", "clash*", "mihomo*", "Meta*", "utun*", "xray*", "hiddify*",
}

// ---------- работа с диапазонами (для Windows, где нужен «блок всего, кроме») ----------

type ipRange struct{ lo, hi netip.Addr }

func prefixRange(p netip.Prefix) ipRange {
	p = p.Masked()
	lo := p.Addr()
	b := lo.As16()
	n := 128
	off := 0
	if lo.Is4() {
		n, off = 32, 12
	}
	for i := p.Bits(); i < n; i++ {
		b[off+i/8] |= 1 << (7 - uint(i%8))
	}
	hi := netip.AddrFrom16(b)
	if lo.Is4() {
		hi = hi.Unmap()
	}
	return ipRange{lo, hi}
}

// complement возвращает все адреса семейства, НЕ попадающие в allowed.
func complement(allowed []netip.Prefix, v4 bool) []ipRange {
	var uni ipRange
	if v4 {
		uni = prefixRange(netip.MustParsePrefix("0.0.0.0/0"))
	} else {
		uni = prefixRange(netip.MustParsePrefix("::/0"))
	}
	var rs []ipRange
	for _, p := range allowed {
		if p.Addr().Is4() == v4 {
			rs = append(rs, prefixRange(p))
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].lo.Less(rs[j].lo) })
	var out []ipRange
	cur := uni.lo
	done := false
	for _, r := range rs {
		if done {
			break
		}
		if cur.Less(r.lo) {
			out = append(out, ipRange{cur, r.lo.Prev()})
		}
		if !r.hi.Less(cur) {
			if r.hi == uni.hi {
				done = true
			} else {
				cur = r.hi.Next()
			}
		}
	}
	if !done {
		out = append(out, ipRange{cur, uni.hi})
	}
	return out
}

func (p Plan) allowedPrefixes() []netip.Prefix {
	var out []netip.Prefix
	out = append(out, p.Servers...)
	out = append(out, p.Direct...)
	add := func(list []string) {
		for _, c := range list {
			out = append(out, netip.MustParsePrefix(c))
		}
	}
	add(alwaysV4)
	add(alwaysV6)
	if p.AllowLAN {
		add(lanV4)
		add(lanV6)
	}
	return out
}
