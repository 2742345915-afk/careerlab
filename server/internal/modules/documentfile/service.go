package documentfile

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"careerlab/server/internal/modules/account"
)

func validateFile(in UploadInput) (string, string, []byte, error) {
	name := strings.TrimSpace(in.Filename)
	if len(in.RequestID) < 8 || len(in.RequestID) > 128 || strings.TrimSpace(in.RequestID) != in.RequestID {
		return "", "", nil, fail(400, "INVALID_REQUEST_ID", "需要8至128字符的请求标识")
	}
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 180 || strings.ContainsAny(name, "/\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", "", nil, fail(400, "INVALID_FILENAME", "文件名不可包含路径或控制字符，最多180字符")
	}
	ext := strings.ToLower(path.Ext(name))
	media := map[string]string{".txt": "text/plain", ".md": "text/markdown", ".pdf": "application/pdf"}[ext]
	if media == "" {
		return "", "", nil, fail(400, "UNSUPPORTED_FILE_TYPE", "仅支持TXT、MD和PDF原文件")
	}
	if len(in.Base64) > base64.StdEncoding.EncodedLen(MaxFileBytes) {
		return "", "", nil, fail(413, "FILE_TOO_LARGE", "原文件最多10 MiB")
	}
	body, err := base64.StdEncoding.Strict().DecodeString(in.Base64)
	if err != nil || base64.StdEncoding.EncodeToString(body) != in.Base64 {
		return "", "", nil, fail(400, "INVALID_FILE_ENCODING", "需要标准base64文件内容")
	}
	if len(body) == 0 || len(body) > MaxFileBytes {
		return "", "", nil, fail(413, "INVALID_FILE_SIZE", "原文件不能为空或超过10 MiB")
	}
	if ext == ".pdf" {
		if !bytes.HasPrefix(body, []byte("%PDF-")) {
			return "", "", nil, fail(400, "FILE_TYPE_MISMATCH", "PDF原文件头无效；存储不会代替解析校验")
		}
	} else if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 || bytes.IndexFunc(body, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) >= 0 {
		return "", "", nil, fail(400, "FILE_TYPE_MISMATCH", "TXT/MD原文件需要有效UTF-8文本")
	}
	h := hash(body)
	if in.SHA256 != "" && in.SHA256 != h {
		return "", "", nil, fail(400, "FILE_HASH_MISMATCH", "原文件SHA256不匹配")
	}
	return name, media, body, nil
}

func hash(body []byte) string { v := sha256.Sum256(body); return hex.EncodeToString(v[:]) }

// begin orders locks consistently with source/account deletion: core shared,
// account shared, then the concrete source row. Deleted accounts never replay.
func (s *Service) begin(ctx context.Context, owner, source string) (*sql.Tx, string, error) {
	if s.DB == nil {
		return nil, "", fail(503, "FILE_STORE_UNAVAILABLE", "原文件存储暂不可用")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, "", err
	}
	failed := func(e error) (*sql.Tx, string, error) { tx.Rollback(); return nil, "", e }
	if err = account.RequireActiveTx(ctx, tx, owner); err != nil {
		return failed(err)
	}
	var deleted bool
	var textHash string
	err = tx.QueryRowContext(ctx, `SELECT deleted,JSON_UNQUOTE(JSON_EXTRACT(payload,'$.hash')) FROM resume_versions WHERE id=? AND owner_id=? FOR SHARE`, source, owner).Scan(&deleted, &textHash)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && deleted) {
		return failed(fail(404, "NOT_FOUND", "资料不存在或无权访问"))
	}
	if err != nil {
		return failed(err)
	}
	if len(textHash) != 64 {
		return failed(fail(409, "SOURCE_VERSION_INVALID", "资料版本摘要不完整"))
	}
	return tx, textHash, nil
}

func (s *Service) Put(ctx context.Context, owner, source string, in UploadInput) (Metadata, bool, error) {
	var empty Metadata
	name, media, content, err := validateFile(in)
	if err != nil {
		return empty, false, err
	}
	tx, textHash, err := s.begin(ctx, owner, source)
	if err != nil {
		return empty, false, err
	}
	defer tx.Rollback()
	// A separate owner mutex avoids upgrading account's shared deletion lock.
	if _, err = tx.ExecContext(ctx, `INSERT INTO document_file_owners(owner_id) VALUES(?) ON DUPLICATE KEY UPDATE owner_id=VALUES(owner_id)`, owner); err != nil {
		return empty, false, err
	}
	h := hash(content)
	requestHash := hash([]byte(source + "\x00" + name + "\x00" + h + "\x00" + textHash))
	var storedRequest sql.NullString
	var storedHash string
	var deleted sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT request_id,request_hash,deleted_at FROM document_files WHERE resume_version_id=? AND owner_id=? FOR UPDATE`, source, owner).Scan(&storedRequest, &storedHash, &deleted)
	if err == nil {
		if deleted.Valid {
			return empty, false, fail(409, "FILE_VERSION_DELETED", "本版本原文件已删除；请建立新资料版本")
		}
		if !storedRequest.Valid || storedRequest.String != in.RequestID || storedHash != requestHash {
			return empty, false, fail(409, "IMMUTABLE_FILE", "本资料版本已有不可变原文件；请建立新版本")
		}
		m, _, e := load(ctx, tx, owner, source, false)
		if e != nil {
			return empty, false, e
		}
		if e = tx.Commit(); e != nil {
			return empty, false, e
		}
		return m, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return empty, false, err
	}
	var reused int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM document_files WHERE owner_id=? AND request_id=?`, owner, in.RequestID).Scan(&reused); err != nil {
		return empty, false, err
	}
	if reused != 0 {
		return empty, false, fail(409, "IDEMPOTENCY_CONFLICT", "同一请求标识不能用于另一份资料")
	}
	var used int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(byte_size),0) FROM document_files WHERE owner_id=? AND deleted_at IS NULL`, owner).Scan(&used); err != nil {
		return empty, false, err
	}
	if used+int64(len(content)) > MaxOwnerBytes {
		return empty, false, fail(413, "FILE_STORAGE_LIMIT", "本账号原文件合计最多100 MiB，请先删除不再保留的原文件")
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return empty, false, err
	}
	m := Metadata{ID: "file_" + hex.EncodeToString(random[:]), ResumeVersionID: source, Filename: name, MediaType: media, SHA256: h, ResumeTextHash: textHash, Bytes: len(content), Status: "STORED", CreatedAt: time.Now().UTC()}
	_, err = tx.ExecContext(ctx, `INSERT INTO document_files(id,owner_id,resume_version_id,request_id,request_hash,filename,media_type,sha256,resume_text_hash,byte_size,content,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, m.ID, owner, source, in.RequestID, requestHash, name, media, h, textHash, len(content), content, m.CreatedAt)
	if err != nil {
		return empty, false, err
	}
	if err = tx.Commit(); err != nil {
		return empty, false, err
	}
	return m, false, nil
}

func load(ctx context.Context, tx *sql.Tx, owner, source string, withContent bool) (Metadata, []byte, error) {
	var m Metadata
	var body []byte
	columns := `id,resume_version_id,filename,media_type,sha256,resume_text_hash,byte_size,created_at`
	args := []any{&m.ID, &m.ResumeVersionID, &m.Filename, &m.MediaType, &m.SHA256, &m.ResumeTextHash, &m.Bytes, &m.CreatedAt}
	if withContent {
		columns += `,content`
		args = append(args, &body)
	}
	err := tx.QueryRowContext(ctx, `SELECT `+columns+` FROM document_files WHERE resume_version_id=? AND owner_id=? AND deleted_at IS NULL FOR SHARE`, source, owner).Scan(args...)
	if errors.Is(err, sql.ErrNoRows) {
		return m, nil, fail(404, "NOT_FOUND", "原文件不存在或无权访问")
	}
	if err != nil {
		return m, nil, err
	}
	if withContent && (len(body) != m.Bytes || hash(body) != m.SHA256) {
		return Metadata{}, nil, fail(503, "FILE_INTEGRITY_FAILURE", "原文件完整性校验失败，请保留文本并联系维护者")
	}
	m.Status = "STORED"
	return m, body, nil
}

func (s *Service) read(ctx context.Context, owner, source string, content bool) (Metadata, []byte, error) {
	tx, _, err := s.begin(ctx, owner, source)
	if err != nil {
		return Metadata{}, nil, err
	}
	defer tx.Rollback()
	m, body, err := load(ctx, tx, owner, source, content)
	if err != nil {
		return Metadata{}, nil, err
	}
	if err = tx.Commit(); err != nil {
		return Metadata{}, nil, err
	}
	return m, body, nil
}

func (s *Service) Get(ctx context.Context, owner, source string) (Metadata, error) {
	m, _, err := s.read(ctx, owner, source, false)
	return m, err
}
func (s *Service) Open(ctx context.Context, owner, source string) (Metadata, []byte, error) {
	return s.read(ctx, owner, source, true)
}

const erase = `UPDATE document_files SET content=NULL,filename='',media_type='',sha256='',resume_text_hash='',byte_size=0,request_id=NULL,request_hash='',deleted_at=COALESCE(deleted_at,UTC_TIMESTAMP(6)) WHERE `

// DeleteSourceTx runs inside the exact source-deletion transaction, after the
// core exclusive lock. The content-free tombstone prevents late resurrection.
func DeleteSourceTx(ctx context.Context, tx *sql.Tx, owner, source string) error {
	_, err := tx.ExecContext(ctx, erase+`owner_id=? AND resume_version_id=?`, owner, source)
	return err
}
func DeleteAccountTx(ctx context.Context, tx *sql.Tx, owner string) error {
	if _, err := tx.ExecContext(ctx, erase+`owner_id=?`, owner); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM document_file_owners WHERE owner_id=?`, owner)
	return err
}
func (s *Service) Delete(ctx context.Context, owner, source string) error {
	tx, _, err := s.begin(ctx, owner, source)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO document_file_owners(owner_id) VALUES(?) ON DUPLICATE KEY UPDATE owner_id=VALUES(owner_id)`, owner); err != nil {
		return err
	}
	var id string
	if err = tx.QueryRowContext(ctx, `SELECT id FROM document_files WHERE resume_version_id=? AND owner_id=? FOR UPDATE`, source, owner).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return fail(404, "NOT_FOUND", "原文件不存在或无权访问")
	} else if err != nil {
		return err
	}
	if err = DeleteSourceTx(ctx, tx, owner, source); err != nil {
		return err
	}
	return tx.Commit()
}
