package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestFeatureFlagsDefaultAllEnabled(t *testing.T) {
	r := &Router{svc: Services{}}
	for _, name := range featureFlagNames {
		if !r.featureOn(name) {
			t.Fatalf("expected feature %s enabled when Features map is nil", name)
		}
	}
}

func TestFeatureFlagGateReturns404(t *testing.T) {
	r := &Router{svc: Services{Features: map[string]bool{
		FeatureConvTasks:  true,
		FeatureConvRename: false,
	}}}
	if !r.featureOn(FeatureConvTasks) {
		t.Fatal("expected conv_tasks enabled")
	}
	rec := httptest.NewRecorder()
	pc := &domain.PrincipalContext{RequestID: "req-test"}
	if r.requireFeature(rec, httptest.NewRequest(http.MethodPost, "/", nil), pc, FeatureConvRename) {
		t.Fatal("expected disabled feature to fail gate")
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestFeatureOverrideRejectsNonAdminAndUnknownFlag(t *testing.T) {
	r := &Router{svc: Services{Features: map[string]bool{}}}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/features/conv_tasks", strings.NewReader(`{"enabled":false}`))
	req.SetPathValue("name", FeatureConvTasks)
	rec := httptest.NewRecorder()
	r.putFeatureOverride(rec, req, &domain.PrincipalContext{RequestID: "req-test"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}
	admin := &domain.PrincipalContext{RequestID: "req-test", Scopes: map[string]bool{"admin": true}}
	req = httptest.NewRequest(http.MethodPut, "/api/v1/features/nope", strings.NewReader(`{"enabled":false}`))
	req.SetPathValue("name", "nope")
	rec = httptest.NewRecorder()
	r.putFeatureOverride(rec, req, admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown flag status = %d, want 400", rec.Code)
	}
}

func TestListFeaturesSnapshot(t *testing.T) {
	r := &Router{svc: Services{Features: map[string]bool{FeatureConvSearch: true}}}
	rec := httptest.NewRecorder()
	r.listFeatures(rec, httptest.NewRequest(http.MethodGet, "/api/v1/features", nil), &domain.PrincipalContext{RequestID: "req-test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var out struct {
		Data map[string]bool `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Data[FeatureConvSearch] {
		t.Fatal("expected conv_search enabled")
	}
	if out.Data[FeatureConvDelete] {
		t.Fatal("expected conv_delete disabled")
	}
	if len(out.Data) != len(featureFlagNames) {
		t.Fatalf("flags = %d, want %d", len(out.Data), len(featureFlagNames))
	}
}
