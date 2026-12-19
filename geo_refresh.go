package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/yourname/vpnlock/geoip"
)

// Supplied by the release build. Never send the read grant to a URL from a cache file.
var geoBase, geoRelayIP, geoRelayHost, geoPin, geoSpare string

func refreshGeo(path, base string, key ed25519.PublicKey, client http.Client) error {
	cached, err := geoip.Load(path, key)
	if err != nil {
		return err
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || cached.Grant == "" {
		return geoip.ErrMissing
	}
	body, err := json.Marshal(map[string]string{"geo_grant": cached.Grant, "geo_version": cached.Version})
	if err != nil {
		return err
	}
	client.Timeout = 6 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Post(base+"/lock/v1/status", "application/json", bytes.NewReader(body))
	if (err != nil || res.StatusCode >= 500 || res.StatusCode == 404 || res.StatusCode/100 == 3) && geoRelayIP != "" && geoRelayHost != "" {
		if err == nil {
			res.Body.Close()
		}
		port := u.Port()
		if port == "" {
			port = "443"
		}
		client.Transport = &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig:   geoip.RelayTLS(geoRelayHost, geoPin, geoSpare),
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(geoRelayIP, port))
			},
		}
		client.Timeout = 15 * time.Second
		res, err = client.Post("https://"+geoRelayHost+"/lock/v1/status", "application/json", bytes.NewReader(body))
	}
	if err != nil {
		return errors.New("не удалось обновить сети стран")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return geoip.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	var reply struct {
		Geo geoip.Bundle `json:"geo"`
	}
	if err != nil || json.Unmarshal(data, &reply) != nil {
		return geoip.ErrInvalid
	}
	if reply.Geo.Version == cached.Version {
		return nil
	}
	reply.Geo.Grant = cached.Grant
	return reply.Geo.Save(path, key)
}
