package main

import (
	"context"
	"github.com/yourname/vpnlock/gui/internal/mocklicense"
	"github.com/yourname/vpnlock/gui/license"
	"path/filepath"
	"slices"
	"testing"
)

func TestOfflineRelayReplacement(t *testing.T) {
	m := mocklicense.New()
	defer m.Server.Close()
	s, err := license.NewSession(m.Client(license.Device{ID: "test-device", Name: "stand", AppVersion: "test", OS: "windows"}), license.NewStore(filepath.Join(t.TempDir(), "test.json")), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = s.Activate(ctx, mocklicense.Key); err != nil {
		t.Fatal(err)
	}
	m.SetAccount(license.Active, license.Settings{Direct: []string{"ru"}, Allow: []string{"192.0.2.2"}, AllowLAN: true})
	if ok, err := s.Refresh(ctx); !ok || err != nil {
		t.Fatal("no refresh", err)
	}
	if !slices.Equal(refreshArgs(s.View(), Status{Enabled: true, Active: true, Servers: []string{"192.0.2.1"}}, false), []string{"set", "--server", "192.0.2.2"}) {
		t.Fatal("relay not replaced")
	}
}

func TestBootstrapBeforeRefresh(t *testing.T) {
	v := license.View{EndpointIPs: []string{"192.0.2.1", "192.0.2.2"}}
	st := Status{Active: true, Enabled: true, Servers: []string{"192.0.2.3", "192.0.2.1"}}
	if !slices.Equal(bootstrapArgs(v, st), []string{"set", "--server", "192.0.2.3,192.0.2.1,192.0.2.2"}) {
		t.Fatal("missing backup")
	}
	st.Servers = append(st.Servers, "192.0.2.2")
	if bootstrapArgs(v, st) != nil {
		t.Fatal("unnecessary change")
	}
}
