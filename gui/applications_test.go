package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestApplicationsRules(t *testing.T) {
	for exe, want := range map[string]bool{
		"/Applications/vpnlock.app/Contents/MacOS/vpnlock-app":                               true,
		"/Volumes/vpnlock/vpnlock.app/Contents/MacOS/vpnlock-app":                            false,
		"/Users/a/Downloads/vpnlock.app/Contents/MacOS/vpnlock-app":                          false,
		"/Applications/Utilities/vpnlock.app/Contents/MacOS/vpnlock-app":                     false,
		"/private/var/folders/x/AppTranslocation/1/d/vpnlock.app/Contents/MacOS/vpnlock-app": false,
	} {
		b, ok := appBundle(exe)
		if !ok || inApplications(b) != want {
			t.Errorf("%s: bundle %q ok=%v inApplications=%v, want %v", exe, b, ok, inApplications(b), want)
		}
	}
	if _, ok := appBundle("/Users/a/go/bin/gui"); ok {
		t.Error("a bare binary is not an app bundle")
	}
	if got := applicationsTarget("/Volumes/vpnlock 0.9/vpnlock.app"); got != "/Applications/vpnlock.app" {
		t.Errorf("target = %q", got)
	}
	for in, want := range map[string]string{
		"/Volumes/vpnlock 0.9/vpnlock.app": "/Volumes/vpnlock 0.9",
		"/Users/a/Downloads/vpnlock.app":   "",
		"/Volumes/":                        "",
	} {
		if got := diskImageVolume(in); got != want {
			t.Errorf("diskImageVolume(%q) = %q, want %q", in, got, want)
		}
	}
}

// Сценарий переноса на настоящей файловой системе: замена старой копии и снятие карантина.
func TestMoveScriptReplacesAndClearsQuarantine(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ditto and xattr are macOS tools")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src", "vpnlock.app")
	dst := filepath.Join(dir, "Applications", "vpnlock.app")
	for path, body := range map[string]string{
		filepath.Join(src, "Contents", "MacOS", "vpnlock-app"): "new",
		filepath.Join(dst, "Contents", "MacOS", "vpnlock-app"): "old",
		filepath.Join(dst, "Contents", "MacOS", "stale"):       "old",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("xattr", "-w", "com.apple.quarantine", "0081;00000000;test;", src).CombinedOutput(); err != nil {
		t.Fatalf("xattr: %v %s", err, out)
	}
	if out, err := exec.Command("/bin/sh", "-c", moveScript, "sh", src, dst).CombinedOutput(); err != nil {
		t.Fatalf("move: %v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "Contents", "MacOS", "vpnlock-app")); string(b) != "new" {
		t.Fatalf("dst binary = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dst, "Contents", "MacOS", "stale")); !os.IsNotExist(err) {
		t.Fatal("old copy was not replaced")
	}
	if exec.Command("xattr", "-p", "com.apple.quarantine", dst).Run() == nil {
		t.Fatal("quarantine left on the copy: it would start translocated again")
	}
	left, _ := filepath.Glob(filepath.Join(dir, "Applications", "*.vpnlock-*"))
	if len(left) != 0 {
		t.Fatalf("temporary copies left: %v", left)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("source must stay in place")
	}
}
