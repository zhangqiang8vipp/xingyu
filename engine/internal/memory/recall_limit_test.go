package memory

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// Recall validates the 1..30 limit (after the enum checks, before any DB access): the zero
// Service (nil pool) would panic if the query ran first.
func TestRecallRejectsOutOfRangeLimitBeforeDB(t *testing.T) {
	s := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	ctx := context.Background()
	for _, limit := range []int{0, -1, 31, 100} {
		_, err := s.Recall(ctx, pc, RecallInput{Limit: limit})
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 30" {
			t.Errorf("Recall(limit=%d) = %v, want 400 limit must be between 1 and 30", limit, err)
		}
	}
	// Enum validation keeps priority over the limit check.
	_, err := s.Recall(ctx, pc, RecallInput{Limit: 0, ScopeType: "bogus"})
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.Message != "scope_type must be one of user, workspace, space, task" {
		t.Errorf("Recall(bad scope_type) = %v, want 400 scope_type message", err)
	}
}
