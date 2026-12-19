package license_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yourname/vpnlock/gui/internal/mocklicense"
	"github.com/yourname/vpnlock/gui/license"
)

func TestVerifyToken(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	for _, tc := range []struct {
		name           string
		device, status string
		offset         int64
		tamper         bool
		want           error
	}{
		{"valid", "device", license.Active, 3600, false, nil},
		{"signed-expired-subscription", "device", license.Expired, 3600, false, nil},
		{"forged", "device", license.Active, 3600, true, license.ErrToken},
		{"other-device", "other", license.Active, 3600, false, license.ErrToken},
		{"expired-token", "device", license.Active, -1, false, license.ErrExpired},
		{"exact-deadline", "device", license.Active, 0, false, license.ErrExpired},
		{"invalid-status", "device", "unknown", 3600, false, license.ErrToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := license.Claims{KeyID: "fixture", DeviceID: tc.device, Status: tc.status, Exp: now.Unix() + tc.offset}
			payload, _ := json.Marshal(claims)
			signature := ed25519.Sign(priv, payload)
			if tc.tamper {
				signature[0] ^= 1
			}
			token := base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature)
			got, err := license.VerifyToken(token, pub, "device", now)
			if !errors.Is(err, tc.want) || tc.want == nil && got != claims {
				t.Fatalf("verification error = %v, want %v", err, tc.want)
			}
		})
	}
	if _, err := license.VerifyToken("bad.token.encoding", pub, "device", now); !errors.Is(err, license.ErrToken) {
		t.Fatalf("malformed token: %v", err)
	}
}

func TestNormalizeKey(t *testing.T) {
	for _, input := range []string{mocklicense.Key, " nvl0000111122223333 ", "nvl-oooo-illi-2222-3333"} {
		if got, err := license.NormalizeKey(input); got != mocklicense.Key || err != nil {
			t.Fatalf("valid input failed: %v", err)
		}
	}
	for _, input := range []string{"", "0000-1111-2222-3333", "NVL-0000-1111-2222-333", "NVL-0000-1111-2222-333U", "NVL-0000-1111-2222-33 3"} {
		if _, err := license.NormalizeKey(input); !errors.Is(err, license.ErrKeyFormat) {
			t.Fatalf("invalid input: %v", err)
		}
	}
}

func TestMockAPI(t *testing.T) {
	ctx := context.Background()
	m := mocklicense.New()
	t.Cleanup(m.Server.Close)
	dev := license.Device{ID: "device", Name: "test-host", OS: "darwin", AppVersion: "test"}
	client := m.Client(dev)
	response, err := client.Activate(ctx, strings.ToLower(strings.ReplaceAll(mocklicense.Key, "-", "")))
	if err != nil || response.Account.Status != license.Active || m.Device() != dev {
		t.Fatalf("activate: %v", err)
	}
	t.Run("expired-and-deactivate", func(t *testing.T) {
		settings := license.Settings{Direct: []string{}, Allow: []string{"192.0.2.11"}, AllowLAN: false}
		m.SetAccount(license.Expired, settings)
		update, err := client.Status(ctx, response.Token)
		if err != nil || update.Account.Status != license.Expired || update.Token == response.Token || update.Settings.AllowLAN {
			t.Fatalf("status: %v", err)
		}
		if err := client.Deactivate(ctx, update.Token); err != nil {
			t.Fatalf("deactivate 204: %v", err)
		}
		if _, err := client.Status(ctx, update.Token); !errors.Is(err, license.ErrRevoked) {
			t.Fatalf("status 401: %v", err)
		}
		if err := client.Deactivate(ctx, update.Token); !errors.Is(err, license.ErrRevoked) {
			t.Fatalf("deactivate 401: %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		code int
		want error
	}{
		{"key-not-found", 401, license.ErrKeyNotFound},
		{"device-limit", 409, license.ErrLimit},
		{"unexpected", 500, license.ErrAPI},
		{"redirect-blocked", 307, license.ErrAPI},
		{"missing-response", 204, license.ErrAPI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.SetCodes(tc.code, 0, 0)
			if _, err := client.Activate(ctx, mocklicense.Key); !errors.Is(err, tc.want) {
				t.Fatalf("activate: %v, want %v", err, tc.want)
			}
		})
	}
	t.Run("deactivate-200", func(t *testing.T) {
		m.SetCodes(0, 0, 200)
		if err := client.Deactivate(ctx, response.Token); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("offline", func(t *testing.T) {
		m.Server.Close()
		if _, err := client.Status(ctx, response.Token); !errors.Is(err, license.ErrOffline) {
			t.Fatalf("status offline: %v", err)
		}
		if _, err := client.Accept(response, time.Now().Add(71*time.Hour)); err != nil {
			t.Fatalf("cache before deadline: %v", err)
		}
		if _, err := client.Accept(response, time.Now().Add(72*time.Hour)); !errors.Is(err, license.ErrExpired) {
			t.Fatalf("cache after deadline: %v", err)
		}
		response.Account.Status = license.Expired
		if _, err := client.Accept(response, time.Now()); !errors.Is(err, license.ErrToken) {
			t.Fatalf("inconsistent account status: %v", err)
		}
	})
}

func TestHTTPContract(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"not JSON", "{}", strings.Repeat(" ", 256<<10) + "{}"} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		client := license.NewClient(server.URL, pub, license.Device{ID: "test"}, server.Client().Transport)
		_, err := client.Status(context.Background(), "fixture")
		server.Close()
		if !errors.Is(err, license.ErrResponse) {
			t.Fatalf("invalid response: %v", err)
		}
	}
	client := license.NewClient("http://example.invalid", pub, license.Device{ID: "test"}, nil)
	if _, err := client.Status(context.Background(), "fixture"); !errors.Is(err, license.ErrUnconfigured) {
		t.Fatalf("insecure API base: %v", err)
	}
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vpnlock", "license.json")
	store := license.NewStore(path)
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	state := license.State{Response: license.Response{Token: "fixture"},
		Preferences: license.Preferences{OwnAddresses: []string{}}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || got.Response.Token != state.Response.Token || got.Preferences.OwnAddresses == nil {
		t.Fatalf("store round trip: %v", err)
	}
	if os.PathSeparator == '/' {
		stat, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if stat.Mode().Perm() != 0o600 {
			t.Fatalf("cache permissions: %o", stat.Mode().Perm())
		}
	}
	state.Response.Token = ""
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	got, err = store.Load()
	if err != nil || got.Response.Token != "" {
		t.Fatalf("clear cache: %v", err)
	}
}

func TestEndpointResolution(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		base string
		want string
	}{
		{"https://192.0.2.10", ""},
		{"https://[2001:db8::10]", ""},
		{"https://127.0.0.1", ""},
		{"https://192.168.0.10", ""},
		{"http://192.0.2.10", ""},
	}
	for _, tt := range tests {
		client := license.NewClient(tt.base, pub, license.Device{ID: "fixture"}, nil)
		if got := strings.Join(client.ResolveEndpoint(context.Background()), ","); got != tt.want {
			t.Errorf("resolution of %s: %q, want %q", tt.base, got, tt.want)
		}
	}
}

func TestActivateRateLimit(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		header  string
		minutes int64
	}{{"1", 1}, {"60", 1}, {"61", 2}, {"", 1}, {"bad", 1}} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", tt.header)
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		client := license.NewClient(server.URL, pub, license.Device{ID: "fixture"}, server.Client().Transport)
		_, err := client.Activate(context.Background(), mocklicense.Key)
		server.Close()
		var wait license.RateLimitError
		if !errors.As(err, &wait) || wait.Minutes != tt.minutes {
			t.Errorf("Retry-After %q: %v, want %d min", tt.header, err, tt.minutes)
		}
	}
}
