package account

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
)

func randomID(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(b), nil
}

// TokenDigest is shared with persistence and transport adapters, so raw session
// credentials are never used as stored lookup keys.
func TokenDigest(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// derivePassword preserves the existing PBKDF2-HMAC-SHA256 format (210,000
// iterations, 256 bits), so existing local accounts remain usable after moving
// their persistence to PostgreSQL.
func derivePassword(password, salt string) string {
	mac := hmac.New(sha256.New, []byte(password))
	b := append([]byte(salt), make([]byte, 4)...)
	binary.BigEndian.PutUint32(b[len(b)-4:], 1)
	mac.Write(b)
	u := mac.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < 210000; i++ {
		mac.Reset()
		mac.Write(u)
		u = mac.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return hex.EncodeToString(out)
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
