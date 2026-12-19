package main

import (
	"slices"
	"testing"

	"github.com/yourname/vpnlock/gui/license"
)

func TestPendingSettings(t *testing.T) {
	st := Status{Updated: "current", Active: true, AllowLAN: true,
		Direct: []string{"ru"}, Servers: []string{"192.0.2.11", "192.0.2.10"}, LastError: "old error"}
	view := license.View{Account: license.Account{Status: license.Active},
		Settings: license.Settings{AllowLAN: true, Direct: []string{"ru"}, Allow: []string{"192.0.2.10", "192.0.2.11"}}}
	if args := pendingArgs(view, st, true); len(args) != 0 {
		t.Fatalf("unchanged settings with a previous error must not be reapplied: %v", args)
	}
	view.EndpointIPs = []string{"192.0.2.12"}
	if args := pendingArgs(view, st, true); !slices.Contains(args, "192.0.2.10,192.0.2.11,192.0.2.12") {
		t.Fatalf("DNS change must offer a set including the new API address: %v", args)
	}
	view.Account.Status = license.Expired
	if args := pendingArgs(view, st, true); !slices.Equal(args, []string{"set", "--server", "192.0.2.11,192.0.2.10,192.0.2.12"}) {
		t.Fatalf("expired subscription must only offer the DNS route: %v", args)
	}
	if args := pendingArgs(view, st, false); len(args) != 0 {
		t.Fatalf("revoked activation must not offer a change: %v", args)
	}
}
