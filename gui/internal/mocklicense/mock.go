// Package mocklicense supports tests with a disposable key pair and local TLS.
package mocklicense

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/gui/license"
)

const Key = "NVL-0000-1111-2222-3333"

type Mock struct {
	Server *httptest.Server
	Public ed25519.PublicKey

	private                                  ed25519.PrivateKey
	mu                                       sync.Mutex
	activateCode, statusCode, deactivateCode int
	status                                   string
	settings                                 license.Settings
	device                                   license.Device
	token                                    string
}

func New() *Mock {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	m := &Mock{Public: public, private: private, status: license.Active,
		settings: license.Settings{Direct: []string{"ru"}, Allow: []string{"192.0.2.10"}, AllowLAN: true}}
	m.Server = httptest.NewTLSServer(http.HandlerFunc(m.handle))
	return m
}

func (m *Mock) Client(device license.Device) license.Client {
	return license.NewClient(m.Server.URL, m.Public, device, m.Server.Client().Transport)
}

func (m *Mock) SetAccount(status string, settings license.Settings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status, m.settings = status, settings
}

func (m *Mock) SetCodes(activate, status, deactivate int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activateCode, m.statusCode, m.deactivateCode = activate, status, deactivate
}

func (m *Mock) Device() license.Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.device
}

func (m *Mock) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || r.TLS == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var req struct {
		GeoVersion string `json:"geo_version"`
		Key        string `json:"key"`
		Token      string `json:"token"`
		license.Device
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.URL.Path {
	case "/lock/v1/activate":
		if m.activateCode != 0 {
			w.WriteHeader(m.activateCode)
			return
		}
		if req.Key != Key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if req.ID == "" || req.Name == "" || req.OS == "" || req.AppVersion == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.device = req.Device
	case "/lock/v1/status", "/lock/v1/deactivate":
		code := m.statusCode
		if r.URL.Path == "/lock/v1/deactivate" {
			code = m.deactivateCode
		}
		if code != 0 {
			w.WriteHeader(code)
			return
		}
		if m.token == "" || m.token != req.Token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/lock/v1/deactivate" {
			m.token = ""
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	claims := license.Claims{KeyID: "mock", DeviceID: m.device.ID, Status: m.status,
		Exp: time.Now().Add(72 * time.Hour).Unix()}
	var geo *geoip.Bundle
	if claims.Status == license.Active {
		data := `{"ru":["192.0.2.0/24","2001:db8::/48"],"by":["198.51.100.0/24","2001:db8:1::/48"],"kz":["203.0.113.0/24","2001:db8:2::/48"]}`
		sum := sha256.Sum256([]byte(data))
		geo = &geoip.Bundle{Version: hex.EncodeToString(sum[:])}
		if req.GeoVersion != geo.Version {
			geo.Data = data
			geo.Signature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(m.private, []byte("vpnlock/geo/v1:"+geo.Version)))
		}
	}
	raw, _ := json.Marshal(claims)
	m.token = base64.RawURLEncoding.EncodeToString(raw) + "." +
		base64.RawURLEncoding.EncodeToString(ed25519.Sign(m.private, raw))
	proof := ""
	if geo != nil {
		proof = base64.RawURLEncoding.EncodeToString(ed25519.Sign(m.private, []byte("vpnlock/geo-response/v1:"+geo.Version+":"+m.token)))
	}
	days := 18
	if m.status == license.Expired {
		days = 0
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(license.Response{
		Geo: geo, GeoProof: proof,
		Token:    m.token,
		Account:  license.Account{Status: m.status, DaysLeft: days, ManageURL: "https://example.invalid/mini-app"},
		Settings: m.settings,
	})
}
