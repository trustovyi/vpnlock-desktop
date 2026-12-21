// vpnlock GUI reads status.json and delegates firewall operations to the core.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/gui/license"
	"github.com/yourname/vpnlock/internal/boot"
)

var (
	//go:embed assets/tray_on.png
	trayOnPNG []byte
	//go:embed assets/tray_off.png
	trayOffPNG []byte
	//go:embed assets/shield_on.png
	shieldOnPNG []byte
	//go:embed assets/shield_off.png
	shieldOffPNG []byte
	//go:embed Icon.png
	appIconPNG []byte

	trayOn    = fyne.NewStaticResource("tray_on.png", trayOnPNG)
	trayOff   = fyne.NewStaticResource("tray_off.png", trayOffPNG)
	shieldOn  = fyne.NewStaticResource("shield_on.png", shieldOnPNG)
	shieldOff = fyne.NewStaticResource("shield_off.png", shieldOffPNG)
	appIcon   = fyne.NewStaticResource("Icon.png", appIconPNG)
)

type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type EntryStatus struct {
	Host  string   `json:"host"`
	IPs   []string `json:"ips"`
	Error string   `json:"error"`
}

// Status — копия структуры из ядра (status.json).
type Status struct {
	unreadable  bool
	ActiveSince int64         `json:"active_since,omitempty"`
	GeoVersion  string        `json:"geo_version"`
	Version     string        `json:"version"`
	Enabled     bool          `json:"enabled"`
	Active      bool          `json:"active"`
	Servers     []string      `json:"servers"`
	SubHost     string        `json:"sub_host"`
	AllowLAN    bool          `json:"allow_lan"`
	LastError   string        `json:"last_error"`
	Updated     string        `json:"updated"`
	Checks      []Check       `json:"checks"`
	Entries     []EntryStatus `json:"entries"`
	Direct      []string      `json:"direct"`
}

func (s Status) checksOK() bool {
	for _, c := range s.Checks {
		if !c.OK && !strings.HasPrefix(c.Name, "Включится после") {
			return false
		}
	}
	return true
}

func (s Status) checkError(endpointIPs []string) string {
	var details []string
	for _, c := range s.Checks {
		if c.OK || strings.HasPrefix(c.Name, "Включится после") {
			continue
		}
		if missing, ok := strings.CutPrefix(c.Detail, "нет в правилах: "); ok {
			var other []string
			for _, ip := range strings.Split(missing, ", ") {
				if slices.Contains(endpointIPs, ip) {
					details = append(details, "Нет разрешения для адреса сервера лицензий "+ip)
				} else {
					other = append(other, ip)
				}
			}
			if len(other) != 0 {
				details = append(details, "Нет разрешения для адресов: "+strings.Join(other, ", "))
			}
		} else if c.Detail != "" {
			details = append(details, c.Detail)
		} else {
			details = append(details, "Не пройдена проверка: "+c.Name)
		}
	}
	return strings.Join(details, "\n")
}

func configDir() string {
	switch runtime.GOOS {
	case "windows":
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "vpnlock")
	case "darwin":
		return "/Library/Application Support/vpnlock"
	default:
		return "/etc/vpnlock"
	}
}

func readStatus() Status {
	return readStatusFile(filepath.Join(configDir(), "status.json"), boot.Start())
}

func readStatusFile(path string, bootTime int64) Status {
	st := Status{AllowLAN: true}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st
	}
	if err != nil || json.Unmarshal(data, &st) != nil || st.Updated == "" || (st.Active && st.ActiveSince > 0 && st.ActiveSince < bootTime) {
		return Status{unreadable: true}
	}
	return st
}

func elapsedText(seconds int64) string {
	seconds = max(seconds, 0)
	return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

// The clock only repaints the label. The service owns the start time.
func (u *ui) runClock(stop <-chan struct{}) {
	clock := time.NewTicker(time.Second)
	defer clock.Stop()
	for {
		select {
		case <-stop:
			return
		case <-clock.C:
			fyne.Do(u.updateElapsed)
		}
	}
}

func (u *ui) updateElapsed() {
	if !u.st.Active || u.st.ActiveSince <= 0 || u.st.unreadable {
		u.elapsed.Hide()
		return
	}
	text := elapsedText(time.Now().Unix() - u.st.ActiveSince)
	if text != u.elapsed.Text {
		u.elapsed.SetText(text)
	}
	u.elapsed.Show()
}

// corePath — ядро лежит рядом с окном (в .app — в Contents/MacOS).
func corePath() string {
	exe, _ := os.Executable()
	name := "vpnlock"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(filepath.Dir(exe), name)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(configDir(), "vpnlock.exe")
	}
	return "/usr/local/bin/vpnlock"
}

// Цветные значки создаются после запуска приложения: Fyne требует, чтобы приложение уже было.
var iconOK, iconBad, iconWait fyne.Resource

func initIcons() {
	iconOK = theme.NewSuccessThemedResource(theme.ConfirmIcon())
	iconBad = theme.NewErrorThemedResource(theme.CancelIcon())
	iconWait = theme.NewWarningThemedResource(theme.ViewRefreshIcon())
}

func bold(s string) *widget.Label {
	return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

func small(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Importance = widget.LowImportance
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}

func (u *ui) setupTray() {
	desk, ok := u.app.(desktop.App)
	if !ok || !trayAvailable() {
		return // нет трея — закрытие окна завершает программу, иначе окно не вернуть
	}
	u.desk = desk
	u.trayState = fyne.NewMenuItem("", nil)
	u.trayState.Disabled = true
	u.trayTog = fyne.NewMenuItem("", u.onToggle)
	open := fyne.NewMenuItem("Открыть окно", func() { u.win.Show(); u.win.RequestFocus() })
	u.trayMenu = fyne.NewMenu("System Kill Switch", u.trayState, fyne.NewMenuItemSeparator(), u.trayTog, open)
	desk.SetSystemTrayMenu(u.trayMenu) // пункт «Выход» Fyne добавляет сам
	desk.SetSystemTrayIcon(trayOff)
}

type ui struct {
	originalVersion *supportLabel
	restarting      bool
	noticeUntil     time.Time
	requestedAt     int64
	elapsed         *widget.Label
	versionLine     *supportLabel
	headerLayout    *fyne.Container
	app             fyne.App
	win             fyne.Window

	session *license.Session
	status  func() Status
	core    func(string, ...string) (string, error)
	st      Status

	requesting, busy                     bool
	coreMessage, licenseError, coreError string

	check             *widget.Label
	action            *container.ThemeOverride
	planStyle         *windowStyle
	shield            *canvas.Image
	title             *widget.Label
	subtitle          *widget.Label
	toggle            *widget.Button
	gear              *widget.Button
	applySettings     *widget.Button
	key               *widget.Entry
	activate          *widget.Button
	help              *widget.Hyperlink
	subscription      *widget.Hyperlink
	subscriptionLabel *widget.Label
	activation        *fyne.Container
	account           *fyne.Container
	progress          *widget.ProgressBarInfinite
	errLabel          *widget.Label
	closeHint         *canvas.Text
	advanced          *advancedUI

	trayMenu  *fyne.Menu
	trayState *fyne.MenuItem
	trayTog   *fyne.MenuItem
	desk      desktop.App
}

func device() license.Device {
	read := func(flag string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, corePath(), flag)
		hideConsole(cmd)
		data, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(data))
	}
	name, _ := os.Hostname()
	return license.Device{ID: read("device-id"), Name: name, OS: runtime.GOOS, AppVersion: read("--version")}
}

func main() {
	if !graphicsReady() {
		return
	}
	// До окна Fyne, как LetsMove: системный вопрос о переносе в «Программы».
	_, _ = offerMove()
	app.SetMetadata(fyne.AppMetadata{ID: "io.github.vpnlock", Name: "System Kill Switch", Icon: appIcon})
	a := app.New()
	u := newUI(a, license.ConfiguredClient(device()), license.UserStore(), readStatus, runElevated)
	u.setupTray()
	stop := make(chan struct{})
	if runtime.GOOS == "linux" {
		go u.checkUpdate()
	} else {
		exe, _ := os.Executable()
		go retireLegacyParent(exe, u.session.Device().AppVersion)
		go u.watchUpdates(stop, exe)
	}
	defer close(stop)
	go u.runClock(stop)
	u.render()

	u.win.SetCloseIntercept(func() {
		if u.desk != nil {
			u.win.Hide()
		} else {
			a.Quit()
		}
	})
	go func() {
		id := networkID()
		watch := networkWatch{last: id, candidate: id, checked: time.Now()}
		poll := time.NewTicker(10 * time.Second)
		refresh := time.NewTicker(3 * time.Second)

		defer poll.Stop()
		defer refresh.Stop()
		fyne.Do(u.checkLicense)
		for {
			select {
			case now := <-poll.C:
				if watch.due(networkID(), now) {
					fyne.Do(u.checkLicense)
				}
			case <-refresh.C:
				fyne.Do(func() {
					u.st = u.status()
					u.render() // also enforces the exact token deadline before a click
				})
			}
		}
	}()
	u.startWindowsMigrationFlows()
	u.win.ShowAndRun()
}

func newUI(a fyne.App, client license.Client, store license.Store, status func() Status, core func(string, ...string) (string, error)) *ui {
	a.SetIcon(appIcon)
	initIcons()
	st := status()
	// Старые сборки хранили свой список пользователя в ядре.
	session, err := license.NewSession(client, store, st.Servers)
	u := &ui{app: a, win: a.NewWindow("System Kill Switch"), session: session, status: status, core: core, st: st}
	if err != nil {
		u.licenseError = err.Error()
	}
	u.build()
	u.render()
	u.win.CenterOnScreen()
	return u
}

func centeredLink() *widget.Hyperlink {
	return widget.NewHyperlinkWithStyle("", nil, fyne.TextAlignCenter, fyne.TextStyle{})
}

const mainWindowWidth = 408

func verifiedProtectionText(countries []string) string {

	if len(countries) == 0 {
		return "Без VPN интернета нет"
	}
	if len(countries) == 1 && countries[0] == "ru" {
		return "Без VPN открываются только российские сайты"
	}
	names := make([]string, 0, len(countries))
	for _, code := range countries {
		switch code {
		case "ru":
			names = append(names, "России")
		case "by":
			names = append(names, "Беларуси")
		case "kz":
			names = append(names, "Казахстана")
		default:
			names = append(names, strings.ToUpper(code))
		}
	}
	countryList := names[0]
	if len(names) > 1 {
		countryList = strings.Join(names[:len(names)-1], ", ") + " и " + names[len(names)-1]
	}
	return "Без VPN открываются только сайты " + countryList
}

func wrapSubtitle(text string, fits func(string) bool) string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line == "" {
			line = word
		} else if next := line + " " + word; fits(next) {
			line = next
		} else {
			lines = append(lines, line)
			line = word
		}
	}
	return strings.Join(append(lines, line), "\n")
}

func (u *ui) build() {
	u.shield = canvas.NewImageFromResource(shieldOff)
	u.shield.FillMode = canvas.ImageFillContain
	u.shield.SetMinSize(fyne.NewSize(44, 44))
	u.elapsed = widget.NewLabel("")
	u.elapsed.TextStyle = fyne.TextStyle{Monospace: true}
	u.title = bold("")
	u.title.SizeName = theme.SizeNameSubHeadingText
	u.subtitle = widget.NewLabel("")
	u.subtitle.Truncation = fyne.TextTruncateOff
	u.check = widget.NewLabel("")
	u.check.SizeName = theme.SizeNameCaptionText
	base := theme.DefaultTheme()
	u.toggle = widget.NewButton("", u.onToggle)
	u.gear = widget.NewButtonWithIcon("", theme.NewThemedResource(fyne.NewStaticResource("gear.svg", gearSVG)), u.openAdvanced)
	u.gear.Importance = widget.LowImportance
	u.applySettings = widget.NewButton("Есть новые настройки — нажмите, чтобы применить", u.applyPending)
	u.applySettings.Importance = widget.LowImportance
	u.progress = widget.NewProgressBarInfinite()
	u.progress.Stop()
	u.progress.Hide()

	u.key = widget.NewPasswordEntry()
	u.key.SetPlaceHolder("NVL-XXXX-XXXX-XXXX-XXXX")
	u.key.OnSubmitted = func(string) { u.activateKey() }
	u.activate = widget.NewButton("Активировать", u.activateKey)
	u.activate.Importance = widget.HighImportance
	u.help = centeredLink()
	u.help.SetText("Где взять ключ?")
	u.subscription = centeredLink()
	u.subscriptionLabel = widget.NewLabel("")
	u.subscriptionLabel.Alignment = fyne.TextAlignCenter
	u.subscriptionLabel.Importance = widget.MediumImportance
	u.activation = container.NewVBox(bold("Ключ"), u.key, u.activate, u.help)
	u.planStyle = &windowStyle{Theme: base, account: true}
	u.account = container.NewVBox(container.NewThemeOverride(container.NewStack(u.subscription, u.subscriptionLabel), u.planStyle))
	u.errLabel = widget.NewLabel("")
	u.errLabel.Alignment = fyne.TextAlignCenter
	u.errLabel.Importance = widget.DangerImportance
	u.closeHint = canvas.NewText("Вы можете полностью закрыть приложение — защита продолжает работать", theme.Color(theme.ColorNameForeground))
	u.closeHint.TextSize = theme.CaptionTextSize() - 1
	u.closeHint.Alignment = fyne.TextAlignCenter

	gearArea := canvas.NewRectangle(nil)
	gearArea.SetMinSize(fyne.NewSize(44, 44))
	gear := container.NewStack(gearArea, u.gear)
	text := container.NewVBox(container.NewBorder(nil, nil, nil, gear, container.NewVBox(u.title, u.elapsed)), u.subtitle, u.check)
	header := container.NewThemeOverride(container.NewBorder(nil, nil, u.shield, nil, text), &windowStyle{Theme: base, header: true})
	u.headerLayout = container.New(layout.NewCustomPaddedLayout(4, 7, 0, 0), header)
	u.action = container.NewThemeOverride(u.toggle, &windowStyle{Theme: base})
	u.versionLine = u.versionLabel().(*supportLabel)
	u.win.SetFixedSize(true)
	u.win.SetContent(container.NewPadded(container.NewVBox(
		u.headerLayout, u.action, u.activation, u.account, u.applySettings, u.progress, u.errLabel, u.closeHint, u.versionLine,
	)))
}

func (u *ui) licenseStatus() string { return u.session.View().Account.Status }

func (u *ui) running() bool { return u.st.Enabled || u.st.Active }

func (u *ui) render() {
	view := u.session.View()
	account := view.Account
	status, running := account.Status, u.running()
	licensed := status != ""
	u.shield.Resource = shieldOff
	u.title.SetText("Защита выключена")
	if running {
		u.shield.Resource = shieldOn
		u.title.SetText("Защита включена")
	}
	if u.st.unreadable {
		u.title.SetText("Статус недоступен")
	} else if running && !u.st.Active {
		u.title.SetText("Защита не активна")
	}
	u.updateElapsed()
	u.subtitle.Show()
	u.check.Hide()
	u.headerLayout.Layout = layout.NewCustomPaddedLayout(4, 11, 0, 0)
	switch {
	case u.busy:
		u.subtitle.SetText(u.coreMessage)
	case u.st.unreadable:
		u.subtitle.SetText("Нужна проверка состояния защиты")
	case !licensed && running:
		u.subtitle.SetText("Защита включена · можно выключить")
	case !licensed:
		u.subtitle.SetText("Активация по ключу из Mini App")
	case !running:
		u.subtitle.SetText("Интернет работает и без VPN")
	case u.st.Active && u.st.checksOK():
		u.check.Importance = widget.SuccessImportance
		u.check.SetText("правила проверены ✓")
		u.check.Show()
		u.headerLayout.Layout = layout.NewCustomPaddedLayout(4, 7, 0, 0)
		// Account for the outer padding, the shield column and the label's insets.
		width := mainWindowWidth - u.shield.MinSize().Width - 5*theme.Padding() - 2*theme.InnerPadding()
		u.subtitle.SetText(wrapSubtitle(verifiedProtectionText(u.st.Direct), func(line string) bool {
			return fyne.MeasureText(line, 13, u.subtitle.TextStyle).Width <= width
		}))
	default:
		u.subtitle.Hide()
		u.check.Importance = widget.WarningImportance
		u.check.SetText("Правила применились не полностью")
		u.check.Show()
		u.headerLayout.Layout = layout.NewCustomPaddedLayout(4, 7, 0, 0)
	}
	if !licensed {
		u.title.SetText("System Kill Switch")
	}

	manage := license.HTTPSURL(account.ManageURL)
	u.help.SetURL(manage)
	u.subscription.SetURL(manage)
	if licensed {
		u.activation.Hide()
		u.account.Show()
		u.gear.Show()
		label := fmt.Sprintf("Подписка активна · ≈ %d дней", max(0, account.DaysLeft))
		u.planStyle.urgent = status == license.Active && account.DaysLeft < 3
		if u.planStyle.urgent {
			label = fmt.Sprintf("Подписка заканчивается · %d дн. — пополнить в боте", max(0, account.DaysLeft))
		}
		if status == license.Expired {
			label = "Подписка закончилась — пополните,\nчтобы снова включить защиту"
		}
		u.subscription.SetText(label)
		u.subscriptionLabel.SetText(label)
		visible(u.subscription, manage != nil)
		visible(u.subscriptionLabel, manage == nil)
	} else {
		u.account.Hide()
		u.gear.Hide()
		u.activation.Show()
		visible(u.help, manage != nil)
		if u.advanced != nil {
			u.advanced.win.Close()
		}
	}
	enabled(u.activate, !u.requesting)
	enabled(u.key, !u.requesting)
	visible(u.action, licensed || running || u.st.unreadable)
	u.toggle.SetText("Включить")
	u.toggle.Importance = widget.HighImportance
	if running {
		u.toggle.SetText("Выключить")
		u.toggle.Importance = widget.DangerImportance
	}
	if u.st.unreadable {
		u.toggle.SetText("Проверить статус")
	}
	missingGeo := status == license.Active && len(view.Settings.Direct) > 0 && view.GeoVersion == ""
	canToggle := !u.busy && (u.st.unreadable || running || (status == license.Active && !missingGeo))
	enabled(u.toggle, canToggle)
	visible(u.applySettings, len(pendingArgs(view, u.st, u.session.CanRefresh())) != 0)
	enabled(u.applySettings, !u.busy && !u.requesting)

	errText := u.licenseError
	if missingGeo && !running && !u.requesting && errText == "" {
		errText = geoip.ErrMissing.Error()
	}
	checkError := ""
	if u.st.Active && !u.busy {
		checkError = u.st.checkError(u.session.View().EndpointIPs)
	}
	if checkError != "" {
		errText = strings.TrimSpace(errText + "\n" + checkError)
	} else if u.coreError != "" {
		errText = strings.TrimSpace(errText + "\n" + u.coreError)
	} else if u.st.LastError != "" && !u.st.Active && licensed && status == license.Active && !u.busy {
		errText = strings.TrimSpace(errText + "\nЯдро сообщило об ошибке")
	}
	switch u.licenseError {
	case license.ErrKeyNotFound.Error(), license.ErrLimit.Error(), license.ErrRevoked.Error():
		errText = strings.Replace(errText, " — ", " —\n", 1)
	}
	u.errLabel.SetText(errText)
	visible(u.errLabel, errText != "")
	visible(u.closeHint, u.st.Active)
	if u.busy || (u.requesting && !licensed) {
		if !u.progress.Visible() {
			u.progress.Show()
			u.progress.Start()
		}
	} else if u.progress.Visible() {
		u.progress.Stop()
		u.progress.Hide()
	}
	u.shield.Refresh()
	u.subtitle.Refresh()
	u.toggle.Refresh()
	if u.desk != nil {
		icon, text := trayOff, "⚪ Защита выключена"
		if running {
			icon, text = trayOn, "✅ Защита включена"
		}
		if u.st.unreadable {
			text = "Статус недоступен"
		} else if running && !u.st.Active {
			icon, text = trayOff, "Защита не активна"
		}
		label := u.toggle.Text
		if u.trayState.Label != text || u.trayTog.Label != label || u.trayTog.Disabled == canToggle {
			u.desk.SetSystemTrayIcon(icon)
			u.trayState.Label = text
			u.trayTog.Label = label
			u.trayTog.Disabled = !canToggle
			u.trayMenu.Refresh()
		}
	}
	resizeCompact(u.win, mainWindowWidth)
	if u.advanced != nil {
		u.advanced.refresh()
	}
}

func resizeCompact(win fyne.Window, width float32) {
	size := win.Content().MinSize()
	size.Width = max(size.Width, width)
	if size != win.Canvas().Size() {
		win.Resize(size)
	}
}

func visible(obj fyne.CanvasObject, show bool) {
	if show && !obj.Visible() {
		obj.Show()
	} else if !show && obj.Visible() {
		obj.Hide()
	}
}

type disableable interface {
	Enable()
	Disable()
	Disabled() bool
}

func enabled(obj disableable, allow bool) {
	if allow && obj.Disabled() {
		obj.Enable()
	} else if !allow && !obj.Disabled() {
		obj.Disable()
	}
}

func (u *ui) activateKey() {
	if u.requesting || u.licenseStatus() != "" {
		return
	}
	input := u.key.Text
	u.licenseRequest(true, func() (bool, error) {
		return u.session.Activate(context.Background(), input)
	}, func(updated bool, err error) {
		if updated {
			u.key.SetText("")
		}
		if err != nil {
			u.licenseError = err.Error()
		}
	})
}

func (u *ui) checkLicense() {
	if u.busy || u.requesting || !u.session.CanRefresh() {
		return
	}
	var dnsChanged bool
	before := u.status()
	if args := bootstrapArgs(u.session.View(), before); len(args) > 0 {
		u.runCoreThen("Обновляю адреса API…", func() {
			if len(bootstrapArgs(u.session.View(), u.status())) == 0 {
				u.checkLicense()
			}
		}, args...)
		return
	}
	u.licenseRequest(true, func() (bool, error) {
		updated, err := u.session.Refresh(context.Background())
		if updated && err == nil && before.Active {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			dnsChanged = changedDNS(ctx, before.Entries, u.session.View().Settings.Allow, net.DefaultResolver.LookupHost)
		}
		return updated, err
	}, func(updated bool, err error) {
		if updated && err == nil {
			u.coreError = ""
			if !u.busy {
				if args := refreshArgs(u.session.View(), u.status(), dnsChanged); len(args) > 0 {
					u.runCore("Обновляю адреса серверов…", args...)
				}
			}
		}
		if errors.Is(err, license.ErrRevoked) || errors.Is(err, license.ErrStorage) || errors.Is(err, geoip.ErrInvalid) || errors.Is(err, geoip.ErrMissing) {
			u.licenseError = err.Error()
		}
	})
}

func (u *ui) deactivate() {
	if u.requesting || u.licenseStatus() == "" {
		return
	}
	u.licenseRequest(false, func() (bool, error) {
		return false, u.session.Deactivate(context.Background())
	}, func(_ bool, err error) {
		if err != nil {
			u.licenseError = err.Error()
		}
	})
}

func (u *ui) licenseRequest(resolve bool, work func() (bool, error), done func(bool, error)) {
	u.requesting = true
	u.licenseError = ""
	u.render()
	go func() {
		if resolve {
			u.session.ResolveEndpoint(context.Background())
		}
		updated, err := work()
		fyne.Do(func() {
			u.requesting = false
			done(updated, err)
			u.render()
		})
	}()
}
