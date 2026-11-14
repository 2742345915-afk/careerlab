package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	accountmodule "careerlab/server/internal/modules/account"
)

// accountRepository adapts the current application transaction boundary to the
// account-owned repository contract. Both local and MySQL adapters use the
// same identity facts; no BFF/secondary authentication store is introduced.
type accountRepository struct{ server *Server }
type accountState struct{ data *Data }

func (r accountRepository) View(ctx context.Context, fn func(accountmodule.Reader) error) error {
	return r.server.view(ctx, func(d Data) error { return fn(accountState{data: &d}) })
}

func (r accountRepository) Update(ctx context.Context, fn func(accountmodule.Writer) error) error {
	return r.server.update(ctx, func(d *Data) error { return fn(accountState{data: d}) })
}

func (s accountState) FindByEmail(email string) (accountmodule.Credential, bool) {
	for _, u := range s.data.Users {
		if u.Email == email {
			return u, true
		}
	}
	return accountmodule.Credential{}, false
}
func (s accountState) FindByID(id string) (accountmodule.Credential, bool) {
	u, exists := s.data.Users[id]
	return u, exists
}
func (s accountState) FindSession(hash string) (accountmodule.Session, bool) {
	session, exists := s.data.Sessions[hash]
	return session, exists
}
func (s accountState) SaveCredential(u accountmodule.Credential) { s.data.Users[u.ID] = u }
func (s accountState) SaveSession(hash string, session accountmodule.Session) {
	s.data.Sessions[hash] = session
}
func (s accountState) DeleteSession(hash string) { delete(s.data.Sessions, hash) }

func (s *Server) accountService() *accountmodule.Service {
	return accountmodule.New(accountRepository{server: s})
}

func accountError(err error) error {
	var ae *accountmodule.Error
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Code {
	case "INVALID_ACCOUNT":
		return fail(400, ae.Code, "需要有效邮箱、昵称和至少12字符密码")
	case "ACCOUNT_UNAVAILABLE":
		return fail(409, ae.Code, "无法创建账号，请检查信息或改用登录")
	case "INVALID_CREDENTIALS":
		return fail(401, ae.Code, "邮箱或密码不正确")
	default:
		return fail(401, "UNAUTHENTICATED", "会话已失效，请重新登录")
	}
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuth(r) {
		writeError(w, fail(429, "RATE_LIMITED", "尝试过于频繁，请稍后重试"))
		return
	}
	var body accountmodule.Registration
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	auth, err := s.accountService().Register(r.Context(), body)
	if err != nil {
		writeError(w, accountError(err))
		return
	}
	cookie(w, auth.Token, int(accountmodule.SessionLifetime.Seconds()), s.cfg.SecureCookies)
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{"user": auth.User})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuth(r) {
		writeError(w, fail(429, "RATE_LIMITED", "尝试过于频繁，请稍后重试"))
		return
	}
	var body accountmodule.Login
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	auth, err := s.accountService().Login(r.Context(), body)
	if err != nil {
		writeError(w, accountError(err))
		return
	}
	cookie(w, auth.Token, int(accountmodule.SessionLifetime.Seconds()), s.cfg.SecureCookies)
	json.NewEncoder(w).Encode(map[string]any{"user": auth.User})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie("careerlab_session")
	if err != nil {
		writeError(w, fail(401, "UNAUTHENTICATED", "请先登录"))
		return
	}
	if _, err := s.accountService().Authenticate(r.Context(), c.Value); err != nil {
		writeError(w, accountError(err))
		return
	}
	if err := s.accountService().Logout(r.Context(), c.Value); err != nil {
		writeError(w, accountError(err))
		return
	}
	cookie(w, "", -1, s.cfg.SecureCookies)
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// Authenticate is the process-local identity boundary injected into other
// modules' HTTP handlers. Browser input cannot choose a user ID.
func (s *Server) Authenticate(r *http.Request) (string, error) {
	c, err := r.Cookie("careerlab_session")
	if err != nil {
		return "", fail(401, "UNAUTHENTICATED", "请先登录")
	}
	u, err := s.accountService().Authenticate(r.Context(), c.Value)
	if err != nil {
		return "", accountError(err)
	}
	return u.ID, nil
}
