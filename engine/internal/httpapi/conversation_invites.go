package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

type conversationInviteRow struct {
	ID               uuid.UUID  `json:"id"`
	ConversationID   uuid.UUID  `json:"conversation_id"`
	Token            string     `json:"token"`
	RequiresApproval bool       `json:"requires_approval"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	MaxUses          int        `json:"max_uses"`
	Uses             int        `json:"uses"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	JoinPath         string     `json:"join_path"`
}

func newInviteToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (r *Router) createConversationInvite(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	var in struct {
		RequiresApproval bool `json:"requires_approval"`
		ExpiresInSeconds int  `json:"expires_in_seconds"`
		MaxUses          int  `json:"max_uses"`
	}
	if err := decodeOptionalJSONBody(req.Body, conversationInviteBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if in.ExpiresInSeconds < 0 || in.ExpiresInSeconds > 2592000 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "expires_in_seconds must be between 0 and 2592000", nil))
		return
	}
	if in.MaxUses < 0 || in.MaxUses > 10000 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "max_uses must be between 0 and 10000", nil))
		return
	}
	token, err := newInviteToken()
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	var out conversationInviteRow
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invites are only supported for group conversations", nil)
		}
		if !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can create invites", nil)
		}
		out = conversationInviteRow{
			ConversationID:   c.ID,
			Token:            token,
			RequiresApproval: in.RequiresApproval,
			MaxUses:          in.MaxUses,
			JoinPath:         "/studio?view=chat&invite=" + token,
		}
		var expires any
		if in.ExpiresInSeconds > 0 {
			expires = time.Now().Add(time.Duration(in.ExpiresInSeconds) * time.Second)
		}
		err = tx.QueryRow(req.Context(), `
			INSERT INTO agent_conversation_invites (tenant_id, conversation_id, token, created_by, requires_approval, expires_at, max_uses)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, expires_at, created_at
		`, pc.TenantID, c.ID, token, pc.EffectiveUserID(), in.RequiresApproval, expires, in.MaxUses).Scan(&out.ID, &out.ExpiresAt, &out.CreatedAt)
		if err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "invite.created", "invite", out.ID.String(), map[string]any{"requires_approval": in.RequiresApproval, "max_uses": in.MaxUses})
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"ok": true, "invite": out})
}

const (
	conversationInvitesDefaultLimit      = 50
	conversationJoinRequestsDefaultLimit = 100
	conversationListPageMaxLimit         = 100
)

// conversationListPage is the parsed paging argument shared by the invite list and the
// join-request list: a strict limit plus an optional opaque (created_at, id) keyset cursor
// using the same encoding as notification/webhook delivery pages.
type conversationListPage struct {
	Limit    int
	BeforeAt *time.Time
	BeforeID *uuid.UUID
}

// parseConversationListPage validates limit (1..max, default def) and cursor before any DB
// access: an explicit out-of-range or non-numeric limit is 400 "limit must be between 1 and
// <max>", a malformed cursor is 400 "invalid cursor".
func parseConversationListPage(q url.Values, def, max int) (conversationListPage, error) {
	var out conversationListPage
	limit, err := parseBoundedLimit(q.Get("limit"), def, max)
	if err != nil {
		return out, err
	}
	out.Limit = limit
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		at, id, ok := decodeNotificationCursor(raw)
		if !ok {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		out.BeforeAt, out.BeforeID = &at, &id
	}
	return out, nil
}

func (r *Router) listConversationInvites(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	page, err := parseConversationListPage(req.URL.Query(), conversationInvitesDefaultLimit, conversationListPageMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	var list []conversationInviteRow
	hasMore := false
	convID := ""
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invites are only supported for group conversations", nil)
		}
		if !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can view invites", nil)
		}
		convID = c.ID.String()
		rows, err := tx.Query(req.Context(), `
			SELECT id, conversation_id, token, requires_approval, expires_at, max_uses, uses, revoked_at, created_at
			FROM agent_conversation_invites
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND ($3::timestamptz IS NULL OR (created_at, id) < ($3, $4::uuid))
			ORDER BY created_at DESC, id DESC
			LIMIT $5
		`, pc.TenantID, c.ID, page.BeforeAt, page.BeforeID, page.Limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		list = []conversationInviteRow{}
		for rows.Next() {
			if len(list) >= page.Limit {
				hasMore = true
				break
			}
			var it conversationInviteRow
			if err := rows.Scan(&it.ID, &it.ConversationID, &it.Token, &it.RequiresApproval, &it.ExpiresAt, &it.MaxUses, &it.Uses, &it.RevokedAt, &it.CreatedAt); err != nil {
				return err
			}
			it.JoinPath = "/studio?view=chat&invite=" + it.Token
			list = append(list, it)
		}
		return rows.Err()
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if hasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextCursor = encodeNotificationCursor(last.CreatedAt, last.ID)
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":            list,
		"conversation_id": convID,
		"count":           len(list),
		"limit":           page.Limit,
		"has_more":        hasMore,
		"next_cursor":     nextCursor,
	})
}

func (r *Router) revokeConversationInvite(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	inviteID, err := uuid.Parse(strings.TrimSpace(req.PathValue("inviteID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid invite id", nil))
		return
	}
	var convID uuid.UUID
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invites are only supported for group conversations", nil)
		}
		if !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can revoke invites", nil)
		}
		convID = c.ID
		tag, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_invites SET revoked_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3 AND revoked_at IS NULL
		`, pc.TenantID, c.ID, inviteID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "invite not found", nil)
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "invite.revoked", "invite", inviteID.String(), nil)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "revoked": true, "invite_id": inviteID.String(), "conversation_id": convID.String()})
}

type invitePreview struct {
	Token            string  `json:"token"`
	ConversationID   string  `json:"conversation_id"`
	Title            string  `json:"title"`
	RequiresApproval bool    `json:"requires_approval"`
	MaxUses          int     `json:"max_uses"`
	Uses             int     `json:"uses"`
	ExpiresAt        *string `json:"expires_at,omitempty"`
	Valid            bool    `json:"valid"`
	Reason           string  `json:"reason,omitempty"`
	AlreadyMember    bool    `json:"already_member"`
}

func inviteInvalidReason(revokedAt, expiresAt *time.Time, maxUses, uses int) string {
	if revokedAt != nil {
		return "revoked"
	}
	if expiresAt != nil && !expiresAt.After(time.Now()) {
		return "expired"
	}
	if maxUses > 0 && uses >= maxUses {
		return "exhausted"
	}
	return ""
}

func (r *Router) previewConversationInvite(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	token := strings.TrimSpace(req.PathValue("token"))
	if token == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid invite token", nil))
		return
	}
	var out invitePreview
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var expiresAt *time.Time
		var revokedAt *time.Time
		err := tx.QueryRow(req.Context(), `
			SELECT i.conversation_id, c.title, i.requires_approval, i.max_uses, i.uses, i.expires_at, i.revoked_at
			FROM agent_conversation_invites i
			JOIN agent_conversations c ON c.id = i.conversation_id AND c.tenant_id = i.tenant_id
			WHERE i.tenant_id = $1 AND i.token = $2 AND c.deleted_at IS NULL AND c.kind = 'group'
		`, pc.TenantID, token).Scan(&out.ConversationID, &out.Title, &out.RequiresApproval, &out.MaxUses, &out.Uses, &expiresAt, &revokedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "invite not found", nil)
		}
		if err != nil {
			return err
		}
		if expiresAt != nil {
			s := expiresAt.UTC().Format(time.RFC3339)
			out.ExpiresAt = &s
		}
		out.Token = token
		out.Reason = inviteInvalidReason(revokedAt, expiresAt, out.MaxUses, out.Uses)
		out.Valid = out.Reason == ""
		var exists bool
		if err := tx.QueryRow(req.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM agent_conversation_members
				WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human'
				  AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			)
		`, pc.TenantID, out.ConversationID, pc.EffectiveUserID().String()).Scan(&exists); err != nil {
			return err
		}
		out.AlreadyMember = exists
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (r *Router) joinConversationByInvite(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	token := strings.TrimSpace(req.PathValue("token"))
	if token == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid invite token", nil))
		return
	}
	var convID uuid.UUID
	var convRoom string
	var joined, pending bool
	var requestID uuid.UUID
	userID := pc.EffectiveUserID().String()
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var inviteID uuid.UUID
		var requiresApproval bool
		var expiresAt, revokedAt *time.Time
		var maxUses, uses int
		var archived bool
		var inviteRoom string
		err := tx.QueryRow(req.Context(), `
			SELECT i.id, i.conversation_id, i.requires_approval, i.max_uses, i.uses, i.expires_at, i.revoked_at,
			       COALESCE((c.metadata->>'archived')::boolean, FALSE), COALESCE(NULLIF(c.room, ''), c.id::text)
			FROM agent_conversation_invites i
			JOIN agent_conversations c ON c.id = i.conversation_id AND c.tenant_id = i.tenant_id
			WHERE i.tenant_id = $1 AND i.token = $2 AND c.deleted_at IS NULL AND c.kind = 'group'
			FOR UPDATE OF i
		`, pc.TenantID, token).Scan(&inviteID, &convID, &requiresApproval, &maxUses, &uses, &expiresAt, &revokedAt, &archived, &inviteRoom)
		convRoom = inviteRoom
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "invite not found", nil)
		}
		if err != nil {
			return err
		}
		switch inviteInvalidReason(revokedAt, expiresAt, maxUses, uses) {
		case "revoked":
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invite has been revoked", nil)
		case "expired":
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invite has expired", nil)
		case "exhausted":
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invite has reached its usage limit", nil)
		}
		if archived {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "group is archived", nil)
		}
		var active bool
		if err := tx.QueryRow(req.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM agent_conversation_members
				WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human'
				  AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			)
		`, pc.TenantID, convID, userID).Scan(&active); err != nil {
			return err
		}
		if active {
			joined = true
			return nil
		}
		if requiresApproval {
			var existing uuid.UUID
			err := tx.QueryRow(req.Context(), `
				SELECT id FROM agent_conversation_join_requests
				WHERE tenant_id = $1 AND conversation_id = $2 AND user_id = $3 AND status = 'pending'
			`, pc.TenantID, convID, pc.EffectiveUserID()).Scan(&existing)
			if err == nil {
				requestID = existing
				pending = true
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := tx.QueryRow(req.Context(), `
				INSERT INTO agent_conversation_join_requests (tenant_id, conversation_id, user_id, invite_id)
				VALUES ($1, $2, $3, $4)
				RETURNING id
			`, pc.TenantID, convID, pc.EffectiveUserID(), inviteID).Scan(&requestID); err != nil {
				return err
			}
			pending = true
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, convID, pc, "join_request.created", "join_request", requestID.String(), map[string]any{"invite_id": inviteID.String()})
			return nil
		}
		if _, err := tx.Exec(req.Context(), `
			INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
			VALUES ($1, $2, 'human', $3, 'member')
			ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET left_at = NULL, role = 'member', muted = FALSE, muted_until = NULL
		`, pc.TenantID, convID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_invites SET uses = uses + 1 WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, inviteID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, convID, pc, "member.joined", "human", userID, map[string]any{"invite_id": inviteID.String()})
		joined = true
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if !pending {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.member", conversationMemberPayload(convID, convRoom, "joined", []map[string]any{{"member_type": "human", "member_id": userID, "role": "member"}}, pc.EffectiveUserID()))
	}
	if r.svc.SSE != nil {
		if pending {
			// Join requests are actionable only by group owners/admins.
			r.broadcastConversationEventRoles(req.Context(), pc.TenantID, convID, "conversation.join_request", map[string]any{
				"conversation_id": convID.String(), "request_id": requestID.String(), "user_id": userID,
			}, []string{"owner", "admin"})
		} else {
			r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
				"conversation_id": convID.String(),
				"member":          map[string]any{"member_type": "human", "member_id": userID, "role": "member"},
			})
		}
	}
	if pending {
		domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": true, "request_id": requestID.String(), "conversation_id": convID.String()})
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "joined": joined, "conversation_id": convID.String()})
}

type joinRequestRow struct {
	ID           string  `json:"id"`
	UserID       string  `json:"user_id"`
	DisplayName  string  `json:"display_name"`
	Status       string  `json:"status"`
	InviteID     string  `json:"invite_id,omitempty"`
	CreatedAt    string  `json:"created_at"`
	DecidedAt    *string `json:"decided_at,omitempty"`
	DecidedBy    string  `json:"decided_by,omitempty"`
	Conversation string  `json:"conversation_id,omitempty"`
}

func (r *Router) listConversationJoinRequests(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("status")))
	if status == "" {
		status = "pending"
	}
	if status != "pending" && status != "approved" && status != "rejected" && status != "all" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid status", nil))
		return
	}
	page, err := parseConversationListPage(req.URL.Query(), conversationJoinRequestsDefaultLimit, conversationListPageMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	var list []joinRequestRow
	hasMore := false
	var lastCreated time.Time
	var lastID uuid.UUID
	convID := ""
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "join requests are only supported for group conversations", nil)
		}
		if !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can view join requests", nil)
		}
		convID = c.ID.String()
		rows, err := tx.Query(req.Context(), `
			SELECT j.id, j.user_id, COALESCE(p.display_name, ''), j.status, COALESCE(j.invite_id::text, ''),
			       j.created_at, j.decided_at, COALESCE(j.decided_by::text, '')
			FROM agent_conversation_join_requests j
			LEFT JOIN principals p ON p.id = j.user_id
			WHERE j.tenant_id = $1 AND j.conversation_id = $2 AND ($3 = 'all' OR j.status = $3)
			  AND ($4::timestamptz IS NULL OR (j.created_at, j.id) < ($4, $5::uuid))
			ORDER BY j.created_at DESC, j.id DESC
			LIMIT $6
		`, pc.TenantID, c.ID, status, page.BeforeAt, page.BeforeID, page.Limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		list = []joinRequestRow{}
		for rows.Next() {
			if len(list) >= page.Limit {
				hasMore = true
				break
			}
			var it joinRequestRow
			var created time.Time
			var decided *time.Time
			if err := rows.Scan(&it.ID, &it.UserID, &it.DisplayName, &it.Status, &it.InviteID, &created, &decided, &it.DecidedBy); err != nil {
				return err
			}
			it.CreatedAt = created.UTC().Format(time.RFC3339)
			if decided != nil {
				s := decided.UTC().Format(time.RFC3339)
				it.DecidedAt = &s
			}
			lastCreated = created
			if id, perr := uuid.Parse(it.ID); perr == nil {
				lastID = id
			}
			list = append(list, it)
		}
		return rows.Err()
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if hasMore && len(list) > 0 && lastID != uuid.Nil {
		nextCursor = encodeNotificationCursor(lastCreated, lastID)
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":            list,
		"conversation_id": convID,
		"count":           len(list),
		"limit":           page.Limit,
		"has_more":        hasMore,
		"next_cursor":     nextCursor,
	})
}

func (r *Router) decideConversationJoinRequest(approve bool) func(http.ResponseWriter, *http.Request, *domain.PrincipalContext) {
	return func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		if !r.tenantReadOK(w, pc, "knowledge:read") {
			return
		}
		if !pc.HasProfile("writer") {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
			return
		}
		requestID, err := uuid.Parse(strings.TrimSpace(req.PathValue("requestID")))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid request id", nil))
			return
		}
		var convID uuid.UUID
		var convRoom string
		var targetUser string
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
			if err != nil {
				return err
			}
			if c.Kind != "group" {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "join requests are only supported for group conversations", nil)
			}
			if !c.canManageGroup() {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can decide join requests", nil)
			}
			convID = c.ID
			convRoom = c.Room
			var status string
			var inviteID *uuid.UUID
			err = tx.QueryRow(req.Context(), `
				SELECT user_id::text, status, invite_id FROM agent_conversation_join_requests
				WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
				FOR UPDATE
			`, pc.TenantID, c.ID, requestID).Scan(&targetUser, &status, &inviteID)
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "join request not found", nil)
			}
			if err != nil {
				return err
			}
			if status != "pending" {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "join request is already decided", nil)
			}
			if approve {
				// Approving never demotes an active group owner/admin: only rejoining former members
				// (left_at set) or plain members fall back to role "member".
				if _, err := tx.Exec(req.Context(), `
					INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
					VALUES ($1, $2, 'human', $3, 'member')
					ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET
						left_at = NULL,
						role = CASE WHEN agent_conversation_members.left_at IS NULL AND agent_conversation_members.role IN ('owner', 'admin')
						            THEN agent_conversation_members.role ELSE 'member' END,
						muted = FALSE, muted_until = NULL
				`, pc.TenantID, c.ID, targetUser); err != nil {
					return err
				}
				if inviteID != nil {
					if _, err := tx.Exec(req.Context(), `
						UPDATE agent_conversation_invites SET uses = uses + 1 WHERE tenant_id = $1 AND id = $2 AND (max_uses = 0 OR uses < max_uses)
					`, pc.TenantID, *inviteID); err != nil {
						return err
					}
				}
			}
			newStatus := "rejected"
			if approve {
				newStatus = "approved"
			}
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversation_join_requests SET status = $4, decided_by = $5, decided_at = NOW()
				WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			`, pc.TenantID, c.ID, requestID, newStatus, pc.EffectiveUserID()); err != nil {
				return err
			}
			if _, err := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, c.ID); err != nil {
				return err
			}
			action := "join_request.rejected"
			if approve {
				action = "join_request.approved"
			}
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, action, "join_request", requestID.String(), map[string]any{"user_id": targetUser})
			return nil
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if approve {
			memberPayload := map[string]any{"member_type": "human", "member_id": targetUser, "role": "member"}
			r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.member", conversationMemberPayload(convID, convRoom, "joined", []map[string]any{memberPayload}, pc.EffectiveUserID()))
			if r.svc.SSE != nil {
				r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
					"conversation_id": convID.String(),
					"member":          memberPayload,
				})
			}
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"ok": true, "approved": approve, "rejected": !approve,
			"request_id": requestID.String(), "member_id": targetUser, "conversation_id": convID.String(),
		})
	}
}
