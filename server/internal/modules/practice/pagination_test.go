package practice

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSessionPageCursorRoundTripsAndRejectsInvalidBounds(t *testing.T) {
	startsAt := time.Date(2030, 1, 2, 3, 4, 5, 123456000, time.UTC)
	cursor := encodeSessionCursor(startsAt, "session_123")
	request := httptest.NewRequest("GET", "/api/v1/practices?limit=25&cursor="+cursor, nil)
	limit, decoded, paged, err := parseSessionPage(request)
	if err != nil || !paged || limit != 25 || decoded == nil || decoded.ID != "session_123" || !decoded.StartsAt.Equal(startsAt) {
		t.Fatalf("cursor did not round trip: limit=%d cursor=%+v paged=%t err=%v", limit, decoded, paged, err)
	}

	for _, raw := range []string{"?limit=0", "?limit=101", "?limit=2&limit=3", "?cursor=%%%"} {
		_, _, _, err := parseSessionPage(httptest.NewRequest("GET", "/api/v1/practices"+raw, nil))
		if err == nil {
			t.Fatalf("expected invalid page query to fail: %s", raw)
		}
	}
	_, _, paged, err = parseSessionPage(httptest.NewRequest("GET", "/api/v1/practices", nil))
	if err != nil || paged {
		t.Fatalf("legacy request should retain non-paged response: paged=%t err=%v", paged, err)
	}
	if strings.Contains(cursor, "session_123") {
		t.Fatal("cursor must not disclose its internal identifier")
	}
}
