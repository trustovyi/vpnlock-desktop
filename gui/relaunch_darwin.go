package main

import (
	"context"
	"github.com/yourname/vpnlock/internal/update"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"
	"time"
)

// Replace the running image in the user session. A successful exec cannot
// leave a stale tray process waiting for Fyne's Quit to finish.
func launchUpdatedGUI(exe string) error {
	return syscall.Exec(exe, []string{exe}, os.Environ())
}

// Only the pre-exec updater starts a child and then asks Fyne to quit.
// Give it time to exit. Never touch launchd, a sibling, or a live bundle.
func retireLegacyParent(exe, current string) {
	const path = "/Applications/vpnlock.app/Contents/MacOS/vpnlock-app"
	parent := os.Getppid()
	if parent <= 1 || !update.Newer(current, "0.8.8") || exe != path {
		return
	}
	time.Sleep(8 * time.Second)
	state := update.Read(configDir())
	age := time.Since(time.Unix(state.Checked, 0))
	if state.Installed != current || age < 0 || age > 10*time.Minute || os.Getppid() != parent {
		return
	}
	// Check the executable of our direct parent, not just its process name.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(parent), "-u", strconv.Itoa(os.Getuid()), "-d", "txt", "-Fn").Output()
	if err == nil && legacyImage(out) && os.Getppid() == parent {
		_ = syscall.Kill(parent, syscall.SIGKILL)
	}
}
func legacyImage(out []byte) bool {
	return regexp.MustCompile(`(?m)^n/Applications/\.vpnlock-stage-[0-9]+/vpnlock\.app/Contents/MacOS/vpnlock-app$`).Match(out)
}
