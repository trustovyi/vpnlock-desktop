package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsUpgrade(t *testing.T) {
	old, newFile := os.Getenv("VL_OLD"), os.Getenv("VL_PACKAGE")
	if old == "" || newFile == "" {
		t.Skip("requires CI packages")
	}
	for _, opened := range []bool{false, true} {
		if !backendActive() {
			t.Fatal("VPNLock test rule missing before upgrade")
		}
		dir := t.TempDir()
		for _, name := range []string{"vpnlock.exe", "vpnlock-app.exe"} {
			b, err := os.ReadFile(filepath.Join(old, name))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, name), b, 0700); err != nil {
				t.Fatal(err)
			}
		}
		core := filepath.Join(dir, "vpnlock.exe")
		if err := checkCore(core, "0.8.6"); err != nil {
			t.Fatal(err)
		}
		if opened {
			cmd := exec.Command(filepath.Join(dir, "vpnlock-app.exe"))
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { cmd.Process.Kill(); cmd.Wait() }()
			time.Sleep(time.Second)
			h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
			if e != nil {
				t.Fatal(e)
			}
			var exit uint32
			e = windows.GetExitCodeProcess(h, &exit)
			windows.CloseHandle(h)
			if e != nil || exit != 259 {
				t.Fatal("GUI did not stay open")
			}
		}
		stop := errors.New("stop")
		if err := replaceWindows(dir, newFile, "0.8.7", func() error { return stop }); !errors.Is(err, stop) {
			t.Fatal(err)
		}
		if err := checkCore(core, "0.8.6"); err != nil {
			t.Fatal(err)
		}
		if err := replaceWindows(dir, newFile, "0.8.7", func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		if !backendActive() {
			t.Fatal("VPNLock test rule missing after upgrade")
		}
		if err := checkCore(core, "0.8.7"); err != nil {
			t.Fatal(err)
		}
	}
}
