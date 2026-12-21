package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/gui/internal/mocklicense"
	"github.com/yourname/vpnlock/gui/license"
)

func TestVersionClipboard(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	c := license.NewClient("", nil, license.Device{ID: "fixture", AppVersion: "0.8.4"}, nil)
	s, err := license.NewSession(c, license.NewStore(filepath.Join(t.TempDir(), "license.json")), nil)
	if err != nil {
		t.Fatal(err)
	}
	u := ui{session: s, app: a}
	l := u.versionLabel().(*supportLabel)
	test.Tap(l)
	if l.Text != "System Kill Switch 0.8.4" || a.Clipboard().Content() != "System Kill Switch 0.8.4\nID компьютера: fixture" {
		t.Fatal("support clipboard mismatch")
	}
}

func TestMissingGeoPreventsFirstEnable(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	m := mocklicense.New()
	defer m.Server.Close()
	c := m.Client(license.Device{ID: "fixture", Name: "test", OS: "darwin", AppVersion: "0.8.4"})
	store := license.NewStore(filepath.Join(t.TempDir(), "license.json"))
	s, err := license.NewSession(c, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Activate(context.Background(), mocklicense.Key); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.GeoPath()); err != nil {
		t.Fatal(err)
	}
	m.Server.Close()
	u := newUI(a, c, store, func() Status { return Status{} }, func(string, ...string) (string, error) { t.Error("must not invoke core"); return "", nil })
	if !u.toggle.Disabled() || u.errLabel.Text != geoip.ErrMissing.Error() {
		t.Fatal("missing first-run warning")
	}
	u.onToggle()
	if u.busy {
		t.Fatal("attempted to enable without lists")
	}
}

func TestUpgrade083ActiveWindowOffline(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	m := mocklicense.New()
	c := m.Client(license.Device{ID: "fixture", Name: "test", OS: "darwin", AppVersion: "0.8.3"})
	store := license.NewStore(filepath.Join(t.TempDir(), "license.json"))
	s, err := license.NewSession(c, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Activate(context.Background(), mocklicense.Key); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.GeoPath()); err != nil {
		t.Fatal(err)
	}
	m.Server.Close()
	st := Status{Enabled: true, Active: true, Direct: []string{"ru"}, Updated: "before"}
	u := newUI(a, c, store, func() Status { return st }, func(string, ...string) (string, error) { t.Error("legacy firewall touched"); return "", nil })
	if _, err := u.session.Refresh(context.Background()); err == nil {
		t.Fatal("expected offline")
	}
	v := u.session.View()
	v.EndpointIPs = []string{"192.0.2.10"}
	if bootstrapArgs(v, st) != nil || refreshArgs(v, st, true) != nil {
		t.Fatal("attempted rule update")
	}
	u.applyPending()
	if u.busy || !u.running() || u.toggle.Disabled() {
		t.Fatal("existing protection must stay on and remain switchable")
	}
}
