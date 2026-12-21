package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWindowsPathHelpers(t *testing.T) {
	if !sameWinPath(`C:\Program Files\vpnlock\vpnlock.exe`, `c:/program files/vpnlock/vpnlock.exe`) {
		t.Fatal("expected case- and slash-insensitive path equality")
	}
	if !sameWinPath(`C:\Program Files\vpnlock\`, `C:\Program Files\vpnlock`) {
		t.Fatal("expected trailing slash normalization")
	}
	if sameWinPath("", `C:\Program Files\vpnlock`) {
		t.Fatal("empty path must not match")
	}
	if !isInWinProgramDir(`C:\Program Files\vpnlock\vpnlock.exe`, `C:\Program Files\vpnlock`) {
		t.Fatal("expected Program Files exe to match")
	}
	if isInWinProgramDir(`C:\Users\a\Downloads\vpnlock\vpnlock.exe`, `C:\Program Files\vpnlock`) {
		t.Fatal("Downloads exe must not match Program Files")
	}
	if isInWinProgramDir(`C:\Program Files\vpnlock\vpnlock-app.exe`, `C:\Program Files\vpnlock`) {
		t.Fatal("GUI binary must not count as installed core")
	}
}

func TestIsPortableWinBundle(t *testing.T) {
	prog := `C:\Program Files\vpnlock`

	// Unpacked ZIP bundle (both vpnlock.exe and vpnlock-app.exe present).
	bundleDir := filepath.Join(t.TempDir(), "Downloads", "vpnlock")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(bundleDir, "vpnlock.exe")
	gui := filepath.Join(bundleDir, "vpnlock-app.exe")
	if err := os.WriteFile(core, []byte("core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gui, []byte("gui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isPortableWinBundle(core, prog) {
		t.Fatal("expected unpacked ZIP bundle to be detected as portable")
	}
	// Already in Program Files must return false.
	if isPortableWinBundle(core, bundleDir) {
		t.Fatal("bundle already inside programDir must not migrate")
	}
	// Standalone CLI binary without sibling vpnlock-app.exe must return false.
	cliDir := t.TempDir()
	cliExe := filepath.Join(cliDir, "vpnlock.exe")
	if err := os.WriteFile(cliExe, []byte("cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if isPortableWinBundle(cliExe, prog) {
		t.Fatal("standalone CLI without vpnlock-app.exe must not migrate as GUI bundle")
	}
	// Renamed standalone CLI (vpnlock-windows-amd64.exe) must return false even if sibling exists.
	renamed := filepath.Join(bundleDir, "vpnlock-windows-amd64.exe")
	if err := os.WriteFile(renamed, []byte("cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if isPortableWinBundle(renamed, prog) {
		t.Fatal("non-vpnlock.exe binary must not migrate as bundle")
	}
	// Symlinked vpnlock-app.exe must not be accepted as a regular file.
	if runtime.GOOS != "windows" {
		symDir := t.TempDir()
		symCore := filepath.Join(symDir, "vpnlock.exe")
		if err := os.WriteFile(symCore, []byte("core"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(gui, filepath.Join(symDir, "vpnlock-app.exe")); err != nil {
			t.Fatal(err)
		}
		if isPortableWinBundle(symCore, prog) {
			t.Fatal("symlinked vpnlock-app.exe must be rejected")
		}
	}
}
