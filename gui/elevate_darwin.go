//go:build darwin

package main

import (
	"os/exec"
	"strings"
)

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func asQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// runElevated показывает стандартное окно macOS с запросом пароля администратора.
func runElevated(bin string, args ...string) (string, error) {
	if len(args) == 1 && args[0] == "status" {
		return runElevatedPrompt("System Kill Switch проверяет состояние защиты.", bin, args...)
	}
	return runElevatedPrompt("System Kill Switch меняет правила сетевого фильтра.", bin, args...)
}

func runElevatedPrompt(prompt, bin string, args ...string) (string, error) {
	out, err := exec.Command("osascript", "-e", shellScript(bin, args...)+" with prompt "+asQuote(prompt)+" with administrator privileges").CombinedOutput()
	return string(out), err
}

// shellScript — команда AppleScript «do shell script» с безопасно экранированными аргументами.
func shellScript(bin string, args ...string) string {
	parts := []string{shQuote(bin)}
	for _, a := range args {
		parts = append(parts, shQuote(a))
	}
	return "do shell script " + asQuote(strings.Join(parts, " ")+" 2>&1")
}

func isCancel(err error, out string) bool { return strings.Contains(out, "-128") }

func elevationHint(err error, text string) string { return text }

func hideConsole(cmd *exec.Cmd) {}
