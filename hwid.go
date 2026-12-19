package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

// Некоторые панели (Remnawave и др.) отдают серверы только клиентам, которые
// присылают ID устройства (HWID), и считают устройства по нему — это занимает
// одно место из лимита устройств подписки. Поэтому отправляем HWID только
// с явного согласия пользователя (флаг --hwid on).
//
// ID стабильный: хэш от ID компьютера. Одинаковый у окна (без прав) и у ядра
// (с правами), без хранения в файлах, и не раскрывает сам ID компьютера.

var reIOPlatformUUID = regexp.MustCompile(`"IOPlatformUUID"\s*=\s*"([^"]+)"`)

func machineID() string {
	switch runtime.GOOS {
	case "linux":
		for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
			if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) > 0 {
				return strings.TrimSpace(string(b))
			}
		}
	case "darwin":
		if out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
			if m := reIOPlatformUUID.FindSubmatch(out); m != nil {
				return string(m[1])
			}
		}
	case "windows":
		if out, err := exec.Command("reg", "query", `HKLM\SOFTWARE\Microsoft\Cryptography`, "/v", "MachineGuid").Output(); err == nil {
			f := strings.Fields(string(out))
			if len(f) > 0 {
				return f[len(f)-1]
			}
		}
	}
	h, _ := os.Hostname()
	return "host:" + h
}

func deviceHWID() string {
	sum := sha256.Sum256([]byte("vpnlock-hwid:" + machineID()))
	return hex.EncodeToString(sum[:])[:32]
}

func deviceOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	default:
		return "Linux"
	}
}
