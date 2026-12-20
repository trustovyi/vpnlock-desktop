package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func Newer(next, current string) bool {
	parse := func(s string) ([3]int, bool) {
		var parts [3]int
		fields := strings.Split(s, ".")
		if len(fields) != 3 {
			return parts, false
		}
		for i, f := range fields {
			n, err := strconv.Atoi(f)
			if err != nil || n < 0 || strconv.Itoa(n) != f {
				return parts, false
			}
			parts[i] = n
		}
		return parts, true
	}
	a, ok := parse(next)
	b, valid := parse(current)
	if !ok || !valid {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func PackageName(platform, arch string) string {
	switch platform {
	case "darwin":
		return "vpnlock-macos.dmg"
	case "windows":
		if arch == "arm64" || arch == "amd64" {
			return "vpnlock-windows-" + arch + ".zip"
		}
	case "linux":
		if arch == "amd64" {
			return "vpnlock-linux-amd64.tar.gz"
		}
	}
	return ""
}

var Invalid = errors.New("invalid update")

func Fetch(url string, dst io.Writer, limit int64, timeout time.Duration) error {
	client := http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 {
			return Invalid
		}
		return nil
	}}
	res, err := client.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return Invalid
	}
	n, err := io.Copy(dst, io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if n == 0 || n > limit {
		return Invalid
	}
	return nil
}

// Never expose a partially downloaded installer or overwrite a previous download.
func Download(url, dir, name, sum string) (string, error) {
	f, err := os.CreateTemp(dir, ".vpnlock-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	err = Fetch(url, io.MultiWriter(f, hash), 512<<20, 10*time.Minute)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if hex.EncodeToString(hash.Sum(nil)) != sum {
		return "", Invalid
	}
	target := filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+"-"+strings.TrimPrefix(filepath.Base(f.Name()), ".vpnlock-")+filepath.Ext(name))
	if err := os.Rename(f.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

const Base = "https://github.com/trustovyi/vpnlock-desktop/releases"

// Use a distinct signing domain: a valid license or GeoIP grant is never an update.
const Domain = "vpnlock/update/v1:"

type updateManifest struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

func Verify(raw, signature []byte, key ed25519.PublicKey, current, name string) (string, string, bool) {
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, append([]byte(Domain), raw...), signature) {
		return "", "", false
	}
	var m updateManifest
	if json.Unmarshal(raw, &m) != nil || !Newer(m.Version, current) {
		return "", "", false
	}
	sum := m.Files[name]
	digest, err := hex.DecodeString(sum)
	if err != nil || len(digest) != sha256.Size {
		return "", "", false
	}
	return m.Version, strings.ToLower(sum), true
}
