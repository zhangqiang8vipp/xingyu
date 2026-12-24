package workflowtpl

import (
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeCategoryFilter(t *testing.T) {
	for _, blank := range []string{"", "   ", "\t\n"} {
		got, err := NormalizeCategoryFilter(blank)
		if err != nil || got != "" {
			t.Fatalf("NormalizeCategoryFilter(%q) = %q, %v; want empty, nil", blank, got, err)
		}
	}
	for raw, want := range map[string]string{
		"engineering":           "engineering",
		"  ENGINEERING ":        "engineering",
		"ops":                   "ops",
		"a":                     "a",
		"team-1_notes":          "team-1_notes",
		strings.Repeat("a", 32): strings.Repeat("a", 32),
		strings.Repeat("Z", 32): strings.Repeat("z", 32),
	} {
		got, err := NormalizeCategoryFilter(raw)
		if err != nil || got != want {
			t.Errorf("NormalizeCategoryFilter(%q) = %q, %v; want %q, nil", raw, got, err, want)
		}
	}
	invalid := []string{
		strings.Repeat("a", 33),
		"bad cat",
		"a/b",
		"-leading",
		"_leading",
		"中文",
		"eng\nops",
		"eng.ops",
		"ops!",
	}
	for _, raw := range invalid {
		got, err := NormalizeCategoryFilter(raw)
		if got != "" {
			t.Errorf("NormalizeCategoryFilter(%q) returned value %q", raw, got)
		}
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "category must match [a-z0-9][a-z0-9_-]{0,31}" {
			t.Errorf("NormalizeCategoryFilter(%q) err = %#v, want 400 category must match [a-z0-9][a-z0-9_-]{0,31}", raw, err)
		}
	}
}
