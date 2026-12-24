package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// A2A adapter bounds and room authorization mirror the War Room room_post rules:
// message bodies are non-empty and at most 64000 bytes, recipients are single agent handles,
// and human callers must belong to the workspace project bound to the target room.
const (
	a2aBodyMaxBytes        = 64000
	a2aAgentHandleMaxBytes = 64
)

var errA2ARoomForbidden = errors.New("not a member of this room's project")

// validA2ARoomKey accepts a trimmed room key of at most roomKeyMaxBytes without control chars.
func validA2ARoomKey(room string) bool {
	if room == "" || len(room) > roomKeyMaxBytes {
		return false
	}
	for _, r := range room {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// validA2AAgentHandle accepts one normalized agent handle (optional leading @ already stripped,
// lowercased): 1..64 bytes without whitespace, control characters or commas.
func validA2AAgentHandle(handle string) bool {
	if handle == "" || len(handle) > a2aAgentHandleMaxBytes {
		return false
	}
	for _, r := range handle {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == ',' {
			return false
		}
	}
	return true
}

// normalizeA2AToAgent validates metadata.to_agent (single handle, optional leading @).
func normalizeA2AToAgent(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	handle := strings.ToLower(strings.TrimPrefix(raw, "@"))
	if !validA2AAgentHandle(handle) {
		return "", false
	}
	return handle, true
}

// authorizeA2ARoomTx enforces the same workspace membership rule as mcp.authorizeRoom:
// only human principals are checked; agent/service principals and legacy unbound rooms pass.
func authorizeA2ARoomTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, room string) error {
	if pc == nil || pc.TenantID == uuid.Nil || pc.ActorType != "user" {
		return nil
	}
	room = strings.TrimSpace(room)
	if room == "" {
		return nil
	}
	var wsID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT workspace_id FROM agent_room_projects WHERE room = $1`, room).Scan(&wsID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	uid := pc.EffectiveUserID()
	var owner uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT owner_principal_id FROM workspaces WHERE id = $1`, wsID).Scan(&owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errA2ARoomForbidden
		}
		return err
	}
	if owner == uid {
		return nil
	}
	var role string
	err = tx.QueryRow(ctx, `
		SELECT role FROM acl_grants
		WHERE resource_type = 'workspace' AND resource_id = $1
		  AND subject_type = 'user' AND subject_id = $2
		  AND effect = 'allow' AND grant_status = 'active' AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > NOW())
		LIMIT 1
	`, wsID, uid).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return errA2ARoomForbidden
	}
	return err
}

// writeA2ADBError maps room authorization failures to -32003, surfaces known application errors
// (conversation post gates, missing resources, bad input) with their safe message, and hides
// internal DB errors.
func writeA2ADBError(w http.ResponseWriter, id json.RawMessage, err error) {
	if errors.Is(err, errA2ARoomForbidden) {
		writeA2AError(w, id, -32003, "not a member of this room's project")
		return
	}
	var ae *domain.AppError
	if errors.As(err, &ae) {
		switch ae.HTTPStatus {
		case http.StatusBadRequest:
			writeA2AError(w, id, -32602, ae.Message)
			return
		case http.StatusForbidden, http.StatusTooManyRequests:
			writeA2AError(w, id, -32003, ae.Message)
			return
		case http.StatusNotFound:
			writeA2AError(w, id, -32004, ae.Message)
			return
		}
	}
	writeA2AError(w, id, -32000, "internal error")
}
