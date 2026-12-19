package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Панели подписок (Remnawave, Marzban, 3x-ui, Hiddify) отвечают по-разному в зависимости
// от того, какой клиент спрашивает. Пробуем по очереди, пока не найдём серверы.
var subUserAgents = []string{"vpnlock/" + version, "v2rayN/7.0", "Happ/2.0", "clash-verge/v2.0.0", "sing-box/1.11.0", "Hiddify/2.5.7", "curl/8.0"}

// normalizeSubURL понимает ссылки вида happ://add/https://... и обрезает пробелы.
func normalizeSubURL(link string) (string, error) {
	link = strings.TrimSpace(link)
	for _, pfx := range []string{"happ://add/", "hiddify://import/", "v2raytun://import/", "streisand://import/", "clash://install-config?url="} {
		if strings.HasPrefix(strings.ToLower(link), pfx) {
			link = link[len(pfx):]
			if u, err := url.QueryUnescape(link); err == nil {
				link = u
			}
		}
	}
	if strings.HasPrefix(link, "happ://") {
		return "", fmt.Errorf("это зашифрованная ссылка Happ (happ://crypt…) — её нельзя прочитать. Возьмите у провайдера обычную https-ссылку подписки (обычно она есть в личном кабинете или боте)")
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", fmt.Errorf("ссылка подписки должна начинаться с https://")
	}
	return link, nil
}

// subError — ошибка подписки; NeedHWID — панель требует ID устройства.
type subError struct {
	msg      string
	NeedHWID bool
}

func (e *subError) Error() string { return e.msg }

// fetchSubscription скачивает подписку и возвращает адреса серверов.
// hwid — присылать ID устройства (только с согласия пользователя, см. hwid.go).
func fetchSubscription(link string, hwid bool) ([]string, error) {
	link, err := normalizeSubURL(link)
	if err != nil {
		return nil, err
	}
	uas := subUserAgents
	if hwid { // панели с проверкой устройств ждут заголовки как от Happ
		uas = append([]string{"Happ/2.0"}, subUserAgents...)
	}
	cl := &http.Client{Timeout: 20 * time.Second}
	var lastBody []byte
	var lastErr error
	var stubs []string
	for _, ua := range uas {
		req, _ := http.NewRequest("GET", link, nil)
		req.Header.Set("User-Agent", ua)
		if hwid {
			req.Header.Set("x-hwid", deviceHWID())
			req.Header.Set("x-device-os", deviceOS())
			req.Header.Set("x-device-model", "vpnlock")
			req.Header.Set("x-ver-os", runtime.GOARCH)
		}
		resp, err := cl.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("не удалось скачать подписку: %v", err)
			break // сетевая ошибка не зависит от User-Agent
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode == 404 || resp.StatusCode == 403 || resp.StatusCode == 401 {
			return nil, fmt.Errorf("сервер подписки ответил %s — ссылка неверная или подписка отключена", resp.Status)
		}
		if err != nil || resp.StatusCode != 200 {
			lastErr = fmt.Errorf("сервер подписки ответил %s", resp.Status)
			continue
		}
		if hosts := parseSubscription(body); len(hosts) > 0 {
			return hosts, nil
		}
		if m := stubMessage(body); m != "" {
			stubs = append(stubs, m)
		}
		lastBody, lastErr = body, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	if len(stubs) > 0 {
		return nil, explainStubs(stubs, hwid)
	}
	return nil, explainEmpty(lastBody)
}

// stubMessage — текст «серверов-заглушек» (адрес 0.0.0.0), которыми панель
// сообщает пользователю, что не так: «Установите Happ», «Включите отправку ID устройства»…
func stubMessage(body []byte) string {
	text := decodeSubBody(body)
	var parts []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		i := strings.Index(line, "#")
		if i < 0 || !strings.Contains(line, "://") {
			continue
		}
		h := strings.Trim(hostFromLink(line), "[]")
		if h != "0.0.0.0" && h != "127.0.0.1" && h != "::" && h != "" {
			continue
		}
		name, err := url.PathUnescape(line[i+1:])
		if err != nil {
			name = line[i+1:]
		}
		if name = strings.TrimSpace(name); name != "" {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, " ")
}

func explainStubs(stubs []string, hwid bool) error {
	// сообщение, которое видит Happ, обычно самое полезное; ищем просьбу про ID устройства
	for _, m := range stubs {
		low := strings.ToLower(m)
		if strings.Contains(low, "id устройства") || strings.Contains(low, "hwid") || strings.Contains(low, "device id") {
			if hwid {
				return &subError{msg: "Провайдер отклонил ID устройства: «" + m + "». Возможно, достигнут лимит устройств подписки."}
			}
			return &subError{NeedHWID: true, msg: "Провайдер отдаёт серверы только с ID устройства: «" + m + "»"}
		}
	}
	return &subError{msg: "Провайдер прислал сообщение вместо серверов: «" + stubs[0] + "»"}
}

func decodeSubBody(body []byte) string {
	text := strings.TrimSpace(string(body))
	if !strings.Contains(text, "://") && !strings.HasPrefix(text, "{") && !strings.Contains(text, "proxies:") {
		if b, ok := tryB64(text); ok {
			text = strings.TrimSpace(string(b))
		}
	}
	return text
}

func tryB64(s string) ([]byte, bool) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("\n", "", "\r", "", " ", "").Replace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	return nil, false
}

var (
	reJSONServer = regexp.MustCompile(`"(?:server|address|add)"\s*:\s*"([^"]+)"`)
	reYAMLServer = regexp.MustCompile(`(?m)\bserver:\s*['"]?([A-Za-z0-9.\-:\[\]]+)`)
)

// parseSubscription понимает: список ссылок (обычный или base64), JSON (sing-box/xray), YAML (Clash).
func parseSubscription(body []byte) []string {
	text := strings.TrimSpace(string(body))
	if !strings.Contains(text, "://") && !strings.HasPrefix(text, "{") && !strings.Contains(text, "proxies:") {
		if b, ok := tryB64(text); ok {
			text = strings.TrimSpace(string(b))
		}
	}
	set := map[string]bool{}
	add := func(h string) {
		h = strings.Trim(strings.TrimSpace(h), "[]")
		if validHost(h) && h != "127.0.0.1" && h != "0.0.0.0" {
			set[strings.ToLower(h)] = true
		}
	}
	// формат vpnlock: {"hosts": ["relay.example.com", "203.0.113.5", "198.51.100.0/24"]}
	var hl struct {
		Hosts []string `json:"hosts"`
	}
	if strings.HasPrefix(text, "{") && json.Unmarshal([]byte(text), &hl) == nil && len(hl.Hosts) > 0 {
		for _, h := range hl.Hosts {
			if n, err := normalizeEntry(h); err == nil {
				set[n] = true
			}
		}
		return sortedKeys(set)
	}
	switch {
	case strings.HasPrefix(text, "{") || strings.HasPrefix(text, "["):
		for _, m := range reJSONServer.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
	case strings.Contains(text, "proxies:"):
		for _, m := range reYAMLServer.FindAllStringSubmatch(text, -1) {
			add(m[1])
		}
	default:
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if h := hostFromLink(line); h != "" {
				add(h)
			} else if line != "" && !strings.HasPrefix(line, "#") && !strings.Contains(line, "://") {
				// простой список адресов: по одному домену/IP/подсети в строке
				if n, err := normalizeEntry(line); err == nil {
					set[n] = true
				}
			}
		}
	}
	return sortedKeys(set)
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// hostFromLink: vless://, vmess://, trojan://, ss://, hysteria2://, hy2://, tuic://, socks://, wireguard://
func hostFromLink(l string) string {
	i := strings.Index(l, "://")
	if i <= 0 {
		return ""
	}
	scheme := strings.ToLower(l[:i])
	rest := l[i+3:]
	switch scheme {
	case "vmess":
		if b, ok := tryB64(strings.SplitN(rest, "#", 2)[0]); ok {
			var v struct {
				Add string `json:"add"`
			}
			if json.Unmarshal(b, &v) == nil {
				return v.Add
			}
		}
		return ""
	case "ss":
		if strings.Contains(strings.SplitN(rest, "#", 2)[0], "@") {
			if u, err := url.Parse(l); err == nil && u.Hostname() != "" {
				return u.Hostname()
			}
		}
		// ss://base64(method:pass@host:port)#name
		if b, ok := tryB64(strings.SplitN(rest, "#", 2)[0]); ok {
			s := string(b)
			if at := strings.LastIndex(s, "@"); at >= 0 {
				if h, _, err := net.SplitHostPort(s[at+1:]); err == nil {
					return h
				}
			}
		}
		return ""
	case "vless", "trojan", "hysteria", "hysteria2", "hy2", "tuic", "socks", "socks5", "http", "https", "wireguard", "wg", "anytls", "naive+https":
		if u, err := url.Parse(l); err == nil {
			return u.Hostname()
		}
	}
	return ""
}

// refreshSubscription обновляет адреса из подписки в конфиге. Ошибка не фатальна — остаются старые.
func refreshSubscription(cfg *Config) error {
	if cfg.Subscription == "" {
		return nil
	}
	hosts, err := fetchSubscription(cfg.Subscription, cfg.SendHWID)
	if err != nil {
		return err
	}
	cfg.SubServers = hosts
	cfg.SubUpdated = time.Now().Format("2006-01-02 15:04")
	return nil
}

// explainEmpty — понятная причина, почему в ответе нет серверов.
func explainEmpty(body []byte) error {
	t := strings.ToLower(strings.TrimSpace(string(body)))
	switch {
	case t == "":
		return fmt.Errorf("подписка пустая — возможно, она истекла или закончился трафик")
	case strings.Contains(t, "<html") || strings.Contains(t, "<!doctype"):
		return fmt.Errorf("по ссылке открылась веб-страница, а не список серверов. Нужна ссылка именно на подписку (её копируют кнопкой «Скопировать ссылку» в боте или личном кабинете)")
	case strings.Contains(t, "happ://crypt"):
		return fmt.Errorf("провайдер отдаёт подписку только в зашифрованном виде Happ — адреса серверов из неё не прочитать. Впишите их в «Разрешённые IP» вручную")
	default:
		return fmt.Errorf("в подписке не найдено ни одного сервера (формат не распознан)")
	}
}
