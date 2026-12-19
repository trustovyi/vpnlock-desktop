//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Скрипт переноса проходит через AppleScript «do shell script» без искажений:
// та же строка, что уходит в окно пароля, только без прав администратора.
func TestMoveScriptThroughAppleScriptQuoting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, `it's "src"`, "vpnlock.app")
	dst := filepath.Join(dir, "Apps $HOME", "vpnlock.app")
	if err := os.MkdirAll(filepath.Join(src, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "Contents", "x"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("osascript", "-e", shellScript("/bin/sh", "-c", moveScript, "sh", src, dst)).CombinedOutput()
	if err != nil {
		t.Fatalf("osascript: %v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "Contents", "x")); string(b) != "ok" {
		t.Fatalf("copy missing, output %s", out)
	}
}
