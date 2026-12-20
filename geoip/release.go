package geoip

import (
	"crypto/ed25519"
	"encoding/base64"
)

// ReleaseKey is independent of the license and GeoIP signing authority.
const releasePublicKey = "n6TTwuevmLypm-Ez1_4Z6Jr05he10OKuFCItgkCeuhc"

func ReleaseKey() ed25519.PublicKey {
	key, _ := base64.RawURLEncoding.DecodeString(releasePublicKey)
	return key
}
