package doc

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// validateListLimit honors an explicit 1..50 limit and rejects out-of-range values with a
// 400 domain error instead of silently rewriting them to a fallback.
func TestValidateListLimit(t *testing.T) {
	for _, in := range []int{1, 2, 25, 50} {
		if err := validateListLimit(in); err != nil {
			t.Errorf("validateListLimit(%d) = %v, want nil", in, err)
		}
	}
	for _, in := range []int{0, -5, 51, 100} {
		err := validateListLimit(in)
		if err == nil {
			t.Errorf("validateListLimit(%d) = nil, want 400", in)
			continue
		}
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 50" {
			t.Errorf("validateListLimit(%d) = %v, want 400 limit must be between 1 and 50", in, err)
		}
	}
}

// The proposal/conflict list methods reject out-of-range limits before touching the database
// (a zero Service has nil pool/auth; reaching them would panic).
func TestListMethodsRejectOutOfRangeLimitBeforeDB(t *testing.T) {
	s := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	docID := uuid.New()
	ctx := context.Background()
	for _, limit := range []int{0, -1, 51} {
		cases := map[string]func() error{
			"ListProposals":     func() error { _, err := s.ListProposals(ctx, pc, docID, limit); return err },
			"ListConflicts":     func() error { _, err := s.ListConflicts(ctx, pc, docID, limit); return err },
			"ListOpenProposals": func() error { _, err := s.ListOpenProposals(ctx, pc, limit); return err },
			"ListOpenConflicts": func() error { _, err := s.ListOpenConflicts(ctx, pc, limit); return err },
		}
		for name, call := range cases {
			err := call()
			var ae *domain.AppError
			if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 50" {
				t.Errorf("%s(limit=%d) = %v, want 400 limit must be between 1 and 50", name, limit, err)
			}
		}
	}
}

// ListPage validates 1..100 before authorizing/querying, and an empty space list is a no-op.
func TestListPageValidatesLimitBeforeAccess(t *testing.T) {
	s := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	ctx := context.Background()
	for _, limit := range []int{0, -1, 101} {
		_, _, err := s.ListPage(ctx, pc, []uuid.UUID{uuid.New()}, limit, nil)
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "limit must be between 1 and 100" {
			t.Errorf("ListPage(limit=%d) = %v, want 400 limit must be between 1 and 100", limit, err)
		}
	}
	docs, hasMore, err := s.ListPage(ctx, pc, nil, 10, nil)
	if err != nil || hasMore || len(docs) != 0 {
		t.Errorf("ListPage(no spaces) = len=%d hasMore=%v err=%v, want empty/false/nil", len(docs), hasMore, err)
	}
}
