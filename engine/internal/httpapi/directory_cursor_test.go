package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func b64url(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func TestHumanDirectoryCursorRoundTrip(t *testing.T) {
	cases := []humanDirectoryCursor{
		{isMe: true, prio: 1, name: "张三", id: uuid.New()},
		{isMe: false, prio: 2, name: "A|B|C", id: uuid.New()},
		{isMe: false, prio: 3, name: "", id: uuid.New()},
		{isMe: false, prio: 1, name: "line\nbreak", id: uuid.New()},
	}
	for _, want := range cases {
		enc := encodeHumanDirectoryCursor(want)
		if len(enc) > directoryCursorMaxBytes {
			t.Fatalf("encoded cursor too long: %d", len(enc))
		}
		got, ok := decodeHumanDirectoryCursor(enc)
		if !ok {
			t.Fatalf("decode(%q) failed", enc)
		}
		if got != want {
			t.Fatalf("round trip = %+v, want %+v", got, want)
		}
	}
}

func TestHumanDirectoryCursorRejectsMalformed(t *testing.T) {
	id := uuid.NewString()
	over := strings.Repeat("A", directoryCursorMaxBytes+1)
	cases := map[string]string{
		"empty":         "",
		"blank":         "   ",
		"oversized":     over,
		"not base64":    "!!!not-base64!!!",
		"empty payload": b64url(""),
		"wrong version": b64url("v2|0|1|name|" + id),
		"bad flag":      b64url("v1|2|1|name|" + id),
		"bad prio":      b64url("v1|0|abc|name|" + id),
		"prio zero":     b64url("v1|0|0|name|" + id),
		"prio high":     b64url("v1|0|4|name|" + id),
		"missing tail":  b64url("v1|0|1|name"),
		"missing flag":  b64url("v1|"),
		"bad uuid":      b64url("v1|0|1|name|not-a-uuid"),
		"nil uuid":      b64url("v1|0|1|name|" + uuid.Nil.String()),
		"extra segment": b64url("v1|0|1|name|" + id + "|extra"),
	}
	absent := map[string]bool{"empty": true, "blank": true, "empty payload": true}
	for name, raw := range cases {
		if got, ok := decodeHumanDirectoryCursor(raw); ok {
			t.Errorf("%s: decode unexpectedly succeeded: %+v", name, got)
		}
		if absent[name] {
			if c, err := parseHumanDirectoryCursor(raw); err != nil || c != nil {
				t.Errorf("%s: parseHumanDirectoryCursor = (%v, %v), want absent (nil, nil)", name, c, err)
			}
			continue
		}
		if c, err := parseHumanDirectoryCursor(raw); err == nil || c != nil {
			t.Errorf("%s: parseHumanDirectoryCursor = (%v, %v), want 400 error", name, c, err)
		}
	}
	if c, err := parseHumanDirectoryCursor(""); err != nil || c != nil {
		t.Fatalf("absent cursor = (%v, %v), want (nil, nil)", c, err)
	}
}

// TestHumanDirectoryCursorHandlersRejectMalformedBeforeDB verifies both
// directory listing handlers validate the opaque cursor before any DB access.
func TestHumanDirectoryCursorHandlersRejectMalformedBeforeDB(t *testing.T) {
	r := &Router{}
	readPC := templateTestPC("knowledge:read")
	valid := encodeHumanDirectoryCursor(humanDirectoryCursor{isMe: false, prio: 2, name: "Alice", id: uuid.New()})
	cases := []struct {
		name string
		path string
		h    func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
	}{
		{"humans", "/api/v1/directory/humans?cursor=not-a-cursor", r.listHumanDirectory},
		{"overview", "/api/v1/directory/overview?cursor=not-a-cursor", r.directoryOverview},
		{"humans bad prio", "/api/v1/directory/humans?cursor=" + url.QueryEscape(b64url("v1|0|9|x|"+uuid.NewString())), r.listHumanDirectory},
		{"overview bad uuid", "/api/v1/directory/overview?cursor=" + url.QueryEscape(b64url("v1|0|1|x|bad")), r.directoryOverview},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.h(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), readPC)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
			if msg := decodeBodyConsistencyError(t, rec); msg != "invalid cursor" {
				t.Fatalf("message = %q, want invalid cursor", msg)
			}
		})
	}
	for _, tc := range []struct {
		name string
		path string
		h    func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
	}{
		{"humans valid cursor reaches db check", "/api/v1/directory/humans?cursor=" + url.QueryEscape(valid), r.listHumanDirectory},
		{"overview valid cursor reaches db check", "/api/v1/directory/overview?cursor=" + url.QueryEscape(valid), r.directoryOverview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.h(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), readPC)
			if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
				t.Fatalf("status = %d body=%s, want 503 db unavailable", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestHumanDirectoryCursorWireGuard checks both directory handlers keep the
// cursor parameter, response field and keyset SQL (with no OFFSET).
func TestHumanDirectoryCursorWireGuard(t *testing.T) {
	dir, err := os.ReadFile("directory.go")
	if err != nil {
		t.Fatalf("read directory.go: %v", err)
	}
	dtext := string(dir)
	for _, check := range []struct {
		needle string
		want   int
	}{
		{`parseHumanDirectoryCursor(req.URL.Query().Get("cursor"))`, 1},
		{`"next_cursor": page.nextCursor`, 1},
		{`"has_more":    page.hasMore`, 1},
		{"ORDER BY (p.id = $3) DESC, d.prio ASC, p.display_name ASC, p.id ASC", 1},
		{"NOT $5::boolean", 1},
		{"d.prio > $7", 1},
		{"p.id > $9", 1},
		{"encodeHumanDirectoryCursor(last)", 1},
	} {
		if got := strings.Count(dtext, check.needle); got != check.want {
			t.Errorf("directory.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
	if strings.Contains(strings.ToUpper(dtext), "OFFSET") {
		t.Error("directory.go must not page with OFFSET")
	}
	contacts, err := os.ReadFile("contacts.go")
	if err != nil {
		t.Fatalf("read contacts.go: %v", err)
	}
	ctext := string(contacts)
	for _, check := range []struct {
		needle string
		want   int
	}{
		{`parseHumanDirectoryCursor(req.URL.Query().Get("cursor"))`, 1},
		{`"next_cursor":             humansNextCursor`, 1},
		{"humanPage.humans, humanPage.hasMore, humanPage.nextCursor", 1},
	} {
		if got := strings.Count(ctext, check.needle); got != check.want {
			t.Errorf("contacts.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
}
