package mcp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xingyu/engine/internal/domain"
)

func TestEvaluateConversationPostGate(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	future := now.Add(time.Minute)
	base := conversationPostGate{Kind: "group", HasMembership: true, Role: "member", FromAgent: "helper"}

	if err := evaluateConversationPostGate(base, now); err != nil {
		t.Fatalf("plain member post must pass: %v", err)
	}
	// Archived blocks everyone (members and non-members alike), group only.
	g := base
	g.Archived = true
	if err := evaluateConversationPostGate(g, now); err == nil || !strings.Contains(err.Error(), "group is archived") {
		t.Fatalf("archived group must reject, got %v", err)
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusForbidden {
		t.Fatalf("archived err = %v, want 403", err)
	}
	g.Kind = "dm"
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("archived flag on dm should not gate: %v", err)
	}
	// Readonly member cannot send; non-membership posts stay allowed.
	g = base
	g.Role = "readonly"
	if err := evaluateConversationPostGate(g, now); err == nil || !strings.Contains(err.Error(), "readonly members cannot send messages") {
		t.Fatalf("readonly must reject, got %v", err)
	}
	g.HasMembership = false
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("non-membership post should not be gated by role: %v", err)
	}
	// Per-member mute: active until rejects, expired until passes.
	g = base
	g.Muted = true
	g.MutedUntil = &future
	if err := evaluateConversationPostGate(g, now); err == nil || !strings.Contains(err.Error(), "you are muted in this conversation") {
		t.Fatalf("active mute must reject, got %v", err)
	}
	g.MutedUntil = &past
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("expired mute should pass: %v", err)
	}
	g.MutedUntil = nil
	if err := evaluateConversationPostGate(g, now); err == nil {
		t.Fatal("indefinite mute must reject")
	}
	// Group muted-all: member blocked while active or indefinite, owner/admin bypass, expired passes.
	g = base
	g.MutedAll = true
	if err := evaluateConversationPostGate(g, now); err == nil || !strings.Contains(err.Error(), "group is muted by an admin") {
		t.Fatalf("muted-all must reject member, got %v", err)
	}
	g.MutedAllUntil = &past
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("expired muted-all should pass: %v", err)
	}
	g.MutedAllUntil = &future
	for _, role := range []string{"owner", "admin", "OWNER"} {
		g.Role = role
		if err := evaluateConversationPostGate(g, now); err != nil {
			t.Fatalf("muted-all must not block %s: %v", role, err)
		}
	}
	g.Role = "member"
	g.Kind = "dm"
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("muted-all only applies to groups: %v", err)
	}
	// Slow mode: human post inside the window is 429, outside passes; agent posts and owner/admin bypass.
	g = base
	g.SlowModeSeconds = 30
	g.ElapsedSeconds = 10.4
	g.FromAgent = "human"
	if err := evaluateConversationPostGate(g, now); err == nil || !strings.Contains(err.Error(), "slow mode: wait 19s") {
		t.Fatalf("slow mode must reject with ceil wait, got %v", err)
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusTooManyRequests {
		t.Fatalf("slow mode err = %v, want 429", err)
	}
	g.ElapsedSeconds = 30
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("slow mode elapsed should pass: %v", err)
	}
	g.ElapsedSeconds = 29.5
	if err := evaluateConversationPostGate(g, now); err == nil || !strings.Contains(err.Error(), "slow mode: wait 1s") {
		t.Fatalf("slow mode wait must be at least 1s, got %v", err)
	}
	g.ElapsedSeconds = 0
	g.FromAgent = "helper"
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("agent posts bypass slow mode: %v", err)
	}
	g.FromAgent = "human"
	g.Role = "admin"
	if err := evaluateConversationPostGate(g, now); err != nil {
		t.Fatalf("admins bypass slow mode: %v", err)
	}
}
