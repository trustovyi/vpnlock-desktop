package license

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	Active  = "active"
	Expired = "expired"
)

var (
	ErrKeyFormat = errors.New("Введите ключ в формате NVL-XXXX-XXXX-XXXX-XXXX")
	ErrToken     = errors.New("Не удалось проверить лицензию")
	ErrExpired   = errors.New("Истёк срок автономной активации")
)

type Claims struct {
	KeyID    string `json:"key_id"`
	DeviceID string `json:"device_id"`
	Status   string `json:"status"`
	Exp      int64  `json:"exp"`
}

func NormalizeKey(input string) (string, error) {
	key := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(input), "-", ""))
	if len(key) != 19 || !strings.HasPrefix(key, "NVL") {
		return "", ErrKeyFormat
	}
	body := strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(key[3:])
	for _, c := range body {
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", c) {
			return "", ErrKeyFormat
		}
	}
	return "NVL-" + body[:4] + "-" + body[4:8] + "-" + body[8:12] + "-" + body[12:], nil
}

// The signature covers the decoded payload bytes. No JSON re-encoding is used.
func verifyClaims(token string, key ed25519.PublicKey, deviceID string) (Claims, error) {
	var claims Claims
	payload, signature, ok := strings.Cut(token, ".")
	if !ok || len(key) != ed25519.PublicKeySize || deviceID == "" {
		return claims, ErrToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return claims, ErrToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || !ed25519.Verify(key, raw, sig) {
		return claims, ErrToken
	}
	if json.Unmarshal(raw, &claims) != nil || claims.KeyID == "" ||
		claims.DeviceID != deviceID || claims.Exp <= 0 ||
		(claims.Status != Active && claims.Status != Expired) {
		return Claims{}, ErrToken
	}
	return claims, nil
}

func VerifyToken(token string, key ed25519.PublicKey, deviceID string, now time.Time) (Claims, error) {
	claims, err := verifyClaims(token, key, deviceID)
	if err != nil {
		return Claims{}, err
	}
	if now.Unix() >= claims.Exp {
		return Claims{}, ErrExpired
	}
	return claims, nil
}
