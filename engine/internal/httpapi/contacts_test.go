package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestContactRequestTransition(t *testing.T) {
	my, peer := contactRequestTransition(false)
	if my != "pending_outgoing" || peer != "pending_incoming" {
		t.Fatalf("new request = (%q,%q), want (pending_outgoing,pending_incoming)", my, peer)
	}
	my, peer = contactRequestTransition(true)
	if my != "accepted" || peer != "accepted" {
		t.Fatalf("reciprocal request = (%q,%q), want (accepted,accepted)", my, peer)
	}
}

func TestExtractAgentModels(t *testing.T) {
	caps := map[string]any{
		"models":        []any{"claude-opus-4-6", "claude-sonnet-4-5", "CLAUDE-OPUS-4-6", ""},
		"model":         "claude-haiku-4-5",
		"default_model": "claude-sonnet-4-5",
	}
	got := extractAgentModels(caps)
	want := []string{"claude-opus-4-6", "claude-sonnet-4-5", "claude-haiku-4-5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extractAgentModels = %v, want %v", got, want)
	}
	if got := extractAgentModels(nil); got != nil {
		t.Fatalf("expected nil for nil caps, got %v", got)
	}
}

func TestNormalizeOrgIDTag(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true},
		{"  org-core-01  ", "org-core-01", true},
		{"550e8400-e29b-41d4-a716-446655440000", "550e8400-e29b-41d4-a716-446655440000", true},
		{"bad id", "", false},
		{"组织", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeOrgIDTag(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("normalizeOrgIDTag(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidateContactTags(t *testing.T) {
	if got, err := validateContactTags(nil); err != nil || got != nil {
		t.Fatalf("nil tags = (%v, %v), want (nil, nil)", got, err)
	}
	if got, err := validateContactTags([]string{}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty tags = (%#v, %v), want non-nil empty slice", got, err)
	}
	got, err := validateContactTags([]string{" 核心 ", "core", "卫健委"})
	if err != nil || !reflect.DeepEqual(got, []string{"核心", "core", "卫健委"}) {
		t.Fatalf("validateContactTags = (%v, %v)", got, err)
	}
	if got, err := validateContactTags([]string{strings.Repeat("签", contactTagMaxRunes)}); err != nil || len(got) != 1 {
		t.Fatalf("24-rune tag should pass, got (%v, %v)", got, err)
	}
	tooMany := make([]string, contactTagMaxCount+1)
	for i := range tooMany {
		tooMany[i] = strings.Repeat("t", i+1)
	}
	cases := []struct {
		name string
		in   []string
		want string
	}{
		{"empty", []string{"  "}, "tag must not be empty"},
		{"too long", []string{strings.Repeat("签", contactTagMaxRunes+1)}, "tag must be at most 24 characters"},
		{"duplicate", []string{"Core", " core "}, "duplicate tag: core"},
		{"too many", tooMany, "at most 12 tags"},
	}
	for _, tc := range cases {
		_, err := validateContactTags(tc.in)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != tc.want {
			t.Errorf("%s: err = %#v, want 400 %q", tc.name, err, tc.want)
		}
	}
}

func TestParseContactTarget(t *testing.T) {
	const pid = "550e8400-e29b-41d4-a716-446655440000"
	cases := []struct {
		name              string
		principal, handle string
		email             string
		want              contactTarget
		wantErr           string
	}{
		{"id", "  " + strings.ToUpper(pid) + " ", "", "", contactTarget{PrincipalID: pid}, ""},
		{"handle", "", "  @Alice ", "", contactTarget{Handle: "alice"}, ""},
		{"email", "", "", " Alice@Example.COM ", contactTarget{Email: "alice@example.com"}, ""},
		{"all", pid, "@bob", "b@x.io", contactTarget{PrincipalID: pid, Handle: "bob", Email: "b@x.io"}, ""},
		{"empty", "  ", "", "", contactTarget{}, ""},
		{"bad id", "not-a-uuid", "", "", contactTarget{}, "principal_id must be a uuid"},
		{"zero id", uuid.Nil.String(), "", "", contactTarget{}, "principal_id must be a uuid"},
		{"handle too long", "", strings.Repeat("h", 129), "", contactTarget{}, "handle must be at most 128 bytes"},
		{"handle space", "", "a b", "", contactTarget{}, "handle must not contain whitespace or control characters"},
		{"email too long", "", "", strings.Repeat("e", 250) + "@x.io", contactTarget{}, "email must be at most 254 bytes"},
		{"email space", "", "", "a b@x.io", contactTarget{}, "email must not contain whitespace or control characters"},
	}
	for _, tc := range cases {
		got, err := parseContactTarget(tc.principal, tc.handle, tc.email)
		if tc.wantErr != "" {
			appErr, ok := err.(*domain.AppError)
			if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != tc.wantErr {
				t.Errorf("%s: err = %#v, want 400 %q", tc.name, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
	if !(contactTarget{}).empty() {
		t.Fatal("zero contactTarget must be empty")
	}
	if (contactTarget{Handle: "a"}).empty() {
		t.Fatal("non-zero contactTarget must not be empty")
	}
}

func TestValidateContactLabels(t *testing.T) {
	ptr := func(s string) *string { return &s }
	ok64 := strings.Repeat("a", contactAliasMaxRunes)
	okNote := strings.Repeat("名", contactNoteMaxRunes)
	okAddr := strings.Repeat("x", contactPeerAddressMaxRunes)
	if err := validateContactLabels(nil, nil, nil); err != nil {
		t.Fatalf("nil fields should pass, got %v", err)
	}
	if err := validateContactLabels(&ok64, &okNote, &okAddr); err != nil {
		t.Fatalf("exact limits should pass, got %v", err)
	}
	for _, tc := range []struct {
		name              string
		alias, note, addr *string
		want              string
	}{
		{"alias", ptr(ok64 + "a"), nil, nil, "alias or note too long"},
		{"note", nil, ptr(okNote + "名"), nil, "alias or note too long"},
		{"addr", nil, nil, ptr(okAddr + "x"), "peer_address too long"},
	} {
		err := validateContactLabels(tc.alias, tc.note, tc.addr)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != tc.want {
			t.Errorf("%s: err = %#v, want 400 %q", tc.name, err, tc.want)
		}
	}
}

func TestTrimmedPtr(t *testing.T) {
	if trimmedPtr(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	got := trimmedPtr(func() *string { s := "  hi  "; return &s }())
	if got == nil || *got != "hi" {
		t.Fatalf("trimmedPtr = %v, want hi", got)
	}
}

func TestContactLabelText(t *testing.T) {
	if got := contactLabelText(nil); got != "" {
		t.Errorf("contactLabelText(nil) = %q, want empty", got)
	}
	empty := ""
	if got := contactLabelText(&empty); got != "" {
		t.Errorf("contactLabelText(&\"\") = %q, want empty", got)
	}
	v := "  keep  "
	if got := contactLabelText(&v); got != "  keep  " {
		t.Errorf("contactLabelText = %q, want %q", got, "  keep  ")
	}
}

func TestContactAcceptedNeedsRefresh(t *testing.T) {
	empty := ""
	alias := "A"
	note := "N"
	cases := []struct {
		name    string
		alias   *string
		note    *string
		starred bool
		tags    []string
		want    bool
	}{
		{"nothing supplied", nil, nil, false, nil, false},
		{"explicit empty alias clears", &empty, nil, false, nil, true},
		{"explicit empty note clears", nil, &empty, false, nil, true},
		{"alias set", &alias, nil, false, nil, true},
		{"note set", nil, &note, false, nil, true},
		{"starred", nil, nil, true, nil, true},
		{"empty tag list clears", nil, nil, false, []string{}, true},
		{"tag list", nil, nil, false, []string{"core"}, true},
	}
	for _, tc := range cases {
		if got := contactAcceptedNeedsRefresh(tc.alias, tc.note, tc.starred, tc.tags); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCreateContactRequestRejectsBadLabelsBeforeDB(t *testing.T) {
	pc := &domain.PrincipalContext{
		RequestID: "r1",
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true},
	}
	cases := []struct {
		name    string
		body    string
		wantMsg string
	}{
		{"malformed json", `{"handle":`, "invalid JSON"},
		{"alias too long", `{"handle":"bob","alias":"` + strings.Repeat("a", contactAliasMaxRunes+1) + `"}`, "alias or note too long"},
		{"note too long", `{"handle":"bob","note":"` + strings.Repeat("n", contactNoteMaxRunes+1) + `"}`, "alias or note too long"},
		{"tag duplicate", `{"handle":"bob","tags":["Core","core"]}`, "duplicate tag: core"},
	}
	for _, tc := range cases {
		r := &Router{}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/contacts/requests", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		r.createContactRequest(rec, req, pc)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
			continue
		}
		var body struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Errorf("%s: decode response: %v", tc.name, err)
			continue
		}
		if body.Error.Message != tc.wantMsg {
			t.Errorf("%s: message = %q, want %q", tc.name, body.Error.Message, tc.wantMsg)
		}
	}
}

func TestUpdateContactRejectsOversizedLabelsBeforeDB(t *testing.T) {
	pc := &domain.PrincipalContext{
		RequestID: "r1",
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true},
	}
	cases := []struct {
		name    string
		body    string
		wantMsg string
	}{
		{"alias", `{"alias":"` + strings.Repeat("a", contactAliasMaxRunes+1) + `"}`, "alias or note too long"},
		{"note", `{"note":"` + strings.Repeat("n", contactNoteMaxRunes+1) + `"}`, "alias or note too long"},
		{"peer_address", `{"peer_address":"` + strings.Repeat("p", contactPeerAddressMaxRunes+1) + `"}`, "peer_address too long"},
		{"tags too many", `{"tags":["1","2","3","4","5","6","7","8","9","10","11","12","13"]}`, "at most 12 tags"},
		{"tag empty", `{"tags":[" "] }`, "tag must not be empty"},
		{"tag too long", `{"tags":["` + strings.Repeat("签", contactTagMaxRunes+1) + `"]}`, "tag must be at most 24 characters"},
		{"tag duplicate", `{"tags":["Core","core"]}`, "duplicate tag: core"},
	}
	for _, tc := range cases {
		r := &Router{}
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/contacts/"+uuid.New().String(), strings.NewReader(tc.body))
		req.SetPathValue("id", uuid.New().String())
		rec := httptest.NewRecorder()
		r.updateContact(rec, req, pc)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400 (body %s)", tc.name, rec.Code, rec.Body.String())
			continue
		}
		if !strings.Contains(rec.Body.String(), tc.wantMsg) {
			t.Errorf("%s: body = %s, want %q", tc.name, rec.Body.String(), tc.wantMsg)
		}
	}
	// Invalid JSON and invalid contact id also fail before DB access.
	for _, tc := range []struct {
		name, id, body, want string
	}{
		{"json", uuid.New().String(), `{`, "invalid JSON"},
		{"id", "not-a-uuid", `{}`, "invalid contact id"},
	} {
		r := &Router{}
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/contacts/x", strings.NewReader(tc.body))
		req.SetPathValue("id", tc.id)
		rec := httptest.NewRecorder()
		r.updateContact(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: status=%d body=%s, want 400 %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}
