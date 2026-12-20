package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"github.com/yourname/vpnlock/gui/license"
)

func TestElapsed(t *testing.T) {
	for n, want := range map[int64]string{-1: "0:00:00", 0: "0:00:00", 773: "0:12:53", 86399: "23:59:59", 86400: "24:00:00", 273909: "76:05:09"} {
		if got := elapsedText(n); got != want {
			t.Fatalf("%d: %s", n, got)
		}
	}
}

func TestReadStatusAndFirstActivation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "status.json")
	st := readStatusFile(p, 10)
	v := license.View{Account: license.Account{Status: license.Active}, Settings: license.Settings{Direct: []string{"ru"}}}
	if st.unreadable || len(pendingArgs(v, st, true)) != 0 {
		t.Fatal("unexpected first-run banner")
	}
	if !readStatusFile(filepath.Dir(p), 10).unreadable {
		t.Fatal("read failure treated as off")
	}
	for _, data := range []string{"{", "{}", `{"updated":"x","active":true,"active_since":9}`} {
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if !readStatusFile(p, 10).unreadable {
			t.Fatal("invalid or stale status accepted")
		}
	}
}

func TestWindowRestoresTimerAndUnreadableStatus(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	dir := t.TempDir()
	store := license.NewStore(filepath.Join(dir, "license.json"))
	client := license.NewClient("", nil, license.Device{ID: "fixture"}, nil)
	path := filepath.Join(dir, "status.json")
	st := Status{Active: true, Enabled: true, ActiveSince: time.Now().Unix() - 90001, Updated: "now"}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	u := newUI(app, client, store, func() Status { return readStatusFile(path, 0) }, func(string, ...string) (string, error) { t.Error("unexpected privileged call"); return "", nil })
	if !u.elapsed.Visible() || !strings.HasPrefix(u.elapsed.Text, "25:00:") {
		t.Fatal("did not restore elapsed time")
	}
	u.st = readStatusFile(dir, 0)
	u.render()
	if u.elapsed.Visible() || u.toggle.Text != "Проверить статус" || u.applySettings.Visible() {
		t.Fatal("failed read treated as disabled")
	}
}
