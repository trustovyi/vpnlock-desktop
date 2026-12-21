package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsUpgrade(t *testing.T) {
	old, newFile := os.Getenv("VL_OLD"), os.Getenv("VL_PACKAGE")
	if old == "" || newFile == "" {
		t.Skip("requires CI packages")
	}
	oldVer := os.Getenv("VL_OLD_VERSION")
	if oldVer == "" {
		oldVer = "0.8.9"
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
		if err := checkCore(core, oldVer); err != nil {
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
		if err := replaceWindows(dir, newFile, version, func() error { return stop }); !errors.Is(err, stop) {
			t.Fatal(err)
		}
		if err := checkCore(core, oldVer); err != nil {
			t.Fatal(err)
		}
		if err := replaceWindows(dir, newFile, version, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		if !backendActive() {
			t.Fatal("VPNLock test rule missing after upgrade")
		}
		if err := checkCore(core, version); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWindowsMigrateBundle(t *testing.T) {
	srcDir := os.Getenv("VL_NEW_DIR")
	if srcDir == "" {
		t.Skip("requires extracted new Windows bundle")
	}
	dstDir := filepath.Join(t.TempDir(), "ProgramFiles", "vpnlock")
	lnkPath := filepath.Join(t.TempDir(), "StartMenu", "vpnlock.lnk")

	if err := migrateWindowsBundle(srcDir, dstDir, version, lnkPath); err != nil {
		t.Fatal(err)
	}
	if err := checkCore(filepath.Join(dstDir, "vpnlock.exe"), version); err != nil {
		t.Fatal(err)
	}
	if !isRegularFile(filepath.Join(dstDir, "vpnlock-app.exe")) {
		t.Fatal("vpnlock-app.exe missing in migrated directory")
	}
	if !isRegularFile(lnkPath) {
		t.Fatal("Start Menu shortcut was not created")
	}
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf(`$s = (New-Object -ComObject WScript.Shell).CreateShortcut('%s'); Write-Output ($s.TargetPath + '|' + $s.WorkingDirectory + '|' + $s.Description)`,
			strings.ReplaceAll(lnkPath, "'", "''"))).CombinedOutput()
	if err != nil {
		t.Fatalf("read shortcut: %v %s", err, out)
	}
	got := strings.TrimSpace(string(out))
	want := filepath.Join(dstDir, "vpnlock-app.exe") + "|" + dstDir + "|vpnlock"
	if !strings.EqualFold(got, want) {
		t.Fatalf("shortcut = %q, want %q", got, want)
	}

	// Re-migrating over an already running GUI binary in dstDir must succeed without killing it.
	cmd := exec.Command(filepath.Join(dstDir, "vpnlock-app.exe"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	time.Sleep(time.Second)
	if err := migrateWindowsBundle(srcDir, dstDir, version, lnkPath); err != nil {
		t.Fatalf("re-migrate over running GUI failed: %v", err)
	}
	if err := checkCore(filepath.Join(dstDir, "vpnlock.exe"), version); err != nil {
		t.Fatal(err)
	}
}

func TestCleanTaskRegistration(t *testing.T) {
	if os.Getenv("VL_PACKAGE") == "" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("isolated Windows runner only")
	}
	name := "VPNLock-CI-" + strconv.Itoa(os.Getpid())
	exe := filepath.Join(t.TempDir(), "vpnlock.exe")
	if err := createRefreshTask(name, exe, "scheduled", "1"); err != nil {
		t.Fatal(err)
	}
	defer exec.Command("schtasks", "/Delete", "/TN", name, "/F").Run()
	raw, err := exec.Command("schtasks", "/Query", "/TN", name, "/XML").Output()
	if err != nil {
		t.Fatal(err)
	}
	xml := strings.ReplaceAll(string(raw), "\x00", "")
	for _, expected := range []string{"scheduled", "PT1M", "S-1-5-18", exe} {
		if !strings.Contains(xml, expected) {
			t.Fatalf("missing %s", expected)
		}
	}
}
