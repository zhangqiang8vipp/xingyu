package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
)

// document_get accepts max_chars with mode=full: the value is range-checked (1..6000) before any
// DB access, and other modes still reject max_chars with the updated message.
func TestDocumentGetFullMaxCharsValidation(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	call := func(args string) *RPCError {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"document_get","arguments":` + args + `}`)})
		return resp.Error
	}
	outlineMsg := "max_chars is only valid with mode=hit, mode=section, or mode=full"
	if e := call(`{"document_id":"` + uuid.New().String() + `","mode":"outline","max_chars":100}`); e == nil || !strings.Contains(e.Message, outlineMsg) {
		t.Fatalf("outline+max_chars: got %+v, want %q", e, outlineMsg)
	}
	if e := call(`{"document_id":"` + uuid.New().String() + `","mode":"history","max_chars":100}`); e == nil || !strings.Contains(e.Message, outlineMsg) {
		t.Fatalf("history+max_chars: got %+v, want %q", e, outlineMsg)
	}
	for _, bad := range []string{"0", "6001", "-1"} {
		if e := call(`{"document_id":"` + uuid.New().String() + `","mode":"full","max_chars":` + bad + `}`); e == nil || !strings.Contains(e.Message, "max_chars must be between 1 and 6000") {
			t.Fatalf("full+max_chars=%s: got %+v, want range 400", bad, e)
		}
	}
	// Valid range passes validation and fails later (document lookup), never on max_chars.
	for _, good := range []string{"1", "1500", "6000"} {
		if e := call(`{"document_id":"` + uuid.New().String() + `","mode":"full","max_chars":` + good + `}`); e != nil && strings.Contains(e.Message, "max_chars") {
			t.Fatalf("full+max_chars=%s rejected on max_chars: %+v", good, e)
		}
	}
}

// truncatedDocViewOf bounds mode=full content to max_chars runes and exposes truncation metadata
// while keeping every Document field flat in the JSON payload.
func TestTruncatedDocViewOf(t *testing.T) {
	d := &doc.Document{Title: "标题", ContentMarkdown: "一二三四五六七八九十"}
	view := truncatedDocViewOf(d, 5)
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got["content_markdown"] != "一二三四五…" || got["truncated"] != true || got["total_chars"].(float64) != 10 || got["max_chars"].(float64) != 5 || got["title"] != "标题" {
		t.Fatalf("unexpected view: %s", raw)
	}
	short, _ := json.Marshal(truncatedDocViewOf(&doc.Document{ContentMarkdown: "abc"}, 10))
	var gotShort map[string]any
	if err := json.Unmarshal(short, &gotShort); err != nil {
		t.Fatalf("unmarshal short: %v", err)
	}
	if gotShort["content_markdown"] != "abc" || gotShort["truncated"] != false || gotShort["total_chars"].(float64) != 3 {
		t.Fatalf("unexpected short view: %s", short)
	}
	if truncatedDocViewOf(d, 0) != any(d) {
		t.Fatal("maxChars <= 0 should return the original document unchanged")
	}
	if truncatedDocViewOf(nil, 5) != nil {
		t.Fatal("nil document should stay nil")
	}
}
