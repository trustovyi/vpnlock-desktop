package main

import (
	"net/netip"
	"testing"
)

func TestPFOptimizedAllowTable(t *testing.T) {
	rules := "pass out quick inet from any to <__automatic_test_0> no state\n" +
		"pass out quick inet6 from any to 2001:0db8:0:0:0:0:0:10/128 no state\n" +
		"pass out quick from any to <vpnlock_direct> no state\n" +
		"block return out quick from any to 192.0.2.99"
	allowed, err := pfAllowedPrefixes(rules, func(table string) (string, error) {
		if table != "__automatic_test_0" {
			t.Fatalf("wrong table queried: %s", table)
		}
		return "  192.0.2.10\n  198.51.100.0/24\n", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for prefix, want := range map[string]bool{
		"192.0.2.10/32": true, "192.0.2.99/32": false, "198.51.100.42/32": true,
		"198.51.100.0/23": false, "2001:db8::10/128": true,
	} {
		if got := prefixAllowed(netip.MustParsePrefix(prefix), allowed); got != want {
			t.Errorf("%s: allowed = %t, want %t", prefix, got, want)
		}
	}
}
