package license

import (
	"net/netip"
	"slices"
	"testing"
)

func TestSharedCDNNeverAutoAllowed(t *testing.T) {
	client := Client{dedicated: map[netip.Addr]bool{}}
	for _, raw := range []string{"104.16.1.1", "2606:4700::1", "::ffff:104.16.1.1", "151.101.1.1", "192.0.2.10", "192.0.2.11"} {
		ip := netip.MustParseAddr(raw).Unmap()
		if raw != "192.0.2.11" {
			client.dedicated[ip] = true
		}
		if got, want := client.allowEndpoint(ip), raw == "192.0.2.10"; got != want {
			t.Errorf("auto allow %s = %t, want %t", raw, got, want)
		}
	}
	if got := FilterServerAllow([]string{"8.47.69.0", "104.16.0.0/16", "2606:4700::1", "192.0.2.10"}); !slices.Equal(got, []string{"192.0.2.10"}) {
		t.Errorf("unexpected server allowlist: %v", got)
	}
}
