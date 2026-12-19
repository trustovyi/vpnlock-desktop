package main

import (
	"io"
	"os"
	"path/filepath"
)

// installedExe — постоянное место для копии программы, которую запускает планировщик.
func installedExe() string {
	switch goos() {
	case "windows":
		return filepath.Join(configDir(), "vpnlock.exe")
	default:
		return "/usr/local/bin/vpnlock"
	}
}

// copySelf кладёт текущий файл в installedExe(), чтобы автообновление не зависело
// от того, куда пользователь скачал программу.
func copySelf() (string, error) {
	dst := installedExe()
	src, err := os.Executable()
	if err != nil {
		return "", err
	}
	if s, _ := filepath.EvalSymlinks(src); s != "" {
		src = s
	}
	if src == dst {
		return dst, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	out.Close()
	_ = os.Remove(dst) // на Windows rename поверх существующего файла не работает
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	return dst, nil
}
