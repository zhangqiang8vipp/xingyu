package doc

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// ListHistory validates the 1..50 limit before touching the document or the database: the zero
// Service (nil pool/auth) would panic if the lookup ran first.
func TestListHistoryRejectsOutOfRangeLimitBeforeDB(t *testing.T) {
	s := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	ctx := context.Background()
	for _, limit := range []int{0, -1, 51, 100} {
		_, err := s.ListHistory(ctx, pc, uuid.New(), limit)
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 50" {
			t.Errorf("ListHistory(limit=%d) = %v, want 400 limit must be between 1 and 50", limit, err)
		}
	}
}
