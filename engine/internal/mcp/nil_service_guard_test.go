package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// Tools that dereference a service directly must report "<x> service unavailable" (503)
// instead of panicking when the server is built without that service. Pure argument
// validation still wins over the service check.
func TestToolsReportUnavailableServicesInsteadOfPanicking(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "publisher", "admin"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	id := uuid.NewString()
	pubArgs := `"site_id":"` + id + `","document_id":"` + id + `","document_version_id":"` + id + `"`

	cases := []struct {
		name string
		tool string
		args string
		want string
	}{
		// document_create resolves the space first; both space and document services are nil here.
		{"document_create missing space_id", "document_create", `{"title":"x"}`, "space_id is required"},
		{"document_create nil space service", "document_create", `{"space_id":"` + id + `","title":"x"}`, "space service unavailable"},
		{"document_create source_url nil space service", "document_create", `{"space_id":"` + id + `","source_url":"https://example.com"}`, "space service unavailable"},
		// Direct doc service dereferences.
		{"document_propose nil doc service", "document_propose", `{"document_id":"` + id + `"}`, "document service unavailable"},
		{"document_archive nil doc service", "document_archive", `{"document_id":"` + id + `","action":"archive"}`, "document service unavailable"},
		{"relation_create nil doc service", "relation_create", `{"source_document_id":"` + id + `","relation_type":"reference","target_uri":"x"}`, "document service unavailable"},
		{"relation_list nil doc service", "relation_list", `{"document_id":"` + id + `"}`, "document service unavailable"},
		// Publication tools validate input before the service check.
		{"publication_preview nil service", "publication_preview", `{` + pubArgs + `,"slug":"x"}`, "publication service unavailable"},
		{"publication_preview bad visibility first", "publication_preview", `{` + pubArgs + `,"visibility":"private"}`, "visibility must be one of public, unlisted, members_only, password"},
		{"publication_apply publish nil service", "publication_apply", `{"action":"publish",` + pubArgs + `,"slug":"x"}`, "publication service unavailable"},
		{"publication_apply publish bad slug first", "publication_apply", `{"action":"publish",` + pubArgs + `,"slug":"bad slug"}`, "slug must be 1-80 characters"},
		{"publication_apply retract nil service", "publication_apply", `{"action":"retract","logical_publication_id":"` + id + `"}`, "publication service unavailable"},
		{"publication_retract nil service", "publication_retract", `{"logical_publication_id":"` + id + `"}`, "publication service unavailable"},
		// Access tools delegate through access_manage.
		{"access_manage grant nil auth service", "access_manage", `{"action":"grant","subject_type":"user","subject_id":"` + id + `","resource_type":"space","resource_id":"` + id + `","role":"viewer","effect":"allow"}`, "auth service unavailable"},
		{"access_manage revoke nil auth service", "access_manage", `{"action":"revoke","grant_id":"` + id + `"}`, "auth service unavailable"},
		{"access_manage revoke missing ids first", "access_manage", `{"action":"revoke"}`, "grant_id or delegation_id is required"},
		// Space tools delegate through space_manage / resolveSpaceByAnyID.
		{"space_manage create missing name first", "space_manage", `{"action":"create"}`, "name is required"},
		{"space_manage create nil space service", "space_manage", `{"action":"create","name":"demo"}`, "space service unavailable"},
		{"space_manage update nil space service", "space_manage", `{"action":"update","space_id":"` + id + `","name":"demo"}`, "space service unavailable"},
		{"context_pack nil space service", "context_pack", `{"query":"x","space_id":"` + id + `"}`, "space service unavailable"},
		{"document_history nil doc service", "document_history", `{"document_id":"` + id + `"}`, "document service unavailable"},
	}
	for _, tc := range cases {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want error containing %q", tc.name, r.Error, tc.want)
		}
	}
}
