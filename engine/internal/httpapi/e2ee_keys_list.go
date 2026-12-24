package httpapi

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
)

// e2eeKeyCursorMaxBytes bounds the opaque cursor of GET /api/v1/e2ee/keys:
// base64url("v1|<own 0|1>|<unix_nano>|<uuid>").
const e2eeKeyCursorMaxBytes = 256

// e2eeKeyCursor is the keyset position of the last key returned in a page.
// own records whether that row belonged to the caller's own keys (the first
// ordering group in scope=tenant).
type e2eeKeyCursor struct {
	own bool
	at  time.Time
	id  uuid.UUID
}

// encodeE2EEKeyCursor formats an E2EE key keyset position as
// base64url("v1|<own 0|1>|<unix_nano>|<uuid>").
func encodeE2EEKeyCursor(c e2eeKeyCursor) string {
	own := "0"
	if c.own {
		own = "1"
	}
	raw := "v1|" + own + "|" + strconv.FormatInt(c.at.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeE2EEKeyCursor parses a cursor produced by encodeE2EEKeyCursor. Any
// malformed, oversized, wrong-version or incomplete value reports ok=false so
// callers reject it with 400 invalid cursor. Epoch-0 nanosecond positions are
// accepted.
func decodeE2EEKeyCursor(raw string) (e2eeKeyCursor, bool) {
	var out e2eeKeyCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > e2eeKeyCursorMaxBytes {
		return out, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return out, false
	}
	rest, ok := strings.CutPrefix(string(b), "v1|")
	if !ok {
		return out, false
	}
	ownPart, rest, ok := strings.Cut(rest, "|")
	if !ok || (ownPart != "0" && ownPart != "1") {
		return out, false
	}
	nanoPart, idPart, ok := strings.Cut(rest, "|")
	if !ok || nanoPart == "" || idPart == "" || strings.Contains(idPart, "|") {
		return out, false
	}
	nano, err := strconv.ParseInt(nanoPart, 10, 64)
	if err != nil || nano < 0 {
		return out, false
	}
	id, err := uuid.Parse(idPart)
	if err != nil || id == uuid.Nil {
		return out, false
	}
	out.own = ownPart == "1"
	out.at = time.Unix(0, nano).UTC()
	out.id = id
	return out, true
}

// listE2EEKeys serves GET /api/v1/e2ee/keys with keyset pagination ordered by
// ((principal_id = caller) DESC, created_at DESC, id DESC). Query validation
// runs before any database access. Response keeps the legacy keys array plus
// total/has_more/next_cursor.
func (r *Router) listE2EEKeys(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	scope := req.URL.Query().Get("scope")
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), doc.E2EEKeyListDefaultLimit, doc.E2EEKeyListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	var cursor *e2eeKeyCursor
	if raw := strings.TrimSpace(req.URL.Query().Get("cursor")); raw != "" {
		c, ok := decodeE2EEKeyCursor(raw)
		if !ok {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil))
			return
		}
		cursor = &c
	}
	if r.svc.Doc == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := doc.E2EEKeyListOptions{Scope: scope, Limit: limit}
	if cursor != nil {
		opts.BeforeOwn = cursor.own
		opts.BeforeAt = cursor.at
		opts.BeforeID = cursor.id
	}
	page, err := r.svc.Doc.ListE2EEKeysPage(req.Context(), pc, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.Keys) > 0 {
		last := page.Keys[len(page.Keys)-1]
		nextCursor = encodeE2EEKeyCursor(e2eeKeyCursor{own: last.PrincipalID == pc.EffectiveUserID(), at: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, keysetListResponse("keys", page.Keys, page.Total, page.HasMore, nextCursor))
}
