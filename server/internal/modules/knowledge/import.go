package knowledge

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"careerlab/server/internal/modules/account"
)

const maxImportBytes = 10 << 20
const maxImportRows = 2000

// ParseImport never executes content or fills missing author claims. All lines
// retain their physical row number; malformed lines remain reviewable results.
func ParseImport(format, content string) ([]ImportRow, error) {
	if len(content) > maxImportBytes {
		return nil, fail(413, "FILE_TOO_LARGE", "导入最多10MiB")
	}
	format = strings.ToUpper(format)
	rows := []ImportRow{}
	add := func(number int, in *RowInput, err error) {
		row := ImportRow{Number: number, Status: "VALID", Input: in}
		if err != nil {
			row.Status = "INVALID"
			row.ErrorCode = "INVALID_ROW"
			row.ErrorMessage = err.Error()
			row.Input = nil
		} else if err = validateRow(*in); err != nil {
			row.Status = "INVALID"
			row.ErrorCode = "INVALID_ROW"
			row.ErrorMessage = err.Error()
		} else {
			row.Hash = Hash(in.Body)
		}
		if len(row.ErrorMessage) > 500 {
			row.ErrorMessage = row.ErrorMessage[:500]
		}
		rows = append(rows, row)
	}
	switch format {
	case "JSONL":
		scan := bufio.NewScanner(strings.NewReader(content))
		scan.Buffer(make([]byte, 4096), maxImportBytes+1)
		number := 0
		for scan.Scan() {
			number++
			line := strings.TrimSpace(scan.Text())
			if line == "" {
				continue
			}
			var in RowInput
			d := json.NewDecoder(strings.NewReader(line))
			d.DisallowUnknownFields()
			err := d.Decode(&in)
			if err == nil {
				if d.Decode(new(any)) != io.EOF {
					err = errors.New("该行包含多余JSON内容")
				}
			}
			add(number, &in, err)
			if len(rows) > maxImportRows {
				return nil, fail(413, "TOO_MANY_ROWS", "一次导入最多2000行，请拆分文件")
			}
		}
		if err := scan.Err(); err != nil {
			return nil, fail(400, "INVALID_IMPORT", "JSONL读取失败")
		}
	case "CSV":
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(content, "\ufeff")))
		r.FieldsPerRecord = -1
		r.ReuseRecord = false
		header, err := r.Read()
		if err != nil {
			return nil, fail(400, "INVALID_CSV", "CSV需包含字段名首行")
		}
		allowedFields := map[string]bool{}
		for _, key := range []string{"sourceId", "contentType", "title", "body", "rightsStatement", "originalUrl", "allowModel", "allowDisplay", "jobDirection", "reportedRound", "reportedAt", "applicableVersion", "discussion", "tags"} {
			allowedFields[key] = true
		}
		seen := map[string]bool{}
		for _, key := range header {
			if !allowedFields[key] || seen[key] {
				return nil, fail(400, "INVALID_CSV_HEADER", "CSV字段名未知或重复")
			}
			seen[key] = true
		}
		for number := 2; ; number++ {
			record, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				add(number, nil, errors.New("CSV引号或列格式无效"))
				continue
			}
			if len(record) != len(header) {
				add(number, nil, errors.New("CSV列数与表头不一致"))
				continue
			}
			values := map[string]any{}
			var parseErr error
			for i, key := range header {
				value := record[i]
				switch key {
				case "allowModel", "allowDisplay":
					v, e := strconv.ParseBool(value)
					if e != nil {
						parseErr = errors.New("用途字段需为true或false")
					}
					values[key] = v
				case "tags":
					tags := []string{}
					if strings.TrimSpace(value) != "" {
						tags = strings.Split(value, "|")
					}
					values[key] = tags
				default:
					values[key] = value
				}
			}
			b, _ := json.Marshal(values)
			var in RowInput
			if err = json.Unmarshal(b, &in); err != nil {
				parseErr = err
			}
			add(number, &in, parseErr)
			if len(rows) > maxImportRows {
				return nil, fail(413, "TOO_MANY_ROWS", "一次导入最多2000行，请拆分文件")
			}
		}
	default:
		return nil, fail(400, "INVALID_FORMAT", "仅支持JSONL和CSV导入")
	}
	if len(rows) == 0 {
		return nil, fail(400, "EMPTY_IMPORT", "没有可预检的内容")
	}
	return rows, nil
}

func (s *Service) Preflight(ctx context.Context, actor, format, content string) (Import, error) {
	rows, err := ParseImport(format, content)
	if err != nil {
		return Import{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Import{}, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return Import{}, err
	}
	result := Import{ID: ID("import"), Format: strings.ToUpper(format), State: "PREFLIGHT", Rows: rows}
	if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_imports(id,created_by,format) VALUES(?,?,?)`, result.ID, actor, result.Format); err != nil {
		return result, err
	}
	seen := map[string]bool{}
	for i := range result.Rows {
		row := &result.Rows[i]
		if row.Status == "VALID" {
			if e := s.sourcePermission(ctx, tx, *row.Input, false); e != nil {
				row.Status = "INVALID"
				row.ErrorCode = "SOURCE_PERMISSION"
				row.ErrorMessage = e.Error()
			} else {
				key := row.Input.SourceID + ":" + row.Hash
				var count int
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id WHERE d.source_id=? AND v.content_hash=?`, row.Input.SourceID, row.Hash).Scan(&count); err != nil {
					return result, err
				}
				if seen[key] || count > 0 {
					row.Status = "DUPLICATE"
					row.ErrorCode = "DUPLICATE_CONTENT"
					row.ErrorMessage = "相同来源和正文已存在或在本批次重复；疑同源需人工处理"
				}
				seen[key] = true
			}
		}
		data, err := json.Marshal(row.Input)
		if err != nil {
			return result, err
		}
		if row.Input == nil {
			data = []byte("null")
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_import_rows(import_id,row_no,status,error_code,error_message,input_data,content_hash) VALUES(?,?,?,?,?,?,?)`, result.ID, row.Number, row.Status, row.ErrorCode, row.ErrorMessage, data, row.Hash); err != nil {
			return result, err
		}
	}
	if err = s.Audit(ctx, tx, actor, "import.preflight", result.ID, map[string]any{"count": len(rows), "format": result.Format}); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Service) GetImport(ctx context.Context, id string) (Import, error) {
	var result Import
	err := s.DB.QueryRowContext(ctx, `SELECT id,format,state FROM knowledge_imports WHERE id=?`, id).Scan(&result.ID, &result.Format, &result.State)
	if err == sql.ErrNoRows {
		return result, fail(404, "IMPORT_NOT_FOUND", "导入记录不存在")
	}
	if err != nil {
		return result, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT row_no,status,error_code,error_message,input_data,content_hash,COALESCE(document_id,''),COALESCE(version_id,'') FROM knowledge_import_rows WHERE import_id=? ORDER BY row_no`, id)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	result.Rows = []ImportRow{}
	for rows.Next() {
		var row ImportRow
		var data []byte
		if err = rows.Scan(&row.Number, &row.Status, &row.ErrorCode, &row.ErrorMessage, &data, &row.Hash, &row.DocumentID, &row.VersionID); err != nil {
			return result, err
		}
		if len(data) > 0 && !bytes.Equal(data, []byte("null")) {
			var input RowInput
			if err = json.Unmarshal(data, &input); err != nil {
				return result, err
			}
			row.Input = &input
		}
		result.Rows = append(result.Rows, row)
	}
	return result, rows.Err()
}

func (s *Service) AcceptImport(ctx context.Context, actor, id string, numbers []int) (Import, error) {
	if len(numbers) == 0 || len(numbers) > maxImportRows {
		return Import{}, fail(400, "SELECT_ROWS", "明确选择1至2000条有效行")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Import{}, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return Import{}, err
	}
	var state string
	if err = tx.QueryRowContext(ctx, `SELECT state FROM knowledge_imports WHERE id=? FOR UPDATE`, id).Scan(&state); err == sql.ErrNoRows {
		return Import{}, fail(404, "IMPORT_NOT_FOUND", "导入记录不存在")
	}
	if err != nil {
		return Import{}, err
	}
	seen := map[int]bool{}
	for _, number := range numbers {
		if seen[number] {
			continue
		}
		seen[number] = true
		var status string
		var data []byte
		if err = tx.QueryRowContext(ctx, `SELECT status,input_data FROM knowledge_import_rows WHERE import_id=? AND row_no=? FOR UPDATE`, id, number).Scan(&status, &data); err == sql.ErrNoRows {
			return Import{}, fail(400, "ROW_NOT_FOUND", fmt.Sprintf("第%d行不存在", number))
		}
		if err != nil {
			return Import{}, err
		}
		if status == "IMPORTED" {
			continue
		}
		if status != "VALID" && status != "FAILED" {
			return Import{}, fail(409, "ROW_NOT_ACCEPTABLE", "只可接受预检有效行或重试失败行")
		}
		var input RowInput
		if err = json.Unmarshal(data, &input); err != nil {
			return Import{}, err
		}
		if err = validateRow(input); err != nil {
			return Import{}, err
		}
		if err = s.sourcePermission(ctx, tx, input, true); err != nil {
			if _, e := tx.ExecContext(ctx, `UPDATE knowledge_import_rows SET status='FAILED',error_code='SOURCE_PERMISSION',error_message=? WHERE import_id=? AND row_no=?`, "来源许可已变化；修正后仅重试失败行", id, number); e != nil {
				return Import{}, e
			}
			continue
		}
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id WHERE d.source_id=? AND v.content_hash=?`, input.SourceID, Hash(input.Body)).Scan(&count); err != nil {
			return Import{}, err
		}
		if count > 0 {
			if _, err = tx.ExecContext(ctx, `UPDATE knowledge_import_rows SET status='DUPLICATE',error_code='DUPLICATE_CONTENT',error_message='该内容已被另一批次导入' WHERE import_id=? AND row_no=?`, id, number); err != nil {
				return Import{}, err
			}
			continue
		}
		doc, version := ID("knowledge"), ID("kv")
		if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_documents(id,source_id) VALUES(?,?)`, doc, input.SourceID); err != nil {
			return Import{}, err
		}
		if err = insertVersion(ctx, tx, actor, doc, version, 1, input); err != nil {
			return Import{}, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE knowledge_import_rows SET status='IMPORTED',error_code='',error_message='',document_id=?,version_id=? WHERE import_id=? AND row_no=?`, doc, version, id, number); err != nil {
			return Import{}, err
		}
	}
	var imported, failed, remaining int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='IMPORTED'),0),COALESCE(SUM(status IN ('FAILED','INVALID','DUPLICATE')),0),COALESCE(SUM(status='VALID'),0) FROM knowledge_import_rows WHERE import_id=?`, id).Scan(&imported, &failed, &remaining); err != nil {
		return Import{}, err
	}
	state = "SUCCEEDED"
	if imported == 0 {
		state = "FAILED"
	} else if failed > 0 || remaining > 0 {
		state = "PARTIAL_FAILED"
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_imports SET state=? WHERE id=?`, state, id); err != nil {
		return Import{}, err
	}
	if err = s.Audit(ctx, tx, actor, "import.accepted", id, map[string]any{"count": imported, "state": state}); err != nil {
		return Import{}, err
	}
	if err = tx.Commit(); err != nil {
		return Import{}, err
	}
	return s.GetImport(ctx, id)
}

func insertVersion(ctx context.Context, tx *sql.Tx, actor, doc, id string, version int, in RowInput) error {
	tags, err := json.Marshal(in.Tags)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO knowledge_versions(id,document_id,version,content_type,title,body,content_hash,original_url,rights_statement,job_direction,reported_round,reported_at,applicable_version,discussion,tags,allow_model,allow_display,created_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, doc, version, in.ContentType, in.Title, in.Body, Hash(in.Body), in.OriginalURL, in.RightsStatement, in.JobDirection, in.ReportedRound, in.ReportedAt, in.ApplicableVersion, in.Discussion, tags, *in.AllowModel, *in.AllowDisplay, actor)
	return err
}
