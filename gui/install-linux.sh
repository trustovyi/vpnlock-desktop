#!/bin/sh
# Установка окна vpnlock в /opt/vpnlock и ярлыка в меню приложений
set -e
cd "$(dirname "$0")"
sudo mkdir -p /opt/vpnlock
sudo cp vpnlock vpnlock-app Icon.png /opt/vpnlock/
sudo chmod 755 /opt/vpnlock/vpnlock /opt/vpnlock/vpnlock-app
sudo cp vpnlock.desktop /usr/share/applications/vpnlock.desktop
echo "Готово: System Kill Switch появился в меню приложений."
