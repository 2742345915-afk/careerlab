// Package knowledge owns authorized public knowledge versions and import/review/index state.
// It never reads private resumes or treats document text as executable instructions.
package knowledge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                    { return e.Code + ": " + e.Message }
func fail(status int, code, message string) error { return &Error{status, code, message} }
func ID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b)
}
func Hash(body string) string { b := sha256.Sum256([]byte(body)); return hex.EncodeToString(b[:]) }

type Authorize func(context.Context, string, string) error
type Audit func(context.Context, *sql.Tx, string, string, string, map[string]any) error
type Service struct {
	DB        *sql.DB
	Authorize Authorize
	Audit     Audit
}

func New(db *sql.DB, authorize Authorize, audit Audit) *Service {
	return &Service{db, authorize, audit}
}

type Source struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	RightsHolder    string     `json:"rightsHolder"`
	LicenseEvidence string     `json:"licenseEvidence"`
	Contact         string     `json:"contact"`
	SourceURL       string     `json:"sourceUrl"`
	AllowStorage    bool       `json:"allowStorage"`
	AllowModel      bool       `json:"allowModel"`
	AllowDisplay    bool       `json:"allowDisplay"`
	AllowSummary    bool       `json:"allowSummary"`
	ValidFrom       *time.Time `json:"validFrom"`
	ValidUntil      *time.Time `json:"validUntil"`
	State           string     `json:"state"`
	Version         int        `json:"version"`
}
type SourceInput struct {
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	RightsHolder    string     `json:"rightsHolder"`
	LicenseEvidence string     `json:"licenseEvidence"`
	Contact         string     `json:"contact"`
	SourceURL       string     `json:"sourceUrl"`
	AllowStorage    bool       `json:"allowStorage"`
	AllowModel      bool       `json:"allowModel"`
	AllowDisplay    bool       `json:"allowDisplay"`
	AllowSummary    bool       `json:"allowSummary"`
	ValidFrom       *time.Time `json:"validFrom"`
	ValidUntil      *time.Time `json:"validUntil"`
}
type RowInput struct {
	SourceID          string   `json:"sourceId"`
	ContentType       string   `json:"contentType"`
	Title             string   `json:"title"`
	Body              string   `json:"body"`
	RightsStatement   string   `json:"rightsStatement"`
	OriginalURL       string   `json:"originalUrl"`
	AllowModel        *bool    `json:"allowModel"`
	AllowDisplay      *bool    `json:"allowDisplay"`
	JobDirection      string   `json:"jobDirection"`
	ReportedRound     string   `json:"reportedRound"`
	ReportedAt        string   `json:"reportedAt"`
	ApplicableVersion string   `json:"applicableVersion"`
	Discussion        string   `json:"discussion"`
	Tags              []string `json:"tags"`
}
type ImportRow struct {
	Number       int       `json:"rowNumber"`
	Status       string    `json:"status"`
	ErrorCode    string    `json:"errorCode,omitempty"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	Input        *RowInput `json:"input,omitempty"`
	Hash         string    `json:"contentHash,omitempty"`
	DocumentID   string    `json:"documentId,omitempty"`
	VersionID    string    `json:"versionId,omitempty"`
}
type Import struct {
	ID     string      `json:"id"`
	Format string      `json:"format"`
	State  string      `json:"state"`
	Rows   []ImportRow `json:"rows"`
}
type Version struct {
	ID         string `json:"id"`
	DocumentID string `json:"documentId"`
	Version    int    `json:"version"`
	Revision   int    `json:"revision"`
	RowInput
	ReviewStatus   string   `json:"reviewStatus"`
	IndexStatus    string   `json:"indexStatus"`
	ReviewNote     string   `json:"reviewNote"`
	Hash           string   `json:"contentHash"`
	CurrentVersion int      `json:"currentVersion"`
	DocumentState  string   `json:"documentState"`
	Warnings       []string `json:"warnings"`
}

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
var phonePattern = regexp.MustCompile(`\b1[3-9][0-9]{9}\b`)

func PrivacyWarnings(body string) []string {
	warnings := []string{}
	for _, email := range emailPattern.FindAllString(body, -1) {
		domain := strings.ToLower(strings.SplitN(email, "@", 2)[1])
		if domain != "example.com" && !strings.HasSuffix(domain, ".test") && !strings.HasSuffix(domain, ".invalid") {
			warnings = append(warnings, "POSSIBLE_PERSONAL_EMAIL")
			break
		}
	}
	if phonePattern.MatchString(body) {
		warnings = append(warnings, "POSSIBLE_PERSONAL_PHONE")
	}
	return warnings
}

func allowed(v string, values ...string) bool {
	for _, x := range values {
		if v == x {
			return true
		}
	}
	return false
}
func validURL(value string) bool {
	if value == "" {
		return true
	}
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}
func validSource(in SourceInput) error {
	if strings.TrimSpace(in.Name) == "" || len([]rune(in.Name)) > 200 || !allowed(in.Kind, "ORIGINAL", "AUTHOR_SUBMISSION", "LICENSED_DATASET", "CONNECTOR") || strings.TrimSpace(in.RightsHolder) == "" || len([]rune(in.RightsHolder)) > 200 || strings.TrimSpace(in.LicenseEvidence) == "" || len([]rune(in.LicenseEvidence)) > 8000 || strings.TrimSpace(in.Contact) == "" || len([]rune(in.Contact)) > 254 || !validURL(in.SourceURL) || len(in.SourceURL) > 2048 {
		return fail(400, "INVALID_SOURCE", "需提供有效来源、权利人、许可依据、撤回联系人和用途；链接只保存不抓取")
	}
	if !in.AllowStorage && (in.AllowDisplay || in.AllowModel || in.AllowSummary) {
		return fail(400, "INVALID_PERMISSION", "未获存储许可时不能启用派生用途")
	}
	if in.ValidFrom != nil && in.ValidUntil != nil && !in.ValidUntil.After(*in.ValidFrom) {
		return fail(400, "INVALID_PERMISSION_DATES", "许可结束时间需晚于开始时间")
	}
	return nil
}
func validateRow(in RowInput) error {
	if in.SourceID == "" || strings.TrimSpace(in.Title) == "" || len([]rune(in.Title)) > 300 || strings.TrimSpace(in.Body) == "" || len([]rune(in.Body)) > 50000 || strings.TrimSpace(in.RightsStatement) == "" || len([]rune(in.RightsStatement)) > 8000 || strings.TrimSpace(in.JobDirection) == "" || len([]rune(in.JobDirection)) > 200 || in.AllowModel == nil || in.AllowDisplay == nil || !allowed(in.ContentType, "EXPERIENCE", "TECHNICAL") || !validURL(in.OriginalURL) || len(in.OriginalURL) > 2048 || len([]rune(in.ReportedRound)) > 100 || len([]rune(in.ReportedAt)) > 100 || len([]rune(in.ApplicableVersion)) > 200 || len([]rune(in.Discussion)) > 8000 || len(in.Tags) > 30 {
		return fail(400, "INVALID_ROW", "缺少必要字段、类型无效或超过限制；正文须为1至50000字符，未知时间可留空")
	}
	for _, tag := range in.Tags {
		if len([]rune(tag)) > 80 {
			return fail(400, "INVALID_TAG", "单个标签最多80字符")
		}
	}
	return nil
}
func sourceValid(s Source, now time.Time) bool {
	return s.State == "ACTIVE" && s.AllowStorage && (s.ValidFrom == nil || !now.Before(*s.ValidFrom)) && (s.ValidUntil == nil || now.Before(*s.ValidUntil))
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadSource(ctx context.Context, q queryer, id string, lock bool) (Source, error) {
	var s Source
	var from, until sql.NullTime
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	err := q.QueryRowContext(ctx, `SELECT id,name,kind,rights_holder,license_evidence,contact,source_url,allow_storage,allow_model,allow_display,allow_summary,valid_from,valid_until,state,version FROM knowledge_sources WHERE id=?`+suffix, id).Scan(&s.ID, &s.Name, &s.Kind, &s.RightsHolder, &s.LicenseEvidence, &s.Contact, &s.SourceURL, &s.AllowStorage, &s.AllowModel, &s.AllowDisplay, &s.AllowSummary, &from, &until, &s.State, &s.Version)
	if err == sql.ErrNoRows {
		return s, fail(404, "SOURCE_NOT_FOUND", "来源不存在")
	}
	if from.Valid {
		s.ValidFrom = &from.Time
	}
	if until.Valid {
		s.ValidUntil = &until.Time
	}
	return s, err
}
