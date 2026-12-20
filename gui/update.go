package main

import (
	"crypto/sha256"
	"encoding/hex"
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

// The source is fixed by the build, never supplied by the license or a user.
var updateBase string

func (u *ui) checkUpdate() {
	name := packageName(runtime.GOOS, runtime.GOARCH)
	if name == "" || !strings.HasPrefix(updateBase, "https://") {
		return
	}
	var buf strings.Builder
	if fetchUpdate(updateBase+"/latest/download/VERSION", &buf, 64, 10*time.Second) != nil {
		return
	}
	next := strings.TrimSpace(buf.String())
	if !newer(next, u.session.Device().AppVersion) {
		return
	}
	base := updateBase + "/download/v" + next + "/"
	buf.Reset()
	if fetchUpdate(base+"SHA256SUMS.txt", &buf, 65536, 10*time.Second) != nil {
		return
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != name {
			continue
		}
		if digest, err := hex.DecodeString(fields[0]); err != nil || len(digest) != sha256.Size {
			return
		}
		fyne.Do(func() { u.offerUpdate(next, base+name, name, fields[0]) })
		return
	}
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
