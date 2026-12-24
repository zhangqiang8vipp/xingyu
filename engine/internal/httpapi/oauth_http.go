package httpapi

import (
	"errors"
	"net/http"

	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

// writeOAuthError renders RFC 6749 errors (`error` string + optional error_description),
// never the normal API error envelope, so MCP OAuth clients can parse them.
func writeOAuthError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	code := "invalid_request"
	desc := "oauth request failed"
	var oe *auth.OAuthError
	if errors.As(err, &oe) {
		if oe.Status > 0 {
			status = oe.Status
		}
		code = oe.Code
		desc = oe.Description
	} else {
		var ae *domain.AppError
		if errors.As(err, &ae) {
			status = ae.HTTPStatus
			if status >= 500 {
				code = "server_error"
				desc = "oauth server error"
			} else {
				desc = ae.Message
			}
		} else if status >= 500 {
			code = "server_error"
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	domain.WriteJSON(w, status, map[string]any{"error": code, "error_description": desc})
}

// oauthJSONBodyError keeps an endpoint-specific OAuth error code for malformed
// JSON while letting an oversized body surface as 413 via writeOAuthError.
func oauthJSONBodyError(code string, err error) error {
	if jsonBodyTooLarge(err) {
		return err
	}
	return &auth.OAuthError{Status: http.StatusBadRequest, Code: code, Description: "invalid JSON"}
}

func writeOAuthJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	domain.WriteJSON(w, status, payload)
}
