package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversationPreferencesInput is the PATCH /conversations/{id}/preferences body. Pointer fields
// distinguish "omitted" from false; at least one must be present.
type conversationPreferencesInput struct {
	Pinned      *bool `json:"pinned"`
	NotifyMuted *bool `json:"notify_muted"`
}

// conversationPreferences is the per-member state returned after an update and embedded in
// conversation list/get rows (pinned / conversation_pinned_at / notify_muted).
type conversationPreferences struct {
	ConversationID       string `json:"conversation_id"`
	Pinned               bool   `json:"pinned"`
	ConversationPinnedAt string `json:"conversation_pinned_at,omitempty"`
	NotifyMuted          bool   `json:"notify_muted"`
}

// parseConversationPreferences validates the request body without touching the database so
// malformed requests fail deterministically with 400.
func parseConversationPreferences(body io.Reader) (*conversationPreferencesInput, error) {
	var in conversationPreferencesInput
	if err := json.NewDecoder(io.LimitReader(body, 4*1024)).Decode(&in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	if in.Pinned == nil && in.NotifyMuted == nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pinned or notify_muted is required", nil)
	}
	return &in, nil
}

// applyConversationPreferences computes the next preference state from the current row and the
// request. Pinning stamps pinned_at once (re-pinning an already pinned conversation keeps the
// original timestamp); unpinning clears it.
func applyConversationPreferences(curPinned bool, curPinnedAt *time.Time, curNotifyMuted bool, in *conversationPreferencesInput, now time.Time) (bool, *time.Time, bool) {
	pinned, pinnedAt, notifyMuted := curPinned, curPinnedAt, curNotifyMuted
	if in.Pinned != nil {
		if *in.Pinned {
			if !pinned || pinnedAt == nil {
				t := now.UTC()
				pinnedAt = &t
			}
			pinned = true
		} else {
			pinned = false
			pinnedAt = nil
		}
	}
	if in.NotifyMuted != nil {
		notifyMuted = *in.NotifyMuted
	}
	return pinned, pinnedAt, notifyMuted
}

// updateConversationPreferences lets any active member pin/unpin a conversation in their own list
// and toggle in-app mention notifications (免打扰) for it. Preferences are private to the caller:
// no SSE broadcast and no conversation event is emitted.
func (r *Router) updateConversationPreferences(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	in, err := parseConversationPreferences(req.Body)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	var prefs conversationPreferences
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		var curPinned, curMuted bool
		var curPinnedAt *time.Time
		err = tx.QueryRow(req.Context(), `
			SELECT pinned, pinned_at, notify_muted FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND member_id = $3 AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, c.ID, pc.EffectiveUserID().String()).Scan(&curPinned, &curPinnedAt, &curMuted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation member not found", nil)
		}
		if err != nil {
			return err
		}
		pinned, pinnedAt, notifyMuted := applyConversationPreferences(curPinned, curPinnedAt, curMuted, in, time.Now())
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET pinned = $4, pinned_at = $5, notify_muted = $6
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND member_id = $3 AND left_at IS NULL
		`, pc.TenantID, c.ID, pc.EffectiveUserID().String(), pinned, pinnedAt, notifyMuted); err != nil {
			return err
		}
		prefs = conversationPreferences{ConversationID: c.ID.String(), Pinned: pinned, NotifyMuted: notifyMuted}
		if pinnedAt != nil {
			prefs.ConversationPinnedAt = pinnedAt.UTC().Format(time.RFC3339)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "preferences": prefs})
}
