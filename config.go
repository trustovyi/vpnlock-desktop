package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type Config struct {
	GeoVersion string   `json:"geo_version,omitempty"`
	Servers    []string `json:"servers"`      // IP или домены VPN-серверов
	AllowLAN   bool     `json:"allow_lan"`    // доступ к локальной сети
	ExtraIfces []string `json:"extra_ifaces"` // доп. интерфейсы (Linux/macOS)

	Subscription string        `json:"subscription,omitempty"` // ссылка подписки (Happ, v2rayN, Hiddify...)
	SubServers   []string      `json:"sub_servers,omitempty"`  // адреса из подписки (последнее обновление)
	SubUpdated   string        `json:"sub_updated,omitempty"`
	LastIPs      []string      `json:"last_ips,omitempty"` // кэш IP — на случай, если DNS недоступен (загрузка ОС)
	Applied      []string      `json:"applied,omitempty"`  // что реально записано в правила (для сверки)
	Entries      []EntryStatus `json:"entries,omitempty"`  // во что развернулся каждый ручной адрес
	Enabled      bool          `json:"enabled"`
	Direct       []string      `json:"direct,omitempty"`    // страны напрямую, без VPN: ["ru"]
	SendHWID     bool          `json:"send_hwid,omitempty"` // присылать ID устройства в запросе подписки (по согласию)            // защита должна быть включена (для автозапуска)
}

func (c Config) allServers() []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, c.Servers...), c.SubServers...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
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

func configPath() string { return filepath.Join(configDir(), "config.json") }

func loadConfig() Config {
	c := Config{AllowLAN: true}
	data, err := os.ReadFile(configPath())
	if err == nil {
		_ = json.Unmarshal(data, &c)
	}
	return c
}

func saveConfig(c Config) error {
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(configPath(), data, 0o600) // в ссылке подписки — секретный токен
}

func splitList(s string) []string {
	var out []string
	// пробел, перевод строки и «;» делят всегда; запятая — только не внутри ссылки
	// (в ссылках бывает alpn=h2,http/1.1)
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ';' || r == '\n' || r == '\r' || r == '\t' }) {
		if strings.Contains(tok, "://") {
			out = append(out, strings.TrimRight(tok, ","))
			continue
		}
		for _, f := range strings.Split(tok, ",") {
			if f = strings.TrimSpace(f); f != "" {
				out = append(out, f)
			}
		}
	}
	return out
}

// validHost — только IP или корректное доменное имя (никаких спецсимволов в правилах).
func validHost(s string) bool {
	s = strings.TrimSuffix(s, ".")
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if len(part) == 0 || len(part) > 63 {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	// у домена последняя часть (зона) должна содержать букву: «1.2.3» — опечатка в IP, а не домен
	parts := strings.Split(s, ".")
	return len(parts) > 1 && strings.IndexFunc(parts[len(parts)-1], func(r rune) bool { return r > '9' }) >= 0
}

func validIface(s string) bool {
	if len(s) == 0 || len(s) > 15 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' || r == '*') {
			return false
		}
	}
	return true
}

// normalizeEntry приводит то, что вставил пользователь, к IP, подсети или домену:
// «socks5://user:pass@1.2.3.4:1080» → «1.2.3.4», «[2001:db8::1]:443» → «2001:db8::1».
func normalizeEntry(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	// ссылки vmess:// и старые ss:// — адрес внутри base64
	if strings.Contains(s, "://") {
		if h := hostFromLink(s); h != "" {
			s = h
		}
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	// сначала отрезаем параметры и название (#…): в них тоже бывают «@» и «/»
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	// подсеть 1.2.3.0/24 — оставить; иначе отрезать путь
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked().String(), nil
	}
	if i := strings.Index(s, "/"); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.ToLower(strings.Trim(s, "[]"))
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().String(), nil
	}
	if validHost(s) {
		return s, nil
	}
	return "", fmt.Errorf("не похоже на IP, подсеть или домен: %q", strings.TrimSpace(raw))
}

// EntryStatus — во что развернулся адрес из списка (для окна).
type EntryStatus struct {
	Host  string   `json:"host"`
	IPs   []string `json:"ips"`
	Error string   `json:"error,omitempty"`
}

// resolveServers превращает список IP/подсетей/доменов в префиксы.
// Невалидные адреса — ошибка; домены, которые не удалось разрешить, — в failed.
func resolveServers(list []string) (out []netip.Prefix, entries []EntryStatus, failed []string, err error) {
	seen := map[netip.Prefix]bool{}
	add := func(p netip.Prefix) {
		p = p.Masked()
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, raw := range list {
		h, e := normalizeEntry(raw)
		if e != nil {
			return nil, nil, nil, e
		}
		st := EntryStatus{Host: h}
		if p, e := netip.ParsePrefix(h); e == nil {
			add(p)
			st.IPs = []string{fmtPrefix(p.Masked())}
		} else if a, e := netip.ParseAddr(h); e == nil {
			add(singlePrefix(a))
			st.IPs = []string{a.String()}
		} else if ips, e := net.LookupIP(h); e != nil {
			failed = append(failed, h)
			st.Error = "не удалось узнать IP домена"
		} else {
			for _, ip := range ips {
				if a, ok := netip.AddrFromSlice(ip); ok && safeResolvedIP(a) {
					add(singlePrefix(a))
					st.IPs = append(st.IPs, a.Unmap().String())
				}
			}
		}
		if len(st.IPs) == 0 && st.Error == "" {
			st.Error = "Нет допустимых адресов вне общих CDN"
		}
		entries = append(entries, st)
	}
	return out, entries, failed, nil
}

// detectWireGuard пытается найти адреса серверов из `wg show all endpoints`.
func detectWireGuard() []string {
	cands := []string{"wg"}
	if runtime.GOOS == "windows" {
		cands = append(cands, `C:\Program Files\WireGuard\wg.exe`)
	}
	if runtime.GOOS == "darwin" {
		cands = append(cands, "/opt/homebrew/bin/wg", "/usr/local/bin/wg")
	}
	for _, bin := range cands {
		out, err := exec.Command(bin, "show", "all", "endpoints").Output()
		if err != nil {
			continue
		}
		var res []string
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) < 3 {
				continue
			}
			if ap, err := netip.ParseAddrPort(f[2]); err == nil {
				res = append(res, ap.Addr().Unmap().String())
			}
		}
		if len(res) > 0 {
			return res
		}
	}
	return nil
}

// plan строит правила. Если часть доменов не разрешилась (нет DNS при загрузке),
// добавляет IP из кэша прошлого раза.
func (c *Config) plan() (Plan, error) {
	all := c.allServers()
	if len(all) == 0 && len(c.Direct) == 0 {
		return Plan{}, fmt.Errorf("нет ни подписки, ни разрешённых IP, ни стран «напрямую»")
	}
	for _, i := range c.ExtraIfces {
		if !validIface(i) {
			return Plan{}, fmt.Errorf("некорректное имя интерфейса: %q", i)
		}
	}
	addrs, _, failed, err := resolveServers(all)
	if err != nil {
		return Plan{}, err
	}
	// статус ручных адресов — для окна
	_, c.Entries, _, _ = resolveServers(c.Servers)
	if len(failed) > 0 {
		cached, _, _, _ := resolveServers(c.LastIPs)
		seen := map[netip.Prefix]bool{}
		for _, a := range addrs {
			seen[a] = true
		}
		for _, a := range cached {
			if !seen[a] {
				addrs = append(addrs, a)
			}
		}
		fmt.Println("Предупреждение: не удалось узнать IP для:", strings.Join(failed, ", "), "— использую сохранённые адреса")
	}
	if len(addrs) == 0 && len(all) > 0 && len(c.Direct) == 0 {
		return Plan{}, fmt.Errorf("не удалось получить ни одного IP сервера")
	}
	if len(failed) == 0 {
		c.LastIPs = nil
		for _, a := range addrs {
			c.LastIPs = append(c.LastIPs, fmtPrefix(a))
		}
	}
	direct, version, err := readDirect(c.Direct)
	if err != nil {
		return Plan{}, err
	}
	return Plan{Servers: addrs, AllowLAN: c.AllowLAN, ExtraIfces: c.ExtraIfces,
		GeoVersion: version, Direct: direct, DirectFile: filepath.Join(geoDir(), "direct.txt")}, nil
}
