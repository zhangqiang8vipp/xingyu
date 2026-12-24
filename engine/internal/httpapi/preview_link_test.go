package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParsePreviewLinkInput(t *testing.T) {
	withBody := func(s string) *strings.Reader { return strings.NewReader(s) }
	cases := []struct {
		name    string
		body    *strings.Reader
		wantLbl string
		wantTTL int
		wantErr bool
		status  int
		msg     string
	}{
		{name: "nil body defaults", body: nil, wantLbl: previewLinkLabelDefault, wantTTL: 72},
		{name: "empty body defaults", body: withBody(""), wantLbl: previewLinkLabelDefault, wantTTL: 72},
		{name: "whitespace body defaults", body: withBody("  \n "), wantLbl: previewLinkLabelDefault, wantTTL: 72},
		{name: "empty object defaults", body: withBody(`{}`), wantLbl: previewLinkLabelDefault, wantTTL: 72},
		{name: "label trimmed", body: withBody(`{"label":"  审阅 v1  "}`), wantLbl: "审阅 v1", wantTTL: 72},
		{name: "blank label falls back", body: withBody(`{"label":"   "}`), wantLbl: previewLinkLabelDefault, wantTTL: 72},
		{name: "explicit ttl", body: withBody(`{"label":"L","ttl_hours":1}`), wantLbl: "L", wantTTL: 1},
		{name: "max ttl", body: withBody(`{"ttl_hours":720}`), wantLbl: previewLinkLabelDefault, wantTTL: 720},
		{name: "label at limit", body: withBody(`{"label":"` + strings.Repeat("限", previewLinkLabelMaxRunes) + `"}`), wantLbl: strings.Repeat("限", previewLinkLabelMaxRunes), wantTTL: 72},
		{name: "malformed json", body: withBody(`{"label":`), wantErr: true, status: http.StatusBadRequest, msg: "invalid JSON"},
		{name: "non-object json", body: withBody(`["x"]`), wantErr: true, status: http.StatusBadRequest, msg: "invalid JSON"},
		{name: "ttl wrong type", body: withBody(`{"ttl_hours":"72"}`), wantErr: true, status: http.StatusBadRequest, msg: "invalid JSON"},
		{name: "label too long", body: withBody(`{"label":"` + strings.Repeat("限", previewLinkLabelMaxRunes+1) + `"}`), wantErr: true, status: http.StatusBadRequest, msg: "label must be at most 120 characters"},
		{name: "label control char", body: withBody(`{"label":"bad\nlabel"}`), wantErr: true, status: http.StatusBadRequest, msg: "label must not contain control characters"},
		{name: "label invalid utf8", body: withBody("{\"label\":\"bad\xffx\"}"), wantErr: true, status: http.StatusBadRequest, msg: "label must not contain control characters"},
		{name: "ttl zero rejected", body: withBody(`{"ttl_hours":0}`), wantErr: true, status: http.StatusBadRequest, msg: "ttl_hours must be between 1 and 720"},
		{name: "ttl negative rejected", body: withBody(`{"ttl_hours":-5}`), wantErr: true, status: http.StatusBadRequest, msg: "ttl_hours must be between 1 and 720"},
		{name: "ttl too large rejected", body: withBody(`{"ttl_hours":721}`), wantErr: true, status: http.StatusBadRequest, msg: "ttl_hours must be between 1 and 720"},
		{name: "oversized body rejected", body: withBody(`{"label":"` + strings.Repeat("x", previewLinkBodyMaxBytes) + `"}`), wantErr: true, status: http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				lbl string
				ttl int
				err error
			)
			if tc.body == nil {
				lbl, ttl, err = parsePreviewLinkInput(nil)
			} else {
				lbl, ttl, err = parsePreviewLinkInput(tc.body)
			}
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got label=%q ttl=%d", lbl, ttl)
				}
				appErr, ok := err.(*domain.AppError)
				if !ok {
					t.Fatalf("expected *domain.AppError, got %T (%v)", err, err)
				}
				if appErr.HTTPStatus != tc.status {
					t.Errorf("status = %d, want %d", appErr.HTTPStatus, tc.status)
				}
				if tc.msg != "" && appErr.Message != tc.msg {
					t.Errorf("message = %q, want %q", appErr.Message, tc.msg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if lbl != tc.wantLbl || ttl != tc.wantTTL {
				t.Errorf("got (%q, %d), want (%q, %d)", lbl, ttl, tc.wantLbl, tc.wantTTL)
			}
		})
	}
}

func TestPreviewTokenAcceptable(t *testing.T) {
	cases := []struct {
		name  string
		token string
		want  bool
	}{
		{"generated token", "prv_" + strings.Repeat("a", 40), true},
		{"empty", "", false},
		{"too long", strings.Repeat("a", previewLinkTokenMaxBytes+1), false},
		{"at limit", strings.Repeat("a", previewLinkTokenMaxBytes), true},
		{"contains space", "prv_ab cd", false},
		{"contains newline", "prv_ab\ncd", false},
		{"contains replacement char", "prv_\ufffd", false},
	}
	for _, tc := range cases {
		if got := previewTokenAcceptable(tc.token); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
