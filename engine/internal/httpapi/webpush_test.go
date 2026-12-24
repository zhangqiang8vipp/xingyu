package httpapi

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func newWebPushTestRouter() *Router {
	return &Router{svc: Services{WebPush: events.NewWebPushService(nil, "", "", "")}}
}

func writerPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
		ToolProfiles: []string{"writer"},
		RequestID:    "req-webpush-test",
	}
}

func readerPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true},
		RequestID: "req-webpush-test",
	}
}

func decodeErr(t *testing.T, rec *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code, body.Error.Message
}

func TestWebPushMutationsRequireWriterProfile(t *testing.T) {
	r := newWebPushTestRouter()
	pc := readerPC()
	// A reader-profile PAT may not register or delete push subscriptions; the profile guard runs
	// before body/id parsing or DB access.
	for name, fn := range map[string]func(http.ResponseWriter, *http.Request, *domain.PrincipalContext){
		"upsert": r.upsertWebPushSubscription,
		"delete": r.deleteWebPushSubscription,
	} {
		var req *http.Request
		if name == "upsert" {
			req = httptest.NewRequest(http.MethodPost, "/api/v1/webpush/subscriptions", strings.NewReader(`{"endpoint":"https://fcm.googleapis.com/fcm/send/abc"}`))
		} else {
			req = httptest.NewRequest(http.MethodDelete, "/api/v1/webpush/subscriptions?id="+uuid.NewString(), nil)
		}
		rec := httptest.NewRecorder()
		fn(rec, req, pc)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403", name, rec.Code)
		}
		code, msg := decodeErr(t, rec)
		if code != domain.ErrScopeInsufficient || msg != "writer profile required" {
			t.Fatalf("%s: error = %s %q", name, code, msg)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: missing Cache-Control no-store", name)
		}
	}
}

func TestWebPushReadEndpointsRequireReadScope(t *testing.T) {
	r := newWebPushTestRouter()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), RequestID: "req-test"}
	for name, fn := range map[string]func(http.ResponseWriter, *http.Request, *domain.PrincipalContext){
		"public-key": r.webPushPublicKey,
		"list":       r.listWebPushSubscriptions,
	} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webpush", nil), pc)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s without knowledge:read: status = %d, want 403", name, rec.Code)
		}
	}
	// With the read scope and an unconfigured VAPID key, endpoints report disabled cleanly.
	okPC := readerPC()
	rec := httptest.NewRecorder()
	r.webPushPublicKey(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webpush/public-key", nil), okPC)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("public-key disabled response = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	(&Router{}).listWebPushSubscriptions(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webpush/subscriptions", nil), okPC)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"subscriptions":[]`) {
		t.Fatalf("list disabled response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestUpsertWebPushSubscriptionValidationBeforeDB(t *testing.T) {
	r := newWebPushTestRouter()
	pc := writerPC()
	for _, bad := range []string{
		`{}`,
		`{"endpoint":"http://fcm.googleapis.com/fcm/send/abc"}`,
		`{"endpoint":"https://127.0.0.1/push"}`,
		`{"endpoint":"https://169.254.169.254/latest/meta-data"}`,
		`{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","keys":{"p256dh":"bad","auth":"bad"}}`,
	} {
		rec := httptest.NewRecorder()
		r.upsertWebPushSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/v1/webpush/subscriptions", strings.NewReader(bad)), pc)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400 (%s)", bad, rec.Code, rec.Body.String())
		}
		if code, _ := decodeErr(t, rec); code != domain.ErrBadRequest {
			t.Fatalf("body %s: code = %s", bad, code)
		}
	}
}

func TestUpsertWebPushSubscriptionDoesNotLeakDBError(t *testing.T) {
	r := newWebPushTestRouter()
	rec := httptest.NewRecorder()
	// Valid input reaches the nil-pool guard and must surface as a generic 500, never a 400 echo.
	body := `{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","keys":{"p256dh":"` + validP256dhForTest(t) + `","auth":"` + validAuthForTest(t) + `"}}`
	r.upsertWebPushSubscription(rec, httptest.NewRequest(http.MethodPost, "/api/v1/webpush/subscriptions", strings.NewReader(body)), writerPC())
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	code, msg := decodeErr(t, rec)
	if code != domain.ErrInternal || msg != "internal server error" {
		t.Fatalf("error = %s %q, want generic internal error", code, msg)
	}
}

func TestDeleteWebPushSubscriptionValidation(t *testing.T) {
	r := newWebPushTestRouter()
	pc := writerPC()
	cases := []struct {
		name   string
		target string
		body   string
	}{
		{"bad query id", "/api/v1/webpush/subscriptions?id=not-a-uuid", ""},
		{"nil query id", "/api/v1/webpush/subscriptions?id=" + uuid.Nil.String(), ""},
		{"bad body id", "/api/v1/webpush/subscriptions", `{"id":"not-a-uuid"}`},
		{"nil body id", "/api/v1/webpush/subscriptions", `{"id":"` + uuid.Nil.String() + `"}`},
		{"missing selector", "/api/v1/webpush/subscriptions", `{}`},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodDelete, tc.target, strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		r.deleteWebPushSubscription(rec, req, pc)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
		}
	}
}

func validP256dhForTest(t *testing.T) string {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
}

func validAuthForTest(t *testing.T) string {
	t.Helper()
	auth := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, auth); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(auth)
}
