//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func goos() string { return "windows" }

const taskName = "VPNLock Refresh"

// Правила брандмауэра на Windows переживают перезагрузку сами,
// задача принимает ручной запрос раз в минуту. Плановая проверка раз в 30 минут.
func installScheduler() error {
	exe := currentExePath()
	if exe == "" {
		return fmt.Errorf("cannot locate vpnlock executable")
	}
	prog := programDir()
	if prog != "" && isPortableWinBundle(exe, prog) {
		if err := migrateWindowsBundle(filepath.Dir(exe), prog, version, startMenuShortcutPath()); err != nil {
			return err
		}
		exe = filepath.Join(prog, "vpnlock.exe")
	}
	if prog != "" && isInWinProgramDir(exe, prog) {
		if err := ensureStatusDir(configDir()); err != nil {
			return err
		}
		if err := prepareControls(filepath.Join(configDir(), "update-controls")); err != nil {
			return err
		}
		ensureBundleShortcut()
		if err := createRefreshTask(taskName, exe, "scheduled", "1"); err != nil {
			return err
		}
		if legacy := installedExe(); !sameWinPath(legacy, exe) {
			_ = os.Remove(legacy)
		}
		return nil
	}
	var err error
	exe, err = copySelf()
	if err != nil {
		return err
	}
	return createRefreshTask(taskName, exe, "refresh", "30")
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
