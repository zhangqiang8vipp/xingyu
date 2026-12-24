package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
)

// document_list validates its optional cursor strictly (400 invalid cursor before touching
// any service) and accepts cursors minted by doc.EncodeDocumentListCursor.
func TestDocumentListCursorValidation(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	call := func(args string) *RPCError {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"document_list","arguments":` + args + `}`)})
		return resp.Error
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	at := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	bad := []string{
		`{"cursor":"not-a-cursor"}`,
		`{"cursor":"` + enc("v2|"+at+"|"+uuid.NewString()) + `"}`,
		`{"cursor":"` + enc("v1|bad-time|"+uuid.NewString()) + `"}`,
		`{"cursor":"` + enc("v1|"+at+"|"+uuid.Nil.String()) + `"}`,
		`{"cursor":"` + strings.Repeat("A", 300) + `"}`,
	}
	for _, args := range bad {
		if e := call(args); e == nil || !strings.Contains(e.Message, "invalid cursor") {
			t.Errorf("%s: got %+v, want 400 invalid cursor", args, e)
		}
	}
	// A valid cursor passes validation and reaches the service guard (no DB in unit tests).
	good := doc.EncodeDocumentListCursor(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), uuid.New())
	for _, args := range []string{
		`{"cursor":"` + good + `"}`,
		`{"space_id":"` + uuid.NewString() + `","limit":50,"cursor":"` + good + `"}`,
	} {
		if e := call(args); e == nil || !strings.Contains(e.Message, "document service unavailable") {
			t.Errorf("%s: got %+v, want document service unavailable", args, e)
		}
	}
}

// document_list advertises keyset paging in its tool schema, description and manual.
func TestDocumentListCursorContract(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	var desc string
	var schema []byte
	found := false
	for _, td := range srv.tools {
		if td.Name == "document_list" {
			found = true
			desc = td.Description
			schema, _ = json.Marshal(td.InputSchema)
		}
	}
	if !found {
		t.Fatal("document_list tool not registered")
	}
	for _, want := range []string{"limit is 1..50 (default 20)", "newest first by updated_at", "next_cursor", "has_more", "malformed cursor", "interoperate with REST"} {
		if !strings.Contains(desc, want) {
			t.Errorf("document_list description missing %q", want)
		}
	}
	for _, want := range []string{`"cursor"`, `"space_id"`, `"limit"`} {
		if !strings.Contains(string(schema), want) {
			t.Errorf("document_list schema missing %q: %s", want, schema)
		}
	}
	for _, want := range []string{"`document_list` (limit 1..50 default 20)", "pass cursor=next_cursor for older pages"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}
