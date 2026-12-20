package main

import (
	"crypto/ed25519"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestUpdateVersion(t *testing.T) {
	for _, v := range []string{"0.8.5", "0.8.4", "0.8.6-rc", "../1", "0.08.6", "1.2", "1.0.-1"} {
		if newer(v, "0.8.5") {
			t.Fatal(v)
		}
	}
	if !newer("0.8.10", "0.8.5") || newer("1.0.0", "test") {
		t.Fatal("version comparison")
	}
	if packageName("windows", "arm64") != "vpnlock-windows-arm64.zip" || packageName("linux", "arm64") != "" || packageName("darwin", "amd64") != "vpnlock-macos.dmg" {
		t.Fatal("platform selection")
	}
}

func TestVerifiedDownload(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "abc") }))
	defer s.Close()
	dir := t.TempDir()
	if _, err := saveUpdate(s.URL, dir, "test.zip", "bad"); err == nil {
		t.Fatal("accepted bad hash")
	}
	if entries, _ := os.ReadDir(dir); len(entries) > 0 {
		t.Fatal("partial download")
	}
	path, err := saveUpdate(s.URL, dir, "test.zip", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "abc" {
		t.Fatal("missing download")
	}
}

func TestSignedUpdate(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"version":"0.8.6","files":{"vpnlock-macos.dmg":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}}`)
	sig := ed25519.Sign(priv, append([]byte(updateDomain), raw...))
	for _, tc := range []struct {
		payload, proof []byte
		version, file  string
		valid          bool
	}{
		{raw, sig, "0.8.5", "vpnlock-macos.dmg", true},
		{raw, nil, "0.8.5", "vpnlock-macos.dmg", false},
		{raw, ed25519.Sign(priv, raw), "0.8.5", "vpnlock-macos.dmg", false},
		{append(raw, ' '), sig, "0.8.5", "vpnlock-macos.dmg", false},
		{raw, sig, "0.8.6", "vpnlock-macos.dmg", false},
		{raw, sig, "0.8.5", "vpnlock-windows-arm64.zip", false},
	} {
		_, _, ok := verifyUpdate(tc.payload, tc.proof, pub, tc.version, tc.file)
		if ok != tc.valid {
			t.Errorf("unexpected result for %s %s", tc.version, tc.file)
		}
	}
}
