//go:build windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func ps(script string) error {
	f, err := os.CreateTemp("", "vpnlock-*.ps1")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	// BOM, чтобы Windows PowerShell 5.1 правильно прочитал кириллицу
	f.Write([]byte{0xEF, 0xBB, 0xBF})
	f.WriteString(script)
	f.Close()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func backendOn(p Plan) error { return ps(GenWinOn(p)) }
func backendOff() error      { return ps(GenWinOff()) }
func backendActive() bool    { return ps(GenWinActive()) == nil }

func isAdmin() bool {
	return exec.Command("net", "session").Run() == nil
}

func elevate(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.Abs(exe)
	argList := ""
	if len(args) > 0 {
		q := make([]string, len(args))
		for i, a := range args {
			q[i] = "'" + strings.ReplaceAll(a, "'", "''") + "'"
		}
		argList = " -ArgumentList " + strings.Join(q, ",")
	}
	script := fmt.Sprintf("Start-Process -FilePath '%s' -Verb RunAs%s", strings.ReplaceAll(exe, "'", "''"), argList)
	if err := exec.Command("powershell.exe", "-NoProfile", "-Command", script).Run(); err != nil {
		return fmt.Errorf("не удалось получить права администратора: %v", err)
	}
	os.Exit(0)
	return nil
}

// pause не даёт окну закрыться сразу после команды при запуске двойным кликом.
func pause() {
	fmt.Print("\nНажмите Enter, чтобы закрыть окно...")
	bufio.NewReader(os.Stdin).ReadString('\n')
}

func backendRules() (string, error) {
	f, err := os.CreateTemp("", "vpnlock-*.ps1")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.Write([]byte{0xEF, 0xBB, 0xBF})
	f.WriteString(fmt.Sprintf(`$r = Get-NetFirewallRule -Group '%s' -ErrorAction SilentlyContinue | Where-Object { $_.Enabled -eq 'True' -and $_.Action -eq 'Block' }
if (-not $r) { exit 1 }
$off = Get-NetFirewallProfile | Where-Object { -not $_.Enabled }
if ($off) { Write-Output 'FIREWALL_OFF'; exit 2 }
$r | Get-NetFirewallAddressFilter | ForEach-Object { $_.RemoteAddress }
`, winGroup))
	f.Close()
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name()).CombinedOutput()
	if strings.Contains(string(out), "FIREWALL_OFF") {
		return "", fmt.Errorf("Брандмауэр Windows выключен — правила не действуют")
	}
	if err != nil {
		return "", fmt.Errorf("правил vpnlock в брандмауэре нет")
	}
	return string(out), nil
}
