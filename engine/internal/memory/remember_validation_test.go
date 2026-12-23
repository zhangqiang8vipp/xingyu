package memory

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// ValidateRememberInput fills defaults, trims enum fields, accepts every value allowed by the
// agent_memories CHECK constraints and rejects anything else with a strict 400.
func TestValidateRememberInput(t *testing.T) {
	var in RememberInput
	if err := ValidateRememberInput(&in); err != nil {
		t.Fatalf("empty input unexpected error: %v", err)
	}
	if in.MemoryType != "semantic" || in.ScopeType != "user" || in.SourceType != "agent_inferred" {
		t.Fatalf("defaults mapped to %+v", in)
	}

	in = RememberInput{MemoryType: " procedural ", ScopeType: " space ", SourceType: " document_extract "}
	if err := ValidateRememberInput(&in); err != nil {
		t.Fatalf("trimmed valid input unexpected error: %v", err)
	}
	if in.MemoryType != "procedural" || in.ScopeType != "space" || in.SourceType != "document_extract" {
		t.Fatalf("trimmed values mapped to %+v", in)
	}

	for _, mt := range []string{"episodic", "semantic", "procedural", "contextual"} {
		v := RememberInput{MemoryType: mt}
		if err := ValidateRememberInput(&v); err != nil {
			t.Errorf("memory_type=%q unexpected error: %v", mt, err)
		}
	}
	for _, st := range []string{"user", "workspace", "space", "task"} {
		v := RememberInput{ScopeType: st}
		if err := ValidateRememberInput(&v); err != nil {
			t.Errorf("scope_type=%q unexpected error: %v", st, err)
		}
	}
	for _, src := range []string{"user_explicit", "agent_inferred", "document_extract", "task_event"} {
		v := RememberInput{SourceType: src}
		if err := ValidateRememberInput(&v); err != nil {
			t.Errorf("source_type=%q unexpected error: %v", src, err)
		}
	}

	for _, mt := range []string{"decision", "rule", "SEMANTIC", "working", "   "} {
		v := RememberInput{MemoryType: mt}
		err := ValidateRememberInput(&v)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "memory_type must be one of episodic, semantic, procedural, contextual" {
			t.Errorf("memory_type=%q: err=%#v", mt, err)
		}
	}
	for _, st := range []string{"project", "org", "tenant", "USER", "   "} {
		v := RememberInput{ScopeType: st}
		err := ValidateRememberInput(&v)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "scope_type must be one of user, workspace, space, task" {
			t.Errorf("scope_type=%q: err=%#v", st, err)
		}
	}
	for _, src := range []string{"agent", "user", "inferred", "AGENT_INFERRED", "   "} {
		v := RememberInput{SourceType: src}
		err := ValidateRememberInput(&v)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "source_type must be one of user_explicit, agent_inferred, document_extract, task_event" {
			t.Errorf("source_type=%q: err=%#v", src, err)
		}
	}
}

// Remember rejects invalid enums before touching the nil pool (a DB access would panic).
func TestRememberRejectsInvalidEnumsBeforeDB(t *testing.T) {
	svc := NewService(nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	base := func() RememberInput {
		return RememberInput{CanonicalKey: "k", Content: map[string]any{"v": "x"}}
	}
	cases := []struct {
		mutate func(*RememberInput)
		want   string
	}{
		{func(v *RememberInput) { v.MemoryType = "decision" }, "memory_type must be one of episodic, semantic, procedural, contextual"},
		{func(v *RememberInput) { v.ScopeType = "project" }, "scope_type must be one of user, workspace, space, task"},
		{func(v *RememberInput) { v.SourceType = "agent" }, "source_type must be one of user_explicit, agent_inferred, document_extract, task_event"},
		// Enum validation wins over the missing canonical_key check.
		{func(v *RememberInput) { v.MemoryType = "rule"; v.CanonicalKey = "" }, "memory_type must be one of"},
	}
	for _, tc := range cases {
		in := base()
		tc.mutate(&in)
		_, err := svc.Remember(context.Background(), pc, in)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || !strings.Contains(appErr.Message, tc.want) {
			t.Errorf("Remember(%+v): err=%#v, want 400 %s", in, err, tc.want)
		}
	}
}

func TestValidateRememberInputTrimsDefaultsWhenWhitespace(t *testing.T) {
	// A whitespace-only enum is not silently defaulted: it is rejected as an invalid value.
	if err := ValidateRememberInput(&RememberInput{ScopeType: "  "}); err == nil {
		t.Fatal("whitespace-only scope_type: expected error")
	}
}
