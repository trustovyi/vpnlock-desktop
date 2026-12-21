package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yourname/vpnlock/internal/update"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestMacUpgrade(t *testing.T) {
	old, file := os.Getenv("VL_OLD"), os.Getenv("VL_PACKAGE")
	if old == "" || file == "" {
		t.Skip("requires old ZIP and new DMG")
	}
	for _, opened := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "open"}[opened], func(t *testing.T) {
			d := t.TempDir()
			if err := exec.Command("/usr/bin/ditto", "-x", "-k", old, d).Run(); err != nil {
				t.Fatal(err)
			}
			// A non-.app directory prevents a live move-to-Applications prompt.
			target := filepath.Join(d, "fixture")
			if err := os.Rename(filepath.Join(d, "vpnlock.app"), target); err != nil {
				t.Fatal(err)
			}
			core := filepath.Join(target, "Contents/MacOS/vpnlock")
			if err := checkCore(core, "0.8.8"); err != nil {
				t.Fatal(err)
			}
			if opened {
				cmd := exec.Command(core + "-app")
				cmd.Env = append(os.Environ(), "HOME="+d, "CFFIXED_USER_HOME="+d)
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() { cmd.Process.Kill(); cmd.Wait() }()
				time.Sleep(2 * time.Second)
				if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
					t.Fatal(err)
				}
			}
			stop := errors.New("cancel")
			if err := replaceApp(target, file, "0.8.9", func() error { return stop }); !errors.Is(err, stop) {
				t.Fatalf("expected stop, got %v", err)
			}
			if err := checkCore(core, "0.8.8"); err != nil {
				t.Fatal(err)
			}
			runFixtureUpdate(t, target, file)
			if err := checkCore(core, "0.8.9"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Exercise the complete installer with independent disposable signing keys.
// Neither a test manifest nor a test package is authorized for production.
func runFixtureUpdate(t *testing.T, target, file string) {
	t.Helper()
	pub, release, _ := ed25519.GenerateKey(nil)
	license, server, _ := ed25519.GenerateKey(nil)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(fmt.Sprintf(`{"version":"0.8.9","files":{"vpnlock-macos.dmg":"%x"}}`, sha256.Sum256(data)))
	sig := ed25519.Sign(release, append([]byte(update.Domain), raw...))
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/download/manifest.json":
			w.Write(raw)
		case "/latest/download/manifest.json.sig":
			w.Write(sig)
		case "/download/v0.8.9/vpnlock-macos.dmg":
			w.Write(data)
		case "/lock/v1/status":
			var q map[string]string
			json.NewDecoder(r.Body).Decode(&q)
			proof := ed25519.Sign(server, []byte("vpnlock/install/v1:"+q["update_version"]+":"+digest+":"+q["nonce"]))
			json.NewEncoder(w).Encode(update.Approval{Manifest: digest, Proof: base64.RawURLEncoding.EncodeToString(proof)})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	job := update.Job{Base: srv.URL, Current: "0.8.8", Key: pub, Temp: t.TempDir(), Name: "vpnlock-macos.dmg",
		Authorize: func(v, h string) error { return update.Confirm(srv.URL, license, v, h) },
		Install:   func(path, v string, commit func() error) error { return replaceApp(target, path, v, commit) }}
	if state := job.Run(func() bool { return true }, false); state.Installed != "0.8.9" || state.Failed {
		t.Fatalf("upgrade failed: %+v", state)
	}
}
