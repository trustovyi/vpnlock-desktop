package license

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRouteSafety(t *testing.T) {
	got := validRoutes([]string{"8.47.69.0", "127.0.0.1", "::ffff:104.16.0.1", "192.0.2.1"}, []string{"192.0.2.1", "192.0.2.2"})
	if !slices.Equal(got, []string{"192.0.2.1", "192.0.2.2"}) {
		t.Fatal("unsafe routes")
	}
	if sharedAddress(netip.MustParseAddr("192.0.2.11")) || sharedAddress(netip.MustParseAddr("192.0.2.12")) {
		t.Fatal("bootstrap filtered")
	}
}
func TestFallbackTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "example.com:") || r.TLS.ServerName != "example.com" {
			t.Error("incorrect Host or SNI")
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	c := Client{routes: []string{"127.0.0.2", "127.0.0.1"}, http: http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}}
	for _, host := range []string{"example.com", "mismatch.invalid"} {
		req, _ := http.NewRequestWithContext(context.Background(), "POST", strings.Replace(srv.URL, "127.0.0.1", host, 1), strings.NewReader("{}"))
		res, err := c.send(req)
		if res != nil {
			res.Body.Close()
		}
		if (err == nil) != (host == "example.com") {
			t.Fatal("certificate validation or fallback failed", err)
		}
	}
}

// The production backup uses a different TLS name. Trust only an ephemeral test certificate.
func TestStatusViaIndependentBackup(t *testing.T) {
	oldRelay, oldHost := relayIP, relayHost
	defer func() { relayIP, relayHost = oldRelay, oldHost }()
	relayIP, relayHost = "192.0.2.12", "relay.example.com"
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"relay.example.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	oldPin, oldSpare := relayCertSHA256, relaySpareSHA256
	defer func() { relayCertSHA256, relaySpareSHA256 = oldPin, oldSpare }()
	relayCertSHA256 = fmt.Sprintf("%x", sha256.Sum256(der))
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != "relay.example.com" || r.Host != "relay.example.com" || r.URL.Path != "/lock/v1/status" || r.Method != "POST" {
			t.Error("incorrect backup route")
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "deny") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(string(b), "fixture") {
			io.WriteString(w, `{"token":"unsigned","account":{"status":"active","days_left":1,"manage_url":""},"settings":{"direct":[],"allow":[],"allow_lan":false}}`)
			return
		}
		if string(b) != "{}" {
			t.Error("lost request body")
		}
		io.WriteString(w, `{"allow":["192.0.2.42"]}`)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}}}
	server.StartTLS()
	defer server.Close()
	c := Client{routes: []string{"127.0.0.2"}, backups: []string{"127.0.0.1"}, http: http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}}
	req, _ := http.NewRequest("POST", strings.Replace(server.URL, "127.0.0.1", "api.example.com", 1)+"/lock/v1/status", strings.NewReader("{}"))
	res, err := c.send(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), "192.0.2.42") {
		t.Fatal("no replacement")
	}
	c.base = strings.TrimSuffix(req.URL.String(), "/lock/v1/status")
	c.key = pub
	c.device.ID = "test"
	if _, err := c.Status(context.Background(), "fixture"); !errors.Is(err, ErrToken) {
		t.Fatal("unsigned relay response was not rejected as ErrToken")
	}
	if _, err := c.Status(context.Background(), "deny"); !errors.Is(err, ErrOffline) {
		t.Fatal("unsigned relay denial must not revoke license")
	}
	relaySpareSHA256, relayCertSHA256 = relayCertSHA256, strings.Repeat("0", 64)
	if _, err := c.Status(context.Background(), "fixture"); !errors.Is(err, ErrToken) {
		t.Fatal("spare pin failed")
	}
	relaySpareSHA256 = ""
	for _, bad := range []string{"", strings.Repeat("0", 64)} {
		relayCertSHA256 = bad
		if _, err := c.Status(context.Background(), "fixture"); !errors.Is(err, ErrOffline) {
			t.Fatal("invalid pin accepted")
		}
	}
	if !slices.Equal(activeRoutes([]string{"192.0.2.42"}, []string{"192.0.2.41"}), []string{"192.0.2.42"}) {
		t.Fatal("retired front retained")
	}
}

func TestMovedFront(t *testing.T) {
	oldRelay, oldHost := relayIP, relayHost
	defer func() { relayIP, relayHost = oldRelay, oldHost }()
	relayIP, relayHost = "192.0.2.12", "relay.example.com"
	oldBase, oldIPs := apiBase, dedicatedAPIIPs
	defer func() { apiBase, dedicatedAPIIPs = oldBase, oldIPs }()
	apiBase, dedicatedAPIIPs = "https://api.example.com", "192.0.2.99"
	c := ConfiguredClient(Device{})
	if !slices.Equal(c.routes, []string{"192.0.2.99"}) || len(c.backups) == 0 {
		t.Fatal("retired bootstrap or missing recovery")
	}
}
