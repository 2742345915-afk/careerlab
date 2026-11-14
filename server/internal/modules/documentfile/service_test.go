package documentfile

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPUploadBodyLimitBeforeDatabaseAccess(t *testing.T) {
	h := New(nil, func(*http.Request) (string, error) { return "explicit-authenticated-fixture", nil })
	r := httptest.NewRequest("POST", "/api/v1/resumes/fixture/file", strings.NewReader(strings.Repeat(" ", MaxJSONBytes+1)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatalf("HTTP body bound: got %d", w.Code)
	}
}

func TestUploadValidationBoundsTypeAndIntegrity(t *testing.T) {
	valid := UploadInput{RequestID: "file-request-0001", Filename: "原始资料.md", Base64: base64.StdEncoding.EncodeToString([]byte("本人原始资料\nUTF-8"))}
	if _, _, _, err := validateFile(valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*UploadInput){
		"path":                func(in *UploadInput) { in.Filename = "../private.txt" },
		"windows_path":        func(in *UploadInput) { in.Filename = `C:\private.txt` },
		"header_injection":    func(in *UploadInput) { in.Filename = "file.txt\r\nInjected: yes" },
		"unsupported":         func(in *UploadInput) { in.Filename = "data.html" },
		"fake_pdf":            func(in *UploadInput) { in.Filename = "data.pdf" },
		"binary_text":         func(in *UploadInput) { in.Base64 = base64.StdEncoding.EncodeToString([]byte{0xff, 0, 1}) },
		"wrong_hash":          func(in *UploadInput) { in.SHA256 = strings.Repeat("a", 64) },
		"noncanonical_base64": func(in *UploadInput) { in.Base64 += "\n" },
		"oversize":            func(in *UploadInput) { in.Base64 = strings.Repeat("A", base64.StdEncoding.EncodedLen(MaxFileBytes)+4) },
	} {
		t.Run(name, func(t *testing.T) {
			in := valid
			change(&in)
			if _, _, _, err := validateFile(in); err == nil {
				t.Fatal("invalid file accepted")
			}
		})
	}
}
