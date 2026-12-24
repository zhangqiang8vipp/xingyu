package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestContactListCursorCodec(t *testing.T) {
	if contactListDefaultLimit != 50 || contactListMaxLimit != 200 || contactListCursorMaxBytes != 1024 {
		t.Fatalf("constants mismatch: %d %d %d", contactListDefaultLimit, contactListMaxLimit, contactListCursorMaxBytes)
	}
	if contactPageAgentsMax != 200 || contactPageRelaysMax != 200 {
		t.Fatalf("enrichment caps mismatch: %d %d", contactPageAgentsMax, contactPageRelaysMax)
	}
	if contactPageAgentLoadLimits.profiles != contactPageAgentsMax || contactPageAgentLoadLimits.relays != contactPageRelaysMax {
		t.Fatalf("load limits mismatch: %+v", contactPageAgentLoadLimits)
	}
	id := uuid.New()
	updated := time.Unix(0, 1700000000123456789).UTC()
	for _, section := range contactListSections {
		for _, starred := range []bool{true, false} {
			want := contactListCursor{section: section, starred: starred, updatedAt: updated, id: id}
			raw := encodeContactListCursor(want)
			if len(raw) > contactListCursorMaxBytes {
				t.Fatalf("encoded cursor too long: %d", len(raw))
			}
			got, ok := decodeContactListCursor(raw, section)
			if !ok || got != want {
				t.Fatalf("roundtrip %+v: got %+v ok=%v", want, got, ok)
			}
			if other := contactSectionFriends; other == section {
				other = contactSectionDevices
			} else {
				// any other valid section must reject this cursor as cross-section
				if _, ok := decodeContactListCursor(raw, other); ok {
					t.Fatalf("cursor for %s accepted for %s", section, other)
				}
			}
		}
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	base := "1700000000123456789"
	bad := []string{
		"",
		"   ",
		"!!!not-base64!!!",
		enc("v2|friends|0|" + base + "|" + id.String()),
		enc("v1"),
		enc("v1|friends"),
		enc("v1|friends|0"),
		enc("v1|friends|0|" + base),
		enc("v1|unknown|0|" + base + "|" + id.String()),
		enc("v1|friends|2|" + base + "|" + id.String()),
		enc("v1|friends|true|" + base + "|" + id.String()),
		enc("v1|friends|0|-1|" + id.String()),
		enc("v1|friends|0|0|" + id.String()),
		enc("v1|friends|0|abc|" + id.String()),
		enc("v1|friends|0|" + base + "|not-a-uuid"),
		enc("v1|friends|0|" + base + "|00000000-0000-0000-0000-000000000000"),
		enc("v1|friends|0|" + base + "|" + id.String() + "|extra"),
		strings.Repeat("A", contactListCursorMaxBytes+1),
	}
	for _, raw := range bad {
		if got, ok := decodeContactListCursor(raw, contactSectionFriends); ok {
			t.Errorf("decode(%q) accepted: %+v", raw, got)
		}
	}
	if _, ok := decodeContactListCursor(encodeContactListCursor(contactListCursor{section: contactSectionFriends, updatedAt: updated, id: id}), "bogus"); ok {
		t.Error("decode accepted unknown section")
	}
}

func requireContactQueryError(t *testing.T, q url.Values, want string) {
	t.Helper()
	_, err := parseContactListQuery(q)
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != want {
		t.Fatalf("parseContactListQuery(%v) err=%#v, want 400 %q", q, err, want)
	}
}

func TestParseContactListQuery(t *testing.T) {
	if q, err := parseContactListQuery(nil); err != nil || q.section != "" || q.limit != 0 || q.cursor != nil {
		t.Fatalf("empty query = %+v err=%v, want zero query", q, err)
	}
	if q, err := parseContactListQuery(url.Values{"section": {"friends"}}); err != nil || q.section != contactSectionFriends || q.limit != contactListDefaultLimit || q.cursor != nil {
		t.Fatalf("default section query = %+v err=%v", q, err)
	}
	if q, err := parseContactListQuery(url.Values{"section": {"devices"}, "limit": {"200"}}); err != nil || q.limit != 200 {
		t.Fatalf("explicit limit query = %+v err=%v", q, err)
	}
	if q, err := parseContactListQuery(url.Values{"section": {" friends "}}); err != nil || q.section != contactSectionFriends {
		t.Fatalf("trimmed section query = %+v err=%v", q, err)
	}
	for _, q := range []url.Values{
		{"limit": {"10"}},
		{"cursor": {"abc"}},
		{"limit": {"10"}, "cursor": {"abc"}},
	} {
		requireContactQueryError(t, q, "section is required when limit or cursor is provided")
	}
	for _, sec := range []string{"bogus", "friends,devices", "FRIENDS"} {
		requireContactQueryError(t, url.Values{"section": {sec}}, "section must be one of friends, incoming, outgoing, devices")
	}
	for _, raw := range []string{"0", "201", "abc", "-1", "1.5"} {
		requireContactQueryError(t, url.Values{"section": {"friends"}, "limit": {raw}}, "limit must be between 1 and 200")
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", 1025)} {
		requireContactQueryError(t, url.Values{"section": {"friends"}, "cursor": {raw}}, "invalid cursor")
	}
	requireContactQueryError(t, url.Values{"section": {"friends"}, "limit": {"999"}, "cursor": {"bad"}}, "limit must be between 1 and 200")
	devicesCursor := encodeContactListCursor(contactListCursor{section: contactSectionDevices, updatedAt: time.Unix(0, 1700000000000000000).UTC(), id: uuid.New()})
	requireContactQueryError(t, url.Values{"section": {"friends"}, "cursor": {devicesCursor}}, "invalid cursor")

	want := contactListCursor{section: contactSectionIncoming, starred: true, updatedAt: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()}
	q, err := parseContactListQuery(url.Values{"section": {"incoming"}, "limit": {"25"}, "cursor": {" " + encodeContactListCursor(want) + " "}})
	if err != nil || q.section != contactSectionIncoming || q.limit != 25 || q.cursor == nil || *q.cursor != want {
		t.Fatalf("valid cursor query = %+v err=%v, want cursor %+v", q, err, want)
	}
}

func TestContactSectionFilter(t *testing.T) {
	cases := []struct {
		section, kind, status string
	}{
		{contactSectionFriends, "human", "accepted"},
		{contactSectionIncoming, "human", "pending_incoming"},
		{contactSectionOutgoing, "human", "pending_outgoing"},
		{contactSectionDevices, "device", ""},
	}
	for _, tc := range cases {
		kind, status := contactSectionFilter(tc.section)
		if kind != tc.kind || status != tc.status {
			t.Errorf("contactSectionFilter(%q) = %q,%q want %q,%q", tc.section, kind, status, tc.kind, tc.status)
		}
	}
}

func TestListContactsValidatesBeforeDB(t *testing.T) {
	r := &Router{}
	reader := templateTestPC("knowledge:read")
	call := func(path string, pc *domain.PrincipalContext) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.listContacts(rec, httptest.NewRequest(http.MethodGet, path, nil), pc)
		return rec
	}
	for _, path := range []string{
		"/api/v1/contacts?section=bogus",
		"/api/v1/contacts?limit=10",
		"/api/v1/contacts?cursor=abc",
		"/api/v1/contacts?section=friends&limit=0",
		"/api/v1/contacts?section=friends&cursor=bad",
	} {
		rec := call(path, reader)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code=%d body=%s, want 400", path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: missing no-store", path)
		}
	}
	for _, raw := range []string{"0", "201", "abc", "-1", "1.5"} {
		rec := call("/api/v1/contacts?section=friends&limit="+raw, reader)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
			t.Errorf("limit=%s: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", 1025)} {
		rec := call("/api/v1/contacts?section=friends&cursor="+url.QueryEscape(raw), reader)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
			t.Errorf("cursor=%q: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
	}
	rec := call("/api/v1/contacts?section=friends&limit=999&cursor=bad", reader)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
		t.Errorf("limit before cursor: code=%d body=%s", rec.Code, rec.Body.String())
	}
	valid := encodeContactListCursor(contactListCursor{section: contactSectionFriends, starred: true, updatedAt: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()})
	for _, path := range []string{
		"/api/v1/contacts",
		"/api/v1/contacts?section=friends",
		"/api/v1/contacts?section=devices&limit=1",
		"/api/v1/contacts?section=outgoing&limit=200",
		"/api/v1/contacts?section=friends&cursor=" + url.QueryEscape(valid),
	} {
		rec := call(path, reader)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Errorf("%s without db: code=%d body=%s, want 503", path, rec.Code, rec.Body.String())
		}
	}
	noScope := templateTestPC("templates:read")
	if rec := call("/api/v1/contacts?section=bogus", noScope); rec.Code != http.StatusForbidden {
		t.Errorf("missing scope with bad section = %d, want 403", rec.Code)
	}
	if rec := call("/api/v1/contacts?section=friends&limit=0", noScope); rec.Code != http.StatusForbidden {
		t.Errorf("missing scope with bad limit = %d, want 403", rec.Code)
	}
}

func TestContactListSQLGuard(t *testing.T) {
	dir := "."
	src, err := os.ReadFile(filepath.Join(dir, "contacts.go"))
	if err != nil {
		t.Fatalf("read contacts.go: %v", err)
	}
	listSrc, err := os.ReadFile(filepath.Join(dir, "contacts_list.go"))
	if err != nil {
		t.Fatalf("read contacts_list.go: %v", err)
	}
	contactsText := strings.ReplaceAll(string(src), "\r\n", "\n")
	listText := strings.ReplaceAll(string(listSrc), "\r\n", "\n")
	all := contactsText + "\n" + listText
	for _, want := range []string{
		"parseContactListQuery(req.URL.Query())",
		"if r.svc.AppPool == nil {",
		`"db unavailable"`,
		"parseBoundedLimit(rawLimit, contactListDefaultLimit, contactListMaxLimit)",
		"section is required when limit or cursor is provided",
		"section must be one of friends, incoming, outgoing, devices",
		`"invalid cursor"`,
		"SELECT COUNT(*), COUNT(*) FILTER (WHERE c.starred)",
		"ORDER BY c.starred DESC, c.updated_at DESC, c.id DESC",
		"LIMIT $9",
		"AND (NOT $8::boolean",
		"OR c.starred < $5",
		"OR (c.starred = $5 AND c.updated_at < $6)",
		"OR (c.starred = $5 AND c.updated_at = $6 AND c.id < $7)",
		"loadMergedAgentsAndRelays(ctx, tx, pc, contactPageAgentLoadLimits)",
		"loadHumanPresenceFor(ctx, tx, pc.TenantID, ids)",
		`"data":             p.rows`,
		`"total":            p.total`,
		`"has_more":         p.hasMore`,
		`"next_cursor":      p.nextCursor`,
		`"agents_truncated": agentsTruncated`,
		`"relays_truncated": relaysTruncated`,
		`"truncated": map[string]bool{`,
		`"friends":  friends.total`,
		`"starred":  friends.starred`,
		`"incoming": incoming.total`,
		`"outgoing": outgoing.total`,
		`"devices":  devices.total`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("contact list paging guard missing %q", want)
		}
	}
	if got := strings.Count(all, "c.kind = $3 AND ($4 = '' OR c.status = $4)"); got != 2 {
		t.Errorf("section filter predicate count = %d, want 2 (count + rows queries)", got)
	}
	if got := strings.Count(all, "return contactListPage{rows: []contactRow{}}, nil"); got != 2 {
		t.Errorf("undefined-table fallback count = %d, want 2", got)
	}
	if !strings.Contains(contactsText, "queryContactSection(req.Context(), tx, pc.TenantID, me, sec, contactListMaxLimit, nil)") {
		t.Error("contacts.go legacy aggregate mode must cap each section at contactListMaxLimit")
	}
	for _, banned := range []string{
		"OFFSET ",
		"agentLoadLimits{}",
		"ORDER BY c.starred DESC, c.updated_at DESC\n\t\t\t`, pc.TenantID, me)",
		"r.loadHumanPresence(req.Context(), tx, pc.TenantID)",
		"loadHumanPresence(ctx, tx, pc.TenantID)",
	} {
		if strings.Contains(all, banned) {
			t.Errorf("contact list paging guard still contains %q", banned)
		}
	}
}
