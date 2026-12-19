package license

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/yourname/vpnlock/geoip"
)

var relayCertSHA256, relaySpareSHA256 string

func validRoutes(groups ...[]string) []string {
	var out []string
	for _, group := range groups {
		for _, raw := range group {
			ip, err := netip.ParseAddr(raw)
			ip = ip.Unmap()
			if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedAddress(ip) || slices.Contains(out, ip.String()) {
				continue
			}
			out = append(out, ip.String())
		}
	}
	return out
}

// An explicit replacement retires a released provider IP. Empty legacy settings keep the compiled defaults.
func activeRoutes(raw, defaults []string) []string {
	if ips := validRoutes(raw); len(ips) > 0 && len(ips) <= 8 {
		return ips
	}
	return defaults
}

// The two TLS identities are fixed by the build. Only status may use the recovery listener.
func (c Client) send(req *http.Request) (*http.Response, error) {
	if len(c.routes) == 0 {
		return c.http.Do(req)
	}
	var last error
	paths := slices.Clone(c.routes)
	if req.URL.Path == "/lock/v1/status" {
		paths = append(paths, c.backups...)
	}
	for i, ip := range paths {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		attempt := req.Clone(req.Context())
		if i >= len(c.routes) {
			attempt.URL.Host = relayHost
			attempt.Host = attempt.URL.Host
		}
		if i > 0 && req.Body != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			attempt.Body = body
		}
		tr := &http.Transport{DisableKeepAlives: true}
		if base, ok := c.http.Transport.(*http.Transport); ok && base.TLSClientConfig != nil {
			tr.TLSClientConfig = &tls.Config{RootCAs: base.TLSClientConfig.RootCAs, MinVersion: tls.VersionTLS12}
		}
		if i >= len(c.routes) {
			tr.TLSClientConfig = geoip.RelayTLS(relayHost, relayCertSHA256, relaySpareSHA256)
		}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			port := req.URL.Port()
			if port == "" {
				port = "443"
			}
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip, port))
		}
		client := c.http
		client.Transport = tr
		client.Timeout = 6 * time.Second
		if i >= len(c.routes) {
			client.Timeout = 15 * time.Second
		}
		res, err := client.Do(attempt)
		if err == nil {
			// A relay error has no signed revocation. Keep the cached license.
			if i >= len(c.routes) && res.StatusCode == http.StatusUnauthorized {
				res.Body.Close()
				return nil, ErrOffline
			}
			retry := res.StatusCode >= 500 || (req.URL.Path == "/lock/v1/status" && (res.StatusCode == http.StatusNotFound || res.StatusCode/100 == 3))
			if !retry || i == len(paths)-1 {
				return res, nil
			}
			res.Body.Close()
			continue
		}
		last = err
	}
	return nil, last
}
