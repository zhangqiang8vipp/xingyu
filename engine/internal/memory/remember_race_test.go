package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestIsIdempotencyUniqueViolation(t *testing.T) {
	if !isIdempotencyUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: idempotencyUniqueIndex}) {
		t.Fatal("23505 on the idempotency unique index must match")
	}
	for _, other := range []*pgconn.PgError{
		{Code: "23505", ConstraintName: "agent_memories_pkey"},
		{Code: "23503", ConstraintName: idempotencyUniqueIndex},
	} {
		if isIdempotencyUniqueViolation(other) {
			t.Errorf("unrelated PgError %+v must not match", other)
		}
	}
	if isIdempotencyUniqueViolation(nil) {
		t.Fatal("nil error must not match")
	}
	if idempotencyUniqueIndex != "uq_agent_memories_owner_idem_hash" {
		t.Fatalf("unexpected index name %q", idempotencyUniqueIndex)
	}
}

func TestRememberIdempotencyRaceRecoveryGuard(t *testing.T) {
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	svc := read("service.go")
	for _, want := range []string{
		"const idempotencyUniqueIndex = \"uq_agent_memories_owner_idem_hash\"",
		"var errIdempotencyUniqueViolation = errors.New(\"memory idempotency key conflict\")",
		"pgErr.Code == \"23505\" && pgErr.ConstraintName == idempotencyUniqueIndex",
		"func lookupRememberByIdempotency(ctx context.Context, tx pgx.Tx, ownerID uuid.UUID, idemHash string) (*RememberResult, error) {",
		"if idemHash != \"\" && isIdempotencyUniqueViolation(err) {",
		"return errIdempotencyUniqueViolation",
		"if errors.Is(err, errIdempotencyUniqueViolation) {",
		"// A concurrent retry with the same owner and idempotency_key won the unique index race;",
		"replay, err := lookupRememberByIdempotency(ctx, tx, ownerID, idemHash)",
		"r, qerr := lookupRememberByIdempotency(ctx, tx, ownerID, idemHash)",
	} {
		if !strings.Contains(svc, want) {
			t.Errorf("memory idempotency race guard missing %q", want)
		}
	}
	if strings.Contains(svc, "IdempotencyKey,") {
		t.Error("raw idempotency key must never be passed as a query parameter")
	}

	sql := read("..", "..", "migrations", "0035_agent_memories_idempotency_unique.sql")
	for _, want := range []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_memories_owner_idem_hash",
		"ON agent_memories (tenant_id, owner_principal_id, source_hash)",
		"WHERE source_hash LIKE 'idem:%';",
		"DROP INDEX IF EXISTS uq_agent_memories_owner_idem_hash;",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("migration 0035 missing %q", want)
		}
	}
}
