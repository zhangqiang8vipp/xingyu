package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

// Bounds for POST /api/v1/categories. The request body is already capped by
// the compact mutation body limit middleware; these per-field limits reject
// overlong or malformed metadata with 400 instead of letting it reach the
// database (or returning untrimmed values in the response).
const (
	categoryNameMaxRunes        = 120
	categorySlugMaxRunes        = 64
	categoryDescriptionMaxRunes = 1000
	categoryBodyMaxBytes        = 64 << 10

	categorySlugUniqueConstraint = "categories_tenant_id_slug_key"
)

// parseCategoryCreate decodes and validates the JSON body of POST /categories.
// It returns trimmed name/slug/description. An empty or missing slug is
// allowed (the handler generates one). Malformed JSON, a missing name, or
// overlong/invalid values return *domain.AppError with HTTP 400 (413 for an
// oversized body).
func parseCategoryCreate(body io.Reader) (string, string, string, error) {
	if body == nil {
		return "", "", "", categoryBadRequest("name required")
	}
	raw, err := io.ReadAll(io.LimitReader(body, categoryBodyMaxBytes+1))
	if err != nil {
		return "", "", "", categoryBadRequest("invalid JSON")
	}
	if len(raw) > categoryBodyMaxBytes {
		return "", "", "", domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return "", "", "", categoryBadRequest("name required")
	}
	var in struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", "", "", categoryBadRequest("invalid JSON")
	}
	name := strings.TrimSpace(in.Name)
	slug := strings.TrimSpace(in.Slug)
	description := strings.TrimSpace(in.Description)
	if name == "" {
		return "", "", "", categoryBadRequest("name required")
	}
	if utf8.RuneCountInString(name) > categoryNameMaxRunes {
		return "", "", "", categoryBadRequest("name must be at most 120 characters")
	}
	if utf8.RuneCountInString(description) > categoryDescriptionMaxRunes {
		return "", "", "", categoryBadRequest("description must be at most 1000 characters")
	}
	if slug != "" {
		if utf8.RuneCountInString(slug) > categorySlugMaxRunes {
			return "", "", "", categoryBadRequest("slug must be at most 64 characters")
		}
		for _, r := range slug {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				continue
			}
			return "", "", "", categoryBadRequest("slug must contain only ASCII letters, digits, hyphens, or underscores")
		}
	}
	return name, slug, description, nil
}

func categoryBadRequest(msg string) *domain.AppError {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

// isCategorySlugUniqueViolation reports whether err is a PostgreSQL unique
// violation on categories(tenant_id, slug), i.e. the slug is already taken in
// the current tenant.
func isCategorySlugUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23505" && pgErr.ConstraintName == categorySlugUniqueConstraint
}

// mapCategoryCreateError converts a duplicate slug race into a 409 Conflict so
// callers can present "slug already exists" rather than an internal error.
func mapCategoryCreateError(err error) error {
	if isCategorySlugUniqueViolation(err) {
		return domain.NewError(http.StatusConflict, domain.ErrConflict, "slug already exists", nil)
	}
	return err
}
