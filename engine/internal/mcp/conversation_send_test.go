package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestConversationSendValidatesConversationID(t *testing.T) {
	s := &Server{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	// Malformed conversation_id is rejected before any DB access.
	raw, _ := json.Marshal(map[string]any{"conversation_id": "not-a-uuid", "body": "hello"})
	_, err := s.handleConversationSend(context.Background(), pc, raw)
	var de *domain.AppError
	if !errors.As(err, &de) {
		t.Fatalf("expected domain error, got %v", err)
	}
	if de.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%v)", de.HTTPStatus, err)
	}

	// Well-formed conversation_id without a DB fails closed with 503 instead of panicking.
	raw, _ = json.Marshal(map[string]any{"conversation_id": uuid.New().String(), "body": "hello"})
	_, err = s.handleConversationSend(context.Background(), pc, raw)
	if !errors.As(err, &de) {
		t.Fatalf("expected domain error, got %v", err)
	}
	if de.HTTPStatus != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (%v)", de.HTTPStatus, err)
	}
}

func TestRoomPostConversationRoomWithoutDB(t *testing.T) {
	s := &Server{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	// Room-only conversation_send (no conversation_id) still reaches handleRoomPost and fails
	// closed when the DB is unavailable rather than panicking on the conversation lookup.
	raw, _ := json.Marshal(map[string]any{"room": uuid.New().String(), "body": "hi"})
	_, err := s.handleConversationSend(context.Background(), pc, raw)
	var de *domain.AppError
	if !errors.As(err, &de) {
		t.Fatalf("expected domain error, got %v", err)
	}
	if de.HTTPStatus != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (%v)", de.HTTPStatus, err)
	}
}
