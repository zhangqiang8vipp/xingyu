package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func TestOutboxDeadLetterManagementRequiresAdmin(t *testing.T) {
	const id = "01a2a2c2-472e-7936-84c6-ec2b90b7c75e"
	r := &Router{}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ops/outbox/dead-letters", nil)
	req.SetPathValue("id", id)
	for name, h := range map[string]func(http.ResponseWriter, *http.Request, *domain.PrincipalContext){
		"list":    r.listOutboxDeadLetters,
		"requeue": r.requeueOutboxDeadLetter,
	} {
		rec := httptest.NewRecorder()
		h(rec, req, &domain.PrincipalContext{Scopes: map[string]bool{"knowledge.read": true}, TenantRole: "member"})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s without admin scope = %d, want 403", name, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "SCOPE_INSUFFICIENT") {
			t.Fatalf("%s body = %s, want SCOPE_INSUFFICIENT", name, rec.Body.String())
		}
	}
}

func TestRequeueOutboxDeadLetterRejectsInvalidID(t *testing.T) {
	r := &Router{}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ops/outbox/dead-letters/not-a-uuid/requeue", nil)
	req.SetPathValue("id", "not-a-uuid")
	rec := httptest.NewRecorder()
	r.requeueOutboxDeadLetter(rec, req, &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "invalid outbox delivery id") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestParseOutboxDeadLetterQuery(t *testing.T) {
	// Defaults: empty consumer, default limit, no cursor.
	q, err := parseOutboxDeadLetterQuery(url.Values{})
	if err != nil || q.ConsumerName != "" || q.Limit != events.DeadLetterDefaultLimit || q.BeforeAt != nil || q.BeforeID != nil {
		t.Fatalf("defaults = %+v err=%v", q, err)
	}
	// Limit is strict 1..100; consumer is trimmed.
	q, err = parseOutboxDeadLetterQuery(url.Values{
		"consumer_name": {"  webhook_dispatcher "},
		"limit":         {"100"},
	})
	if err != nil || q.ConsumerName != "webhook_dispatcher" || q.Limit != events.DeadLetterMaxLimit {
		t.Fatalf("max = %+v err=%v", q, err)
	}
	for _, raw := range []string{"101", "999", "abc", "0", "-3", "12abc", "1.5"} {
		_, err = parseOutboxDeadLetterQuery(url.Values{"limit": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "limit must be between 1 and 100" {
			t.Fatalf("limit=%s err = %#v, want 400 limit must be between 1 and 100", raw, err)
		}
	}
	// Valid cursor round-trips into the exclusive keyset pair.
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	id := uuid.MustParse("01a2a2c2-472e-7936-84c6-ec2b90b7c75e")
	q, err = parseOutboxDeadLetterQuery(url.Values{"cursor": {encodeNotificationCursor(at, id)}})
	if err != nil || q.BeforeAt == nil || q.BeforeID == nil || !q.BeforeAt.Equal(at) || *q.BeforeID != id {
		t.Fatalf("cursor = %+v err=%v", q, err)
	}
	// Invalid cursor and over-long consumer are 400.
	if _, err := parseOutboxDeadLetterQuery(url.Values{"cursor": {"!!!"}}); err == nil {
		t.Fatal("invalid cursor must be rejected")
	}
	if _, err := parseOutboxDeadLetterQuery(url.Values{"consumer_name": {strings.Repeat("c", 129)}}); err == nil {
		t.Fatal("over-long consumer_name must be rejected")
	}
}

func TestOutboxDeadLetterListResponse(t *testing.T) {
	// Empty page serializes an empty array and no cursor.
	body := outboxDeadLetterListResponse("", &events.DeadLetterPage{})
	if list, ok := body["deliveries"].([]events.OutboxDeadLetter); !ok || len(list) != 0 {
		t.Fatalf("empty deliveries = %#v", body["deliveries"])
	}
	if body["next_cursor"] != "" || body["has_more"] != false {
		t.Fatalf("empty page shape = %#v", body)
	}
	// Full page with has_more encodes the last row's (updated_at, id) cursor.
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	first := uuid.MustParse("01a2a2c2-472e-7936-84c6-ec2b90b7c75e")
	last := uuid.MustParse("01a2a2c2-472e-7936-84c6-ec2b90b7c75f")
	page := &events.DeadLetterPage{
		Deliveries: []events.OutboxDeadLetter{
			{ID: first, ConsumerName: "webhook_dispatcher", UpdatedAt: at},
			{ID: last, ConsumerName: "webhook_dispatcher", UpdatedAt: at.Add(-time.Second)},
		},
		HasMore: true,
		Total:   7,
	}
	body = outboxDeadLetterListResponse("webhook_dispatcher", page)
	if body["consumer_name"] != "webhook_dispatcher" || body["total"] != int64(7) || body["has_more"] != true {
		t.Fatalf("page shape = %#v", body)
	}
	cursor, _ := body["next_cursor"].(string)
	gotAt, gotID, ok := events.DecodeNotificationCursor(cursor)
	if !ok || !gotAt.Equal(at.Add(-time.Second)) || gotID != last {
		t.Fatalf("cursor round trip = (%v, %v, %v) from %q", gotAt, gotID, ok, cursor)
	}
}
