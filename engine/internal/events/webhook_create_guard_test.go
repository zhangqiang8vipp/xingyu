package events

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

func requireAppError(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var appErr *domain.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("error = %v, want *domain.AppError", err)
	}
	if appErr.HTTPStatus != status {
		t.Fatalf("error status = %d (%v), want %d", appErr.HTTPStatus, err, status)
	}
	if msg != "" && appErr.Message != msg {
		t.Fatalf("error message = %q, want %q", appErr.Message, msg)
	}
}

func TestNormalizeWebhookName(t *testing.T) {
	for _, blank := range []string{"", "   ", "\t\n"} {
		_, err := normalizeWebhookName(blank)
		requireAppError(t, err, http.StatusBadRequest, "name must not be empty")
	}
	if _, err := normalizeWebhookName(strings.Repeat("n", WebhookNameMaxRunes+1)); err == nil {
		t.Fatal("201-byte name must be rejected")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "name must be at most 200 characters")
	}
	if _, err := normalizeWebhookName(strings.Repeat("名", WebhookNameMaxRunes+1)); err == nil {
		t.Fatal("201-rune name must be rejected")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "name must be at most 200 characters")
	}
	got, err := normalizeWebhookName("  " + strings.Repeat("名", WebhookNameMaxRunes) + "  ")
	if err != nil {
		t.Fatalf("200-rune name must be accepted: %v", err)
	}
	if got != strings.Repeat("名", WebhookNameMaxRunes) {
		t.Fatalf("name = %q, want trimmed 200-rune value", got)
	}
	if got, err := normalizeWebhookName("  alerts  "); err != nil || got != "alerts" {
		t.Fatalf("name = (%q,%v), want trimmed alerts", got, err)
	}
}

func TestNormalizeWebhookTargetURL(t *testing.T) {
	for _, blank := range []string{"", "   "} {
		_, err := normalizeWebhookTargetURL(blank)
		requireAppError(t, err, http.StatusBadRequest, "target_url must not be empty")
	}
	prefix := "https://example.com/"
	exact := prefix + strings.Repeat("a", WebhookTargetURLMaxBytes-len(prefix))
	if len(exact) != WebhookTargetURLMaxBytes {
		t.Fatalf("fixture len = %d", len(exact))
	}
	if got, err := normalizeWebhookTargetURL("  " + exact + "  "); err != nil || got != exact {
		t.Fatalf("2048-byte url = (len=%d,%v), want trimmed exact", len(got), err)
	}
	_, err := normalizeWebhookTargetURL(exact + "a")
	requireAppError(t, err, http.StatusBadRequest, "target_url must be at most 2048 bytes")

	_, err = normalizeWebhookTargetURL("http://127.0.0.1:8080/hook")
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusUnprocessableEntity {
		t.Fatalf("loopback url error = %v, want 422 AppError", err)
	}
	if got, err := normalizeWebhookTargetURL("  https://example.com/hook  "); err != nil || got != "https://example.com/hook" {
		t.Fatalf("url = (%q,%v), want trimmed https url", got, err)
	}
}

func TestValidateWebhookUpdateSharesCreateBounds(t *testing.T) {
	str := func(s string) *string { return &s }
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str(strings.Repeat("n", WebhookNameMaxRunes+1))}); err == nil {
		t.Fatal("overlong update name must be rejected")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "name must be at most 200 characters")
	}
	prefix := "https://example.com/"
	overlong := prefix + strings.Repeat("a", WebhookTargetURLMaxBytes-len(prefix)+1)
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{TargetURL: str(overlong)}); err == nil {
		t.Fatal("overlong update target_url must be rejected")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "target_url must be at most 2048 bytes")
	}
}

func TestCreateWebhookGuards(t *testing.T) {
	ctx := context.Background()
	pc := &domain.PrincipalContext{TenantID: uuid.New()}
	const hook = "https://example.com/hook"

	// Nil receiver never panics.
	var nilSvc *WebhookService
	_, _, err := nilSvc.CreateWebhook(ctx, pc, "alerts", hook, nil, nil)
	requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")

	// Without a database pool every pure check still runs first and fails deterministically.
	svc := &WebhookService{}
	if _, _, err := svc.CreateWebhook(ctx, nil, "alerts", hook, nil, nil); err == nil {
		t.Fatal("nil principal must be rejected")
	} else {
		requireAppError(t, err, http.StatusUnauthorized, "unauthenticated")
	}
	for _, tc := range []struct {
		name, target string
		events       []string
		convs        []string
		status       int
		msg          string
	}{
		{"   ", hook, nil, nil, http.StatusBadRequest, "name must not be empty"},
		{strings.Repeat("n", WebhookNameMaxRunes+1), hook, nil, nil, http.StatusBadRequest, "name must be at most 200 characters"},
		{"alerts", "   ", nil, nil, http.StatusBadRequest, "target_url must not be empty"},
		{"alerts", strings.Repeat("https://example.com/", 200), nil, nil, http.StatusBadRequest, "target_url must be at most 2048 bytes"},
		{"alerts", "http://127.0.0.1:8080/hook", nil, nil, http.StatusUnprocessableEntity, ""},
		{"alerts", hook, []string{" "}, nil, http.StatusBadRequest, "subscribed_events must contain at least one event name"},
		{"alerts", hook, nil, []string{"not-a-uuid"}, http.StatusBadRequest, "conversation_ids entries must be uuids"},
		{"alerts", hook, nil, nil, http.StatusServiceUnavailable, "db unavailable"},
	} {
		_, _, err := svc.CreateWebhook(ctx, pc, tc.name, tc.target, tc.events, tc.convs)
		if err == nil {
			t.Fatalf("CreateWebhook(name=%q,target len=%d) must fail", tc.name, len(tc.target))
		}
		if tc.status == http.StatusUnprocessableEntity {
			var appErr *domain.AppError
			if !errors.As(err, &appErr) || appErr.HTTPStatus != tc.status || appErr.Code != domain.ErrSSRFBlocked {
				t.Fatalf("SSRF error = %v, want 422 %s", err, domain.ErrSSRFBlocked)
			}
			continue
		}
		requireAppError(t, err, tc.status, tc.msg)
	}

	// Constructor-built service with nil pool behaves the same as the zero value.
	_, _, err = NewWebhookService(nil, nil).CreateWebhook(ctx, pc, "  alerts  ", "  "+hook+"  ", nil, nil)
	requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestCreateWebhookSourceGuard(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	hookSrc := read("webhook.go")
	start := strings.Index(hookSrc, "func (w *WebhookService) CreateWebhook(")
	if start < 0 {
		t.Fatal("CreateWebhook not found")
	}
	end := strings.Index(hookSrc[start:], "\n}\n")
	if end < 0 {
		t.Fatal("CreateWebhook end not found")
	}
	body := hookSrc[start : start+end]
	order := []string{
		"if w == nil",
		"if pc == nil",
		"normalizeWebhookName(name)",
		"normalizeWebhookTargetURL(targetURL)",
		"NormalizeWebhookEvents(subscribed)",
		"NormalizeWebhookConversationIDs(conversationIDs)",
		"if w.appPool == nil",
		"w.appPool.WithTenantTx",
	}
	last := -1
	for _, token := range order {
		idx := strings.Index(body, token)
		if idx < 0 {
			t.Fatalf("CreateWebhook missing %q", token)
		}
		if idx <= last {
			t.Fatalf("CreateWebhook order broken at %q", token)
		}
		last = idx
	}
	if !strings.Contains(body, "pc.TenantID, normName, normTarget, security.SHA256Hex(secret)") {
		t.Fatal("INSERT must store the normalized name and target_url")
	}

	manageSrc := read("webhook_manage.go")
	for _, token := range []string{
		"const WebhookNameMaxRunes = 200",
		"const WebhookTargetURLMaxBytes = 2048",
		"func normalizeWebhookName(raw string) (string, error)",
		"func normalizeWebhookTargetURL(raw string) (string, error)",
		"if len(trimmed) > WebhookTargetURLMaxBytes",
		"if len([]rune(trimmed)) > WebhookNameMaxRunes",
	} {
		if !strings.Contains(manageSrc, token) {
			t.Fatalf("webhook_manage.go missing %q", token)
		}
	}
	updStart := strings.Index(manageSrc, "func validateWebhookUpdate(")
	updEnd := strings.Index(manageSrc[updStart:], "\n}\n")
	if updStart < 0 || updEnd < 0 {
		t.Fatal("validateWebhookUpdate not found")
	}
	upd := manageSrc[updStart : updStart+updEnd]
	if !strings.Contains(upd, "normalizeWebhookName(*in.Name)") || !strings.Contains(upd, "normalizeWebhookTargetURL(*in.TargetURL)") {
		t.Fatal("validateWebhookUpdate must delegate to the shared validators")
	}
	if strings.Contains(upd, "> 200") {
		t.Fatal("validateWebhookUpdate must not keep an inline 200-rune limit")
	}
}
