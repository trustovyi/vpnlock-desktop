package main

import (
	"fyne.io/fyne/v2/test"
	"github.com/yourname/vpnlock/gui/license"
	"github.com/yourname/vpnlock/internal/update"
	"path/filepath"
	"testing"
	"time"
)

func TestServiceUpdateLine(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	client := license.NewClient("", nil, license.Device{ID: "fixture", AppVersion: "0.8.7"}, nil)
	session, err := license.NewSession(client, license.NewStore(filepath.Join(t.TempDir(), "license.json")), nil)
	if err != nil {
		t.Fatal(err)
	}
	u := ui{app: app, session: session}
	u.versionLine = u.versionLabel().(*supportLabel)
	for _, example := range []struct {
		state update.State
		want  string
	}{
		{update.State{Checked: 1, Available: "0.8.8"}, "Доступна версия 0.8.8 · Обновить"},
		{update.State{Checked: 2, Failed: true}, failedUpdate + " · Обновить"},
		{update.State{Checked: 3, Installed: "0.8.7"}, "System Kill Switch обновлён до 0.8.7"},
		{update.State{Checked: 3, Installed: "0.8.7"}, "System Kill Switch 0.8.7"},
	} {
		u.showUpdate(example.state, "")
		if u.versionLine.Text != example.want {
			t.Fatalf("got %q want %q", u.versionLine.Text, example.want)
		}
		u.noticeUntil = time.Time{}
	}
}
