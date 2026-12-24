package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationLimit(t *testing.T) {
	cases := []struct {
		raw     string
		def     int
		want    int
		wantErr bool
	}{
		{"", 50, 50, false},
		{"   ", 30, 30, false},
		{"1", 50, 1, false},
		{"25", 50, 25, false},
		{" 100 ", 50, 100, false},
		{"0", 50, 0, true},
		{"-1", 50, 0, true},
		{"101", 50, 0, true},
		{"500", 30, 0, true},
		{"abc", 50, 0, true},
		{"12abc", 50, 0, true},
		{"1.5", 50, 0, true},
		{"+5", 50, 5, false},
	}
	for _, tc := range cases {
		got, err := parseConversationLimit(tc.raw, tc.def)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("parseConversationLimit(%q, %d) = %d, want error", tc.raw, tc.def, got)
			}
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("parseConversationLimit(%q) error type = %T, want *domain.AppError", tc.raw, err)
			}
			if appErr.HTTPStatus != 400 || appErr.Message != "limit must be between 1 and 100" {
				t.Fatalf("parseConversationLimit(%q) error = %d %q, want 400 limit must be between 1 and 100", tc.raw, appErr.HTTPStatus, appErr.Message)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseConversationLimit(%q, %d) unexpected error: %v", tc.raw, tc.def, err)
		}
		if got != tc.want {
			t.Fatalf("parseConversationLimit(%q, %d) = %d, want %d", tc.raw, tc.def, got, tc.want)
		}
	}
}

func TestConversationLimitOpenAPISummaries(t *testing.T) {
	raw, err := json.Marshal(OpenAPISpec(""))
	if err != nil {
		t.Fatalf("marshal OpenAPI: %v", err)
	}
	spec := string(raw)
	for _, want := range []string{
		"List DM/group/room conversations (cursor paginated; kind, project_id, q at most 200 chars (400 if longer), pinned, limit 1..100 default 50, cursor)",
		"only_open=true keeps open task cards; limit 1..100 default 50)",
		"Search message bodies within a conversation (q required, at most 200 chars (400 if longer), before, limit 1..100 default 30",
		"from_agent sender filter (agent handle: optional leading @, at most 64 bytes, no whitespace, else 400), before, limit 1..100 default 30)",
		"from_agent sender filter (agent handle: optional leading @, at most 64 bytes, no whitespace, else 400 from_agent must be an agent handle))",
		"for_agent addressed/mentioned agent filter (agent handle: optional leading @, at most 64 bytes, no whitespace, else 400 for_agent must be an agent handle), before=",
	} {
		if !strings.Contains(spec, want) {
			t.Fatalf("OpenAPI spec missing summary fragment %q", want)
		}
	}
}

func TestParseConversationForAgent(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"", ""},
		{"   ", ""},
		{"claude", "claude"},
		{" @Claude ", "claude"},
		{"Codex", "codex"},
		{"agent.one-2", "agent.one-2"},
	} {
		got, err := parseConversationForAgent(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("parseConversationForAgent(%q) = %q err=%v, want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"@", " @ ", "a b", "claude\tx", strings.Repeat("a", 65)} {
		_, err := parseConversationForAgent(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "for_agent must be an agent handle" {
			t.Fatalf("parseConversationForAgent(%q) err = %v, want 400 for_agent must be an agent handle", bad, err)
		}
	}
}

func TestConversationForAgentOpenAPISummary(t *testing.T) {
	raw, _ := json.Marshal(OpenAPISpec(""))
	spec := string(raw)
	for _, want := range []string{"for_agent=", "inbox view", "echoed as for_agent/reader"} {
		if !strings.Contains(spec, want) {
			t.Fatalf("OpenAPI message list summary missing %q", want)
		}
	}
}
