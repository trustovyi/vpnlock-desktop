//go:build windows

package main

import (
	"fmt"
	"os/exec"
)

func goos() string { return "windows" }

const taskName = "VPNLock Refresh"

// Правила брандмауэра на Windows переживают перезагрузку сами,
// задача нужна только для обновления подписки каждые 30 минут.
func installScheduler() error {
	exe, err := copySelf()
	if err != nil {
		return err
	}
	out, err := exec.Command("schtasks", "/Create", "/F", "/TN", taskName,
		"/TR", fmt.Sprintf(`"%s" refresh`, exe),
		"/SC", "MINUTE", "/MO", "30", "/RU", "SYSTEM", "/RL", "HIGHEST").CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks: %v %s", err, out)
	}
	return nil
}

func uninstallScheduler() error {
	_ = exec.Command("schtasks", "/Delete", "/F", "/TN", taskName).Run()
	return nil
}

// Правила брандмауэра сохраняются сами; задача нужна для обновления подписки.
func schedulerInstalled() bool {
	return exec.Command("schtasks", "/Query", "/TN", taskName).Run() == nil
}
