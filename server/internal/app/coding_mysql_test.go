package app

import (
	"fmt"
	"testing"
	"time"
)

func TestMySQLSubmissionReplay(t *testing.T) {
	s, _ := mysqlTestServers(t)
	if err := s.db.Update(func(d *Data) error { return nil }); err != nil {
		t.Fatalf("no-op before registration: %v", err)
	}
	c := account(t, s, fmt.Sprintf("coding-replay-%d@integration.test", time.Now().UnixNano()))
	i := interview(t, s, c, true)
	base := "/api/v1/interviews/" + i.ID
	w := call(t, s, "POST", base+"/control", map[string]any{"action": "CODING", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	*i = value[Interview](t, w)
	body := map[string]any{"requestId": id("request"), "kind": "FORMAL", "language": "JAVASCRIPT", "code": "throw new Error('not executed');", "expectedVersion": i.Version}
	path := base + "/submissions/" + id("submission")
	w = call(t, s, "POST", path, body, c, false)
	mustStatus(t, w, 201)
	if err := s.db.Update(func(d *Data) error { return nil }); err != nil {
		t.Fatalf("no-op after saved snapshot: %v", err)
	}
	w = call(t, s, "POST", path, body, c, false)
	mustStatus(t, w, 200)
	if len(value[Submission](t, w).Attempts) != 1 {
		t.Fatal("replay duplicated execution attempt")
	}
}
