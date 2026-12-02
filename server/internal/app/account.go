package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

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
func (s accountState) FindRecoveryCode(email string) (accountmodule.Credential, accountmodule.RecoveryCode, bool) {
	for id, user := range s.data.Users {
		if user.Email == email {
			code, exists := s.data.RecoveryCodes[id]
			return user, code, exists && !user.Deleted
		}
	}
	return accountmodule.Credential{}, accountmodule.RecoveryCode{}, false
}
func (s accountState) FindEmailTokenByDigest(digest, kind string) (accountmodule.Credential, accountmodule.EmailToken, bool) {
	for key, token := range s.data.EmailTokens {
		if token.Kind != kind || token.Digest != digest {
			continue
		}
		userID := strings.SplitN(key, "\x00", 2)[0]
		user, exists := s.data.Users[userID]
		return user, token, exists && !user.Deleted
	}
	return accountmodule.Credential{}, accountmodule.EmailToken{}, false
}
func (s accountState) SaveCredential(u accountmodule.Credential) { s.data.Users[u.ID] = u }
func (s accountState) SaveSession(hash string, session accountmodule.Session) {
	s.data.Sessions[hash] = session
}
func (s accountState) DeleteSession(hash string) { delete(s.data.Sessions, hash) }
func (s accountState) SaveRecoveryCode(userID string, code accountmodule.RecoveryCode) {
	if s.data.RecoveryCodes == nil {
		s.data.RecoveryCodes = map[string]accountmodule.RecoveryCode{}
	}
	s.data.RecoveryCodes[userID] = code
}
func (s accountState) DeleteRecoveryCode(userID string) { delete(s.data.RecoveryCodes, userID) }
func emailTokenKey(userID, kind string) string          { return userID + "\x00" + kind }
func (s accountState) SaveEmailToken(userID string, token accountmodule.EmailToken) {
	if s.data.EmailTokens == nil {
		s.data.EmailTokens = map[string]accountmodule.EmailToken{}
	}
	s.data.EmailTokens[emailTokenKey(userID, token.Kind)] = token
}
func (s accountState) DeleteEmailToken(userID, kind string) {
	delete(s.data.EmailTokens, emailTokenKey(userID, kind))
}
func (s accountState) DeleteSessionsByUser(userID string) {
	for hash, session := range s.data.Sessions {
		if session.UserID == userID {
			delete(s.data.Sessions, hash)
		}
	}
}

func (s *Server) accountService() *accountmodule.Service {
	return accountmodule.NewWithOptions(accountRepository{server: s}, s.cfg.EmailMailer != nil)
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
	case "INVALID_RECOVERY":
		return fail(400, ae.Code, "邮箱、恢复码或新密码不正确，或恢复码已使用")
	case "EMAIL_UNVERIFIED":
		return fail(403, ae.Code, "请先完成邮箱验证")
	default:
		return fail(401, "UNAUTHENTICATED", "会话已失效，请重新登录")
	}
}

func (s *Server) sendEmailAction(r *http.Request, recipient, kind, token string) error {
	var subject, purpose, route, lifetime string
	switch kind {
	case accountmodule.EmailTokenVerification:
		subject, purpose, route, lifetime = "CareerLab 邮箱验证", "验证邮箱", "/verify-email", "24 小时"
	case accountmodule.EmailTokenPasswordReset:
		subject, purpose, route, lifetime = "CareerLab 重设密码", "重设密码", "/reset-password", "30 分钟"
	default:
		subject, purpose = "CareerLab 账号请求", "确认账号请求"
	}
	body := "我们收到了与此邮箱有关的 CareerLab 账号请求。如果该邮箱对应的账号可以执行此操作，请使用下面的链接。若不是本人操作，请忽略此邮件。"
	if token != "" {
		link := strings.TrimRight(s.cfg.EmailPublicURL, "/") + route + "?token=" + token
		body += "\n\n" + purpose + "：\n" + link + "\n\n链接有效期：" + lifetime + "。"
	}
	return s.cfg.EmailMailer.Send(r.Context(), strings.ToLower(strings.TrimSpace(recipient)), subject, body)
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
	if invites := s.cfg.registrationInvites(); len(invites) > 0 && !inviteMatches(strings.TrimSpace(body.InviteCode), invites) {
		writeError(w, fail(403, "REGISTRATION_INVITE_REQUIRED", "当前版本需要有效的邀请码才能注册"))
		return
	}
	auth, err := s.accountService().Register(r.Context(), body)
	if err != nil {
		if s.cfg.EmailMailer != nil && errors.Is(err, accountmodule.ErrUnavailableAccount) {
			if sendErr := s.sendEmailAction(r, body.Email, accountmodule.EmailTokenVerification, ""); sendErr != nil {
				writeError(w, fail(503, "EMAIL_DELIVERY_FAILED", "账号请求邮件暂未发送，请稍后重试"))
				return
			}
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(map[string]any{"status": "REGISTRATION_RECEIVED", "emailVerificationRequired": true})
			return
		}
		writeError(w, accountError(err))
		return
	}
	if auth.EmailVerificationToken != "" {
		if s.cfg.EmailMailer == nil {
			writeError(w, fail(503, "EMAIL_NOT_CONFIGURED", "邮箱服务未配置，无法完成账号验证"))
			return
		}
		if err := s.sendEmailAction(r, auth.User.Email, accountmodule.EmailTokenVerification, auth.EmailVerificationToken); err != nil {
			writeError(w, fail(503, "EMAIL_DELIVERY_FAILED", "验证邮件暂未发送，请稍后重试"))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]any{"status": "REGISTRATION_RECEIVED", "emailVerificationRequired": true})
		return
	}
	cookie(w, auth.Token, int(accountmodule.SessionLifetime.Seconds()), s.cfg.SecureCookies)
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{"user": auth.User, "emailVerificationRequired": false})
}

func inviteMatches(value string, invites []string) bool {
	if value == "" {
		return false
	}
	matched := false
	for _, invite := range invites {
		if constantEqual(value, invite) {
			matched = true
		}
	}
	return matched
}

func (s *Server) requestEmailVerification(w http.ResponseWriter, r *http.Request) {
	if s.cfg.EmailMailer == nil {
		writeError(w, fail(503, "EMAIL_NOT_CONFIGURED", "邮箱服务未配置"))
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	token, err := s.accountService().IssueEmailToken(r.Context(), body.Email, accountmodule.EmailTokenVerification)
	if err != nil {
		writeError(w, accountError(err))
		return
	}
	if err := s.sendEmailAction(r, body.Email, accountmodule.EmailTokenVerification, token); err != nil {
		writeError(w, fail(503, "EMAIL_DELIVERY_FAILED", "验证邮件暂未发送，请稍后重试"))
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"status": "EMAIL_VERIFICATION_REQUESTED"})
}

func (s *Server) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.accountService().VerifyEmailToken(r.Context(), body.Token); err != nil {
		writeError(w, accountError(err))
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"status": "EMAIL_VERIFIED"})
}

func (s *Server) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	if s.cfg.EmailMailer == nil {
		writeError(w, fail(503, "EMAIL_NOT_CONFIGURED", "邮箱服务未配置"))
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	token, err := s.accountService().IssueEmailToken(r.Context(), body.Email, accountmodule.EmailTokenPasswordReset)
	if err != nil {
		writeError(w, accountError(err))
		return
	}
	if err := s.sendEmailAction(r, body.Email, accountmodule.EmailTokenPasswordReset, token); err != nil {
		writeError(w, fail(503, "EMAIL_DELIVERY_FAILED", "重设邮件暂未发送，请稍后重试"))
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"status": "PASSWORD_RESET_REQUESTED"})
}

func (s *Server) resetPasswordWithEmail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.accountService().ResetPasswordWithEmailToken(r.Context(), body.Token, body.Password); err != nil {
		writeError(w, accountError(err))
		return
	}
	cookie(w, "", -1, s.cfg.SecureCookies)
	json.NewEncoder(w).Encode(map[string]any{"status": "PASSWORD_RESET", "sessionsRevoked": true})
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

func (s *Server) createRecoveryCode(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuth(r) {
		writeError(w, fail(429, "RATE_LIMITED", "尝试过于频繁，请稍后重试"))
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	c, err := r.Cookie("careerlab_session")
	if err != nil {
		writeError(w, fail(401, "UNAUTHENTICATED", "请先登录"))
		return
	}
	code, err := s.accountService().CreateRecoveryCode(r.Context(), c.Value, body.Password)
	if err != nil {
		writeError(w, accountError(err))
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"recoveryCode": code})
}

func (s *Server) recoverAccount(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuth(r) {
		writeError(w, fail(429, "RATE_LIMITED", "尝试过于频繁，请稍后重试"))
		return
	}
	var body accountmodule.Recovery
	if err := decode(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.accountService().Recover(r.Context(), body); err != nil {
		writeError(w, accountError(err))
		return
	}
	cookie(w, "", -1, s.cfg.SecureCookies)
	json.NewEncoder(w).Encode(map[string]any{"status": "PASSWORD_RESET", "sessionsRevoked": true})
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
