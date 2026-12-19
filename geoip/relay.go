package geoip

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
)

func RelayTLS(relayHost, relayCertSHA256, relaySpareSHA256 string) *tls.Config {
	// Only the pinned leaf is a trust anchor. Verify SAN and lifetime as well.
	return &tls.Config{MinVersion: tls.VersionTLS12, ServerName: relayHost,
		InsecureSkipVerify: true, // replaced by VerifyConnection for a self-signed leaf
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) != 1 || relayHost == "" {
				return errors.New("invalid relay certificate")
			}
			leaf := cs.PeerCertificates[0]
			sum := sha256.Sum256(leaf.Raw)
			pin := hex.EncodeToString(sum[:])
			if pin != relayCertSHA256 && pin != relaySpareSHA256 {
				return errors.New("relay pin mismatch")
			}
			pool := x509.NewCertPool()
			pool.AddCert(leaf)
			_, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: relayHost})
			return err
		}}
}
