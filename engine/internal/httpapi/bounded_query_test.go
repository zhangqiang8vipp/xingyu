package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

// The optional free-text q filter on REST list endpoints shares one rule: it is trimmed and
// capped at 200 runes (multibyte-safe); longer values are rejected with 400
// "q must be at most 200 characters" before any database access.
func TestTrimBoundedQuery(t *testing.T) {
	if got, err := trimBoundedQuery("  alice  "); err != nil || got != "alice" {
		t.Fatalf("trimBoundedQuery simple: got %q err=%v", got, err)
	}
	if got, err := trimBoundedQuery("   "); err != nil || got != "" {
		t.Fatalf("trimBoundedQuery blank: got %q err=%v", got, err)
	}
	exact := strings.Repeat("评", 200)
	if got, err := trimBoundedQuery("  " + exact + "  "); err != nil || got != exact {
		t.Fatalf("trimBoundedQuery 200 runes: err=%v runes=%d", err, len([]rune(got)))
	}
	for _, over := range []string{
		strings.Repeat("a", 201),
		strings.Repeat("评", 201),
		"  " + strings.Repeat("评", 201) + "  ",
	} {
		got, err := trimBoundedQuery(over)
		if got != "" {
			t.Errorf("trimBoundedQuery overlong returned value %q", got)
		}
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "q must be at most 200 characters" {
			t.Errorf("trimBoundedQuery overlong: err=%#v, want 400 q must be at most 200 characters", err)
		}
	}
}

func TestHumanDirectoryPattern(t *testing.T) {
	if got := humanDirectoryPattern(""); got != "" {
		t.Fatalf("empty q pattern = %q, want empty", got)
	}
	if got := humanDirectoryPattern(`50%_off\x`); got != `%50\%\_off\\x%` {
		t.Fatalf("escape pattern = %q", got)
	}
}

// listHumanDirectory and listTenantMembers reject an overlong q with 400 before touching the
// database (nil Router fields: any DB access would panic, so reaching a clean 400/503 proves
// the validation order).
func TestRestListQBoundRejectsOverlongBeforeDB(t *testing.T) {
	r := &Router{}
	readPC := templateTestPC("knowledge:read")
	adminPC := templateTestPC("admin:manage")
	over := url.QueryEscape(strings.Repeat("长", 201))
	exact := url.QueryEscape("  " + strings.Repeat("长", 200) + "  ")

	cases := []struct {
		name   string
		path   string
		handle func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		pc     *domain.PrincipalContext
	}{
		{"directory overlong ascii", "/api/v1/directory/humans?q=" + strings.Repeat("a", 201), r.listHumanDirectory, readPC},
		{"directory overlong multibyte padded", "/api/v1/directory/humans?q=" + over, r.listHumanDirectory, readPC},
		{"directory overview overlong ascii", "/api/v1/directory/overview?q=" + strings.Repeat("a", 201), r.directoryOverview, readPC},
		{"directory overview overlong multibyte padded", "/api/v1/directory/overview?q=" + over, r.directoryOverview, readPC},
		{"tenant members overlong ascii", "/api/v1/tenant/members?q=" + strings.Repeat("a", 201), r.listTenantMembers, adminPC},
		{"tenant members overlong multibyte padded", "/api/v1/tenant/members?q=" + over, r.listTenantMembers, adminPC},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		tc.handle(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), tc.pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "q must be at most 200 characters") {
			t.Errorf("%s: code=%d body=%s, want 400 q must be at most 200 characters", tc.name, rec.Code, rec.Body.String())
		}
	}

	// A 200-rune q (after trimming) passes validation and only fails on the missing DB pool.
	for _, tc := range []struct {
		name string
		path string
		h    func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		pc   *domain.PrincipalContext
	}{
		{"directory boundary", "/api/v1/directory/humans?q=" + exact, r.listHumanDirectory, readPC},
		{"directory overview boundary", "/api/v1/directory/overview?q=" + exact, r.directoryOverview, readPC},
		{"directory 200 limit accepted", "/api/v1/directory/humans?limit=200", r.listHumanDirectory, readPC},
		{"directory overview 200 limit accepted", "/api/v1/directory/overview?limit=200", r.directoryOverview, readPC},
		{"tenant members boundary", "/api/v1/tenant/members?q=" + exact, r.listTenantMembers, adminPC},
	} {
		rec := httptest.NewRecorder()
		tc.h(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), tc.pc)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Errorf("%s: code=%d body=%s, want 503 db unavailable", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Directory listings cap at 200 (matching desktop's limit=200) and reject 201.
	for _, tc := range []struct {
		name, path string
		h          func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		want       int
		msg        string
	}{
		{"directory limit 201", "/api/v1/directory/humans?limit=201", r.listHumanDirectory, http.StatusBadRequest, "limit must be between 1 and 200"},
		{"directory overview limit 201", "/api/v1/directory/overview?limit=201", r.directoryOverview, http.StatusBadRequest, "limit must be between 1 and 200"},
		{"directory limit zero", "/api/v1/directory/humans?limit=0", r.listHumanDirectory, http.StatusBadRequest, "limit must be between 1 and 200"},
	} {
		rec := httptest.NewRecorder()
		tc.h(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), readPC)
		if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.msg) {
			t.Errorf("%s: code=%d body=%s, want %d %q", tc.name, rec.Code, rec.Body.String(), tc.want, tc.msg)
		}
	}

	// Non-admin callers still get 403 on the tenant member list regardless of q.
	rec := httptest.NewRecorder()
	r.listTenantMembers(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tenant/members?q="+over, nil), readPC)
	if rec.Code != http.StatusForbidden {
		t.Errorf("tenant members as non-admin = %d, want 403", rec.Code)
	}
}
