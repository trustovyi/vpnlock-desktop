package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTwoIndependentSignatures(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	server, key, _ := ed25519.GenerateKey(nil)
	data := []byte("installed")
	raw := []byte(fmt.Sprintf(`{"version":"0.8.7","files":{"file.zip":"%x"}}`, sha256.Sum256(data)))
	sig := ed25519.Sign(priv, append([]byte(Domain), raw...))
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	for _, tc := range []string{"ok", "manual", "disabled", "revoked", "revoked-before-swap", "bad-signature", "bad-file", "replay", "wrong-key", "wrong-hash", "network", "disk"} {
		t.Run(tc, func(t *testing.T) {
			installed, requests, downloads := false, 0, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/latest/download/manifest.json":
					w.Write(raw)
				case "/latest/download/manifest.json.sig":
					if tc == "bad-signature" {
						w.Write(make([]byte, 64))
					} else {
						w.Write(sig)
					}
				case "/download/v0.8.7/file.zip":
					downloads++
					if tc == "bad-file" {
						w.Write([]byte("substitute"))
					} else {
						w.Write(data)
					}
				case "/lock/v1/status":
					requests++
					if tc == "network" {
						w.WriteHeader(503)
						return
					}
					if tc == "revoked" || tc == "revoked-before-swap" && requests == 2 {
						w.Write([]byte("{}"))
						return
					}
					var q map[string]string
					json.NewDecoder(r.Body).Decode(&q)
					k, h, n := key, hash, q["nonce"]
					if tc == "replay" {
						n = "stale"
					}
					if tc == "wrong-key" {
						k = priv
					}
					if tc == "wrong-hash" {
						h = "another"
					}
					proof := ed25519.Sign(k, []byte("vpnlock/install/v1:"+q["update_version"]+":"+h+":"+n))
					json.NewEncoder(w).Encode(Approval{h, base64.RawURLEncoding.EncodeToString(proof)})
				default:
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			dir := t.TempDir()
			job := Job{srv.URL, "0.8.6", "file.zip", dir, pub, func(v, h string) error { return Confirm(srv.URL, server, v, h) }, func(file, v string, commit func() error) error {
				if tc == "disk" {
					return os.ErrPermission
				}
				if err := commit(); err != nil {
					return err
				}
				installed = true
				return nil
			}}
			s := job.Run(func() bool { return tc != "disabled" && tc != "manual" }, tc == "manual")
			want := tc == "ok" || tc == "manual"
			if installed != want || (s.Installed == "0.8.7") != want {
				t.Fatal(s)
			}
			if (tc == "bad-file" || tc == "network" || tc == "bad-signature" || tc == "disk") != s.Failed {
				t.Fatal(s)
			}
			if !want && tc != "bad-file" && tc != "disk" && tc != "revoked-before-swap" && downloads != 0 {
				t.Fatal("download without authorization")
			}
			if files, _ := os.ReadDir(dir); len(files) != 0 {
				t.Fatal("leftover files")
			}
		})
	}
}

func TestPreferenceAndRequests(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "update-controls"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"request", "disabled"} {
		if Exists(Flag(dir, name)) {
			t.Fatal("unexpected initial flag")
		}
		for _, value := range []bool{true, true, false, false} {
			if err := SetFlag(dir, name, value); err != nil || Exists(Flag(dir, name)) != value {
				t.Fatal(name, value, err)
			}
		}
	}
}
