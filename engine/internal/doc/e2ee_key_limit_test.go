package doc

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestRegisterE2EEKeyLimitConstants(t *testing.T) {
	if E2EEKeyActiveMaxPerPrincipal != 32 || E2EEKeyTotalMaxPerPrincipal != 200 {
		t.Fatalf("E2EE key caps = %d/%d, want 32/200", E2EEKeyActiveMaxPerPrincipal, E2EEKeyTotalMaxPerPrincipal)
	}
}

// RegisterE2EEKey validates kid/label sizes before decoding the SM2 key or
// touching the database: the zero Service (nil pool) would panic otherwise.
func TestRegisterE2EEKeyRejectsOversizedKidAndLabelBeforeDB(t *testing.T) {
	s := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	ctx := context.Background()

	_, err := s.RegisterE2EEKey(ctx, pc, RegisterE2EEKeyInput{KID: strings.Repeat("k", 129), PublicKey: "bad"})
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "kid must be at most 128 bytes" {
		t.Errorf("oversized kid = %v, want 400 kid must be at most 128 bytes", err)
	}

	_, err = s.RegisterE2EEKey(ctx, pc, RegisterE2EEKeyInput{KID: "ok", Label: strings.Repeat("标", 121), PublicKey: "bad"})
	ae = nil
	if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "label must be at most 120 characters" {
		t.Errorf("oversized label = %v, want 400 label must be at most 120 characters", err)
	}

	// Boundary values pass validation and reach the SM2 parser.
	for _, in := range []RegisterE2EEKeyInput{
		{KID: strings.Repeat("k", 128), PublicKey: "bad"},
		{KID: "ok", Label: strings.Repeat("标", 120), PublicKey: "bad"},
	} {
		_, err := s.RegisterE2EEKey(ctx, pc, in)
		ae = nil
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || !strings.HasPrefix(ae.Message, "invalid SM2 public key") {
			t.Errorf("boundary input = %v, want invalid SM2 public key", err)
		}
	}
}

func TestRegisterE2EEKeyLimitSQLGuard(t *testing.T) {
	raw, err := os.ReadFile("e2ee.go")
	if err != nil {
		t.Fatalf("read e2ee.go: %v", err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"E2EEKeyActiveMaxPerPrincipal = 32",
		"E2EEKeyTotalMaxPerPrincipal  = 200",
		"SELECT pg_advisory_xact_lock(hashtext('e2ee_keys:' || $1::text))",
		"SELECT COUNT(*) FILTER (WHERE status = 'active' AND kid <> $2)",
		"COUNT(*) FILTER (WHERE kid <> $2)",
		"FROM user_e2ee_keys WHERE principal_id = $1",
		"if keyActive >= E2EEKeyActiveMaxPerPrincipal {",
		`domain.NewError(http.StatusConflict, domain.ErrConflict, fmt.Sprintf("active E2EE key limit reached (max %d); rotate or revoke a key first", E2EEKeyActiveMaxPerPrincipal), nil)`,
		"if keyTotal >= E2EEKeyTotalMaxPerPrincipal {",
		`domain.NewError(http.StatusConflict, domain.ErrConflict, fmt.Sprintf("E2EE key limit reached (max %d); reuse an existing kid", E2EEKeyTotalMaxPerPrincipal), nil)`,
		`if len(kid) > 128 {`,
		`if utf8.RuneCountInString(label) > 120 {`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("E2EE key limit guard missing %q", want)
		}
	}
	if strings.Contains(text, "pg_advisory_lock(") {
		t.Error("E2EE key guard must use transaction-scoped pg_advisory_xact_lock only")
	}
}
