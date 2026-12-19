// Package geoip authenticates the exact same snapshot in the GUI and privileged core.
package geoip

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
)

var ErrMissing = errors.New("Нет проверенного списка сетей стран. Подключитесь к интернету и обновите лицензию перед включением защиты.")
var ErrInvalid = errors.New("Не удалось проверить список сетей стран. Обновите лицензию при подключённом интернете.")

type Bundle struct {
	Grant     string `json:"grant,omitempty"`
	Version   string `json:"version"`
	Signature string `json:"signature"`
	Data      string `json:"data"`
}

func Key() ed25519.PublicKey {
	key, _ := base64.RawURLEncoding.DecodeString(publicKey)
	return key
}

func (b Bundle) Verify(key ed25519.PublicKey) (map[string][]netip.Prefix, error) {
	sum := sha256.Sum256([]byte(b.Data))
	sig, err := base64.RawURLEncoding.DecodeString(b.Signature)
	if len(key) != ed25519.PublicKeySize || err != nil || b.Version != hex.EncodeToString(sum[:]) ||
		!ed25519.Verify(key, []byte("vpnlock/geo/v1:"+b.Version), sig) {
		return nil, ErrInvalid
	}
	var lists map[string][]netip.Prefix
	if json.Unmarshal([]byte(b.Data), &lists) != nil || len(lists) != 3 {
		return nil, ErrInvalid
	}
	for _, cc := range []string{"ru", "by", "kz"} {
		v4, v6 := false, false
		for _, p := range lists[cc] {
			if !p.IsValid() || p.Masked() != p || p.Bits() < 8 || p.Addr().Is4In6() || !p.Addr().IsGlobalUnicast() || p.Addr().IsPrivate() {
				return nil, ErrInvalid
			}
			if p.Addr().Is4() {
				v4 = true
			} else {
				v6 = true
			}
		}
		if !v4 || !v6 {
			return nil, ErrInvalid
		}
	}
	return lists, nil
}

func Load(path string, key ed25519.PublicKey) (Bundle, error) {
	b, _, err := Read(path, key)
	return b, err
}
func Read(path string, key ed25519.PublicKey) (Bundle, map[string][]netip.Prefix, error) {
	f, err := os.Open(path)
	if err != nil {
		return Bundle{}, nil, ErrMissing
	}
	defer f.Close()
	var b Bundle
	raw, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil || json.Unmarshal(raw, &b) != nil {
		return Bundle{}, nil, ErrInvalid
	}
	lists, err := b.Verify(key)
	if err != nil {
		return Bundle{}, nil, err
	}
	return b, lists, nil
}

// Save replaces only a verified snapshot and never truncates the previous file.
func (b Bundle) Save(path string, key ed25519.PublicKey) error {
	if _, err := b.Verify(key); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".geo-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

var publicKey = "czJalGjjYoPSMKFy9MtlTFdwFSNumgv3y8olEYnRJ0s"
