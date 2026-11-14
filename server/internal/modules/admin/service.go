// Package admin owns explicit management grants and content-free operator audit.
// Management permissions never grant access to private resumes or hidden tests.
package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"careerlab/server/internal/modules/account"
	"careerlab/server/internal/modules/knowledge"
)

const SourceWrite = "source.write"
const KnowledgeRead = "knowledge.read"
const KnowledgeImport = "knowledge.import"
const KnowledgeReview = "knowledge.review"
const KnowledgePublish = "knowledge.publish"
const AuditRead = "audit.read"
const GrantWrite = "grant.write"
const CatalogWrite = "catalog.write"
const CatalogPublish = "catalog.publish"

var Capabilities = []string{SourceWrite, KnowledgeRead, KnowledgeImport, KnowledgeReview, KnowledgePublish, AuditRead, GrantWrite, CatalogWrite, CatalogPublish}

type Service struct{ DB *sql.DB }

func (s *Service) Require(ctx context.Context, actor, capability string) error {
	var found int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_grants WHERE user_id=? AND capability=?`, actor, capability).Scan(&found)
	if err != nil {
		return err
	}
	if found != 1 {
		return &knowledge.Error{Status: 403, Code: "CAPABILITY_DENIED", Message: "当前账号没有此后台操作权限"}
	}
	return nil
}
func Audit(ctx context.Context, tx *sql.Tx, actor, action, target string, metadata map[string]any) error {
	body, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO admin_audit(id,actor_id,action,target_id,metadata) VALUES(?,?,?,?,?)`, knowledge.ID("audit"), actor, action, target, body)
	return err
}

// Bootstrap is an operator-only startup setting, not an HTTP self-grant.
// It only grants an existing account explicitly named by the local operator.
// It does not create users, confirm email ownership, or read private content.
func Bootstrap(ctx context.Context, db *sql.DB, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var actor string
	err = tx.QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(&actor)
	if err == sql.ErrNoRows {
		return &knowledge.Error{Status: 409, Code: "BOOTSTRAP_ACCOUNT_MISSING", Message: "后台初始化账号尚未注册；注册后再设置BOOTSTRAP_ADMIN_EMAIL并重启"}
	}
	if err != nil {
		return err
	}
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return err
	}
	changed := 0
	for _, cap := range Capabilities {
		result, e := tx.ExecContext(ctx, `INSERT IGNORE INTO admin_grants(user_id,capability,granted_by) VALUES(?,?,?)`, actor, cap, actor)
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return e
		}
		changed += int(n)
	}
	if changed > 0 {
		if err = Audit(ctx, tx, actor, "admin.bootstrap", actor, map[string]any{"capabilities": changed}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Service) Grant(ctx context.Context, actor, target, capability string, allow bool) error {
	valid := false
	for _, cap := range Capabilities {
		if cap == capability {
			valid = true
		}
	}
	if !valid {
		return &knowledge.Error{Status: 400, Code: "INVALID_CAPABILITY", Message: "权限能力无效"}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return err
	}
	if err = account.RequireActiveTx(ctx, tx, target); err != nil {
		return err
	}
	var user string
	if err = tx.QueryRowContext(ctx, `SELECT id FROM account_users WHERE id=?`, target).Scan(&user); err == sql.ErrNoRows {
		return &knowledge.Error{Status: 404, Code: "ACCOUNT_NOT_FOUND", Message: "目标账号不存在"}
	}
	if err != nil {
		return err
	}
	if allow {
		_, err = tx.ExecContext(ctx, `INSERT IGNORE INTO admin_grants(user_id,capability,granted_by) VALUES(?,?,?)`, target, capability, actor)
	} else {
		if target == actor && capability == GrantWrite {
			return &knowledge.Error{Status: 409, Code: "CANNOT_REVOKE_SELF_GRANT", Message: "请由另一有权限管理员撤销此权限"}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM admin_grants WHERE user_id=? AND capability=?`, target, capability)
	}
	if err != nil {
		return err
	}
	if err = Audit(ctx, tx, actor, "admin.grant_changed", target, map[string]any{"capability": capability, "allow": allow}); err != nil {
		return err
	}
	return tx.Commit()
}
