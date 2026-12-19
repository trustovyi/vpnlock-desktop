package main

import (
	"errors"
	"path/filepath"
	"strings"
)

// errNotInApplications — macOS-приложение запущено не из «Программ» (из образа диска,
// «Загрузок» или через App Translocation). Службу launchd на такой путь не ставим:
// он временный или исчезнет, и защита не поднимется после перезагрузки.
var errNotInApplications = errors.New("vpnlock запущен не из папки «Программы»: перенесите vpnlock.app в /Applications и включите защиту снова")

// appBundle возвращает путь к .app, если exe лежит в X.app/Contents/MacOS/.
func appBundle(exe string) (string, bool) {
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	bundle := filepath.Dir(contents)
	if filepath.Base(macos) != "MacOS" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(bundle, ".app") {
		return "", false
	}
	return bundle, true
}

// inApplications — .app лежит прямо в /Applications (не в подпапке, не в ~/Applications).
func inApplications(bundle string) bool {
	return filepath.Dir(bundle) == "/Applications"
}

// daemonTarget выбирает файл для службы: ядро внутри .app — только из /Applications,
// без копирования; одиночный консольный файл копируется в постоянное место.
func daemonTarget(exe string, copy func() (string, error)) (string, error) {
	if bundle, ok := appBundle(exe); ok {
		if !inApplications(bundle) {
			return "", errNotInApplications
		}
		return exe, nil
	}
	return copy()
}
