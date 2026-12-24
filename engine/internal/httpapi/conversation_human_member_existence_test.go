package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/xingyu/engine/internal/domain"
)

type stubHumanMemberRow struct {
	scanErr error
	scanned *int
}

func (r stubHumanMemberRow) Scan(dest ...any) error {
	if r.scanned != nil {
		*r.scanned = *r.scanned + 1
	}
	if r.scanErr != nil {
		return r.scanErr
	}
	if len(dest) == 1 {
		if p, ok := dest[0].(*int); ok {
			*p = 1
		}
	}
	return nil
}

type stubHumanMemberQuerier struct {
	rows []stubHumanMemberRow
	next int
	sqls []string
	args [][]any
}

func (q *stubHumanMemberQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	q.sqls = append(q.sqls, sql)
	q.args = append(q.args, args)
	if q.next >= len(q.rows) {
		return stubHumanMemberRow{scanErr: errors.New("unexpected QueryRow")}
	}
	r := q.rows[q.next]
	q.next++
	return r
}

func TestRequireActiveHumanMembersSkipsAgents(t *testing.T) {
	q := &stubHumanMemberQuerier{}
	members := []conversationMemberInput{{Type: "agent", ID: "claude"}, {Type: "agent", ID: "codex"}}
	if err := requireActiveHumanMembers(context.Background(), q, members); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(q.sqls) != 0 {
		t.Fatalf("agent-only members must not query principals, got %d queries", len(q.sqls))
	}
}

func TestRequireActiveHumanMembersAcceptsActiveHuman(t *testing.T) {
	humanID := uuid.New()
	scanned := 0
	q := &stubHumanMemberQuerier{rows: []stubHumanMemberRow{{scanned: &scanned}}}
	members := []conversationMemberInput{{Type: "human", ID: humanID.String()}, {Type: "agent", ID: "claude"}}
	if err := requireActiveHumanMembers(context.Background(), q, members); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(q.sqls) != 1 || scanned != 1 {
		t.Fatalf("want exactly one lookup, got %d queries / %d scans", len(q.sqls), scanned)
	}
	if !strings.Contains(q.sqls[0], "principal_type = 'user'") || !strings.Contains(q.sqls[0], "status = 'active'") {
		t.Fatalf("lookup must require an active user principal, got SQL %q", q.sqls[0])
	}
	if len(q.args[0]) != 1 || q.args[0][0] != humanID {
		t.Fatalf("lookup arg = %v, want %s", q.args[0], humanID)
	}
}

func TestRequireActiveHumanMembersRejectsUnknownHuman(t *testing.T) {
	humanID := uuid.New()
	q := &stubHumanMemberQuerier{rows: []stubHumanMemberRow{{scanErr: pgx.ErrNoRows}}}
	err := requireActiveHumanMembers(context.Background(), q, []conversationMemberInput{{Type: "human", ID: humanID.String()}})
	ae, ok := err.(*domain.AppError)
	if !ok {
		t.Fatalf("want *domain.AppError, got %v", err)
	}
	if ae.HTTPStatus != http.StatusNotFound || ae.Code != domain.ErrNotFound {
		t.Fatalf("want 404 %s, got %d %s", domain.ErrNotFound, ae.HTTPStatus, ae.Code)
	}
	if ae.Message != "human member not found: "+humanID.String() {
		t.Fatalf("message = %q", ae.Message)
	}
}

func TestRequireActiveHumanMembersChecksEveryHuman(t *testing.T) {
	first := uuid.New()
	second := uuid.New()
	scanned := 0
	q := &stubHumanMemberQuerier{rows: []stubHumanMemberRow{{scanned: &scanned}, {scanErr: pgx.ErrNoRows}}}
	err := requireActiveHumanMembers(context.Background(), q, []conversationMemberInput{
		{Type: "human", ID: first.String()}, {Type: "agent", ID: "claude"}, {Type: "human", ID: second.String()},
	})
	ae, ok := err.(*domain.AppError)
	if !ok || ae.HTTPStatus != http.StatusNotFound {
		t.Fatalf("want 404 for the second human, got %v", err)
	}
	if ae.Message != "human member not found: "+second.String() {
		t.Fatalf("message = %q", ae.Message)
	}
	if scanned != 1 || len(q.sqls) != 2 {
		t.Fatalf("want lookups for both humans, got %d queries / %d scans", len(q.sqls), scanned)
	}
}

func TestRequireActiveHumanMembersRejectsMalformedHumanID(t *testing.T) {
	q := &stubHumanMemberQuerier{}
	for _, id := range []string{"not-a-uuid", uuid.Nil.String()} {
		err := requireActiveHumanMembers(context.Background(), q, []conversationMemberInput{{Type: "human", ID: id}})
		ae, ok := err.(*domain.AppError)
		if !ok || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "invalid human member id" {
			t.Fatalf("id %q: want 400 invalid human member id, got %v", id, err)
		}
	}
	if len(q.sqls) != 0 {
		t.Fatalf("malformed human ids must be rejected before querying, got %d queries", len(q.sqls))
	}
}

func TestRequireActiveHumanMembersPropagatesQueryError(t *testing.T) {
	boom := errors.New("boom")
	q := &stubHumanMemberQuerier{rows: []stubHumanMemberRow{{scanErr: boom}}}
	err := requireActiveHumanMembers(context.Background(), q, []conversationMemberInput{{Type: "human", ID: uuid.New().String()}})
	if !errors.Is(err, boom) {
		t.Fatalf("want query error propagated, got %v", err)
	}
}
