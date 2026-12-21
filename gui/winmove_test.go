package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestWindowsGUIPathAndArgs(t *testing.T) {
	prog := `C:\Program Files\vpnlock`
	if !isWinAppInProgramDir(`C:\Program Files\vpnlock\vpnlock-app.exe`, prog) {
		t.Fatal("expected Program Files GUI to match")
	}
	if isWinAppInProgramDir(`C:\Users\a\Downloads\vpnlock\vpnlock-app.exe`, prog) {
		t.Fatal("Downloads GUI must not match Program Files")
	}

	dir, pid := parseMigrationArgs([]string{"--migrated-from", `C:\Users\a\Downloads\vpnlock`, "--wait-pid", "4242"})
	if dir != `C:\Users\a\Downloads\vpnlock` || pid != 4242 {
		t.Fatalf("got (%q, %d)", dir, pid)
	}
	dir, pid = parseMigrationArgs([]string{"--wait-pid", "-5", "--migrated-from"})
	if dir != "" || pid != 0 {
		t.Fatalf("invalid args should be ignored, got (%q, %d)", dir, pid)
	}

	// Portable GUI bundle detection.
	bundle := filepath.Join(t.TempDir(), "vpnlock")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	appExe := filepath.Join(bundle, "vpnlock-app.exe")
	coreExe := filepath.Join(bundle, "vpnlock.exe")
	if err := os.WriteFile(appExe, []byte("app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if isPortableWinApp(appExe, prog) {
		t.Fatal("must require sibling vpnlock.exe")
	}
	if err := os.WriteFile(coreExe, []byte("core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isPortableWinApp(appExe, prog) {
		t.Fatal("expected portable GUI bundle")
	}
	if isPortableWinApp(appExe, bundle) {
		t.Fatal("already in Program Files must return false")
	}
}

func TestOldDirCleanupPlanAndExecution(t *testing.T) {
	root := t.TempDir()
	prog := filepath.Join(root, "Program Files", "vpnlock")
	downloads := filepath.Join(root, "Downloads")
	protected := []string{downloads, root}

	// Case 1: Dedicated Downloads\vpnlock folder containing only vpnlock binaries -> removes files and folder.
	bundle := filepath.Join(downloads, "vpnlock")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vpnlock.exe", "vpnlock-app.exe"} {
		if err := os.WriteFile(filepath.Join(bundle, name), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plan, ok := planOldDirCleanup(bundle, prog, protected)
	if !ok || !plan.RemoveDir || len(plan.Files) != 2 {
		t.Fatalf("unexpected plan for dedicated folder: ok=%v plan=%+v", ok, plan)
	}
	if err := executeOldDirCleanup(plan, func(time.Duration) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bundle); !os.IsNotExist(err) {
		t.Fatalf("expected dedicated folder to be removed, err=%v", err)
	}

	// Case 2: User unpacked directly into Downloads alongside personal files -> removes ONLY vpnlock binaries.
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	keepFile := filepath.Join(downloads, "important.txt")
	if err := os.WriteFile(keepFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vpnlock.exe", "vpnlock-app.exe"} {
		if err := os.WriteFile(filepath.Join(downloads, name), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plan, ok = planOldDirCleanup(downloads, prog, protected)
	if !ok || plan.RemoveDir || len(plan.Files) != 2 {
		t.Fatalf("Downloads with extra files must not remove dir: ok=%v plan=%+v", ok, plan)
	}
	if err := executeOldDirCleanup(plan, func(time.Duration) {}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(keepFile); err != nil || string(b) != "keep" {
		t.Fatalf("user file must survive cleanup: %v %q", err, b)
	}
	for _, name := range []string{"vpnlock.exe", "vpnlock-app.exe"} {
		if _, err := os.Stat(filepath.Join(downloads, name)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed", name)
		}
	}

	// Case 3: Protected directory containing ONLY vpnlock files -> removes files, NEVER removes directory.
	protectedOnly := filepath.Join(root, "Desktop")
	if err := os.MkdirAll(protectedOnly, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(protectedOnly, "vpnlock.exe"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, ok = planOldDirCleanup(protectedOnly, prog, append(protected, protectedOnly))
	if !ok || plan.RemoveDir {
		t.Fatalf("protected dir must never be marked RemoveDir: ok=%v plan=%+v", ok, plan)
	}

	// Case 4: Program Files itself or its parent must be rejected.
	if err := os.MkdirAll(prog, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prog, "vpnlock.exe"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := planOldDirCleanup(prog, prog, protected); ok {
		t.Fatal("Program Files dir must be rejected")
	}
	if _, ok := planOldDirCleanup(filepath.Dir(prog), prog, protected); ok {
		t.Fatal("parent of Program Files must be rejected")
	}

	// Case 5: Symlink directory must be rejected.
	if runtime.GOOS != "windows" {
		target := filepath.Join(root, "real-vpnlock")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "vpnlock.exe"), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "link-vpnlock")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, ok := planOldDirCleanup(link, prog, protected); ok {
			t.Fatal("symlink directory must be rejected")
		}
	}
}
