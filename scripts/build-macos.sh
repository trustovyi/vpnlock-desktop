#!/bin/bash
# Сборка vpnlock.app (arm64 + x86_64) и релизных архивов macOS:
#   dist/vpnlock-macos.dmg — образ: vpnlock.app и ярлык «Программы» (перетащить → установлено);
#   dist/vpnlock-macos.zip — тот же .app архивом (старые ссылки и обновление).
#
# bash scripts/build-macos.sh [ВЕРСИЯ]
#
# Подпись и нотаризация включаются переменными окружения; без них — ad-hoc подпись
# (macOS покажет «неизвестный разработчик»):
#   MACOS_SIGN_IDENTITY   "Developer ID Application: Имя (TEAMID)" из связки ключей;
#   MACOS_NOTARY_PROFILE  профиль `xcrun notarytool store-credentials`, или
#   MACOS_NOTARY_KEY / MACOS_NOTARY_KEY_ID / MACOS_NOTARY_ISSUER  ключ App Store Connect API (.p8).
#   DMG_LAYOUT=1          фон и расстановка значков в окне образа через Finder (в CI обязательно;
#                         локально macOS спросит разрешение управлять Finder).
set -euo pipefail
cd "$(dirname "$0")/.."

VER=${1:-0.0.0}
VER=${VER#v}
source scripts/license-flags.sh
APP=build/vpnlock.app
rm -rf "$APP" build/dmg build/dmg-bg*.png dist/vpnlock-macos.dmg dist/vpnlock-macos.zip
mkdir -p build dist "$APP/Contents/MacOS" "$APP/Contents/Resources"

for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags="-s -w $core_flags" -o build/vpnlock-$arch .
  (cd gui && CGO_ENABLED=1 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags="-s -w $license_flags" -o ../build/app-$arch .)
done
lipo -create -output "$APP/Contents/MacOS/vpnlock-app" build/app-arm64 build/app-amd64
lipo -create -output "$APP/Contents/MacOS/vpnlock" build/vpnlock-arm64 build/vpnlock-amd64

ICONSET=build/icon.iconset
rm -rf "$ICONSET" && mkdir "$ICONSET"
for s in 16 32 128 256 512; do
  sips -z $s $s gui/Icon.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
  sips -z $((s*2)) $((s*2)) gui/Icon.png --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/icon.icns"

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>System Kill Switch</string>
  <key>CFBundleDisplayName</key><string>System Kill Switch</string>
  <key>CFBundleIdentifier</key><string>io.github.vpnlock</string>
  <key>CFBundleExecutable</key><string>vpnlock-app</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$VER</string>
  <key>CFBundleVersion</key><string>$VER</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
plutil -lint "$APP/Contents/Info.plist" >/dev/null

# Подпись: сначала вложенное ядро, затем сам .app (его главный файл — vpnlock-app).
if [ -n "${MACOS_SIGN_IDENTITY:-}" ]; then
  for f in "$APP/Contents/MacOS/vpnlock" "$APP"; do
    codesign --force --options runtime --timestamp -s "$MACOS_SIGN_IDENTITY" "$f"
  done
else
  echo "MACOS_SIGN_IDENTITY не задан — ad-hoc подпись (без Developer ID)"
  codesign --force --deep -s - "$APP"
fi
codesign --verify --deep --strict "$APP"

ditto -c -k --keepParent "$APP" dist/vpnlock-macos.zip

# Образ: vpnlock.app + ярлык на /Applications, фон со стрелкой и раскладка окна Finder
# (как у Telegram, Chrome): значок слева, «Программы» справа. Координаты значков —
# те же, что у стрелки в scripts/dmgbg (AppX, LinkX, IconY).
STAGE=build/dmg
mkdir -p "$STAGE/.background"
ditto "$APP" "$STAGE/vpnlock.app"
ln -s /Applications "$STAGE/Applications"
go run ./scripts/dmgbg build/dmg-bg.png 1
go run ./scripts/dmgbg build/dmg-bg@2x.png 2
tiffutil -cathidpicheck build/dmg-bg.png build/dmg-bg@2x.png -out "$STAGE/.background/background.tiff" >/dev/null
RW=build/vpnlock-rw.dmg
rm -f "$RW"
SIZE=$(( $(du -sm "$STAGE" | cut -f1) + 20 ))
hdiutil create -quiet -volname vpnlock -srcfolder "$STAGE" -fs HFS+ -format UDRW -size ${SIZE}m -ov "$RW"
if [ "${DMG_LAYOUT:-0}" = 1 ]; then
  [ -e /Volumes/vpnlock ] && { echo "уже подключён том /Volumes/vpnlock — отключите его" >&2; exit 1; }
  DEV=$(hdiutil attach -readwrite -noverify -noautoopen -mountpoint /Volumes/vpnlock "$RW" | awk '/Apple_HFS/{print $1}')
  osascript <<'OSA'
tell application "Finder"
  tell disk "vpnlock"
    open
    set current view of container window to icon view
    set toolbar visible of container window to false
    set statusbar visible of container window to false
    -- 540×380 точек под заголовком окна, как у фона
    set the bounds of container window to {200, 120, 740, 528}
    set opts to the icon view options of container window
    set arrangement of opts to not arranged
    set icon size of opts to 112
    set text size of opts to 13
    set background picture of opts to file ".background:background.tiff"
    set position of item "vpnlock.app" of container window to {140, 170}
    set position of item "Applications" of container window to {400, 170}
    close
    open
    update without registering applications
    delay 2
    close
  end tell
end tell
OSA
  # Finder пишет раскладку в .DS_Store не сразу: ждём файл, без него образ «голый».
  for _ in $(seq 1 20); do [ -s /Volumes/vpnlock/.DS_Store ] && break; sleep 0.5; done
  [ -s /Volumes/vpnlock/.DS_Store ] || { hdiutil detach -quiet "$DEV"; echo "Finder не сохранил раскладку окна" >&2; exit 1; }
  rm -rf /Volumes/vpnlock/.fseventsd
  sync
  hdiutil detach -quiet "$DEV"
fi
hdiutil convert -quiet "$RW" -format UDZO -imagekey zlib-level=9 -o dist/vpnlock-macos.dmg
rm -f "$RW"
[ -n "${MACOS_SIGN_IDENTITY:-}" ] && codesign --force --timestamp -s "$MACOS_SIGN_IDENTITY" dist/vpnlock-macos.dmg

# Нотаризация: образ целиком (в билет попадает и .app внутри), затем скрепка на образ.
notary=()
if [ -n "${MACOS_NOTARY_PROFILE:-}" ]; then
  notary=(--keychain-profile "$MACOS_NOTARY_PROFILE")
elif [ -n "${MACOS_NOTARY_KEY:-}" ]; then
  notary=(--key "$MACOS_NOTARY_KEY" --key-id "$MACOS_NOTARY_KEY_ID" --issuer "$MACOS_NOTARY_ISSUER")
fi
if [ ${#notary[@]} -gt 0 ]; then
  [ -n "${MACOS_SIGN_IDENTITY:-}" ] || { echo "нотаризация требует MACOS_SIGN_IDENTITY" >&2; exit 1; }
  xcrun notarytool submit dist/vpnlock-macos.dmg "${notary[@]}" --wait
  xcrun stapler staple dist/vpnlock-macos.dmg
  spctl -a -t open --context context:primary-signature -v dist/vpnlock-macos.dmg
fi

hdiutil verify -quiet dist/vpnlock-macos.dmg
ls -l dist/vpnlock-macos.dmg dist/vpnlock-macos.zip
