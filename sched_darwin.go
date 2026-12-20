//go:build darwin

package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func goos() string { return "darwin" }

const (
	plistLabel = "com.vpnlock.refresh"
	plistPath  = "/Library/LaunchDaemons/com.vpnlock.refresh.plist"
)

// launchd: запуск при загрузке системы и каждые 30 минут.
func installScheduler() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if s, _ := filepath.EvalSymlinks(exe); s != "" {
		exe = s
	}
	// Ядро из .app — только из /Applications; консольный файл — копия в /usr/local/bin.
	if exe, err = daemonTarget(exe, copySelf); err != nil {
		return err
	}
	plist := launchdPlist(plistLabel, exe)
	_ = exec.Command("launchctl", "bootout", "system/"+plistLabel).Run()
	if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("launchctl", "bootstrap", "system", plistPath).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl: %v %s", err, out)
	}
	return nil
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func launchdPlist(label, exe string) string {
	action, interval := "refresh", 1800
	if exe == macApp+"/Contents/MacOS/vpnlock" {
		action, interval = "scheduled", 60
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>StartInterval</key><integer>%d</integer>
  <key>StandardOutPath</key><string>/var/log/vpnlock.log</string>
  <key>StandardErrorPath</key><string>/var/log/vpnlock.log</string>
</dict>
</plist>
`, xmlText(label), xmlText(exe), action, interval)
}

func uninstallScheduler() error {
	if _, err := os.Stat(plistPath); err != nil {
		return nil
	}
	_ = exec.Command("launchctl", "bootout", "system/"+plistLabel).Run()
	return os.Remove(plistPath)
}

func schedulerInstalled() bool { _, err := os.Stat(plistPath); return err == nil }
