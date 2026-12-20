package main

import (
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
