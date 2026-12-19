# Sourced by release builds. Never print linker flags.
license_flags=
core_flags=
if [[ ${GITHUB_REF:-} == refs/tags/* ]]; then
  [[ ${API_BASE:-} =~ ^https://[a-z0-9.-]+$ &&
     ${FRONT_IP:-} =~ ^[0-9.]+$ &&
     ${RELAY_IP:-} =~ ^[0-9.]+$ &&
     $FRONT_IP != "$RELAY_IP" &&
     ${RELAY_HOST:-} =~ ^[a-z0-9-]+(\.[a-z0-9-]+)+$ &&
     ${RELAY_SPARE_SHA256:-} =~ ^[0-9a-f]{64}$ &&
     ${RELAY_CERT_SHA256:-} != "$RELAY_SPARE_SHA256" &&
     ${RELAY_CERT_SHA256:-} =~ ^[0-9a-f]{64}$ ]] || {
    echo 'Missing or invalid license routing settings' >&2
    exit 1
  }
  core_flags="-X main.geoBase=$API_BASE -X main.geoRelayIP=$RELAY_IP -X main.geoRelayHost=$RELAY_HOST"
  core_flags+=" -X main.geoPin=$RELAY_CERT_SHA256 -X main.geoSpare=$RELAY_SPARE_SHA256"
  pkg=github.com/yourname/vpnlock/gui/license
  license_flags="-X $pkg.apiBase=$API_BASE -X $pkg.dedicatedAPIIPs=$FRONT_IP"
  license_flags+=" -X $pkg.relayIP=$RELAY_IP -X $pkg.relayHost=$RELAY_HOST -X $pkg.relayCertSHA256=$RELAY_CERT_SHA256 -X $pkg.relaySpareSHA256=$RELAY_SPARE_SHA256"
fi
