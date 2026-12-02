package modelcredential

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"careerlab/server/internal/modules/account"
)

const maxVersion int64 = 9007199254740991

func newAEAD(encoded string) cipher.AEAD {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil
	}
	block, err := aes.NewCipher(key)
	for n := range key {
		key[n] = 0
	}
	if err != nil {
		return nil
	}
	out, err := cipher.NewGCM(block)
	if err != nil {
		return nil
	}
	return out
}

func NewService(db *sql.DB, options Options) *Service {
	s := &Service{DB: db, providers: []Provider{
		{ID: "OPENAI", Label: "OpenAI", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-4o-mini"},
		{ID: "DEEPSEEK", Label: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", DefaultModel: "deepseek-chat"},
		{ID: "DASHSCOPE", Label: "阿里云百炼", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", DefaultModel: "qwen-plus"},
	}}
	valid := true
	for id, raw := range options.ProviderBaseURLs {
		found := false
		for n := range s.providers {
			if s.providers[n].ID != id {
				continue
			}
			found = true
			u, err := url.Parse(raw)
			if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
				valid = false
				continue
			}
			ip := net.ParseIP(u.Hostname())
			if u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
				valid = false
				continue
			}
			s.providers[n].BaseURL = strings.TrimRight(raw, "/")
		}
		if !found {
			valid = false
		}
	}
	if !valid {
		return s
	}
	s.aead = newAEAD(options.EncryptionKey)
	if s.aead != nil && options.PreviousEncryptionKey != "" && options.PreviousEncryptionKey != options.EncryptionKey {
		s.previous = newAEAD(options.PreviousEncryptionKey)
	}
	return s
}
func (s *Service) ready() error {
	if s.DB == nil || s.aead == nil {
		return fail(503, "MODEL_CONFIG_UNAVAILABLE", "模型密钥加密存储尚未配置")
	}
	return nil
}
func (s *Service) provider(id string) (Provider, bool) {
	for _, p := range s.providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}
func aad(owner, provider string, version int64) []byte {
	b, _ := json.Marshal([]any{"careerlab-model-credential-v1", owner, provider, version})
	return b
}
func (s *Service) decrypt(owner, provider string, version int64, nonce, ciphertext []byte) ([]byte, bool, error) {
	plain, err := s.aead.Open(nil, nonce, ciphertext, aad(owner, provider, version))
	if err == nil {
		return plain, false, nil
	}
	if s.previous != nil {
		plain, err = s.previous.Open(nil, nonce, ciphertext, aad(owner, provider, version))
		if err == nil {
			return plain, true, nil
		}
	}
	return nil, false, err
}
func (s *Service) encrypt(owner, provider string, version int64, plain []byte) ([]byte, []byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return nonce, s.aead.Seal(nil, nonce, plain, aad(owner, provider, version)), nil
}
func (s *Service) reencryptPrevious(owner, provider string, version int64, plain []byte, usedPrevious bool) ([]byte, []byte, bool, error) {
	if !usedPrevious {
		return nil, nil, false, nil
	}
	nonce, ciphertext, err := s.encrypt(owner, provider, version, plain)
	return nonce, ciphertext, err == nil, err
}
func (s *Service) begin(ctx context.Context, owner string, exclusive bool) (*sql.Tx, error) {
	if s.DB == nil {
		return nil, fail(503, "MODEL_CONFIG_UNAVAILABLE", "模型密钥存储暂不可用")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	if err = account.RequireActiveTx(ctx, tx, owner); err != nil {
		tx.Rollback()
		return nil, err
	}
	// Account shared lock plus the per-owner primary key serialize all writes.
	// The core's exclusive account-deletion barrier always precedes this row.
	if exclusive {
		_, err = tx.ExecContext(ctx, `INSERT INTO account_model_credentials(owner_id,updated_at) VALUES(?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE owner_id=VALUES(owner_id)`, owner)
		if err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return tx, nil
}
func (s *Service) publicRow(ctx context.Context, tx *sql.Tx, owner string) (PublicConfig, error) {
	out := PublicConfig{Providers: append([]Provider{}, s.providers...)}
	var at time.Time
	err := tx.QueryRowContext(ctx, `SELECT ciphertext IS NOT NULL,provider,model,key_hint,credential_version,updated_at FROM account_model_credentials WHERE owner_id=? FOR SHARE`, owner).Scan(&out.Configured, &out.Provider, &out.Model, &out.KeyHint, &out.Version, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.UpdatedAt = &at
	return out, nil
}
func (s *Service) Get(ctx context.Context, owner string) (PublicConfig, error) {
	if err := s.ready(); err != nil {
		return PublicConfig{}, err
	}
	tx, err := s.begin(ctx, owner, false)
	if err != nil {
		return PublicConfig{}, err
	}
	defer tx.Rollback()
	out, err := s.publicRow(ctx, tx, owner)
	if err != nil {
		return PublicConfig{}, err
	}
	return out, tx.Commit()
}
func (s *Service) Put(ctx context.Context, owner string, in PutInput) (PublicConfig, error) {
	if err := s.ready(); err != nil {
		return PublicConfig{}, err
	}
	if _, ok := s.provider(in.Provider); !ok {
		return PublicConfig{}, fail(400, "INVALID_MODEL_PROVIDER", "请选择支持的模型服务商")
	}
	if in.Model == "" || len(in.Model) > 128 || !utf8.ValidString(in.Model) || strings.TrimSpace(in.Model) != in.Model || strings.IndexFunc(in.Model, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return PublicConfig{}, fail(400, "INVALID_MODEL_NAME", "模型名称需要1至128字节且不可包含空白或控制字符")
	}
	if in.APIKey == "" || len(in.APIKey) > 8192 || !utf8.ValidString(in.APIKey) || strings.IndexFunc(in.APIKey, func(r rune) bool { return r > 126 || r < 33 }) >= 0 {
		return PublicConfig{}, fail(400, "INVALID_MODEL_KEY", "每次保存均需提供有效且非空的API密钥")
	}
	tx, err := s.begin(ctx, owner, true)
	if err != nil {
		return PublicConfig{}, err
	}
	defer tx.Rollback()
	var version int64
	if err = tx.QueryRowContext(ctx, `SELECT credential_version FROM account_model_credentials WHERE owner_id=? FOR UPDATE`, owner).Scan(&version); err != nil {
		return PublicConfig{}, err
	}
	if version >= maxVersion {
		return PublicConfig{}, fail(409, "MODEL_CREDENTIAL_VERSION_EXHAUSTED", "密钥版本已达上限")
	}
	version++
	nonce := make([]byte, s.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return PublicConfig{}, err
	}
	plain := []byte(in.APIKey)
	encrypted := s.aead.Seal(nil, nonce, plain, aad(owner, in.Provider, version))
	for n := range plain {
		plain[n] = 0
	}
	hint := "****"
	if len(in.APIKey) > 4 {
		hint = in.APIKey[len(in.APIKey)-4:]
	}
	_, err = tx.ExecContext(ctx, `UPDATE account_model_credentials SET provider=?,model=?,key_hint=?,credential_version=?,ciphertext=?,nonce=?,updated_at=UTC_TIMESTAMP(6) WHERE owner_id=?`, in.Provider, in.Model, hint, version, encrypted, nonce, owner)
	if err != nil {
		return PublicConfig{}, err
	}
	out, err := s.publicRow(ctx, tx, owner)
	if err != nil {
		return PublicConfig{}, err
	}
	return out, tx.Commit()
}
func (s *Service) Resolve(ctx context.Context, owner string, expected *int64) (Credential, error) {
	if err := s.ready(); err != nil {
		return Credential{}, err
	}
	tx, err := s.begin(ctx, owner, false)
	if err != nil {
		return Credential{}, err
	}
	defer tx.Rollback()
	var out Credential
	var encrypted, nonce []byte
	// Resolution may migrate old ciphertext in this transaction. Taking the
	// exclusive row lock up front avoids competing shared-lock upgrades during
	// simultaneous requests after a key rotation.
	err = tx.QueryRowContext(ctx, `SELECT provider,model,credential_version,ciphertext,nonce FROM account_model_credentials WHERE owner_id=? FOR UPDATE`, owner).Scan(&out.Provider, &out.Model, &out.Version, &encrypted, &nonce)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(encrypted) == 0) {
		return Credential{}, fail(503, "MODEL_KEY_REQUIRED", "请先配置自己的模型API密钥")
	}
	if err != nil {
		return Credential{}, err
	}
	if expected != nil && *expected != out.Version {
		return Credential{}, fail(409, "MODEL_CREDENTIAL_CHANGED", "模型密钥已变更，请重新发起请求")
	}
	p, ok := s.provider(out.Provider)
	if !ok || len(nonce) != s.aead.NonceSize() {
		return Credential{}, fail(503, "MODEL_CREDENTIAL_UNAVAILABLE", "模型密钥不可用，请重新配置")
	}
	plain, usedPrevious, err := s.decrypt(owner, out.Provider, out.Version, nonce, encrypted)
	if err != nil {
		return Credential{}, fail(503, "MODEL_CREDENTIAL_UNAVAILABLE", "模型密钥不可用，请重新配置")
	}
	out.BaseURL = p.BaseURL
	out.APIKey = string(plain)
	rotatedNonce, rotatedCiphertext, rotated, err := s.reencryptPrevious(owner, out.Provider, out.Version, plain, usedPrevious)
	for n := range plain {
		plain[n] = 0
	}
	if err != nil {
		return Credential{}, err
	}
	if rotated {
		// Keep the credential version stable so an in-flight request is not
		// invalidated solely by rotation. Upgrade this row atomically.
		if _, err = tx.ExecContext(ctx, `UPDATE account_model_credentials SET ciphertext=?,nonce=?,updated_at=UTC_TIMESTAMP(6) WHERE owner_id=? AND credential_version=?`, rotatedCiphertext, rotatedNonce, owner, out.Version); err != nil {
			return Credential{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Credential{}, err
	}
	return out, nil
}
func (s *Service) Delete(ctx context.Context, owner string) (PublicConfig, error) {
	// Removal is still available when the encryption master key is absent.
	tx, err := s.begin(ctx, owner, true)
	if err != nil {
		return PublicConfig{}, err
	}
	defer tx.Rollback()
	if err = DeleteAccountTx(ctx, tx, owner); err != nil {
		return PublicConfig{}, err
	}
	out, err := s.publicRow(ctx, tx, owner)
	if err != nil {
		return PublicConfig{}, err
	}
	return out, tx.Commit()
}

// DeleteAccountTx is called inside the same transaction that revokes sessions.
// The owner/version tombstone prevents old credential versions being reused.
func DeleteAccountTx(ctx context.Context, tx *sql.Tx, owner string) error {
	_, err := tx.ExecContext(ctx, `UPDATE account_model_credentials SET provider='',model='',key_hint='',credential_version=CASE WHEN credential_version<? THEN credential_version+1 ELSE credential_version END,ciphertext=NULL,nonce=NULL,updated_at=UTC_TIMESTAMP(6) WHERE owner_id=?`, maxVersion, owner)
	return err
}
