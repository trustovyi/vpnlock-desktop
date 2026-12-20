package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type State struct {
	Available string
	Installed string
	Failed    bool
	Checked   int64
}

func Flag(dir, name string) string { return filepath.Join(dir, "update-controls", name) }
func Exists(path string) bool      { _, err := os.Lstat(path); return err == nil }
func SetFlag(dir, name string, on bool) error {
	p := Flag(dir, name)
	if !on {
		err := os.Remove(p)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}
func Read(dir string) (s State) {
	b, err := os.ReadFile(filepath.Join(dir, "update.json"))
	if err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return
}

type Approval struct {
	Manifest string `json:"manifest_sha256"`
	Proof    string `json:"proof"`
}

func (a Approval) Valid(key ed25519.PublicKey, v, hash, nonce string) bool {
	sig, err := base64.RawURLEncoding.DecodeString(a.Proof)
	return err == nil && a.Manifest == hash && len(key) == ed25519.PublicKeySize &&
		ed25519.Verify(key, []byte("vpnlock/install/v1:"+v+":"+hash+":"+nonce), sig)
}

var Denied = errors.New("release not approved")

func Confirm(base string, key ed25519.PublicKey, v, hash string) error {
	n := make([]byte, 32)
	if _, err := rand.Read(n); err != nil {
		return err
	}
	nonce := hex.EncodeToString(n)
	body, _ := json.Marshal(map[string]string{"update_version": v, "nonce": nonce})
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Post(base+"/lock/v1/status", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == 400 || res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 404 {
		return Denied
	}
	if res.StatusCode != 200 {
		return Invalid
	}
	var a Approval
	data, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return err
	}
	if json.Unmarshal(data, &a) != nil || !a.Valid(key, v, hash, nonce) {
		return Denied
	}
	return nil
}

type Job struct {
	Base, Current, Name, Temp string
	Key                       ed25519.PublicKey
	Authorize                 func(version, hash string) error
	Install                   func(path, version string, commit func() error) error
}

func (j Job) Run(automatic func() bool, manual bool) (s State) {
	s.Checked = time.Now().Unix()
	if err := j.run(&s, automatic, manual); err != nil && !errors.Is(err, Denied) {
		s.Failed = true
	}
	return
}
func (j Job) run(s *State, automatic func() bool, manual bool) error {
	url := j.Base + "/latest/download/manifest.json"
	var raw, sig bytes.Buffer
	if err := Fetch(url, &raw, 65536, 15*time.Second); err != nil {
		return err
	}
	if err := Fetch(url+".sig", &sig, 64, 15*time.Second); err != nil {
		return err
	}
	v, sum, ok := Verify(raw.Bytes(), sig.Bytes(), j.Key, "0.0.0", j.Name)
	if !ok {
		return Invalid
	}
	if !Newer(v, j.Current) {
		return nil
	}
	s.Available = v
	h := sha256.Sum256(raw.Bytes())
	commit := func() error {
		if !manual && !automatic() {
			return Denied
		}
		return j.Authorize(v, hex.EncodeToString(h[:]))
	}
	if err := commit(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(j.Temp, ".vpnlock-download-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path, err := Download(j.Base+"/download/v"+v+"/"+j.Name, dir, j.Name, sum)
	if err != nil {
		return err
	}
	if err = j.Install(path, v, commit); err != nil {
		return err
	}
	s.Available = ""
	s.Installed = v
	return nil
}
