// vpnlock — простой kill switch: «Вкл» — интернет только через VPN, «Выкл» — как обычно.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/yourname/vpnlock/geoip"
)

const version = "0.9.0"

func usage() {
	fmt.Print(`vpnlock ` + version + ` — интернет только через VPN

Использование:
  vpnlock                      меню (вкл / выкл)
  vpnlock on  [--server IP]    включить: без VPN интернета нет
  vpnlock off                  выключить: обычный интернет
  vpnlock status               показать состояние
  vpnlock set [флаги]          изменить настройки (без включения)
  vpnlock refresh              обновить подписку и правила (это делает автообновление)
  vpnlock rules [--os linux|darwin|windows] [--server IP]
                               показать правила, ничего не меняя

Флаги для on/rules:
  --server  IP или домены VPN-серверов через запятую (запоминаются)
  --sub-file  то же, но ссылка читается из файла (не видна в списке процессов)
  --sub     ссылка подписки (https://...) — адреса серверов берутся из неё
            и обновляются автоматически каждые 30 минут
  --hwid on|off  присылать ID устройства в запросе подписки (если провайдер требует;
                 займёт одно место из лимита устройств подписки)
  --direct  страны напрямую, без VPN: ru,by,kz (как geoip:ru → direct в Happ)
  --server none / --sub none / --direct none — очистить
  --no-lan  запретить и локальную сеть (роутер, принтер)
  --lan     снова разрешить локальную сеть
`)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		ensureAdmin(args)
		menu()
		return
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "on", "off", "refresh", "set", "status", "setup-updates":
		statusCmd = true
	}
	defer func() {
		if statusCmd && isAdmin() {
			writeStatus("")
		}
	}()
	switch cmd {
	case "on":
		ensureAdmin(args)
		cfg := applyFlags(cmd, rest)
		exitOn(turnOn(cfg))
	case "off":
		ensureAdmin(args)
		exitOn(turnOff())
	case "status":
		ensureAdmin(args)
		printStatus(loadConfig())
	case "set":
		ensureAdmin(args)
		cfg := applyFlags("set", rest)
		if cfg.Enabled && len(cfg.Direct) > 0 {
			_, err := geoip.Load(geoFile(), geoip.Key())
			exitOn(err)
		}
		if cfg.Subscription != "" && len(cfg.SubServers) == 0 {
			exitOn(refreshSubscription(&cfg))
		}
		_, cfg.Entries, _, _ = resolveServers(cfg.Servers)
		exitOn(saveConfig(cfg))
		if cfg.Enabled {
			exitOn(turnOn(cfg))
		}
	case "setup-updates":
		if !installedBundle() && !canMigrateBundle() {
			exitOn(fmt.Errorf("install the app in the system applications directory first"))
			return
		}
		ensureAdmin(args)
		exitOn(installScheduler())
	case "scheduled":
		if !isAdmin() {
			exitOn(fmt.Errorf("administrator required"))
			return
		}
		exitOn(scheduled())
	case "refresh":
		if !isAdmin() {
			exitOn(fmt.Errorf("нужны права администратора"))
		}
		// Existing macOS launchd jobs still invoke "refresh" until re-enrolled.
		if runtime.GOOS == "darwin" && installedBundle() && os.Getppid() == 1 {
			statusCmd = false
			exitOn(scheduled())
		} else {
			exitOn(refresh())
		}
	case "rules":
		cfg := applyFlags(cmd, rest)
		target := runtime.GOOS
		for i, a := range rest {
			if a == "--os" && i+1 < len(rest) {
				target = rest[i+1]
			}
		}
		if cfg.Subscription != "" {
			exitOn(refreshSubscription(&cfg))
		}
		if len(cfg.allServers()) == 0 {
			cfg.Servers = []string{"203.0.113.10"} // пример
		}
		p, err := cfg.plan()
		exitOn(err)
		switch target {
		case "linux":
			fmt.Print(GenNft(p))
		case "darwin", "mac", "macos":
			fmt.Print(GenPf(p))
		case "windows":
			fmt.Print(GenWinOn(p))
		default:
			exitOn(fmt.Errorf("неизвестная ОС: %s", target))
		}
	case "sub-check":
		// проверка ссылки подписки для окна — без прав администратора, ничего не меняет.
		// vpnlock sub-check [--hwid] [ссылка | -]   («-» — ссылка из stdin)
		res := map[string]any{"ok": false}
		useHWID, link := false, ""
		for _, a := range rest {
			if a == "--hwid" {
				useHWID = true
			} else if a != "-" {
				link = a
			}
		}
		if link == "" {
			data, _ := io.ReadAll(io.LimitReader(os.Stdin, 8192))
			link = strings.TrimSpace(string(data))
		}
		if hosts, err := fetchSubscription(link, useHWID); err != nil {
			res["error"] = err.Error()
			if se, ok := err.(*subError); ok && se.NeedHWID {
				res["need_hwid"] = true
			}
		} else {
			res["ok"], res["count"] = true, len(hosts)
		}
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
		if res["ok"] != true {
			os.Exit(1)
		}
	case "-h", "--help", "help":
		usage()
	case "device-id":
		// The GUI uses the same hashed identity without elevating privileges.
		fmt.Println(deviceHWID())
	case "-v", "--version", "version":
		fmt.Println(version)
	default:
		usage()
		os.Exit(2)
	}
}

func exitOn(err error) {
	if err != nil {
		if isAdmin() && statusCmd {
			writeStatus(err.Error())
		}
		fmt.Fprintln(os.Stderr, "Ошибка:", err)
		os.Exit(1)
	}
}

// statusCmd — команда меняет состояние, после неё обновляем status.json для окна.
var statusCmd bool

func ensureAdmin(args []string) {
	if !isAdmin() {
		exitOn(elevate(args))
	}
}

// applyFlags читает флаги, для "on" сохраняет изменения в конфиг.
func applyFlags(cmd string, rest []string) Config {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	server := fs.String("server", "", "")
	sub := fs.String("sub", "", "")
	subFile := fs.String("sub-file", "", "")
	geoPath := fs.String("geo-file", "", "")
	direct := fs.String("direct", "", "")
	hwid := fs.String("hwid", "", "")
	noLan := fs.Bool("no-lan", false, "")
	lan := fs.Bool("lan", false, "")
	fs.String("os", "", "")
	_ = fs.Parse(rest)
	// ссылка из файла — чтобы токен подписки не был виден в списке процессов
	if *geoPath != "" && (cmd == "on" || cmd == "set") {
		exitOn(importGeo(*geoPath))
	}
	if *subFile != "" {
		data, err := os.ReadFile(*subFile)
		exitOn(err)
		*sub = strings.TrimSpace(string(data))
	}

	cfg := Config{AllowLAN: true}
	if cmd == "on" || cmd == "set" {
		cfg = loadConfig()
	}
	if *server == "none" {
		cfg.Servers = nil
	} else if *server != "" {
		cfg.Servers = nil
		for _, e := range splitList(*server) {
			n, err := normalizeEntry(e)
			exitOn(err)
			cfg.Servers = append(cfg.Servers, n)
		}
	}
	if *sub == "none" {
		cfg.Subscription, cfg.SubServers = "", nil
	} else if *sub != "" && strings.TrimSpace(*sub) != cfg.Subscription {
		cfg.Subscription = strings.TrimSpace(*sub)
		cfg.SubServers = nil
	}
	switch *hwid {
	case "on":
		cfg.SendHWID = true
	case "off":
		cfg.SendHWID = false
	}
	if *direct == "none" {
		cfg.Direct = nil
	} else if *direct != "" {
		cfg.Direct = nil
		for _, cc := range splitList(strings.ToLower(*direct)) {
			if !validCountry(cc) {
				exitOn(fmt.Errorf("поддерживаются страны ru, by, kz. Неизвестный код %q", cc))
			}
			cfg.Direct = append(cfg.Direct, cc)
		}
		sort.Strings(cfg.Direct)
	}
	if *noLan {
		cfg.AllowLAN = false
	}
	if *lan {
		cfg.AllowLAN = true
	}
	return cfg
}

// Record the actual application time, before verification and launchd setup.
// A refresh of an already active firewall keeps its original start.
var appliedAt int64

var applyBackendOn = backendOn

func applyProtection(p Plan) error {
	active := backendActive()
	if err := applyBackendOn(p); err != nil {
		return err
	}
	if !active {
		appliedAt = time.Now().Unix()
	}
	return nil
}

func turnOn(cfg Config) error {
	if cfg.Subscription != "" {
		if err := refreshSubscription(&cfg); err != nil {
			if len(cfg.SubServers) == 0 {
				return err
			}
			fmt.Println("Предупреждение:", err, "— использую прошлый список серверов")
		} else {
			fmt.Printf("Подписка: найдено серверов — %d\n", len(cfg.SubServers))
		}
	}
	if len(cfg.allServers()) == 0 && len(cfg.Direct) == 0 {
		if found := detectWireGuard(); len(found) > 0 {
			fmt.Println("Найден сервер WireGuard:", strings.Join(found, ", "))
			cfg.Servers = found
		} else {
			return fmt.Errorf("не знаю адрес VPN-сервера. Укажите: vpnlock on --server 1.2.3.4, --sub https://ссылка-подписки или --direct ru (если VPN подключается к российским адресам)")
		}
	}
	p, err := cfg.plan()
	if err != nil {
		return err
	}
	if err := applyProtection(p); err != nil {
		return err
	}
	cfg.Enabled = true
	cfg.GeoVersion = p.GeoVersion
	cfg.Applied = nil
	for _, a := range p.Servers {
		cfg.Applied = append(cfg.Applied, fmtPrefix(a))
	}
	if err := saveConfig(cfg); err != nil {
		fmt.Println("Предупреждение: не удалось сохранить настройки:", err)
	}
	if cs := verifyRules(p.Servers, p.Direct); !allOK(cs) {
		return fmt.Errorf("правила применились неправильно — %s", failedChecks(cs))
	}
	fmt.Printf("✅ ВКЛЮЧЕНО: интернет только через VPN. Разрешено IP серверов: %d\n", len(p.Servers))
	if p.AllowLAN {
		fmt.Println("   Локальная сеть разрешена.")
	}
	if len(cfg.Direct) > 0 {
		var names []string
		for _, cc := range cfg.Direct {
			names = append(names, countryName(cc))
		}
		fmt.Printf("   Напрямую, без VPN: %s (%d сетей)\n", strings.Join(names, ", "), len(p.Direct))
	}
	if err := installScheduler(); err != nil {
		fmt.Println("Предупреждение: автообновление/автозапуск не настроены:", err)
	} else {
		fmt.Println("   Автообновление: каждые 30 минут, защита включается сама после перезагрузки.")
	}
	return nil
}

func turnOff() error {
	appliedAt = 0
	if err := backendOff(); err != nil {
		return err
	}
	cfg := loadConfig()
	cfg.Enabled = false
	_ = saveConfig(cfg)
	if !installedBundle() {
		_ = uninstallScheduler()
	}
	fmt.Println("⚪ ВЫКЛЮЧЕНО: интернет работает и без VPN.")
	return nil
}

// refresh вызывается планировщиком: при загрузке ОС и каждые 30 минут.
func refresh() error {
	return refreshExisting(loadConfig(), geoFile(), backendActive, refreshReady)
}

// While upgrading an active legacy installation the window must first obtain
// the signed cache. Do not rebuild rules or persist partial settings meanwhile.
func refreshExisting(cfg Config, path string, active func() bool, ready func(Config) error) error {
	if !cfg.Enabled {
		return nil
	}
	if len(cfg.Direct) > 0 {
		if _, err := geoip.Load(path, geoip.Key()); err != nil {
			if active() {
				return nil
			}
			return err
		}
	}
	return ready(cfg)
}

func refreshReady(cfg Config) error {
	ts := time.Now().Format("2006-01-02 15:04:05")
	if len(cfg.Direct) > 0 {
		if err := refreshGeo(geoFile(), geoBase, geoip.Key(), http.Client{}); err != nil {
			fmt.Println(ts, "Сети стран не обновлены. Проверяю сохранённую копию.")
		}
	}
	if err := refreshSubscription(&cfg); err != nil {
		fmt.Println(ts, "подписка не обновлена:", err)
	}
	p, err := cfg.plan()
	if err != nil {
		return err
	}
	if err := applyProtection(p); err != nil {
		return err
	}
	cfg.GeoVersion = p.GeoVersion
	cfg.Applied = nil
	for _, a := range p.Servers {
		cfg.Applied = append(cfg.Applied, fmtPrefix(a))
	}
	_ = saveConfig(cfg)
	if cs := verifyRules(p.Servers, p.Direct); !allOK(cs) {
		return fmt.Errorf("правила применились неправильно — %s", failedChecks(cs))
	}
	fmt.Printf("%s правила обновлены и проверены, IP серверов: %d\n", ts, len(p.Servers))
	return nil
}

func printStatus(cfg Config) {
	if backendActive() {
		fmt.Println("Состояние: ✅ ВКЛЮЧЕНО (без VPN интернета нет)")
	} else {
		fmt.Println("Состояние: ⚪ выключено")
	}
	srv := "не заданы"
	if len(cfg.Servers) > 0 {
		srv = strings.Join(cfg.Servers, ", ")
	}
	lan := "разрешена"
	if !cfg.AllowLAN {
		lan = "запрещена"
	}
	fmt.Printf("Разрешённые IP: %s | Локальная сеть: %s\n", srv, lan)
	if cfg.Subscription != "" {
		fmt.Printf("Подписка CLI: серверов %d, обновлена %s\n", len(cfg.SubServers), orDash(cfg.SubUpdated))
	} else {
		fmt.Println("URL подписки для CLI: не задан (не относится к лицензии VPNLock)")
	}
	if backendActive() {
		for _, c := range verifyRules(parsePrefixes(cfg.Applied), mustDirect(cfg.Direct)) {
			mark := "✅"
			if !c.OK {
				mark = "❌"
			}
			fmt.Printf("  %s %s %s\n", mark, c.Name, c.Detail)
		}
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func menu() {
	in := bufio.NewReader(os.Stdin)
	read := func() string {
		s, err := in.ReadString('\n')
		if err != nil {
			os.Exit(0)
		}
		return strings.TrimSpace(s)
	}
	for {
		cfg := loadConfig()
		fmt.Println("\n========== vpnlock ==========")
		printStatus(cfg)
		fmt.Println("-----------------------------")
		fmt.Println("1 — Включить   2 — Выключить")
		fmt.Println("3 — Разрешённые IP   4 — Локальная сеть вкл/выкл")
		fmt.Println("5 — Ссылка подписки   6 — Обновить подписку сейчас")
		fmt.Println("0 — Выход")
		fmt.Print("> ")
		var err error
		switch read() {
		case "1":
			if len(cfg.allServers()) == 0 && cfg.Subscription == "" && len(detectWireGuard()) == 0 {
				fmt.Print("Вставьте ссылку подписки (https://...) или IP/домены серверов через запятую: ")
				in := read()
				if strings.HasPrefix(in, "http") || strings.HasPrefix(in, "happ://") {
					cfg.Subscription = in
				} else {
					cfg.Servers = splitList(in)
				}
			}
			err = turnOn(cfg)
		case "2":
			err = turnOff()
		case "3":
			fmt.Print("Разрешённые IP, подсети или домены VPN/прокси (через запятую): ")
			cfg.Servers = splitList(read())
			if cfg.Servers, err = resolveCheck(cfg.Servers); err == nil {
				err = saveConfig(cfg)
				if err == nil && backendActive() {
					err = turnOn(cfg) // обновить правила сразу
				}
			}
		case "4":
			cfg.AllowLAN = !cfg.AllowLAN
			err = saveConfig(cfg)
			if err == nil && backendActive() {
				err = turnOn(cfg)
			}
		case "5":
			fmt.Print("Ссылка подписки (пусто — удалить): ")
			cfg.Subscription = read()
			cfg.SubServers = nil
			if cfg.Subscription != "" {
				if err = refreshSubscription(&cfg); err == nil {
					fmt.Printf("Найдено серверов: %d\n", len(cfg.SubServers))
				}
			}
			if err == nil {
				err = saveConfig(cfg)
				if err == nil && backendActive() {
					err = turnOn(cfg)
				}
			}
		case "6":
			if cfg.Subscription == "" {
				fmt.Println("Подписка не задана (пункт 5)")
				continue
			}
			if err = refreshSubscription(&cfg); err == nil {
				fmt.Printf("Найдено серверов: %d\n", len(cfg.SubServers))
				err = saveConfig(cfg)
				if err == nil && backendActive() {
					err = turnOn(cfg)
				}
			}
		case "0", "q":
			return
		}
		if err != nil {
			fmt.Println("❌ Ошибка:", err)
			writeStatus(err.Error())
		} else {
			writeStatus("")
		}
	}
}

func resolveCheck(list []string) ([]string, error) {
	var out []string
	for _, h := range list {
		n, err := normalizeEntry(h)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func mustDirect(ccs []string) []netip.Prefix {
	d, _ := loadDirect(ccs)
	return d
}
