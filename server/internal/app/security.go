package app

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"time"

	accountmodule "careerlab/server/internal/modules/account"
)

func id(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b)
}
func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func constantEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func publicUser(u userRecord) User   { return User{ID: u.ID, Email: u.Email, Name: u.Name} }
func (s *Server) user(r *http.Request, d *Data) (userRecord, error) {
	c, err := r.Cookie("careerlab_session")
	if err != nil {
		return userRecord{}, fail(401, "UNAUTHENTICATED", "请先登录")
	}
	u, err := accountmodule.ResolveSession(accountState{data: d}, c.Value, time.Now())
	if err != nil {
		return userRecord{}, accountError(err)
	}
	return d.Users[u.ID], nil
}
func cookie(w http.ResponseWriter, token string, age int, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: "careerlab_session", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure, MaxAge: age})
}
