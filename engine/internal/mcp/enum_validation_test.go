package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// Enum-like string arguments must either default (when omitted) or be rejected with 400.
// Previously knowledge_search.detail and context_pack.format fell back silently to their
// default on unknown values, and an unknown room_lease.action was treated as "acquire"
// (writing a lease). Each tool now rejects explicit unknown values before doing any work.
func TestMCPToolEnumValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}

	// knowledge_search detail
	for _, detail := range []string{"directory", "summary", "FULLTEXT", "auto "} {
		if detail == "auto " { // trimmed value is valid; checked below with the ok cases
			continue
		}
		r := call("knowledge_search", `{"query":"x","detail":"`+detail+`"}`)
		if r.Error == nil || !strings.Contains(r.Error.Message, "detail must be one of auto, brief, compact, full") {
			t.Errorf("knowledge_search detail=%q: got %+v, want 400 detail error", detail, r.Error)
		}
	}
	for _, args := range []string{
		`{"query":"x"}`,
		`{"query":"x","detail":""}`,
		`{"query":"x","detail":"AUTO"}`,
		`{"query":"x","detail":" auto "}`,
		`{"query":"x","detail":"brief"}`,
		`{"query":"x","detail":"compact"}`,
		`{"query":"x","detail":"full"}`,
	} {
		r := call("knowledge_search", args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "search service unavailable") {
			t.Errorf("knowledge_search %s: got %+v, want search service unavailable after validation", args, r.Error)
		}
	}
	// Pre-existing validations keep their priority over detail.
	if r := call("knowledge_search", `{"query":"x","detail":"bogus","top_k":0}`); r.Error == nil || !strings.Contains(r.Error.Message, "top_k must be between 1 and 20") {
		t.Errorf("top_k error should precede detail error: got %+v", r.Error)
	}
	if r := call("knowledge_search", `{"detail":"bogus"}`); r.Error == nil || !strings.Contains(r.Error.Message, "query is required") {
		t.Errorf("query error should precede detail error: got %+v", r.Error)
	}

	// context_pack format
	for _, format := range []string{"yaml", "xml", "text"} {
		r := call("context_pack", `{"query":"x","format":"`+format+`"}`)
		if r.Error == nil || !strings.Contains(r.Error.Message, "format must be json or markdown") {
			t.Errorf("context_pack format=%q: got %+v, want 400 format error", format, r.Error)
		}
	}
	for _, args := range []string{
		`{"query":"x"}`,
		`{"query":"x","format":""}`,
		`{"query":"x","format":"json"}`,
		`{"query":"x","format":"JSON"}`,
		`{"query":"x","format":"markdown"}`,
		`{"query":"x","format":"md"}`,
	} {
		if r := call("context_pack", args); r.Error != nil {
			t.Errorf("context_pack %s: unexpected error %+v", args, r.Error)
		}
	}
	// Existing range validation keeps priority over format.
	if r := call("context_pack", `{"query":"x","format":"yaml","token_budget":350}`); r.Error == nil || !strings.Contains(r.Error.Message, "token_budget must be between 400 and 8000") {
		t.Errorf("token_budget error should precede format error: got %+v", r.Error)
	}

	// room_lease action
	for _, action := range []string{"delete", "releases", "renew-leases", "steal"} {
		r := call("room_lease", `{"resource_key":"k","agent_name":"claude","action":"`+action+`"}`)
		if r.Error == nil || !strings.Contains(r.Error.Message, "action must be acquire, renew or release") {
			t.Errorf("room_lease action=%q: got %+v, want 400 action error", action, r.Error)
		}
	}
	if r := call("room_lease", `{"action":"delete"}`); r.Error == nil || !strings.Contains(r.Error.Message, "resource_key and agent_name are required") {
		t.Errorf("required-field error should precede action error: got %+v", r.Error)
	}
	for _, args := range []string{
		`{"resource_key":"k","agent_name":"claude"}`,
		`{"resource_key":"k","agent_name":"claude","action":""}`,
		`{"resource_key":"k","agent_name":"claude","action":"acquire"}`,
		`{"resource_key":"k","agent_name":"claude","action":"RENEW"}`,
		`{"resource_key":"k","agent_name":"claude","action":" release "}`,
	} {
		r := call("room_lease", args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("room_lease %s: got %+v, want db unavailable after validation", args, r.Error)
		}
	}

	// publication_preview / publication_apply visibility: unknown values are rejected
	// before any DB access (no silent echo in preview, no CHECK constraint 500 on publish).
	pubPC := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "publisher"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	pubCall := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pubPC, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	pubDoc := `{"site_id":"` + uuid.NewString() + `","document_id":"` + uuid.NewString() + `","document_version_id":"` + uuid.NewString() + `","slug":"x"`
	const pubVisErr = "visibility must be one of public, unlisted, members_only, password"
	for _, vis := range []string{"private", "draft", "members-only", "public,unlisted"} {
		if r := pubCall("publication_preview", pubDoc+`,"visibility":"`+vis+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, pubVisErr) {
			t.Errorf("publication_preview visibility=%q: got %+v, want 400 visibility error", vis, r.Error)
		}
		if r := pubCall("publication_apply", `{"action":"publish",`+pubDoc[len(`{`):]+`,"visibility":"`+vis+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, pubVisErr) {
			t.Errorf("publication_apply visibility=%q: got %+v, want 400 visibility error", vis, r.Error)
		}
	}

	// Tool descriptions document the rejection contract.
	for _, phrase := range []string{
		"detail is one of auto, brief, compact, full (anything else is rejected with 400)",
		"format is json or markdown (anything else is rejected with 400)",
		"action must be acquire, renew or release (anything else is rejected with 400)",
		"visibility is one of public, unlisted, members_only, password (default public; anything else is rejected with 400)",
	} {
		found := false
		for _, td := range srv.tools {
			if strings.Contains(td.Description, phrase) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no tool description contains %q", phrase)
		}
	}
}
