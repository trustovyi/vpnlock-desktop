package main

import (
	"errors"
	"path/filepath"
	"strings"
)

// Правила места установки macOS-приложения. Ядро (../bundle.go) ставит службу launchd
// только на /Applications/X.app; окно предлагает перенести себя туда (как LetsMove).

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

// inApplications — .app лежит прямо в /Applications.
func inApplications(bundle string) bool { return filepath.Dir(bundle) == "/Applications" }

// applicationsTarget — куда переносить: /Applications/<имя исходного .app>.
func applicationsTarget(origin string) string {
	return filepath.Join("/Applications", filepath.Base(origin))
}

// diskImageVolume — точка монтирования, если приложение открыто прямо с образа диска.
func diskImageVolume(origin string) string {
	rest, ok := strings.CutPrefix(origin, "/Volumes/")
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(rest, "/")
	if !ok || name == "" {
		return ""
	}
	return "/Volumes/" + name
}

// moveScript ($1 — исходный .app, $2 — цель в /Applications): копия рядом с целью,
// снятие карантина (иначе копия снова запустится через App Translocation), замена
// старой копии одним переименованием.
const moveScript = `set -e
src=$1; dst=$2; new="$dst.vpnlock-new"; old="$dst.vpnlock-old"
rm -rf "$new" "$old"
ditto "$src" "$new"
xattr -dr com.apple.quarantine "$new" 2>/dev/null || true
if [ -e "$dst" ]; then mv "$dst" "$old"; fi
mv "$new" "$dst"
rm -rf "$old"
`

// relaunchScript ($1 — pid старого окна, $2 — новый .app, $3 — образ диска или пусто):
// ждёт выхода, закрывает старое окно из заменённой копии (иначе open лишь активирует
// его), открывает копию из «Программ» и отключает образ, с которого запускались.
const relaunchScript = `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done
pkill -f -- "^$2/Contents/MacOS/vpnlock-app" 2>/dev/null && sleep 1
open "$2"
if [ -n "$3" ] && hdiutil info | awk -F'\t' -v v="$3" '$NF==v{f=1} END{exit !f}'; then
  hdiutil detach -quiet "$3" || true
fi
`

var errMoveCancelled = errors.New("перенос отменён")
