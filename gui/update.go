package main

import (
	"bytes"
	"crypto/ed25519"

	"os"
	"path/filepath"
	"runtime"

	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/internal/update"
)

func (u *ui) checkUpdate() {
	name := update.PackageName(runtime.GOOS, runtime.GOARCH)
	if name == "" {
		return
	}
	const url = update.Base + "/latest/download/manifest.json"
	var raw, sig bytes.Buffer
	if update.Fetch(url, &raw, 65536, 10*time.Second) != nil ||
		update.Fetch(url+".sig", &sig, ed25519.SignatureSize, 10*time.Second) != nil {
		return
	}
	next, sum, ok := update.Verify(raw.Bytes(), sig.Bytes(), geoip.ReleaseKey(), u.session.Device().AppVersion, name)
	if !ok {
		return
	}
	// Neither a server redirect nor a manifest field can select a different package.
	target := update.Base + "/download/v" + next + "/" + name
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
					path, err = update.Download(url, dir, name, sum)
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

const failedUpdate = "Не удалось обновиться, повторим позже"

func (u *ui) watchUpdates(stop <-chan struct{}, exe string) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		s := update.Read(configDir())
		fyne.Do(func() { u.showUpdate(s, exe) })
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

func (u *ui) showUpdate(s update.State, exe string) {
	label := u.versionLine
	current := u.session.Device().AppVersion
	if update.Newer(s.Installed, current) && !u.busy && !u.requesting && !u.restarting {
		if device().AppVersion != s.Installed {
			return
		}
		// Relaunch in the original user session. The service never starts a GUI as root.
		if err := launchUpdatedGUI(exe); err != nil {
			label.SetText(failedUpdate)
			return
		}
		u.restarting = true
		go u.app.Quit()
		return
	}
	if s.Installed == current && current != "" && u.app.Preferences().String("notified-update") != current {
		u.app.Preferences().SetString("notified-update", current)
		u.noticeUntil = time.Now().Add(8 * time.Second)
	}
	if time.Now().Before(u.noticeUntil) {
		label.SetText("System Kill Switch обновлён до " + current)
		return
	}
	if s.Checked == 0 {
		return
	}
	if u.originalVersion == nil {
		u.originalVersion = u.versionLabel().(*supportLabel)
	}
	normal := u.originalVersion
	label.copyInfo = normal.copyInfo
	label.Importance = widget.MediumImportance
	text := normal.Text
	if update.Newer(s.Available, current) || s.Failed {
		label.Importance = widget.HighImportance
		text = "Доступна версия " + s.Available + " · Обновить"
		if s.Failed {
			text = failedUpdate + " · Обновить"
		}
		label.copyInfo = func() {
			if err := update.SetFlag(configDir(), "request", true); err != nil {
				label.SetText(failedUpdate)
				return
			}
			u.requestedAt = s.Checked
			label.SetText("Проверяем обновление…")
		}
		if u.requestedAt == s.Checked {
			text = "Проверяем обновление…"
		}
	}
	if label.Text != text {
		label.SetText(text)
	}
}
func (u *ui) updateSetting() fyne.CanvasObject {
	if runtime.GOOS == "linux" {
		blank := container.NewWithoutLayout()
		blank.Hide()
		return blank
	}
	c := newSwitch()
	c.SetChecked(!update.Exists(update.Flag(configDir(), "disabled")))
	c.OnChanged = func(enabled bool) {
		if err := update.SetFlag(configDir(), "disabled", !enabled); err != nil {
			c.Checked = !enabled
			c.Refresh()
			u.versionLine.SetText(failedUpdate)
		}
	}
	return container.NewBorder(nil, nil, nil, c, settingText("Обновлять автоматически", "Новые версии ставятся сами, защита не прерывается"))
}
