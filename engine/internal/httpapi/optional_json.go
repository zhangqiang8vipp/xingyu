package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/xingyu/engine/internal/domain"
)

// optionalJSONBodyDefaultBytes is the default ceiling for small optional JSON
// bodies such as mark-read ({message_id}) and conversation digest ({space_id,title}).
const optionalJSONBodyDefaultBytes = 16 << 10

// Per-endpoint ceilings for the remaining bodies decoded through
// decodeOptionalJSONBody. They mirror the limits those handlers previously
// applied with io.LimitReader / http.MaxBytesReader.
const (
	resetPasswordBodyMaxBytes    = 64 << 10
	featureOverrideBodyMaxBytes  = 16 << 10
	documentRollbackBodyMaxBytes = 16 << 10
	templateApplyBodyMaxBytes    = 32 << 10
	messageRetractBodyMaxBytes   = 4 << 10
	warRoomDeleteBodyMaxBytes    = 32 << 10
	templateMutationBodyMaxBytes = 64 << 10
)

// decodeOptionalJSONBody decodes a JSON body into dst when one is present.
// An empty or whitespace-only body is a no-op (the endpoint keeps its
// defaults), matching the historical behavior of endpoints whose JSON body is
// optional. Unlike the old `_ = json.NewDecoder(...).Decode(&in)` calls, a
// malformed or non-object body returns 400 `invalid JSON` and a body larger
// than maxBytes returns 413 `request body too large`, rather than being
// silently ignored (e.g. turning a broken mark-read request into "mark
// everything read").
func decodeOptionalJSONBody(r io.Reader, maxBytes int64, dst any) error {
	if r == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return jsonBodyReadError(err)
	}
	if int64(len(raw)) > maxBytes {
		return domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	return nil
}

// jsonBodyReadError maps a failed body read to the matching API error. When the
// body is wrapped in http.MaxBytesReader (the router-level mutation cap) an
// oversized body surfaces as *http.MaxBytesError and must be reported as 413,
// not mislabeled as malformed JSON.
func jsonBodyReadError(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil)
	}
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
}

// jsonBodyTooLarge reports whether err is the 413 produced by the body
// decoders above, so handlers that keep a custom 400 message for malformed
// JSON can still let an oversized body surface as 413.
func jsonBodyTooLarge(err error) bool {
	var ae *domain.AppError
	return errors.As(err, &ae) && ae.HTTPStatus == http.StatusRequestEntityTooLarge
}

// readBoundedRawBody reads a non-JSON request body (ZIP archive, ActivityPub
// activity) up to maxBytes. Bodies larger than maxBytes return 413
// `request body too large` instead of being silently truncated by
// io.LimitReader as the previous io.ReadAll calls did, and read errors surface
// as 400 `invalid request body` (or 413 when the router-level MaxBytesReader
// tripped first).
func readBoundedRawBody(r io.Reader, maxBytes int64) ([]byte, error) {
	if r == nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid request body", nil)
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		if jsonBodyTooLarge(jsonBodyReadError(err)) {
			return nil, jsonBodyReadError(err)
		}
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid request body", nil)
	}
	if int64(len(raw)) > maxBytes {
		return nil, domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil)
	}
	return raw, nil
}

// decodeRequiredJSONBody decodes a mandatory JSON body. It differs from
// decodeOptionalJSONBody only in that an empty or whitespace-only body is
// rejected with 400 `invalid JSON`, matching handlers that historically fed
// the body straight to json.NewDecoder. Bodies larger than maxBytes return
// 413 `request body too large` instead of being truncated into a parse error.
func decodeRequiredJSONBody(r io.Reader, maxBytes int64, dst any) error {
	if r == nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return jsonBodyReadError(err)
	}
	if int64(len(raw)) > maxBytes {
		return domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	return nil
}
