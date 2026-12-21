#!/bin/bash
# Only pfctl queries are privileged. Test fixtures never replace the installed app.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$HOME/sdk/go/bin:$PATH"
export VL_OLD="${1:-/tmp/vl088-release/vpnlock-macos.zip}"
export VL_PACKAGE="$PWD/dist/vpnlock-macos.dmg"
test -f "$VL_OLD" && test -f "$VL_PACKAGE" || exit 1
snapshot(){
 sudo /sbin/pfctl -s info 2>/dev/null | grep 'Status: Enabled' >/dev/null
 sudo /sbin/pfctl -a com.apple/vpnlock -sr 2>/dev/null |
 awk '/block/{active=1} {print} END {if(!active)exit 1}' | shasum -a 256
}
sudo -v
initial=$(snapshot) || { echo 'PF protection is not active or cannot be read'; exit 1; }
for state in closed open; do
 go test -count=1 -run "^TestMacUpgrade$/^$state$" .
 test "$initial" = "$(snapshot)" || { echo 'PF changed';exit 1; }
done
echo 'PASS: 0.8.8 to test build, closed and open, PF active and unchanged'
