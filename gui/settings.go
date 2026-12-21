package main

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/gui/license"
)

type advancedUI struct {
	u   *ui
	win fyne.Window

	own      []string
	lan      *settingSwitch
	lanDirty bool
	live     map[string]EntryStatus
	add      *widget.Entry
	addBtn   *widget.Button
	addErr   *widget.Label
	list     *fyne.Container
	scroll   *container.Scroll
	save     *widget.Button
	remove   []*widget.Button
	unlink   *widget.Button
}

func (u *ui) openAdvanced() {
	if u.licenseStatus() == "" {
		return
	}
	if u.advanced != nil {
		u.advanced.win.RequestFocus()
		return
	}
	a := &advancedUI{u: u, win: u.app.NewWindow("Настройки — System Kill Switch"),
		own: slices.Clone(u.session.View().Preferences.OwnAddresses), live: map[string]EntryStatus{}}
	u.advanced = a
	a.win.SetOnClosed(func() { u.advanced = nil })
	a.lan = newSwitch()
	a.lan.SetChecked(u.allowLAN())
	a.lan.OnChanged = func(bool) {
		a.lanDirty = a.lan.Checked != u.allowLAN()
		a.refresh()
	}
	a.add = widget.NewEntry()
	a.add.SetPlaceHolder("IP, подсеть, домен или строка прокси")
	a.add.OnSubmitted = func(string) { a.addEntries() }
	a.addBtn = widget.NewButtonWithIcon("", theme.ContentAddIcon(), a.addEntries)
	a.addBtn.Importance = widget.HighImportance
	a.addErr = widget.NewLabel("Проверьте формат адреса")
	a.addErr.Importance = widget.DangerImportance
	a.addErr.Hide()
	a.list = container.NewVBox()
	a.scroll = container.NewVScroll(a.list)
	a.save = widget.NewButton("Сохранить изменения", a.saveSettings)
	a.save.Importance = widget.HighImportance
	a.unlink = widget.NewButton("Отвязать этот компьютер", a.confirmUnlink)
	a.unlink.Importance = widget.LowImportance
	base := windowStyle{Theme: u.app.Settings().Theme()}
	unlink := container.NewThemeOverride(a.unlink, &settingsTheme{windowStyle: base, danger: true})
	a.win.SetFixedSize(true)
	rows := container.New(layout.NewCustomPaddedVBoxLayout(8),
		container.NewBorder(nil, nil, nil, a.lan, settingText("Локальная сеть", "Принтер, роутер, устройства дома")),
		u.updateSetting(), widget.NewSeparator(), settingText("Свои адреса", "IP Адреса, которые открываются при включённой защите."),
		container.NewBorder(nil, nil, nil, a.addBtn, a.add), a.addErr, a.scroll, a.save,
		widget.NewSeparator(), container.NewVBox(unlink, u.versionLabel()))
	a.win.SetContent(container.NewThemeOverride(container.New(layout.NewCustomPaddedLayout(8, 8, 12, 12), rows), &settingsTheme{windowStyle: base}))
	a.rebuild()
	a.win.CenterOnScreen()
	a.win.Show()
}

func (a *advancedUI) editable() bool {
	return a.u.licenseStatus() == license.Active && !a.u.busy && !a.u.requesting
}

func (a *advancedUI) refresh() {
	edit := a.editable()
	dirty := a.lanDirty || !slices.Equal(a.own, a.u.session.View().Preferences.OwnAddresses)
	if !a.lanDirty && a.lan.Checked != a.u.allowLAN() {
		a.lan.SetChecked(a.u.allowLAN())
	}
	enabled(a.lan, edit)
	enabled(a.add, edit)
	enabled(a.addBtn, edit)
	enabled(a.save, edit && dirty)
	enabled(a.unlink, !a.u.requesting && !a.u.busy && a.u.licenseStatus() != "")
	for _, button := range a.remove {
		enabled(button, edit)
	}
	visible(a.save, dirty)
	resizeCompact(a.win, 408)
}

func (a *advancedUI) addEntries() {
	if !a.editable() {
		return
	}
	var invalid []string
	for _, raw := range splitList(a.add.Text) {
		address, err := normalizeEntry(raw)
		if err != nil {
			invalid = append(invalid, raw)
			continue
		}
		if !slices.Contains(a.own, address) {
			a.own = append(a.own, address)
		}
	}
	visible(a.addErr, len(invalid) > 0)
	a.add.SetText(strings.Join(invalid, ", "))
	a.rebuild()
}

func (a *advancedUI) rebuild() {
	a.list.RemoveAll()
	a.remove = nil
	edit := a.editable()
	for _, address := range a.own {
		entry, ok := a.live[address]
		if !ok {
			entry = a.checkAddress(address)
		}
		icon, detail := fyne.Resource(addressCheck), ""
		switch {
		case entry.Error == "…":
			icon, detail = iconWait, "проверяю…"
		case entry.Error != "":
			icon, detail = iconBad, entry.Error
		case len(entry.IPs) > 0 && !(len(entry.IPs) == 1 && entry.IPs[0] == address):
			detail = "→ " + strings.Join(entry.IPs, ", ")
		}
		name := small(address)
		name.TextStyle = fyne.TextStyle{Monospace: true}
		name.Importance = widget.MediumImportance
		label := small(detail)
		label.Importance = widget.LowImportance
		del := widget.NewButtonWithIcon("", theme.CancelIcon(), func() {
			if a.editable() {
				a.own = slices.DeleteFunc(a.own, func(s string) bool { return s == address })
				a.rebuild()
			}
		})
		del.Importance = widget.LowImportance
		enabled(del, edit)
		a.remove = append(a.remove, del)
		a.list.Add(container.NewBorder(nil, nil, widget.NewIcon(icon), del, container.NewVBox(name, label)))
		visible(label, detail != "")
	}
	rows := min(len(a.own), 4)
	height := float32(0)
	for _, row := range a.list.Objects[:rows] {
		height += row.MinSize().Height
	}
	height += float32(max(0, rows-1)) * theme.Padding()
	a.scroll.SetMinSize(fyne.NewSize(0, height))
	visible(a.scroll, rows > 0)
	a.refresh()
}

func (a *advancedUI) checkAddress(address string) EntryStatus {
	if _, err := netip.ParsePrefix(address); err == nil || net.ParseIP(address) != nil {
		entry := EntryStatus{Host: address, IPs: []string{address}}
		a.live[address] = entry
		return entry
	}
	pending := EntryStatus{Host: address, Error: "…"}
	a.live[address] = pending
	go func() {
		addrs, err := net.LookupHost(address)
		fyne.Do(func() {
			if a.u.advanced != a {
				return
			}
			entry := EntryStatus{Host: address, IPs: addrs}
			if err != nil {
				entry.Error = "не найден"
			}
			a.live[address] = entry
			a.rebuild()
		})
	}()
	return pending
}

func (a *advancedUI) saveSettings() {
	u := a.u
	if !a.editable() {
		return
	}
	prefs := license.Preferences{OwnAddresses: slices.Clone(a.own), LANOverride: u.session.View().Preferences.LANOverride}
	if a.lanDirty {
		value := a.lan.Checked
		prefs.LANOverride = &value
	}
	if err := u.session.SavePreferences(prefs); err != nil {
		u.licenseError = err.Error()
		u.render()
		return
	}
	u.licenseError = ""
	a.lanDirty = false
	u.applyPending()
	u.render()
}

func (u *ui) allowLAN() bool { return allowLAN(u.session.View()) }

func allowLAN(view license.View) bool {
	if view.Preferences.LANOverride != nil {
		return *view.Preferences.LANOverride
	}
	return view.Settings.AllowLAN
}

type coreSettings struct {
	direct, servers []string
	lan             bool
}

var errSettings = errors.New("Сервис активации вернул некорректные настройки защиты")

func settings(view license.View) (coreSettings, error) {
	server := view.Settings
	cfg := coreSettings{lan: allowLAN(view)}
	for _, raw := range server.Direct {
		code := strings.ToLower(raw)
		if len(code) != 2 || code[0] < 'a' || code[0] > 'z' || code[1] < 'a' || code[1] > 'z' {
			return coreSettings{}, errSettings
		}
		cfg.direct = append(cfg.direct, code)
	}
	slices.Sort(cfg.direct)
	cfg.direct = slices.Compact(cfg.direct)
	for _, source := range [][]string{license.FilterServerAllow(server.Allow), view.Preferences.OwnAddresses, view.EndpointIPs} {
		for _, raw := range source {
			address, err := normalizeEntry(raw)
			if err != nil || strings.ContainsAny(raw, " ,;\t\r\n?#@%") ||
				!(validHost(strings.ToLower(raw)) || net.ParseIP(raw) != nil || strings.Contains(raw, "/") && validPrefix(raw)) {
				return coreSettings{}, errSettings
			}
			if !slices.Contains(cfg.servers, address) {
				cfg.servers = append(cfg.servers, address)
			}
		}
	}
	return cfg, nil
}

func validPrefix(raw string) bool {
	_, err := netip.ParsePrefix(raw)
	return err == nil
}

func (c coreSettings) args(action string) []string {
	value := func(values []string) string {
		if len(values) == 0 {
			return "none"
		}
		return strings.Join(values, ",")
	}
	lan := "--no-lan"
	if c.lan {
		lan = "--lan"
	}
	return []string{action, "--direct", value(c.direct), "--server", value(c.servers), lan, "--sub", "none"}
}

func sameMembers(a, b []string) bool {
	normalized := func(values []string) []string {
		copy := slices.Clone(values)
		slices.Sort(copy)
		return slices.Compact(copy)
	}
	return slices.Equal(normalized(a), normalized(b))
}

func pendingArgs(view license.View, st Status, canRefresh bool) []string {
	// The first on command already includes the complete activation settings.
	if st.unreadable || (st.Updated == "" && !st.Enabled && !st.Active) {
		return nil
	}
	if view.Account.Status == license.Active {
		cfg, err := settings(view)
		if err == nil && (st.SubHost != "" || st.AllowLAN != cfg.lan ||
			!sameMembers(st.Direct, cfg.direct) || !sameMembers(st.Servers, cfg.servers)) {
			return cfg.args("set")
		}
		return nil
	}
	// If the subscription has expired, a user may still allow just the API endpoint.
	if !st.Active || !canRefresh {
		return nil
	}
	servers := slices.Clone(st.Servers)
	for _, ip := range view.EndpointIPs {
		if !slices.Contains(servers, ip) {
			servers = append(servers, ip)
		}
	}
	if len(servers) == len(st.Servers) {
		return nil
	}
	return []string{"set", "--server", strings.Join(servers, ",")}
}

func (u *ui) applyPending() {
	if u.busy || u.requesting {
		return
	}
	u.st = u.status()
	if args := pendingArgs(u.session.View(), u.st, u.session.CanRefresh()); len(args) != 0 {
		u.runCore("Применяю настройки…", args...)
	} else {
		u.render()
	}
}

func (u *ui) onToggle() {
	if u.busy {
		return
	}
	u.st = u.status()
	if u.st.unreadable {
		u.runCore("Проверяю статус…", "status")
		return
	}
	if u.running() {
		u.runCore("Выключаю…", "off")
		return
	}
	view := u.session.View()
	if view.Account.Status != license.Active {
		u.render()
		return
	}
	if mustMove() {
		u.offerMoveFromUI()
		return
	}
	cfg, err := settings(view)
	if err != nil {
		u.coreError = err.Error()
		u.render()
		return
	}
	u.runCore("Включаю…", cfg.args("on")...)
}

func (u *ui) runCore(message string, args ...string) {
	u.runCoreThen(message, nil, args...)
}
func (u *ui) runCoreThen(message string, done func(), args ...string) {
	if args[0] == "on" || args[0] == "set" {
		v := u.session.View()
		if len(u.st.Direct) > 0 || (v.Account.Status == license.Active && len(v.Settings.Direct) > 0) {
			if v.GeoVersion == "" {
				u.coreError = geoip.ErrMissing.Error()
				u.render()
				return
			}
			args = append(args, "--geo-file", u.session.GeoPath())
		}
	}
	u.busy = true
	u.coreError = ""
	u.coreMessage = message
	u.render()
	go func() {
		out, err := u.core(corePath(), args...)
		fyne.Do(func() {
			u.busy = false
			u.st = u.status()
			if err != nil && !((args[0] == "set" || args[0] == "setup-updates") && isCancel(err, out)) {
				u.coreError = coreOperationError(err, out)
			}
			u.render()
			if err == nil && (args[0] == "on" || args[0] == "set" || args[0] == "setup-updates") {
				if u.relaunchMigratedWindows() {
					return
				}
			}
			if err == nil && done != nil {
				done()
			}
		})
	}()
}

func coreOperationError(err error, out string) string {
	if isCancel(err, out) {
		return "Операция отменена"
	}
	lower := strings.ToLower(out)
	if strings.Contains(lower, "(-60005)") || strings.Contains(lower, "(-10004)") || strings.Contains(lower, "not authorized") {
		return "Права администратора не получены"
	}
	if strings.Contains(lower, "authentication agent") {
		return "Системное окно запроса прав администратора недоступно"
	}
	return "Ядро не завершило операцию"
}

func (a *advancedUI) confirmUnlink() {
	d := dialog.NewConfirm("Отвязать этот компьютер?", "Ключ освободится, защита System Kill Switch на этом компьютере\nвыключится. Отвязать?", func(ok bool) {
		if ok {
			a.unlinkConfirmed()
		}
	}, a.win)
	d.SetConfirmText("Отвязать")
	d.SetDismissText("Отмена")
	d.Show()
}
func (a *advancedUI) unlinkConfirmed() {
	u := a.u
	if u.busy || u.requesting || u.advanced != a || u.licenseStatus() == "" {
		return
	}
	u.st = u.status()
	if u.running() || u.st.unreadable {
		u.runCoreThen("Выключаю…", func() {
			if u.running() || u.st.unreadable {
				u.coreError = "Не удалось подтвердить выключение защиты"
				u.render()
				return
			}
			u.deactivate()
		}, "off")
		return
	}
	u.deactivate()
}
