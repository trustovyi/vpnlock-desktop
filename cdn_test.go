package main

import (
	"net/netip"
	"os"
	"testing"
)

func TestSharedDNS(t *testing.T) {
	raw, e := os.ReadFile("gui/license/shared-cdn.txt")
	if e != nil || string(raw) != sharedRanges {
		t.Fatal("core and GUI lists differ")
	}
	for _, ip := range []string{"::ffff:8.47.69.0", "104.16.0.5", "2606:4700::1", "127.0.0.1"} {
		if safeResolvedIP(netip.MustParseAddr(ip)) {
			t.Fatal("unsafe DNS result")
		}
	}
	if !safeResolvedIP(netip.MustParseAddr("188.72.112.1")) {
		t.Fatal("LTE blocked")
	}
}
