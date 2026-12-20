package geoip

import (
	"bytes"
	"crypto/ed25519"
	"testing"
)

func TestReleaseKeyIsIndependent(t *testing.T) {
	if len(ReleaseKey()) != ed25519.PublicKeySize || bytes.Equal(Key(), ReleaseKey()) {
		t.Fatal("invalid or reused release key")
	}
}
