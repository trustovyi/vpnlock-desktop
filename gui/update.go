package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/yourname/vpnlock/geoip"
)

func newer(next, current string) bool {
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

func packageName(platform, arch string) string {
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

var invalidUpdate = errors.New("invalid update")

func fetchUpdate(url string, dst io.Writer, limit int64, timeout time.Duration) error {
	client := http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 {
			return invalidUpdate
		}
		return nil
	}}
	res, err := client.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return invalidUpdate
	}
	n, err := io.Copy(dst, io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if n == 0 || n > limit {
		return invalidUpdate
	}
	return nil
}

// Never expose a partially downloaded installer or overwrite a previous download.
func saveUpdate(url, dir, name, sum string) (string, error) {
	f, err := os.CreateTemp(dir, ".vpnlock-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	err = fetchUpdate(url, io.MultiWriter(f, hash), 512<<20, 10*time.Minute)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if hex.EncodeToString(hash.Sum(nil)) != sum {
		return "", invalidUpdate
	}
	target := filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+"-"+strings.TrimPrefix(filepath.Base(f.Name()), ".vpnlock-")+filepath.Ext(name))
	if err := os.Rename(f.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

const updateBase = "https://github.com/trustovyi/vpnlock-desktop/releases"

// Use a distinct signing domain: a valid license or GeoIP grant is never an update.
const updateDomain = "vpnlock/update/v1:"

type updateManifest struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

func verifyUpdate(raw, signature []byte, key ed25519.PublicKey, current, name string) (string, string, bool) {
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, append([]byte(updateDomain), raw...), signature) {
		return "", "", false
	}
	var m updateManifest
	if json.Unmarshal(raw, &m) != nil || !newer(m.Version, current) {
		return "", "", false
	}
	sum := m.Files[name]
	digest, err := hex.DecodeString(sum)
	if err != nil || len(digest) != sha256.Size {
		return "", "", false
	}
	return m.Version, strings.ToLower(sum), true
}

func (u *ui) checkUpdate() {
	name := packageName(runtime.GOOS, runtime.GOARCH)
	if name == "" {
		return
	}
	const url = updateBase + "/latest/download/manifest.json"
	var raw, sig bytes.Buffer
	if fetchUpdate(url, &raw, 65536, 10*time.Second) != nil ||
		fetchUpdate(url+".sig", &sig, ed25519.SignatureSize, 10*time.Second) != nil {
		return
	}
	next, sum, ok := verifyUpdate(raw.Bytes(), sig.Bytes(), geoip.ReleaseKey(), u.session.Device().AppVersion, name)
	if !ok {
		return
	}
	// Neither a server redirect nor a manifest field can select a different package.
	target := updateBase + "/download/v" + next + "/" + name
	fyne.Do(func() { u.offerUpdate(next, target, name, sum) })
}

func (u *ui) offerUpdate(version, url, name, sum string) {
	label := u.versionLine
	caption := "Доступна версия " + version + " · Обновить"
	label.Importance = widget.HighImportance
	label.SetText(caption)
	label.copyInfo = func() {
		label.copyInfo = func() {}
		label.SetText("Скачиваем обновление…")
		go func() {
			home, err := os.UserHomeDir()
			var path string
			if err == nil {
				dir := filepath.Join(home, "Downloads")
				if err = os.MkdirAll(dir, 0700); err == nil {
					path, err = saveUpdate(url, dir, name, sum)
				}
			}
			fyne.Do(func() {
				u.offerUpdate(version, url, name, sum)
				if err != nil {
					dialog.ShowInformation("Обновление", "Не удалось скачать или проверить файл. Повторите попытку позже.", u.win)
					return
				}
				dialog.ShowInformation("Обновление скачано", "Файл проверен. Закройте приложение и установите обновление из файла:\n"+path, u.win)
			})
		}()
	}
}
