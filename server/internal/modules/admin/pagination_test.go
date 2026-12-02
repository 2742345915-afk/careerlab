package admin

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestParsePageDefaultsAndBounds(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/v1/admin/audit", nil)
	limit, cursor, paged, err := parsePage(request, false)
	if err != nil || paged || cursor != nil || limit != 0 {
		t.Fatalf("legacy response changed: limit=%d cursor=%v paged=%t err=%v", limit, cursor, paged, err)
	}
	request = httptest.NewRequest("GET", "/api/v1/admin/audit?limit=25", nil)
	limit, cursor, paged, err = parsePage(request, false)
	if err != nil || !paged || cursor != nil || limit != 25 {
		t.Fatalf("page params not parsed: limit=%d cursor=%v paged=%t err=%v", limit, cursor, paged, err)
	}
	for _, raw := range []string{"?limit=0", "?limit=101", "?limit=2&limit=3", "?cursor=%%%", "?limit=2&cursor="} {
		request = httptest.NewRequest("GET", "/api/v1/admin/audit"+raw, nil)
		if _, _, _, err = parsePage(request, false); err == nil {
			t.Fatalf("accepted invalid page query %q", raw)
		}
	}
}

func TestCursorRoundTripsForTimedAndGrantLists(t *testing.T) {
	created := time.Date(2026, 11, 14, 12, 30, 0, 123000, time.FixedZone("UTC+8", 8*60*60))
	timed := httptest.NewRequest("GET", "/api/v1/admin/audit?limit=10&cursor="+encodeTimeCursor(created, "audit_abc"), nil)
	_, cursor, _, err := parsePage(timed, false)
	if err != nil || cursor == nil || cursor.ID != "audit_abc" || !cursor.Time.Equal(created.UTC()) {
		t.Fatalf("timed cursor did not round trip: cursor=%+v err=%v", cursor, err)
	}
	grant := httptest.NewRequest("GET", "/api/v1/admin/grants?limit=10&cursor="+encodeGrantCursor("user_123", "audit.read"), nil)
	_, cursor, _, err = parsePage(grant, true)
	if err != nil || cursor == nil || cursor.User != "user_123" || cursor.Capability != "audit.read" {
		t.Fatalf("grant cursor did not round trip: cursor=%+v err=%v", cursor, err)
	}
	if _, _, _, err = parsePage(grant, false); err == nil {
		t.Fatal("grant cursor accepted by a time-ordered list")
	}
}
