package license

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yourname/vpnlock/geoip"
)

// Set at build time with -ldflags -X. An unconfigured build has no API access.
var apiBase, relayIP, relayHost string

var dedicatedAPIIPs string

var (
	ErrUnconfigured = errors.New("Адрес API или ключ проверки лицензии ещё не настроен")
	ErrDevice       = errors.New("Не удалось определить ID компьютера")
	ErrKeyNotFound  = errors.New("Ключ не найден — проверьте или возьмите новый в Mini App")
	ErrLimit        = errors.New("Ключ уже активирован на 3 компьютерах — отвяжите лишний в Mini App")
	ErrRevoked      = errors.New("Активация отозвана — введите ключ снова")
	ErrOffline      = errors.New("Сервис активации недоступен. Проверьте подключение и повторите")
	ErrAPI          = errors.New("Сервис активации вернул ошибку. Повторите позже")
	ErrResponse     = errors.New("Не удалось прочитать ответ сервиса активации")
)

type Account struct {
	Status    string `json:"status"`
	DaysLeft  int    `json:"days_left"`
	ManageURL string `json:"manage_url"`
}

type Settings struct {
	FrontIPs []string `json:"front_ips,omitempty"`
	Direct   []string `json:"direct"`
	Allow    []string `json:"allow"`
	AllowLAN bool     `json:"allow_lan"`
}

type Response struct {
	GeoProof string        `json:"geo_proof,omitempty"`
	Geo      *geoip.Bundle `json:"geo,omitempty"`
	Token    string        `json:"token"`
	Account  Account       `json:"account"`
	Settings Settings      `json:"settings"`
}

type Device struct {
	ID         string `json:"device_id"`
	Name       string `json:"device_name"`
	OS         string `json:"os"`
	AppVersion string `json:"app_version"`
}

type Client struct {
	geoVersion string
	base       string
	routes     []string
	backups    []string
	dedicated  map[netip.Addr]bool
	key        ed25519.PublicKey
	device     Device
	http       http.Client
}

func ConfiguredClient(device Device) Client {
	key := geoip.Key()
	client := NewClient(apiBase, key, device, nil)
	client.dedicated = make(map[netip.Addr]bool)
	for _, raw := range strings.Split(dedicatedAPIIPs, ",") {
		if ip, err := netip.ParseAddr(raw); err == nil {
			client.dedicated[ip.Unmap()] = true
		}
	}
	if u := HTTPSURL(client.base); u != nil && relayHost != "" {
		client.backups = validRoutes([]string{relayIP})
		client.routes = activeRoutes(strings.Split(dedicatedAPIIPs, ","), nil)
		for _, ip := range client.routes {
			client.dedicated[netip.MustParseAddr(ip)] = true
		}
	}
	return client
}

func NewClient(base string, key ed25519.PublicKey, device Device, transport http.RoundTripper) Client {
	u := HTTPSURL(base)
	if u == nil || u.RawQuery != "" || u.Fragment != "" {
		base = ""
	}
	return Client{
		base: strings.TrimRight(base, "/"), key: append(ed25519.PublicKey(nil), key...), device: device,
		http: http.Client{
			Timeout:   12 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// ResolveEndpoint looks up just the configured API host, never an address supplied in an API response.
func (c Client) ResolveEndpoint(ctx context.Context) []string {
	u := HTTPSURL(c.base)
	if u == nil || len(c.key) != ed25519.PublicKeySize {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resolved, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return nil
	}
	var ips []string
	for _, ip := range resolved {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() {
			continue
		}
		if !c.allowEndpoint(ip) {
			continue
		}
		ips = append(ips, ip.String())
	}
	slices.Sort(ips)
	return slices.Compact(ips)
}

type RateLimitError struct{ Minutes int64 }

func (e RateLimitError) Error() string {
	return fmt.Sprintf("Слишком много попыток — попробуйте через %d мин", e.Minutes)
}

func retryAfter(value string, now time.Time) RateLimitError {
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		if until, parseErr := http.ParseTime(value); parseErr == nil {
			remaining := until.Sub(now)
			seconds = int64(remaining / time.Second)
			if remaining%time.Second > 0 {
				seconds++
			}
		}
	}
	return RateLimitError{Minutes: 1 + (max(1, seconds)-1)/60}
}

func HTTPSURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil
	}
	return u
}

func (c Client) Accept(response Response, now time.Time) (Claims, error) {
	claims, err := verifyClaims(response.Token, c.key, c.device.ID)
	if err != nil || claims.Status != response.Account.Status {
		return Claims{}, ErrToken
	}
	if now.Unix() >= claims.Exp {
		return claims, ErrExpired
	}
	return claims, nil
}

func (c Client) Activate(ctx context.Context, input string) (Response, error) {
	key, err := NormalizeKey(input)
	if err != nil {
		return Response{}, err
	}
	return c.response(ctx, "activate", struct {
		Key string `json:"key"`
		Device
		GeoVersion string `json:"geo_version"`
	}{key, c.device, c.geoVersion})
}

func (c Client) Status(ctx context.Context, token string) (Response, error) {
	response, err := c.response(ctx, "status", struct {
		Token      string `json:"token"`
		GeoVersion string `json:"geo_version"`
	}{token, c.geoVersion})
	// A rolled-back API rejects unknown fields with 401. Confirm before clearing the license.
	if errors.Is(err, ErrRevoked) {
		return c.response(ctx, "status", tokenRequest{token})
	}
	return response, err
}

func (c Client) Deactivate(ctx context.Context, token string) error {
	return c.post(ctx, "deactivate", tokenRequest{token}, nil)
}

type tokenRequest struct {
	Token string `json:"token"`
}

func (c Client) response(ctx context.Context, action string, input any) (Response, error) {
	var wire struct {
		GeoProof string        `json:"geo_proof"`
		Geo      *geoip.Bundle `json:"geo"`
		Token    string        `json:"token"`
		Account  *struct {
			Status    string  `json:"status"`
			DaysLeft  *int    `json:"days_left"`
			ManageURL *string `json:"manage_url"`
		} `json:"account"`
		Settings *struct {
			FrontIPs []string `json:"front_ips"`
			Direct   []string `json:"direct"`
			Allow    []string `json:"allow"`
			AllowLAN *bool    `json:"allow_lan"`
		} `json:"settings"`
	}
	if err := c.post(ctx, action, input, &wire); err != nil {
		return Response{}, err
	}
	if wire.Account == nil || wire.Account.DaysLeft == nil || wire.Account.ManageURL == nil ||
		wire.Settings == nil || wire.Settings.Direct == nil || wire.Settings.Allow == nil || wire.Settings.AllowLAN == nil {
		return Response{}, ErrResponse
	}
	if *wire.Account.ManageURL != "" && HTTPSURL(*wire.Account.ManageURL) == nil {
		return Response{}, ErrResponse
	}
	response := Response{
		Geo:      wire.Geo,
		Token:    wire.Token,
		Account:  Account{Status: wire.Account.Status, DaysLeft: *wire.Account.DaysLeft, ManageURL: *wire.Account.ManageURL},
		Settings: Settings{FrontIPs: wire.Settings.FrontIPs, Direct: wire.Settings.Direct, Allow: wire.Settings.Allow, AllowLAN: *wire.Settings.AllowLAN},
	}
	claims, err := c.Accept(response, time.Now())
	if err != nil {
		return Response{}, err
	}
	if wire.Geo != nil {
		proof, err := base64.RawURLEncoding.DecodeString(wire.GeoProof)
		message := []byte("vpnlock/geo-response/v1:" + wire.Geo.Version + ":" + wire.Token)
		if err != nil || claims.Status != Active || len(wire.Geo.Version) != 64 || !ed25519.Verify(c.key, message, proof) {
			return Response{}, geoip.ErrInvalid
		}
		if wire.Geo.Data != "" {
			if _, err := wire.Geo.Verify(c.key); err != nil {
				return Response{}, err
			}
		} else if c.geoVersion != wire.Geo.Version {
			return Response{}, geoip.ErrMissing
		}
	} else if wire.GeoProof != "" {
		return Response{}, geoip.ErrMissing
	}
	return response, nil
}

func (c Client) post(ctx context.Context, action string, input, output any) error {
	if c.base == "" || len(c.key) != ed25519.PublicKeySize {
		return ErrUnconfigured
	}
	if c.device.ID == "" {
		return ErrDevice
	}
	body, err := json.Marshal(input)
	if err != nil {
		return ErrAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/lock/v1/"+action, bytes.NewReader(body))
	if err != nil {
		return ErrUnconfigured
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.send(req)
	if err != nil {
		// Transport errors can include the URL. Show only a fixed message.
		return ErrOffline
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusTooManyRequests && action == "activate":
		return retryAfter(res.Header.Get("Retry-After"), time.Now())
	case res.StatusCode == http.StatusUnauthorized:
		if action == "activate" {
			return ErrKeyNotFound
		}
		return ErrRevoked
	case res.StatusCode == http.StatusConflict && action == "activate":
		return ErrLimit
	case output == nil && (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNoContent):
		return nil
	case res.StatusCode != http.StatusOK:
		return ErrAPI
	}
	const maxResponse = 4 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return ErrOffline
	}
	if len(data) > maxResponse || json.Unmarshal(data, output) != nil {
		return ErrResponse
	}
	return nil
}
