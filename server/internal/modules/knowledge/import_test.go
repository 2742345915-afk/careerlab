package knowledge

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImportParserPreservesInvalidRowsAndExplicitPurposes(t *testing.T) {
	content := `{"sourceId":"source-test","contentType":"EXPERIENCE","title":"原创经历","body":"正文","rightsStatement":"本人原创","allowModel":true,"allowDisplay":false,"jobDirection":"后端"}`
	rows, err := ParseImport("JSONL", content+"\n{broken}\n"+strings.Replace(content, `"allowModel":true,`, "", 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Status != "VALID" || rows[1].Status != "INVALID" || rows[2].Status != "INVALID" {
		t.Fatalf("unexpected preflight %#v", rows)
	}
	if rows[0].Input.AllowDisplay == nil || *rows[0].Input.AllowDisplay {
		t.Fatal("explicit false display permission lost")
	}
	var input map[string]any
	if err = json.Unmarshal([]byte(content), &input); err != nil {
		t.Fatal(err)
	}
	input["contentType"] = "PRIVATE_RESUME"
	b, _ := json.Marshal(input)
	rows, err = ParseImport("JSONL", string(b))
	if err != nil || rows[0].Status != "INVALID" {
		t.Fatal("private resume type accepted by public import")
	}
	rows, err = ParseImport("CSV", "sourceId,contentType,title,body,rightsStatement,allowModel,allowDisplay,jobDirection,tags\ns1,TECHNICAL,事务,数据库事务,原创,true,false,Go,事务|幂等\n")
	if err != nil || len(rows) != 1 || rows[0].Status != "VALID" || len(rows[0].Input.Tags) != 2 {
		t.Fatalf("CSV parse: %#v %v", rows, err)
	}
	if _, err = ParseImport("CSV", "body,unknown\n内容,错误\n"); err == nil {
		t.Fatal("unknown CSV header accepted")
	}
	if _, err = ParseImport("JSONL", strings.Repeat("x", maxImportBytes+1)); err == nil {
		t.Fatal("oversized import accepted")
	}
}

func TestChunksCoverLongChineseWithoutSplittingRunes(t *testing.T) {
	body := strings.Repeat("事务🙂", 1000)
	parts := Chunks(body)
	if len(parts) < 2 {
		t.Fatal("long content not chunked")
	}
	for _, part := range parts {
		if len([]rune(part)) > 1200 || !strings.Contains(body, part) {
			t.Fatal("invalid chunk boundary")
		}
	}
	if parts[0][:len("事务🙂")] != "事务🙂" {
		t.Fatal("first content altered")
	}
}

func TestChunksPreferDocumentStructureAndPreserveCode(t *testing.T) {
	body := "# 受控组件\n状态由 React 管理。\n\n# 非受控组件\n使用 DOM。\n\n## 代码\n```ts\nconst title = '# not a heading';\n```"
	parts := Chunks(body)
	if len(parts) != 3 || !strings.Contains(parts[0], "受控组件") || !strings.Contains(parts[1], "非受控组件") || !strings.Contains(parts[2], "# not a heading") {
		t.Fatalf("structured chunks split unexpectedly: %#v", parts)
	}
}
