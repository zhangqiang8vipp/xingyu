package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// publication_preview / publication_apply(action=publish) validate slug, canonical_url and
// authors via pub.NormalizePublishInput before any DB/service access (srv has no services here).
func TestPublicationToolsRejectMalformedPayloadsBeforeDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"publisher"},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	doc := `"site_id":"` + uuid.NewString() + `","document_id":"` + uuid.NewString() + `","document_version_id":"` + uuid.NewString() + `"`
	previewBad := []struct {
		name string
		args string
		want string
	}{
		{"slug space", `{` + doc + `,"slug":"bad slug"}`, "slug must be 1-80 characters"},
		{"slug slash", `{` + doc + `,"slug":"a/b"}`, "slug must be 1-80 characters"},
		{"slug too long", `{` + doc + `,"slug":"` + strings.Repeat("a", 81) + `"}`, "slug must be 1-80 characters"},
		{"bad json type", `{"site_id":123}`, "invalid arguments"},
	}
	for _, tc := range previewBad {
		r := call("publication_preview", tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("publication_preview %s: got %+v, want error containing %q", tc.name, r.Error, tc.want)
		}
	}
	applyBad := []struct {
		name string
		args string
		want string
	}{
		{"slug space", `{"action":"publish",` + doc + `,"slug":"bad slug"}`, "slug must be 1-80 characters"},
		{"canonical ftp", `{"action":"publish",` + doc + `,"canonical_url":"ftp://example.com/x"}`, "canonical_url must be an absolute http(s) URL"},
		{"canonical relative", `{"action":"publish",` + doc + `,"canonical_url":"/x"}`, "canonical_url must be an absolute http(s) URL"},
		{"author empty name", `{"action":"publish",` + doc + `,"authors":[{"display_name":"  "}]}`, "authors[0].display_name is required"},
		{"author bad role", `{"action":"publish",` + doc + `,"authors":[{"display_name":"A","role":"boss"}]}`, "authors[0].role must be one of"},
		{"author long note", `{"action":"publish",` + doc + `,"authors":[{"display_name":"A","contribution_note":"` + strings.Repeat("n", 501) + `"}]}`, "authors[0].contribution_note too long"},
	}
	for _, tc := range applyBad {
		r := call("publication_apply", tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("publication_apply %s: got %+v, want error containing %q", tc.name, r.Error, tc.want)
		}
	}
}

// Slug conflicts surface as 409 CONFLICT from pub.Service.Publish; the tool description and the
// product manual must tell agents so they can pick another slug instead of retrying blindly.
func TestPublicationApplyDescriptionDocumentsSlugConflict(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	found := false
	for _, td := range srv.tools {
		if td.Name != "publication_apply" {
			continue
		}
		found = true
		for _, want := range []string{
			"409 CONFLICT `slug already exists`",
			"current (not withdrawn) publication on the same site",
		} {
			if !strings.Contains(td.Description, want) {
				t.Errorf("publication_apply description missing %q", want)
			}
		}
	}
	if !found {
		t.Fatal("publication_apply tool not found in registry")
	}
	for _, want := range []string{
		"409 `slug already exists`",
		"current (not withdrawn) publication on the same site",
	} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}
