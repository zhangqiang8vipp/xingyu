package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParseBlobUploadFilename(t *testing.T) {
	longName := strings.Repeat("a", 256)
	okMultibyte := strings.Repeat("影", 255)
	cases := []struct {
		name    string
		body    *string
		want    string
		wantErr bool
		status  int
		msg     string
	}{
		{name: "nil body uses default", body: nil, want: ""},
		{name: "empty body uses default", body: strPtr(""), want: ""},
		{name: "whitespace body uses default", body: strPtr("  \n\t "), want: ""},
		{name: "valid filename", body: strPtr(`{"filename":"report.pdf"}`), want: "report.pdf"},
		{name: "filename trimmed", body: strPtr(`{"filename":"  notes.md  "}`), want: "notes.md"},
		{name: "empty filename uses default", body: strPtr(`{"filename":"   "}`), want: ""},
		{name: "unknown fields ignored", body: strPtr(`{"filename":"a.txt","extra":1}`), want: "a.txt"},
		{name: "malformed json rejected", body: strPtr(`{"filename":`), wantErr: true, status: http.StatusBadRequest, msg: "invalid JSON"},
		{name: "non-object json rejected", body: strPtr(`["a.txt"]`), wantErr: true, status: http.StatusBadRequest, msg: "invalid JSON"},
		{name: "wrong type rejected", body: strPtr(`{"filename":123}`), wantErr: true, status: http.StatusBadRequest, msg: "invalid JSON"},
		{name: "over 255 runes rejected", body: strPtr(`{"filename":"` + longName + `"}`), wantErr: true, status: http.StatusBadRequest, msg: "filename must be at most 255 characters"},
		{name: "255 multibyte runes accepted", body: strPtr(`{"filename":"` + okMultibyte + `"}`), want: okMultibyte},
		{name: "newline control char rejected", body: strPtr(`{"filename":"bad\nname.txt"}`), wantErr: true, status: http.StatusBadRequest, msg: "filename must not contain control characters"},
		{name: "nul control char rejected", body: strPtr(`{"filename":"bad\u0000name.txt"}`), wantErr: true, status: http.StatusBadRequest, msg: "filename must not contain control characters"},
		{name: "invalid utf8 rejected", body: strPtr("{\"filename\":\"bad\xffname.txt\"}"), wantErr: true, status: http.StatusBadRequest, msg: "filename must not contain control characters"},
		{name: "oversized body rejected", body: strPtr(`{"filename":"` + strings.Repeat("x", blobUploadSessionBodyBytes) + `"}`), wantErr: true, status: http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body *strings.Reader
			if tc.body != nil {
				body = strings.NewReader(*tc.body)
			}
			var got string
			var err error
			if body == nil {
				got, err = parseBlobUploadFilename(nil)
			} else {
				got, err = parseBlobUploadFilename(body)
			}
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got filename %q", got)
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
			if got != tc.want {
				t.Errorf("filename = %q, want %q", got, tc.want)
			}
		})
	}
}

func strPtr(s string) *string { return &s }
