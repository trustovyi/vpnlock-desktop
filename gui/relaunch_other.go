//go:build !darwin

package main

import "os/exec"

func launchUpdatedGUI(exe string) error {
	return exec.Command(exe).Start()
}
