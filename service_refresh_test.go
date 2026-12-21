//go:build windows || darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRefreshDueBackoff(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Second)
	bootTime := now.Add(-2 * time.Hour).Unix()

	// Fresh state: due immediately.
	if !refreshDue(dir, now, bootTime) {
		t.Fatal("expected refresh due when no stamp exists")
	}

	// Failed attempt writes refresh.try only: must back off for 5 minutes (not retry every 1 min).
	tryPath := filepath.Join(dir, "refresh.try")
	if err := os.WriteFile(tryPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tryPath, now.Add(-2*time.Minute), now.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if refreshDue(dir, now, bootTime) {
		t.Fatal("failed refresh must not retry within 5 minutes")
	}
	if err := os.Chtimes(tryPath, now.Add(-6*time.Minute), now.Add(-6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !refreshDue(dir, now, bootTime) {
		t.Fatal("failed refresh should retry after 5 minutes")
	}

	// Successful attempt writes refresh.time: must not run again for 30 minutes.
	okPath := filepath.Join(dir, "refresh.time")
	if err := os.WriteFile(okPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(okPath, now.Add(-15*time.Minute), now.Add(-15*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if refreshDue(dir, now, bootTime) {
		t.Fatal("successful refresh must not run again before 30 minutes")
	}
	if err := os.Chtimes(okPath, now.Add(-31*time.Minute), now.Add(-31*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !refreshDue(dir, now, bootTime) {
		t.Fatal("refresh should be due after 30 minutes")
	}

	// After reboot (bootTime newer than both stamps): due immediately.
	if err := os.Chtimes(tryPath, now.Add(-2*time.Minute), now.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(okPath, now.Add(-2*time.Minute), now.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !refreshDue(dir, now, now.Add(-1*time.Minute).Unix()) {
		t.Fatal("refresh must run after reboot even if stamps are recent")
	}
}
