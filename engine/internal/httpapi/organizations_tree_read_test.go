package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

func TestOrgTreeCursorRoundTrip(t *testing.T) {
	base := time.Date(2026, 12, 24, 8, 30, 15, 123456000, time.UTC)
	cases := []orgTreeCursor{
		{createdAt: base, id: uuid.New()},
		{createdAt: time.Unix(0, 0).UTC(), id: uuid.New()},
		{createdAt: base.In(time.FixedZone("CST", 8*3600)), id: uuid.New()},
	}
	for _, want := range cases {
		enc := encodeOrgTreeCursor(want)
		if len(enc) > orgTreeCursorMaxBytes {
			t.Fatalf("encoded cursor too long: %d", len(enc))
		}
		got, ok := decodeOrgTreeCursor(enc)
		if !ok {
			t.Fatalf("decode(%q) failed", enc)
		}
		if !got.createdAt.Equal(want.createdAt) || got.id != want.id {
			t.Fatalf("round trip = %+v, want %+v", got, want)
		}
	}
}

func TestOrgTreeCursorRejectsMalformed(t *testing.T) {
	id := uuid.NewString()
	over := b64url(strings.Repeat("v1|1|", orgTreeCursorMaxBytes))
	cases := map[string]string{
		"empty":         "",
		"blank":         "   ",
		"oversized":     over,
		"not base64":    "!!!not-base64!!!",
		"empty payload": b64url(""),
		"wrong version": b64url("v2|1|" + id),
		"missing id":    b64url("v1|1"),
		"missing nano":  b64url("v1||" + id),
		"extra segment": b64url("v1|1|" + id + "|extra"),
		"bad nano":      b64url("v1|abc|" + id),
		"negative nano": b64url("v1|-5|" + id),
		"bad uuid":      b64url("v1|1|not-a-uuid"),
		"nil uuid":      b64url("v1|1|" + uuid.Nil.String()),
	}
	absent := map[string]bool{"empty": true, "blank": true, "empty payload": true}
	for name, raw := range cases {
		if got, ok := decodeOrgTreeCursor(raw); ok {
			t.Errorf("%s: decode unexpectedly succeeded: %+v", name, got)
		}
		if absent[name] {
			if c, err := parseOrgTreeCursor(raw); err != nil || c != nil {
				t.Errorf("%s: parseOrgTreeCursor = (%v, %v), want absent (nil, nil)", name, c, err)
			}
			continue
		}
		if c, err := parseOrgTreeCursor(raw); err == nil || c != nil {
			t.Errorf("%s: parseOrgTreeCursor = (%v, %v), want 400 error", name, c, err)
		}
	}
	if c, err := parseOrgTreeCursor(""); err != nil || c != nil {
		t.Fatalf("absent cursor = (%v, %v), want (nil, nil)", c, err)
	}
}

// orgTreeReadReq builds a GET request for the organization tree read handlers
// and pins the {id} path value that ServeMux would normally extract.
func orgTreeReadReq(t *testing.T, target, orgID string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if orgID != "" {
		req.SetPathValue("id", orgID)
	}
	return req
}

// TestOrgTreeReadHandlersValidateBeforeDB verifies every paginated
// organization tree read handler validates path ids, limit and cursor before
// touching the database, and that valid input reaches the nil-pool guard.
func TestOrgTreeReadHandlersValidateBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	orgID := uuid.NewString()
	validCursor := encodeOrgTreeCursor(orgTreeCursor{createdAt: time.Now().UTC(), id: uuid.New()})

	type readCase struct {
		name    string
		path    string
		orgID   string
		h       func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		status  int
		message string
	}
	cases := []readCase{
		{"orgs bad cursor", "/api/v1/organizations?cursor=not-a-cursor", "", r.listOrganizations, 400, "invalid cursor"},
		{"orgs bad cursor prio", "/api/v1/organizations?cursor=" + url.QueryEscape(b64url("v1|x|"+uuid.NewString())), "", r.listOrganizations, 400, "invalid cursor"},
		{"orgs limit zero", "/api/v1/organizations?limit=0", "", r.listOrganizations, 400, "limit must be between 1 and 200"},
		{"orgs limit high", "/api/v1/organizations?limit=201", "", r.listOrganizations, 400, "limit must be between 1 and 200"},
		{"orgs limit text", "/api/v1/organizations?limit=abc", "", r.listOrganizations, 400, "limit must be between 1 and 200"},
		{"orgs valid reaches db", "/api/v1/organizations?limit=10&cursor=" + url.QueryEscape(validCursor), "", r.listOrganizations, 503, "db unavailable"},
		{"orgs default reaches db", "/api/v1/organizations", "", r.listOrganizations, 503, "db unavailable"},
		{"units bad org id", "/api/v1/organizations/not-a-uuid/units?cursor=bad", "not-a-uuid", r.listOrganizationUnits, 400, "invalid org id"},
		{"units bad cursor", "/api/v1/organizations/" + orgID + "/units?cursor=bad", orgID, r.listOrganizationUnits, 400, "invalid cursor"},
		{"units limit high", "/api/v1/organizations/" + orgID + "/units?limit=201", orgID, r.listOrganizationUnits, 400, "limit must be between 1 and 200"},
		{"units valid reaches db", "/api/v1/organizations/" + orgID + "/units?cursor=" + url.QueryEscape(validCursor), orgID, r.listOrganizationUnits, 503, "db unavailable"},
		{"teams bad org id", "/api/v1/organizations/not-a-uuid/teams?limit=0", "not-a-uuid", r.listOrganizationTeams, 400, "invalid org id"},
		{"teams bad cursor", "/api/v1/organizations/" + orgID + "/teams?cursor=bad", orgID, r.listOrganizationTeams, 400, "invalid cursor"},
		{"teams valid reaches db", "/api/v1/organizations/" + orgID + "/teams?limit=2", orgID, r.listOrganizationTeams, 503, "db unavailable"},
		{"members bad org id", "/api/v1/organizations/not-a-uuid/members?limit=0", "not-a-uuid", r.listOrganizationMembers, 400, "invalid org id"},
		{"members bad cursor", "/api/v1/organizations/" + orgID + "/members?cursor=bad", orgID, r.listOrganizationMembers, 400, "invalid cursor"},
		{"members limit zero", "/api/v1/organizations/" + orgID + "/members?limit=0", orgID, r.listOrganizationMembers, 400, "limit must be between 1 and 200"},
		{"members valid reaches db", "/api/v1/organizations/" + orgID + "/members?limit=200&cursor=" + url.QueryEscape(validCursor), orgID, r.listOrganizationMembers, 503, "db unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.h(rec, orgTreeReadReq(t, tc.path, tc.orgID), pc)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.message) {
				t.Fatalf("body = %s, want %q", rec.Body.String(), tc.message)
			}
		})
	}
}

// fakeOrgRows feeds collectOrgTreePage canned keyset positions so the probe
// row / has_more / next_cursor logic can be exercised without a database.
type fakeOrgRows struct {
	positions []orgTreeCursor
	next      int
}

func (f *fakeOrgRows) Close()                                       {}
func (f *fakeOrgRows) Err() error                                   { return nil }
func (f *fakeOrgRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (f *fakeOrgRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (f *fakeOrgRows) Next() bool {
	if f.next >= len(f.positions) {
		return false
	}
	f.next++
	return true
}
func (f *fakeOrgRows) Scan(dest ...any) error {
	*dest[0].(*orgTreeCursor) = f.positions[f.next-1]
	return nil
}
func (f *fakeOrgRows) Values() ([]any, error) { return nil, nil }
func (f *fakeOrgRows) RawValues() [][]byte    { return nil }
func (f *fakeOrgRows) Conn() *pgx.Conn        { return nil }

func TestCollectOrgTreePageProbeSemantics(t *testing.T) {
	base := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	mk := func(n int) []orgTreeCursor {
		out := make([]orgTreeCursor, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, orgTreeCursor{createdAt: base.Add(time.Duration(i) * time.Second), id: uuid.New()})
		}
		return out
	}
	scan := func(rows pgx.Rows) (orgTreeCursor, orgTreeCursor, error) {
		var pos orgTreeCursor
		if err := rows.Scan(&pos); err != nil {
			return orgTreeCursor{}, orgTreeCursor{}, err
		}
		return pos, pos, nil
	}

	t.Run("probe row flips has_more and is not returned", func(t *testing.T) {
		all := mk(3)
		rows := &fakeOrgRows{positions: all}
		page, err := collectOrgTreePage(rows, 2, scan)
		if err != nil {
			t.Fatalf("collect: %v", err)
		}
		if len(page.items) != 2 || !page.hasMore {
			t.Fatalf("page len=%d hasMore=%v, want 2,true", len(page.items), page.hasMore)
		}
		c, ok := decodeOrgTreeCursor(page.nextCursor)
		if !ok {
			t.Fatalf("next_cursor %q does not decode", page.nextCursor)
		}
		if !c.createdAt.Equal(all[1].createdAt) || c.id != all[1].id {
			t.Fatalf("cursor = %+v, want last returned row %+v", c, all[1])
		}
		// Resume strictly after the cursor: the probe row becomes the only row
		// left, so the second page is short and has no cursor.
		var tail []orgTreeCursor
		for _, p := range all {
			if p.createdAt.After(c.createdAt) || (p.createdAt.Equal(c.createdAt) && p.id.String() > c.id.String()) {
				tail = append(tail, p)
			}
		}
		page2, err := collectOrgTreePage(&fakeOrgRows{positions: tail}, 2, scan)
		if err != nil {
			t.Fatalf("collect page2: %v", err)
		}
		if len(page2.items) != 1 || page2.hasMore || page2.nextCursor != "" {
			t.Fatalf("page2 len=%d hasMore=%v cursor=%q, want 1,false,\"\"", len(page2.items), page2.hasMore, page2.nextCursor)
		}
	})

	t.Run("exact limit has no next cursor", func(t *testing.T) {
		rows := &fakeOrgRows{positions: mk(2)}
		page, err := collectOrgTreePage(rows, 2, scan)
		if err != nil {
			t.Fatalf("collect: %v", err)
		}
		if len(page.items) != 2 || page.hasMore || page.nextCursor != "" {
			t.Fatalf("page len=%d hasMore=%v cursor=%q, want 2,false,\"\"", len(page.items), page.hasMore, page.nextCursor)
		}
	})

	t.Run("empty page serializes as empty slice", func(t *testing.T) {
		page, err := collectOrgTreePage(&fakeOrgRows{}, 2, scan)
		if err != nil {
			t.Fatalf("collect: %v", err)
		}
		if page.items == nil || len(page.items) != 0 || page.hasMore || page.nextCursor != "" {
			t.Fatalf("page = %+v, want non-nil empty slice without cursor", page)
		}
	})
}

// TestOrgTreeReadWireGuard locks the keyset SQL, response fields and router
// delegation so no organization tree list can silently regress to a full scan.
func TestOrgTreeReadWireGuard(t *testing.T) {
	data, err := os.ReadFile("organizations_tree_read.go")
	if err != nil {
		t.Fatalf("read organizations_tree_read.go: %v", err)
	}
	text := string(data)
	for _, check := range []struct {
		needle string
		want   int
	}{
		{`parseOrgTreeCursor(query.Get("cursor"))`, 4},
		{`parseBoundedLimit(query.Get("limit"), orgTreeDefaultLimit, orgTreeMaxLimit)`, 4},
		{`"has_more":`, 4},
		{`"next_cursor":`, 4},
		{`FROM organizations`, 1},
		{`FROM organization_units`, 1},
		{`FROM organization_teams`, 1},
		{`FROM organization_members`, 1},
		{`WHERE (NOT $1::boolean OR created_at > $2 OR (created_at = $2 AND id > $3))`, 1},
		{`AND (NOT $2::boolean OR created_at > $3 OR (created_at = $3 AND id > $4))`, 3},
		{`ORDER BY created_at ASC, id ASC`, 4},
		{`LIMIT $4`, 1},
		{`LIMIT $5`, 3},
		{`encodeOrgTreeCursor(last)`, 1},
	} {
		if got := strings.Count(text, check.needle); got != check.want {
			t.Errorf("organizations_tree_read.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
	if strings.Contains(strings.ToUpper(text), "OFFSET") {
		t.Error("organizations_tree_read.go must not page with OFFSET")
	}
	for _, h := range []string{"listOrganizations", "listOrganizationUnits", "listOrganizationTeams", "listOrganizationMembers"} {
		if got := strings.Count(text, "func (r *Router) "+h+"("); got != 1 {
			t.Errorf("handler %s defined %d times, want 1", h, got)
		}
	}

	router, err := os.ReadFile("router_parity.go")
	if err != nil {
		t.Fatalf("read router_parity.go: %v", err)
	}
	rtext := string(router)
	for _, want := range []string{
		`r.mux.HandleFunc("GET /api/v1/organizations", r.withAuth(r.listOrganizations))`,
		`r.mux.HandleFunc("GET /api/v1/organizations/{id}/units", r.withAuth(r.listOrganizationUnits))`,
		`r.mux.HandleFunc("GET /api/v1/organizations/{id}/teams", r.withAuth(r.listOrganizationTeams))`,
		`r.mux.HandleFunc("GET /api/v1/organizations/{id}/members", r.withAuth(r.listOrganizationMembers))`,
	} {
		if got := strings.Count(rtext, want); got != 1 {
			t.Errorf("router_parity.go count(%q) = %d, want 1", want, got)
		}
	}
	if strings.Contains(rtext, "FROM organizations ORDER BY created_at ASC") {
		t.Error("router_parity.go still contains the unbounded organizations list query")
	}
}
