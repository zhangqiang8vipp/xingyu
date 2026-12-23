package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationPreferences(t *testing.T) {
	in, err := parseConversationPreferences(strings.NewReader(`{"pinned":true}`))
	if err != nil || in.Pinned == nil || !*in.Pinned || in.NotifyMuted != nil {
		t.Fatalf("pinned=true parse = (%+v, %v)", in, err)
	}
	in, err = parseConversationPreferences(strings.NewReader(`{"pinned":false,"notify_muted":true}`))
	if err != nil || in.Pinned == nil || *in.Pinned || in.NotifyMuted == nil || !*in.NotifyMuted {
		t.Fatalf("pinned=false,notify_muted=true parse = (%+v, %v)", in, err)
	}
	if _, err := parseConversationPreferences(strings.NewReader(`{}`)); err == nil {
		t.Fatal("empty body must be rejected")
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("empty body error = %v, want 400 AppError", err)
	}
	if _, err := parseConversationPreferences(strings.NewReader(`not-json`)); err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
}

func TestApplyConversationPreferences(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	trueVal, falseVal := true, false

	// Pin an unpinned conversation stamps pinned_at.
	p, at, m := applyConversationPreferences(false, nil, false, &conversationPreferencesInput{Pinned: &trueVal}, now)
	if !p || at == nil || !at.Equal(now) || m {
		t.Fatalf("pin = (%v,%v,%v)", p, at, m)
	}
	// Re-pinning keeps the original timestamp.
	earlier := now.Add(-time.Hour)
	p2, at2, _ := applyConversationPreferences(true, &earlier, false, &conversationPreferencesInput{Pinned: &trueVal}, now)
	if !p2 || at2 == nil || !at2.Equal(earlier) {
		t.Fatalf("re-pin = (%v,%v)", p2, at2)
	}
	// Pinned without a timestamp gets one.
	p3, at3, _ := applyConversationPreferences(true, nil, false, &conversationPreferencesInput{Pinned: &trueVal}, now)
	if !p3 || at3 == nil || !at3.Equal(now) {
		t.Fatalf("pin missing timestamp = (%v,%v)", p3, at3)
	}
	// Unpinning clears pinned_at.
	p4, at4, _ := applyConversationPreferences(true, &earlier, false, &conversationPreferencesInput{Pinned: &falseVal}, now)
	if p4 || at4 != nil {
		t.Fatalf("unpin = (%v,%v)", p4, at4)
	}
	// notify_muted only leaves pinned untouched.
	p5, at5, m5 := applyConversationPreferences(true, &earlier, false, &conversationPreferencesInput{NotifyMuted: &trueVal}, now)
	if !p5 || at5 == nil || !at5.Equal(earlier) || !m5 {
		t.Fatalf("notify_muted = (%v,%v,%v)", p5, at5, m5)
	}
	p6, at6, m6 := applyConversationPreferences(true, &earlier, true, &conversationPreferencesInput{NotifyMuted: &falseVal}, now)
	if !p6 || at6 == nil || m6 {
		t.Fatalf("unmute = (%v,%v,%v)", p6, at6, m6)
	}
}

func TestUpdateConversationPreferencesRequiresWriter(t *testing.T) {
	r := &Router{}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/conversations/"+uuid.NewString()+"/preferences", strings.NewReader(`{"pinned":true}`))
	rec := httptest.NewRecorder()
	pc := &domain.PrincipalContext{
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true},
		RequestID: "req-test",
	}
	r.updateConversationPreferences(rec, req, pc)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader profile status = %d, want 403", rec.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Error.Code != domain.ErrScopeInsufficient || body.Error.Message != "writer profile required" {
		t.Fatalf("error body = %+v", body.Error)
	}
}

func TestUpdateConversationPreferencesRejectsBadBody(t *testing.T) {
	r := &Router{}
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true},
		ToolProfiles: []string{"writer"},
		RequestID:    "req-test",
	}
	for name, raw := range map[string]string{"empty": `{}`, "bad json": `{`} {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/conversations/"+uuid.NewString()+"/preferences", strings.NewReader(raw))
		rec := httptest.NewRecorder()
		r.updateConversationPreferences(rec, req, pc)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", name, rec.Code)
		}
	}
}

func TestExcludeMutedNotifyTargets(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	targets := []uuid.UUID{a, b, c}
	if got := excludeMutedNotifyTargets(targets, nil); len(got) != 3 {
		t.Fatalf("no muted set changed targets: %v", got)
	}
	got := excludeMutedNotifyTargets(targets, map[uuid.UUID]bool{b: true})
	if len(got) != 2 || got[0] != a || got[1] != c {
		t.Fatalf("exclude muted = %v, want [%v %v]", got, a, c)
	}
	if got := excludeMutedNotifyTargets(targets, map[uuid.UUID]bool{a: true, b: true, c: true}); len(got) != 0 {
		t.Fatalf("all muted = %v, want empty", got)
	}
	if got := excludeMutedNotifyTargets(nil, map[uuid.UUID]bool{a: true}); len(got) != 0 {
		t.Fatalf("nil targets = %v", got)
	}
}
