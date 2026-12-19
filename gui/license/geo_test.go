package license_test

import (
	"context"
	"errors"
	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/gui/internal/mocklicense"
	"github.com/yourname/vpnlock/gui/license"
	"os"
	"path/filepath"
	"testing"
)

func TestSignedGeoOfflineAndConditionalRefresh(t *testing.T) {
	m := mocklicense.New()
	defer m.Server.Close()
	client := m.Client(license.Device{ID: "fixture", Name: "test", OS: "darwin", AppVersion: "0.8.4"})
	store := license.NewStore(filepath.Join(t.TempDir(), "license.json"))
	restart := func() *license.Session {
		s, err := license.NewSession(client, store, nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := restart()
	ctx := context.Background()
	if s.View().GeoVersion != "" {
		t.Fatal("unexpected initial cache")
	}
	if _, err := s.Activate(ctx, mocklicense.Key); err != nil {
		t.Fatal(err)
	}
	b, err := geoip.Load(s.GeoPath(), m.Public)
	if err != nil || b.Version == "" {
		t.Fatal("missing verified snapshot")
	}
	before, _ := os.Stat(s.GeoPath())
	if _, err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(s.GeoPath())
	if !os.SameFile(before, after) {
		t.Fatal("unchanged snapshot was downloaded again")
	}
	altered := b
	altered.Data += " "
	if !errors.Is(altered.Save(s.GeoPath(), m.Public), geoip.ErrInvalid) {
		t.Fatal("modified data accepted")
	}
	altered = b
	altered.Signature = "invalid"
	if !errors.Is(altered.Save(s.GeoPath(), m.Public), geoip.ErrInvalid) {
		t.Fatal("invalid signature accepted")
	}
	if restart().View().GeoVersion != b.Version {
		t.Fatal("lost last good file")
	}
	if err := os.WriteFile(s.GeoPath(), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	s = restart()
	if s.View().GeoVersion != "" {
		t.Fatal("corrupt cache accepted")
	}
	if _, err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	m.Server.Close()
	s = restart()
	if _, err := s.Refresh(ctx); !errors.Is(err, license.ErrOffline) {
		t.Fatal("expected offline")
	}
	if s.View().GeoVersion != b.Version {
		t.Fatal("offline cache lost")
	}
}
