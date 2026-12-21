//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// runElevated: pkexec показывает графическое окно ввода пароля (polkit).
func runElevated(bin string, args ...string) (string, error) {
	if os.Geteuid() == 0 {
		out, err := exec.Command(bin, args...).CombinedOutput()
		return string(out), err
	}
	pk, err := exec.LookPath("pkexec")
	if err != nil {
		return "", fmt.Errorf("не найден pkexec (polkit). Установите policykit-1 или запустите окно через sudo")
	}
	out, err := exec.Command(pk, append([]string{bin}, args...)...).CombinedOutput()
	return string(out), err
}

// pkexec возвращает 126, если пользователь закрыл окно пароля.
func isCancel(err error, out string) bool {
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode() == 126
	}
	return false
}

// elevationHint — понятный текст для ошибок pkexec. В Ubuntu 24.04 и отмена окна пароля,
// и неверный пароль дают код 127 и «Not authorized», различить их нельзя.
func elevationHint(err error, text string) string {
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 127 {
		return text
	}
	low := strings.ToLower(text)
	if strings.Contains(low, "authentication agent") {
		return "Не открылось окно ввода пароля: в системе не запущен агент polkit. Запустите System Kill Switch из обычной графической сессии или выполните: sudo /opt/vpnlock/vpnlock on"
	}
	return "Права администратора не получены — ввод пароля отменён или пароль неверный."
}

func hideConsole(cmd *exec.Cmd) {}
