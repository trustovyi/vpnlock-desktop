package main

import (
	"context"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"github.com/yourname/vpnlock/gui/internal/mocklicense"
	"github.com/yourname/vpnlock/gui/license"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSettingsCapture(t *testing.T) {
	path := os.Getenv("SETTINGS_PNG")
	if path == "" {
		t.Skip()
	}
	app := fyne.CurrentApp()
	if runtime.GOOS != "darwin" {
		app = test.NewApp()
	}
	m := mocklicense.New()
	defer m.Server.Close()
	d := license.Device{ID: "test-device", Name: "test-host", OS: runtime.GOOS, AppVersion: os.Getenv("SETTINGS_VERSION")}
	var u *ui
	fyne.DoAndWait(func() {
		u = newUI(app, m.Client(d), license.NewStore(filepath.Join(t.TempDir(), "license.json")), func() Status { return Status{} }, nil)
	})
	if _, err := u.session.Activate(context.Background(), mocklicense.Key); err != nil {
		t.Fatal(err)
	}
	fyne.DoAndWait(func() {
		u.render()
		u.openAdvanced()
		a := u.advanced
		a.own = []string{"192.0.2.22", "198.51.100.2"}
		a.rebuild()
	})
	time.Sleep(time.Second)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fyne.DoAndWait(func() { err = png.Encode(f, u.advanced.win.Canvas().Capture()); u.advanced.win.Close(); u.win.Close() })
	if err != nil {
		t.Fatal(err)
	}
}
