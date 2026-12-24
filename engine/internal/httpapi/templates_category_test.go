package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// REST GET /api/v1/workflow-templates validates the optional category filter with the same
// [a-z0-9][a-z0-9_-]{0,31} rule as template create/update before any DB access; blank means
// no filter, and values are trimmed/lowercased before matching.
func TestListTemplatesCategoryFilterValidation(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	call := func(rawQuery string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates?"+rawQuery, nil)
		r.listTemplates(rec, req, pc)
		return rec
	}

	invalid := []string{
		"bad+cat",
		"a%2Fb",
		"-leading",
		"_leading",
		"eng.ops",
		url.QueryEscape("中文"),
		strings.Repeat("a", 33),
		url.QueryEscape("  bad cat  "),
	}
	for _, cat := range invalid {
		rec := call("scope=official&category=" + cat)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "category must match [a-z0-9][a-z0-9_-]{0,31}") {
			t.Errorf("category=%s: code=%d body=%s, want 400 category must match", cat, rec.Code, rec.Body.String())
		}
	}

	parse := func(rec *httptest.ResponseRecorder) (int, int) {
		var out struct {
			Data  []map[string]any `json:"data"`
			Total int              `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("invalid list payload: %v (%s)", err, rec.Body.String())
		}
		return len(out.Data), out.Total
	}

	// Blank category lists every official template.
	if rec := call("scope=official&category="); rec.Code != http.StatusOK {
		t.Fatalf("blank category: code=%d body=%s", rec.Code, rec.Body.String())
	} else if n, total := parse(rec); n != 5 || total != 5 {
		t.Fatalf("blank category: len=%d total=%d, want 5/5", n, total)
	}
	// Trimmed + lowercased engineering matches the two engineering built-ins.
	if rec := call("scope=official&category=" + url.QueryEscape("  ENGINEERING ")); rec.Code != http.StatusOK {
		t.Fatalf("uppercase category: code=%d body=%s", rec.Code, rec.Body.String())
	} else if n, total := parse(rec); n != 2 || total != 2 {
		t.Fatalf("uppercase category: len=%d total=%d, want 2/2", n, total)
	}
	// Well-formed but unknown category is a valid empty filter result.
	if rec := call("scope=official&category=unknown-cat"); rec.Code != http.StatusOK {
		t.Fatalf("unknown category: code=%d body=%s", rec.Code, rec.Body.String())
	} else if n, total := parse(rec); n != 0 || total != 0 {
		t.Fatalf("unknown category: len=%d total=%d, want 0/0", n, total)
	}
	// 32-character boundary is accepted.
	if rec := call("scope=official&category=" + strings.Repeat("a", 32)); rec.Code != http.StatusOK {
		t.Fatalf("32-char category: code=%d body=%s", rec.Code, rec.Body.String())
	}
}
