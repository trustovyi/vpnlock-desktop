package main

import (
	_ "embed"
	"net/netip"
	"strings"
)

//go:embed shared-cdn.txt
var sharedRanges string
var cdnPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range strings.Fields(sharedRanges) {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

func safeResolvedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range cdnPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
