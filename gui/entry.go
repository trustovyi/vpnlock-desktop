package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// Та же логика, что в ядре (config.go): приводим вставленное к IP, подсети или домену.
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
	return "", fmt.Errorf("«%s» — не похоже на IP, подсеть или домен", strings.TrimSpace(raw))
}

func validHost(s string) bool {
	if len(s) == 0 || len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if len(part) == 0 || len(part) > 63 {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	parts := strings.Split(s, ".")
	return strings.IndexFunc(parts[len(parts)-1], func(r rune) bool { return r > '9' }) >= 0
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
