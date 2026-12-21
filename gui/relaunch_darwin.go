package main

import (
	"os"
	"syscall"
)

// Replace the running image in the user session. A successful exec cannot
// leave a stale tray process waiting for Fyne's Quit to finish.
func launchUpdatedGUI(exe string) error {
	return syscall.Exec(exe, []string{exe}, os.Environ())
}
