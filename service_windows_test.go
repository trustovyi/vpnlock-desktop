package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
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
	lnkPath := filepath.Join(t.TempDir(), "StartMenu", "System Kill Switch.lnk")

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
	parts := strings.Split(strings.TrimSpace(string(out)), "|")
	if len(parts) != 3 || parts[2] != "System Kill Switch" {
		t.Fatalf("unexpected shortcut output: %q", strings.TrimSpace(string(out)))
	}
	wantTarget, _ := filepath.EvalSymlinks(filepath.Join(dstDir, "vpnlock-app.exe"))
	gotTarget, _ := filepath.EvalSymlinks(parts[0])
	wantWork, _ := filepath.EvalSymlinks(dstDir)
	gotWork, _ := filepath.EvalSymlinks(parts[1])
	if !sameWinPath(gotTarget, wantTarget) || !sameWinPath(gotWork, wantWork) {
		t.Fatalf("shortcut = (%q, %q), want (%q, %q)", gotTarget, gotWork, wantTarget, wantWork)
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

func TestWindowsDownloadsEnableFlow(t *testing.T) {
	pkg := os.Getenv("VL_PACKAGE")
	if pkg == "" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("VL_ENABLE_FLOW") != "1" {
		t.Skip("isolated Windows runner enable flow only")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	downloads := filepath.Join(home, "Downloads", "vpnlock-ci-enable-"+strconv.Itoa(os.Getpid()))
	progDir := programDir()
	lnkPath := startMenuShortcutPath()
	cleanup := func() {
		_ = backendOff()
		_ = uninstallScheduler()
		_ = os.RemoveAll(progDir)
		_ = os.Remove(lnkPath)
		_ = os.RemoveAll(downloads)
	}
	cleanup()
	defer cleanup()

	if err := os.MkdirAll(downloads, 0755); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(pkg)
	if err != nil {
		t.Fatalf("open zip %s: %v", pkg, err)
	}
	for _, f := range zr.File {
		dst := filepath.Join(downloads, filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0755); err != nil {
				zr.Close()
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			zr.Close()
			t.Fatal(err)
		}
		rc, err := f.Open()
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		outFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			rc.Close()
			zr.Close()
			t.Fatal(err)
		}
		_, err = io.Copy(outFile, rc)
		rc.Close()
		closeErr := outFile.Close()
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		if closeErr != nil {
			zr.Close()
			t.Fatal(closeErr)
		}
	}
	zr.Close()
	srcDir := filepath.Join(downloads, "vpnlock")
	srcCore := filepath.Join(srcDir, "vpnlock.exe")
	srcGui := filepath.Join(srcDir, "vpnlock-app.exe")
	if out, err := exec.Command(srcCore, "--version").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != version {
		t.Fatalf("srcCore %s --version: err=%v out=%q want=%q", srcCore, err, strings.TrimSpace(string(out)), version)
	}

	// Azure runners expose an SR-IOV VF as Physical without a TCP/IP interface,
	// so apply a real scoped VPNLock firewall rule blocking only 192.0.2.1.
	prevOn, prevExe := applyBackendOn, currentExePath
	applyBackendOn = func(Plan) error {
		return ps(`Get-NetFirewallRule -Group 'VPNLock' -ErrorAction SilentlyContinue | Remove-NetFirewallRule
New-NetFirewallRule -DisplayName 'VPNLock: block IPv4 outside VPN #1' -Group 'VPNLock' -Direction Outbound -Action Block -RemoteAddress '192.0.2.1' | Out-Null`)
	}
	currentExePath = func() string { return srcCore }
	defer func() {
		applyBackendOn = prevOn
		currentExePath = prevExe
	}()

	if err := turnOn(Config{Servers: []string{"198.51.100.10"}, AllowLAN: true}); err != nil {
		t.Fatalf("turnOn from Downloads failed: %v", err)
	}

	dstCore := filepath.Join(progDir, "vpnlock.exe")
	dstGui := filepath.Join(progDir, "vpnlock-app.exe")
	if err := checkCore(dstCore, version); err != nil {
		t.Fatalf("migrated core check failed: %v", err)
	}
	srcGuiBytes, err := os.ReadFile(srcGui)
	if err != nil {
		t.Fatal(err)
	}
	dstGuiBytes, err := os.ReadFile(dstGui)
	if err != nil {
		t.Fatal(err)
	}
	if string(srcGuiBytes) != string(dstGuiBytes) {
		t.Fatal("migrated vpnlock-app.exe content mismatch")
	}
	if !isRegularFile(lnkPath) {
		t.Fatal("Start Menu shortcut missing after enable")
	}
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf(`(New-Object -ComObject WScript.Shell).CreateShortcut('%s').TargetPath`,
			strings.ReplaceAll(lnkPath, "'", "''"))).CombinedOutput()
	if err != nil {
		t.Fatalf("read shortcut: %v %s", err, out)
	}
	if !sameWinPath(strings.TrimSpace(string(out)), dstGui) {
		t.Fatalf("shortcut target = %q, want %q", strings.TrimSpace(string(out)), dstGui)
	}
	raw, err := exec.Command("schtasks", "/Query", "/TN", taskName, "/XML").Output()
	if err != nil {
		t.Fatalf("query task: %v", err)
	}
	xml := strings.ReplaceAll(string(raw), "\x00", "")
	for _, expected := range []string{dstCore, "scheduled", "PT1M", "S-1-5-18"} {
		if !strings.Contains(xml, expected) {
			t.Fatalf("task XML missing %s", expected)
		}
	}
	if _, err := os.Stat(filepath.Join(configDir(), "update-controls")); err != nil {
		t.Fatalf("update-controls missing: %v", err)
	}
	if !backendActive() {
		t.Fatal("firewall rule not active after enable")
	}

	// Running off from the migrated Program Files binary removes firewall rules
	// while keeping the scheduled update task registered.
	if out, err := exec.Command(dstCore, "off").CombinedOutput(); err != nil {
		t.Fatalf("off failed: %v %s", err, out)
	}
	if backendActive() {
		t.Fatal("firewall rule still active after off")
	}
	if !schedulerInstalled() {
		t.Fatal("VPNLock Refresh task was removed on off for Program Files installation")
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
