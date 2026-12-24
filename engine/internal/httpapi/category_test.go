package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseCategoryCreate(t *testing.T) {
	longName := strings.Repeat("名", categoryNameMaxRunes+1)
	maxName := strings.Repeat("名", categoryNameMaxRunes)
	longDesc := strings.Repeat("述", categoryDescriptionMaxRunes+1)
	maxDesc := strings.Repeat("述", categoryDescriptionMaxRunes)
	longSlug := strings.Repeat("a", categorySlugMaxRunes+1)
	maxSlug := strings.Repeat("a", categorySlugMaxRunes)

	cases := []struct {
		name     string
		body     string
		wantName string
		wantSlug string
		wantDesc string
		wantCode string // AppError.Message; empty means no error
	}{
		{"empty body", "", "", "", "", "name required"},
		{"whitespace body", "  \n\t ", "", "", "", "name required"},
		{"malformed json", `{"name":`, "", "", "", "invalid JSON"},
		{"non object json", `["x"]`, "", "", "", "invalid JSON"},
		{"wrong field type", `{"name":123}`, "", "", "", "invalid JSON"},
		{"trailing garbage", `{"name":"a"} x`, "", "", "", "invalid JSON"},
		{"missing name", `{"slug":"notes"}`, "", "", "", "name required"},
		{"blank name", `{"name":"   "}`, "", "", "", "name required"},
		{"trimmed values", `{"name":" 随笔 ","slug":" notes ","description":" 日常 "}`, "随笔", "notes", "日常", ""},
		{"slug optional", `{"name":"设计"}`, "设计", "", "", ""},
		{"max name", `{"name":"` + maxName + `"}`, maxName, "", "", ""},
		{"overlong name", `{"name":"` + longName + `"}`, "", "", "", "name must be at most 120 characters"},
		{"max description", `{"name":"a","description":"` + maxDesc + `"}`, "a", "", maxDesc, ""},
		{"overlong description", `{"name":"a","description":"` + longDesc + `"}`, "", "", "", "description must be at most 1000 characters"},
		{"max slug", `{"name":"a","slug":"` + maxSlug + `"}`, "a", maxSlug, "", ""},
		{"overlong slug", `{"name":"a","slug":"` + longSlug + `"}`, "", "", "", "slug must be at most 64 characters"},
		{"slug with space", `{"name":"a","slug":"my notes"}`, "", "", "", "slug must contain only ASCII letters, digits, hyphens, or underscores"},
		{"slug with slash", `{"name":"a","slug":"a/b"}`, "", "", "", "slug must contain only ASCII letters, digits, hyphens, or underscores"},
		{"slug non ascii", `{"name":"a","slug":"分类"}`, "", "", "", "slug must contain only ASCII letters, digits, hyphens, or underscores"},
		{"slug mixed ascii", `{"name":"a","slug":"Notes_2026-x"}`, "a", "Notes_2026-x", "", ""},
		{"whitespace only slug falls back", `{"name":"a","slug":"   "}`, "a", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, slug, desc, err := parseCategoryCreate(strings.NewReader(tc.body))
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if name != tc.wantName || slug != tc.wantSlug || desc != tc.wantDesc {
					t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", name, slug, desc, tc.wantName, tc.wantSlug, tc.wantDesc)
				}
				return
			}
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			if appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != tc.wantCode {
				t.Fatalf("got status=%d message=%q, want 400 %q", appErr.HTTPStatus, appErr.Message, tc.wantCode)
			}
		})
	}

	t.Run("nil body", func(t *testing.T) {
		if _, _, _, err := parseCategoryCreate(nil); err == nil {
			t.Fatal("nil body should be rejected")
		}
	})

	t.Run("oversized body", func(t *testing.T) {
		big := `{"name":"a","description":"` + strings.Repeat("x", categoryBodyMaxBytes) + `"}`
		_, _, _, err := parseCategoryCreate(strings.NewReader(big))
		var appErr *domain.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("err = %v, want *domain.AppError", err)
		}
		if appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
			t.Fatalf("got status=%d message=%q, want 413 request body too large", appErr.HTTPStatus, appErr.Message)
		}
	})
}

func TestCategorySlugConflictMapping(t *testing.T) {
	hit := &pgconn.PgError{Code: "23505", ConstraintName: categorySlugUniqueConstraint}
	if !isCategorySlugUniqueViolation(hit) {
		t.Fatal("23505 on categories_tenant_id_slug_key should match")
	}
	if isCategorySlugUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "categories_pkey"}) {
		t.Fatal("23505 on another constraint must not match")
	}
	if isCategorySlugUniqueViolation(&pgconn.PgError{Code: "23503", ConstraintName: categorySlugUniqueConstraint}) {
		t.Fatal("non-23505 code must not match")
	}
	if isCategorySlugUniqueViolation(nil) {
		t.Fatal("nil error must not match")
	}

	var appErr *domain.AppError
	if !errors.As(mapCategoryCreateError(hit), &appErr) || appErr.HTTPStatus != http.StatusConflict || appErr.Code != domain.ErrConflict || appErr.Message != "slug already exists" {
		t.Fatalf("duplicate slug should map to 409 slug already exists, got %#v", appErr)
	}

	other := errors.New("boom")
	if got := mapCategoryCreateError(other); got != other {
		t.Fatalf("unrelated error should pass through unchanged, got %v", got)
	}
}
