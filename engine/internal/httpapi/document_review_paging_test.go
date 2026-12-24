package httpapi

import (
	"errors"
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

func TestReviewAnnotationListConstants(t *testing.T) {
	if reviewAnnotationListDefaultLimit != 100 || reviewAnnotationListMaxLimit != 200 {
		t.Fatalf("review annotation limits = %d/%d, want 100/200", reviewAnnotationListDefaultLimit, reviewAnnotationListMaxLimit)
	}
}

func TestReviewDetailsValidationBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	docID := uuid.New()
	call := func(rawQuery string) error {
		target := "/api/v1/documents/" + docID.String() + "/review"
		if rawQuery != "" {
			target += "?" + rawQuery
		}
		req := httptest.NewRequest(http.MethodGet, target, nil)
		_, err := r.reviewDetails(req, pc, docID)
		return err
	}
	for _, q := range []string{"limit=0", "limit=201", "limit=abc", "limit=-1", "limit=1.5"} {
		err := call(q)
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 200" {
			t.Errorf("%s: err=%v, want 400 limit must be between 1 and 200", q, err)
		}
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", timeIDCursorMaxBytes+1)} {
		err := call("cursor=" + url.QueryEscape(raw))
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "invalid cursor" {
			t.Errorf("cursor=%q: err=%v, want 400 invalid cursor", raw, err)
		}
	}
	err := call("limit=999&cursor=bad")
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 200" {
		t.Errorf("limit before cursor: err=%v", err)
	}
	valid := encodeTimeIDCursor(timeIDCursor{at: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()})
	for _, q := range []string{"", "limit=1", "limit=200", "cursor=" + url.QueryEscape(valid), "limit=25&cursor=" + url.QueryEscape(valid)} {
		err := call(q)
		ae = nil
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusServiceUnavailable || ae.Message != "db unavailable" {
			t.Errorf("q=%q without db: err=%v, want 503 db unavailable", q, err)
		}
	}
}

func TestReviewDetailsPagingSQLGuard(t *testing.T) {
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	studio := read("studio.go")
	limits := read("document_review_list.go")
	all := studio + "\n" + limits
	for _, want := range []string{
		"reviewAnnotationListDefaultLimit = 100",
		"reviewAnnotationListMaxLimit     = 200",
		"parseTimeIDListQuery(req.URL.Query(), reviewAnnotationListDefaultLimit, reviewAnnotationListMaxLimit)",
		`if r.svc.Doc == nil || r.svc.AppPool == nil {`,
		`"db unavailable"`,
		`AND (NOT $2::boolean OR created_at < $3 OR (created_at = $3 AND id < $4))`,
		`ORDER BY created_at DESC, id DESC LIMIT $5`,
		`SELECT COUNT(*) FROM document_annotations WHERE document_id=$1`,
		`encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})`,
		`"total": total, "has_more": hasMore, "next_cursor": nextCursor`,
		`register("GET /api/v1/documents/{id}/review", "knowledge:read", r.reviewDetails)`,
		`annotations := make([]collab.Annotation, 0)`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("review paging guard missing %q", want)
		}
	}
	for _, banned := range []string{
		"OFFSET ",
		"FROM document_annotations WHERE document_id=$1 ORDER BY created_at DESC`",
		"var annotations []collab.Annotation",
	} {
		if strings.Contains(all, banned) {
			t.Errorf("review paging guard still contains %q", banned)
		}
	}
}
