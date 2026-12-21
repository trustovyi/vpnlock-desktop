//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func goos() string { return "linux" }

const (
	unitService = "/etc/systemd/system/vpnlock.service"
	unitTimer   = "/etc/systemd/system/vpnlock.timer"
)

// Сервис запускается при загрузке ДО поднятия сети (защита без «окна» утечки)
// и по таймеру каждые 30 минут — обновляет подписку и правила.
func installScheduler() error {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return fmt.Errorf("systemd не найден — автообновление и автозапуск недоступны")
	}
	exe, err := copySelf()
	if err != nil {
		return err
	}
	service := fmt.Sprintf(`[Unit]
Description=vpnlock: интернет только через VPN
DefaultDependencies=no
After=local-fs.target
Before=network-pre.target
Wants=network-pre.target

[Service]
Type=oneshot
ExecStart=%s refresh

[Install]
WantedBy=multi-user.target
`, exe)
	timer := `[Unit]
Description=vpnlock: обновление подписки

[Timer]
OnBootSec=2min
OnUnitActiveSec=30min

[Install]
WantedBy=timers.target
`
	if err := os.WriteFile(unitService, []byte(service), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(unitTimer, []byte(timer), 0o644); err != nil {
		return err
	}
	_ = exec.Command("systemctl", "daemon-reload").Run()
	if out, err := exec.Command("systemctl", "enable", "vpnlock.service", "vpnlock.timer").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl enable: %v %s", err, out)
	}
	_ = exec.Command("systemctl", "start", "vpnlock.timer").Run()
	return nil
}

func uninstallScheduler() error {
	if _, err := os.Stat(unitService); err != nil {
		return nil
	}
	_ = exec.Command("systemctl", "disable", "--now", "vpnlock.timer", "vpnlock.service").Run()
	os.Remove(unitService)
	os.Remove(unitTimer)
	_ = exec.Command("systemctl", "daemon-reload").Run()
	return nil
}

func schedulerInstalled() bool { _, err := os.Stat(unitService); return err == nil }

func scheduled() error       { return refresh() }
func installedBundle() bool  { return false }
func canMigrateBundle() bool { return false }
func ensureBundleShortcut()  {}
