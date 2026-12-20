package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"github.com/yourname/vpnlock/gui/license"
	"github.com/yourname/vpnlock/internal/update"
)

// Build this test binary next to a 0.8.7 core to exercise the actual
// version probe and process launch without closing the user's window.
func TestServiceRelaunch(t *testing.T) {
	if os.Getenv("VL_RELAUNCH_TEST") != "1" {
		t.Skip("requires a staged core")
	}
	d := t.TempDir()
	exe := filepath.Join(d, "fixture")
	marker := filepath.Join(d, "started")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\ntouch \"$(dirname \"$0\")/started\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	client := license.NewClient("", nil, license.Device{ID: "fixture", AppVersion: "0.8.6"}, nil)
	session, err := license.NewSession(client, license.NewStore(filepath.Join(d, "license.json")), nil)
	if err != nil {
		t.Fatal(err)
	}
	u := ui{app: test.NewApp(), session: session}
	u.versionLine = u.versionLabel().(*supportLabel)
	u.showUpdate(update.State{Installed: "0.8.8", Checked: 1}, exe)
	if u.restarting {
		t.Fatal("restarted with wrong installed core")
	}
	u.busy = true
	u.showUpdate(update.State{Installed: "0.8.7", Checked: 2}, exe)
	if u.restarting {
		t.Fatal("interrupted active operation")
	}
	u.busy = false
	u.showUpdate(update.State{Installed: "0.8.7", Checked: 2}, exe)
	if !u.restarting {
		t.Fatal("restart not dispatched")
	}
	deadline := time.Now().Add(3 * time.Second)
	for !update.Exists(marker) {
		if time.Now().After(deadline) {
			t.Fatal("child did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
