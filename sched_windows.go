//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func goos() string { return "windows" }

const taskName = "VPNLock Refresh"

// Правила брандмауэра на Windows переживают перезагрузку сами,
// задача принимает ручной запрос раз в минуту. Плановая проверка раз в 30 минут.
func installScheduler() error {
	exe, err := os.Executable()
	action, interval := "scheduled", "1"
	if !installedBundle() {
		exe, err = copySelf()
		action, interval = "refresh", "30"
	}
	if err != nil {
		return err
	}
	return createRefreshTask(taskName, exe, action, interval)
}
func createRefreshTask(name, exe, action, interval string) error {
	out, err := exec.Command("schtasks", "/Create", "/F", "/TN", name,
		"/TR", fmt.Sprintf(`"%s" %s`, exe, action),
		"/SC", "MINUTE", "/MO", interval, "/RU", "SYSTEM", "/RL", "HIGHEST").CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks: %v %s", err, out)
	}
	return nil
}

func uninstallScheduler() error {
	_ = exec.Command("schtasks", "/Delete", "/F", "/TN", taskName).Run()
	return nil
}

// Правила брандмауэра сохраняются сами; задача обслуживает подписку и приложение.
func schedulerInstalled() bool {
	return exec.Command("schtasks", "/Query", "/TN", taskName).Run() == nil
}
