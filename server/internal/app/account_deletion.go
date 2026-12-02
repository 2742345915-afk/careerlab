package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	if !s.allowAuth(r) {
		writeError(w, fail(429, "RATE_LIMITED", "尝试过于频繁，请稍后重试"))
		return
	}
	var input struct{ Password, Confirmation string }
	if err := decode(w, r, &input); err != nil {
		writeError(w, err)
		return
	}
	if input.Confirmation != "DELETE" {
		writeError(w, fail(400, "DELETION_CONFIRMATION_REQUIRED", "请明确输入DELETE确认永久删除账号及私人内容"))
		return
	}
	c, err := r.Cookie("careerlab_session")
	if err != nil {
		writeError(w, fail(401, "UNAUTHENTICATED", "请先登录"))
		return
	}
	proof, err := s.accountService().ConfirmPassword(r.Context(), c.Value, input.Password)
	if err != nil {
		writeError(w, accountError(err))
		return
	}
	at := time.Now().UTC()
	err = s.update(r.Context(), func(d *Data) error {
		current, err := s.user(r, d)
		if err != nil {
			return err
		}
		if current.ID != proof.ID || !constantEqual(current.Hash, proof.Hash) || current.Salt != proof.Salt {
			return fail(401, "INVALID_CREDENTIALS", "账号已变更，请重新验证密码")
		}
		deleteAccountData(d, current.ID, at)
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	cookie(w, "", -1, s.cfg.SecureCookies)
	json.NewEncoder(w).Encode(map[string]any{"status": "DELETED", "deletedAt": at, "accessRevoked": true, "onlineTextCleared": true})
}

func deleteAccountData(d *Data, owner string, at time.Time) {
	credential := d.Users[owner]
	credential.Deleted = true
	credential.DeletedAt = &at
	credential.Email = owner + "@deleted.invalid"
	credential.Name = "已删除账号"
	credential.Hash = ""
	credential.Salt = ""
	d.Users[owner] = credential
	delete(d.RecoveryCodes, owner)
	for key := range d.EmailTokens {
		if strings.HasPrefix(key, owner+"\x00") {
			delete(d.EmailTokens, key)
		}
	}
	for key := range d.EmailTokens {
		if strings.HasPrefix(key, owner+"\x00") {
			delete(d.EmailTokens, key)
		}
	}
	for key, session := range d.Sessions {
		if session.UserID == owner {
			delete(d.Sessions, key)
		}
	}
	for _, source := range d.Resumes {
		if source.OwnerID != owner {
			continue
		}
		source.Deleted = true
		source.Consent = false
		source.Status = "DELETED"
		source.Name = ""
		source.Text = ""
		source.Claims = []Claim{}
		source.Analysis = nil
	}
	for _, job := range d.Jobs {
		if job.OwnerID != owner {
			continue
		}
		job.Deleted = true
		job.Title = ""
		job.Company = ""
		job.JD = ""
		job.SourceURL = ""
		job.Analysis = nil
		job.Deadline = nil
		job.Requirements = []JobRequirement{}
		job.Status = "DELETED"
		job.StateVersion++
	}
	for _, interview := range d.Interviews {
		if interview.OwnerID == owner && !interview.Deleted {
			deleteInterview(d, interview, at)
		}
	}
	for key, task := range d.Tasks {
		if task.OwnerID == owner {
			delete(d.Tasks, key)
		}
	}
}
