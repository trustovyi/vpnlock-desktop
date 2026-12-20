package main

import (
	"net/netip"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yourname/vpnlock/geoip"
)

var countryNames = map[string]string{"ru": "Россия", "by": "Беларусь", "kz": "Казахстан"}

func countryName(cc string) string {
	if n, ok := countryNames[cc]; ok {
		return n
	}
	return strings.ToUpper(cc)
}

func validCountry(cc string) bool {
	_, ok := countryNames[cc]
	return ok
}

func geoDir() string { return filepath.Join(configDir(), "geo") }

func geoFile() string { return filepath.Join(geoDir(), "countries.json") }

func importGeo(path string) error {
	b, err := geoip.Load(path, geoip.Key())
	if err != nil {
		return err
	}
	if err := ensureStatusDir(configDir()); err != nil {
		return err
	}
	return b.Save(geoFile(), geoip.Key())
}

// mergePrefixes убирает дубли и вложенные сети (меньше правил — быстрее файрвол).
func mergePrefixes(ps []netip.Prefix) []netip.Prefix {
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Addr() != ps[j].Addr() {
			return ps[i].Addr().Less(ps[j].Addr())
		}
		return ps[i].Bits() < ps[j].Bits()
	})
	var out []netip.Prefix
	for _, p := range ps {
		if n := len(out); n > 0 && out[n-1].Contains(p.Addr()) && out[n-1].Bits() <= p.Bits() {
			continue
		}
		out = append(out, p)
	}
	return out
}

func loadDirect(ccs []string) ([]netip.Prefix, error) {
	ps, _, err := readDirect(ccs)
	return ps, err
}
func readDirect(ccs []string) ([]netip.Prefix, string, error) {
	if len(ccs) == 0 {
		return nil, "", nil
	}
	b, lists, err := geoip.Read(geoFile(), geoip.Key())
	if err != nil {
		return nil, "", err
	}
	var all []netip.Prefix
	for _, cc := range ccs {
		if len(lists[cc]) == 0 {
			return nil, "", geoip.ErrMissing
		}
		all = append(all, lists[cc]...)
	}
	return mergePrefixes(all), b.Version, nil
}
