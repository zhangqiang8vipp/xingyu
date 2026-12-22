package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	if r.requireFeature(rec, pc, FeatureConvRename) {
		t.Fatal("expected disabled feature to fail gate")
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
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
