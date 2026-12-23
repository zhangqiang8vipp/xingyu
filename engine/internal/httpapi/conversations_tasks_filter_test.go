package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationTaskLimit(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"", 50},
		{"   ", 50},
		{"1", 1},
		{" 25 ", 25},
		{"200", 200},
		{"201", 200},
		{"500", 200},
		{"0", 50},
		{"-3", 50},
		{"abc", 50},
		{"12abc", 12},
	}
	for _, tc := range cases {
		if got := parseConversationTaskLimit(tc.raw); got != tc.want {
			t.Fatalf("parseConversationTaskLimit(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestParseConversationTaskBefore(t *testing.T) {
	id := uuid.New()
	for _, raw := range []string{id.String(), " " + strings.ToUpper(id.String()) + " "} {
		got, err := parseConversationTaskBefore(raw)
		if err != nil || got != id {
			t.Fatalf("parseConversationTaskBefore(%q) = %v err=%v, want %s", raw, got, err, id)
		}
	}
	for _, raw := range []string{"", "   "} {
		got, err := parseConversationTaskBefore(raw)
		if err != nil || got != uuid.Nil {
			t.Fatalf("parseConversationTaskBefore(%q) = %v err=%v, want nil uuid", raw, got, err)
		}
	}
	for _, bad := range []string{"not-a-uuid", "123", uuid.Nil.String(), "00000000-0000-0000-0000-000000000000"} {
		_, err := parseConversationTaskBefore(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "before must be a uuid" {
			t.Fatalf("bad before %q err = %v, want 400 before must be a uuid", bad, err)
		}
	}
}

func TestConversationTasksOpenAPIPagination(t *testing.T) {
	spec := OpenAPISpec("")
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal openapi: %v", err)
	}
	for _, want := range []string{
		"List task cards in a conversation newest first",
		"for_agent addressed/mentioned agent filter",
		"returns limit/has_more/next_cursor)",
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("openapi missing tasks pagination summary %s", want)
		}
	}
}
