package main

import (
	"context"
	"errors"
	"github.com/yourname/vpnlock/gui/license"
	"slices"
	"testing"
	"time"
)

func TestNetworkChangeAndPeriodicRefresh(t *testing.T) {
	now := time.Unix(100, 0)
	w := networkWatch{last: "wifi", candidate: "wifi", checked: now}
	if w.due("ethernet", now.Add(time.Minute)) || !w.due("ethernet", now.Add(70*time.Second)) || w.due("ethernet", now.Add(90*time.Second)) || !w.due("ethernet", now.Add(6*time.Minute+10*time.Second)) {
		t.Fatal("transition or timer")
	}
	if w.due("", now.Add(time.Hour)) || w.due("", now.Add(2*time.Hour)) {
		t.Fatal("offline")
	}
}

func TestRefreshPreservesManualAndPolicy(t *testing.T) {
	v := license.View{Account: license.Account{Status: license.Active}, Settings: license.Settings{Allow: []string{"192.0.2.2"}}, Preferences: license.Preferences{OwnAddresses: []string{"192.0.2.3"}}}
	s := Status{Enabled: true, Active: true, Servers: []string{"192.0.2.1"}}
	if !slices.Equal(refreshArgs(v, s, false), []string{"set", "--server", "192.0.2.2,192.0.2.3"}) {
		t.Fatal("rotation")
	}
	s.Servers = []string{"192.0.2.3", "192.0.2.2"}
	if refreshArgs(v, s, false) != nil || refreshArgs(v, s, true) == nil {
		t.Fatal("unchanged or DNS")
	}
	for _, st := range []Status{{}, {Active: true, Enabled: true, SubHost: "private.example"}, {Enabled: true}, {Active: true}} {
		if refreshArgs(v, st, true) != nil {
			t.Fatal("must not toggle or overwrite subscription")
		}
	}
	v.Account.Status = license.Expired
	if refreshArgs(v, s, true) != nil {
		t.Fatal("expired")
	}
}

func TestLTEEdgeRotation(t *testing.T) {
	const host = "edge.example.com"
	entries := []EntryStatus{{Host: host, IPs: []string{"192.0.2.4"}}}
	for _, tc := range []struct {
		answer string
		want   bool
	}{{"192.0.2.4", false}, {"", false}, {"192.0.2.5", true}} {
		got := changedDNS(context.Background(), entries, []string{host}, func(context.Context, string) ([]string, error) {
			if tc.answer == "" {
				return nil, errors.New("offline")
			}
			return []string{tc.answer}, nil
		})
		if got != tc.want {
			t.Fatal(tc)
		}
	}
}

func TestCountryChangeReappliesUnchangedServers(t *testing.T) {
	v := license.View{GeoVersion: "new", Account: license.Account{Status: license.Active}, Settings: license.Settings{Allow: []string{"192.0.2.10"}}}
	st := Status{Enabled: true, Active: true, Direct: []string{"ru"}, Servers: []string{"192.0.2.10"}, GeoVersion: "old"}
	if refreshArgs(v, st, false) == nil {
		t.Fatal("country change ignored")
	}
	st.GeoVersion = v.GeoVersion
	if refreshArgs(v, st, false) != nil {
		t.Fatal("unnecessary reapply")
	}
}
