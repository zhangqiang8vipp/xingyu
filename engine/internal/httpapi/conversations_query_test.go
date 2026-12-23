package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

// q on conversation lists and message search is bounded to 200 runes (counted after trimming,
// multibyte-safe): longer values used to be silently cut to the first 200 runes on message
// search and passed through unbounded on the list endpoint; both are now 400.
func TestTrimConversationQuery(t *testing.T) {
	if got, err := trimConversationQuery("  deplo  "); err != nil || got != "deplo" {
		t.Fatalf("trimConversationQuery simple: got %q err=%v", got, err)
	}
	if got, err := trimConversationQuery("   "); err != nil || got != "" {
		t.Fatalf("trimConversationQuery blank: got %q err=%v", got, err)
	}
	exact := strings.Repeat("长", 200)
	if got, err := trimConversationQuery("  " + exact + "  "); err != nil || got != exact {
		t.Fatalf("trimConversationQuery 200 runes: err=%v runes=%d", err, len([]rune(got)))
	}
	for _, over := range []string{
		strings.Repeat("长", 201),
		"  " + strings.Repeat("长", 201) + "  ",
		strings.Repeat("a", 201),
	} {
		got, err := trimConversationQuery(over)
		if got != "" {
			t.Errorf("trimConversationQuery overlong returned value %q", got)
		}
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "q must be at most 200 characters" {
			t.Errorf("trimConversationQuery overlong: err=%#v, want 400 q must be at most 200 characters", err)
		}
	}
}

// listConversations rejects an overlong q with 400 before touching the database (nil Router
// fields: any DB access would panic, so reaching a clean 400 proves the ordering).
func TestListConversationsRejectsOverlongQuery(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	req := httptest.NewRequest("GET", "/api/v1/conversations?q="+strings.Repeat("%E9%95%BF", 201), nil)
	rec := httptest.NewRecorder()
	r.listConversations(rec, req, pc)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "q must be at most 200 characters") {
		t.Fatalf("overlong q: code=%d body=%s, want 400 q must be at most 200 characters", rec.Code, rec.Body.String())
	}
}
