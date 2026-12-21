package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"github.com/yourname/vpnlock/gui/license"
	"github.com/yourname/vpnlock/internal/update"
)

func TestServiceRelaunch(t *testing.T) {
	if os.Getenv("VL_RELAUNCH_CHILD") == "yes" {
		testRelaunchChild(t)
		return
	}
	d := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(d, "old-gui")
	if err = os.WriteFile(child, bin, 0700); err != nil {
		t.Fatal(err)
	}
	// corePath resolves the adjacent core rather than any installed application.
	if err = os.WriteFile(filepath.Join(d, "vpnlock"), []byte("#!/bin/sh\necho 0.8.8\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(d, "new-gui"), []byte("#!/bin/sh\nprintf %s \"$$\" > started\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, child, "-test.run=^TestServiceRelaunch$")
	cmd.Dir = d
	cmd.Env = append(os.Environ(), "VL_RELAUNCH_CHILD=yes")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	pid, err := os.ReadFile(filepath.Join(d, "started"))
	if err != nil || string(pid) != strconv.Itoa(cmd.Process.Pid) {
		t.Fatal("replacement did not retain the original PID", err)
	}
}

func testRelaunchChild(t *testing.T) {
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(d, "new-gui")
	client := license.NewClient("", nil, license.Device{ID: "fixture", AppVersion: "0.8.7"}, nil)
	session, err := license.NewSession(client, license.NewStore(filepath.Join(d, "license.json")), nil)
	if err != nil {
		t.Fatal(err)
	}
	u := ui{app: test.NewApp(), session: session}
	u.versionLine = u.versionLabel().(*supportLabel)
	// An early exec must fail the test even if the child exits successfully.
	u.showUpdate(update.State{Installed: "0.8.9", Checked: 1}, "/usr/bin/false")
	u.busy = true
	u.showUpdate(update.State{Installed: "0.8.8", Checked: 2}, "/usr/bin/false")
	u.busy = false
	u.showUpdate(update.State{Installed: "0.8.8", Checked: 2}, filepath.Join(d, "missing"))
	if u.versionLine.Text != failedUpdate {
		t.Fatal("missing image was not reported")
	}
	u.showUpdate(update.State{Installed: "0.8.8", Checked: 2}, exe)
	t.Fatal("successful exec returned to the old GUI")
}

func TestLegacyParentImage(t *testing.T) {
	const tail = "/vpnlock.app/Contents/MacOS/vpnlock-app"
	if !legacyImage([]byte("p13\nftxt\nn/Applications/.vpnlock-stage-123" + tail + "\n")) {
		t.Fatal("staged image")
	}
	for _, path := range []string{"/Applications" + tail, "/tmp/.vpnlock-stage-123" + tail, "/Applications/.vpnlock-stage-123" + tail + "2", "/Applications/.vpnlock-stage-123/vpnlock.app/Contents/MacOS/vpnlock"} {
		if legacyImage([]byte("n" + path)) {
			t.Fatal(path)
		}
	}
}
