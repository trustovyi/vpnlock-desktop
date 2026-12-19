//go:build windows

package main

import (
	"os/exec"
	"strings"
	"syscall"
)

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// runElevated: окно UAC, ядро запускается скрыто. Вывод ядра не перехватить
// (ограничение RunAs) — текст ошибки окно берёт из status.json.
func runElevated(bin string, args ...string) (string, error) {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = psQuote(`"` + a + `"`)
	}
	argList := ""
	if len(q) > 0 {
		argList = " -ArgumentList " + strings.Join(q, ",")
	}
	script := "try { $p = Start-Process -FilePath " + psQuote(bin) + argList +
		" -Verb RunAs -WindowStyle Hidden -Wait -PassThru; exit $p.ExitCode } catch { Write-Output 'CANCELLED'; exit 1223 }"
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	out, err := cmd.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "CANCELLED") {
		return "", err // подробности в status.json
	}
	return string(out), err
}

func isCancel(err error, out string) bool { return strings.Contains(out, "CANCELLED") }

func elevationHint(err error, text string) string { return text }

// hideConsole — ядро консольное; без этого при чтении ID устройства или версии мелькало бы чёрное окно.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
