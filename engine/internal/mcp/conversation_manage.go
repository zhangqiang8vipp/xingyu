package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	conversationManageTitleMaxRunes = 80
	conversationManageMaxMembers    = 50
)

// conversationMemberSpec identifies one Agent Desk conversation member: an agent handle
// (stored as member_type=agent, lower-case) or a human principal uuid (member_type=human).
type conversationMemberSpec struct {
	Type string
	ID   string
}

func (m conversationMemberSpec) key() string {
	return m.Type + ":" + strings.ToLower(m.ID)
}

// conversationManageTool is the MCP counterpart of the Agent Desk conversation management
// REST endpoints (create conversation, add/remove members, rename, leave, transfer owner,
// dissolve). It lets an agent spin up a group or DM that loops in humans and other agents,
// keep membership tidy and close groups without the UI.
func conversationManageTool() ToolDef {
	return ToolDef{
		Name:    "conversation_manage",
		Title:   "管理会话（查看详情/建群/建单聊、加人、移人、改标题/群设置、改角色/禁言、退群/转让群主/解散、置顶/免打扰、编辑/撤回/置顶消息、群邀请与入群审批、审计事件、会话沉淀、标记未读）",
		Profile: "writer",
		Toolset: "rooms",
		Description: "Use to create an Agent Desk group or DM and manage its members without the Web UI. " +
			"action=create makes a group (kind=group, default), a dm (kind=dm, exactly one other member in members[]) or a room-bound conversation (kind=room, requires room as the room key and reuses an existing conversation bound to that room); owned by the calling user and adds members[] (\"agent:<handle>\" or \"human:<uuid>\"; bare values are agent handles; agent handles follow the agent handle rule: optional leading @, lowercased, at most 64 bytes, no whitespace or control characters); an optional project_id (uuid) files the new conversation under that project just like REST POST /api/v1/conversations (a malformed project_id, a title longer than 80 characters or a dm without exactly one other member is rejected with 400 before any DB access); an existing DM pair is reused instead of duplicated. " +
			"action=add_members adds members[] to conversation_id (or room); action=remove_member removes member (\"agent:<handle>\" or \"human:<uuid>\"); any invalid member entry (unknown type, empty id, malformed agent handle, non-uuid human) is rejected with 400 invalid member before any DB access; action=rename sets title (<=80 chars, gated by conv_rename). " +
			"action=update_member changes a human member's role (role: admin, member or readonly; ownership moves via transfer_owner only) and/or mute state (muted=true|false, or muted_until RFC3339 in the future which implies muted=true) on member (\"human:<uuid>\"; group only; owner/admin required; the owner cannot be changed, admins cannot manage other admins or grant admin, and you cannot change your own role or mute yourself). " +
			"action=leave makes the calling user leave a group (the group owner must transfer ownership first); action=transfer_owner hands the group to another human member (member=\"human:<uuid>\", owner only; the previous owner becomes admin); action=dissolve soft-deletes a group for everyone (owner only, gated by conv_delete; memberships close and invites are revoked). " +
			"action=set_preferences sets the calling user's own per-member preferences on conversation_id (or room): pinned=true|false puts the conversation at the top of their conversation list, and notify_muted=true|false (免打扰) stops conversation.mention notifications for them in this conversation; either or both may be passed. " +
			"action=update_settings (conversation_id or room; any of announcement <=1000 chars, description <=500, avatar_url http(s) <=500, model printable ASCII <=64 with empty clearing it, auto_digest=true|false, slow_mode_seconds 0..300, muted_all=true|false, muted_all_until RFC3339 in the future which implies muted_all=true, archived=true|false) changes group settings the same way as REST PATCH /api/v1/conversations/{id}; on a group the caller (human or from_agent role) must be owner/admin, on a DM only auto_digest, model and announcement are accepted (the rest are 400 group-only), at least one setting is required, and the change is audited as conversation.updated and broadcast as SSE conversation.updated (+ lifecycle webhook). " +
			"action=edit_message (conversation_id or room, message_id, body, from_agent) replaces the body of a message the calling agent sent (the same helper handle used as from_agent when posting; human messages are edited through REST by their human sender only): body is trimmed, non-empty and <=64000 bytes; non-sender 403, retracted 409, archived group or readonly member 403, missing 404; metadata edited_at/edit_count are stamped and echoed by conversation_read/room_read, original created_at/client_msg_id/mentions stay untouched (no mention re-notify, no webhook); re-sending the stored body is a no-op (edited=false); a real edit broadcasts SSE conversation.message with edited=true. " +
			"action=retract_message (conversation_id or room, message_id, optional reason <=200 chars) withdraws a message as a tombstone: allowed for the sender (calling human for human messages, or the calling agent handle via from_agent) or a group owner/admin; gated by conv_delete; idempotent; broadcasts SSE conversation.message with retracted=true. " +
			"action=pin_message (conversation_id or room, message_id, from_agent) pins one message in the conversation the same way as REST POST /api/v1/conversations/{id}/messages/{messageID}/pin: in a group the caller (human or from_agent role) must be owner/admin, in a DM any member may pin; the message must exist (404 message not found) and not be retracted (400 retracted message cannot be pinned); stores pinned_message_id/pinned_by/pinned_at in conversation metadata, audits message.pinned and broadcasts SSE conversation.updated. " +
			"action=unpin_message (conversation_id or room, message_id) clears the pin when message_id matches the current pinned message (404 message is not pinned otherwise; same group role gate), audits message.unpinned and broadcasts SSE conversation.updated. " +
			"action=list_events (conversation_id or room, optional limit 1..200 default 50, optional before RFC3339 or cursor = the previous next_cursor; passing both is 400) reads the conversation audit log like REST GET /api/v1/conversations/{id}/events: newest first rows {id, conversation_id, actor_type, actor_id, actor_name?, action, target_type?, target_id?, detail?, created_at} covering role/mute changes, invites, join-request decisions, message edits/retractions/pins and settings updates; in a group the caller (human or from_agent role) must be owner/admin (403 only group owner or admin can view audit events), in a DM any member may read; returns events, count, has_more, next_before (RFC3339 timestamp of the oldest row) and next_cursor (opaque keyset cursor for the next older page when has_more is true; interoperable with REST and never skips rows that share a timestamp). " +
			"Group invites and join requests (group only, owner/admin required, human caller or from_agent role): action=create_invite (conversation_id or room; optional requires_approval=true|false, expires_in_seconds 0..2592000 with 0 = never expires, max_uses 0..10000 with 0 = unlimited) mints an invite token and returns ok + invite {id, conversation_id, token, requires_approval, expires_at, max_uses, uses, created_at, join_path} (audited as invite.created; join_path is the /studio?view=chat&invite=<token> link to hand to a human); action=list_invites (conversation_id or room; optional limit 1..100 default 50, optional cursor = the previous page's next_cursor; out-of-range limit or malformed cursor is 400 before any DB access) lists newest invites (tokens included, revoked ones show revoked_at) and returns invites, count, limit, has_more and next_cursor; action=revoke_invite (invite_id) marks the invite revoked (404 invite not found, audited as invite.revoked); action=list_join_requests (optional status=pending|approved|rejected|all, default pending; optional limit 1..100 default 100, optional cursor = the previous page's next_cursor) lists newest join requests with display_name and returns join_requests, count, limit, has_more and next_cursor; REST GET /api/v1/conversations/{id}/invites and /join-requests mirror the same limit/cursor contract with identical cursors; action=approve_join_request (request_id) adds the requester as an active human member (role member; an active owner/admin keeps their role and is never demoted), consumes one use of the originating invite when present, and broadcasts SSE conversation.updated (+ lifecycle webhook); action=reject_join_request (request_id) marks the request rejected; both decisions are audited (join_request.approved / join_request.rejected), already-decided requests are 400 and missing ones 404. " +
			"action=get (conversation_id or room, optional from_agent) reads one conversation's metadata and settings like REST GET /api/v1/conversations/{id}: title, kind, project_id, created_at/updated_at, archived, auto_digest, muted_all/muted_all_until, slow_mode_seconds, announcement/description/avatar_url/model, pinned_message_id/pinned_by/pinned_at, readable by any active member (human caller or for_agent), non-members get conversation not found; it returns my_role (best of human_role and agent_role), the calling human's pinned/notify_muted/muted_until/conversation_pinned_at preferences, unread + reader (agent:<handle> when from_agent is set, else user:<uuid>) and members[] with member_type/member_id/role/muted/muted_until/notify_muted/pinned/joined_at (+display_name for humans). " +
			"action=digest (conversation_id or room, optional space_id, optional title, optional from_agent) distills the conversation into a traceable knowledge document like REST POST /api/v1/conversations/{id}/digest: it reads up to the latest 500 messages (decisions/results/reviews highlighted first, full chronological timeline with message ids and references/sources, secrets auto-redacted), then creates the document in space_id (or the first readable space when omitted) or updates the single existing digest document for that conversation (legacy_source_system=xingyu-conversation, so re-digesting never duplicates); any active member may digest (human caller or the for_agent agent), non-members get conversation not found; returns message_count, highlights, redacted, redaction_findings, source_conversation_id, source_room, document_id, space_id, title, slug, head_version, head_version_id, updated (on re-digest) and hint. " +
			"action=mark_unread (conversation_id or room, optional message_id, optional from_agent) resets the effective reader's read cursor backwards like REST DELETE /api/v1/conversations/{id}/read: without message_id the cursor is cleared so every visible message is unread again; with message_id the cursor moves to the message just before it so that message and newer are unread (404 message not found in conversation when unknown); without for_agent the caller's human cursor user:<uuid> is reset (same key as conversation_list/get/REST), with for_agent the agent:<handle> cursor is reset and unread counts only messages addressed to that agent or broadcasts; any active member may reset their own cursor, non-members get conversation not found; returns ok, conversation_id, room, reader, reset, unread, via, last_read_id/last_read_at (when a cursor remains) and hint. " +
			"Group owner/admin may add, remove and rename; for agents pass from_agent (its agent role counts too; `from_agent` must be an agent handle: optional leading @, at most 64 bytes, no whitespace, anything else is rejected with 400 `from_agent must be an agent handle`); `members[]` and `member` arguments obey the same agent handle rule (optional leading @, lowercased, at most 64 bytes, no whitespace or control characters) and invalid member entries are rejected with 400 invalid member before any DB access; non-members get conversation not found. Returns conversation_id, room and the active members.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action":             map[string]any{"type": "string", "enum": []string{"create", "add_members", "remove_member", "rename", "update_member", "update_settings", "leave", "transfer_owner", "dissolve", "set_preferences", "edit_message", "retract_message", "create_invite", "list_invites", "revoke_invite", "list_join_requests", "approve_join_request", "reject_join_request", "pin_message", "unpin_message", "list_events", "get", "digest", "mark_unread"}},
				"space_id":           map[string]any{"type": "string"},
				"kind":               map[string]any{"type": "string", "enum": []string{"group", "dm", "room"}},
				"project_id":         map[string]any{"type": "string"},
				"title":              map[string]any{"type": "string"},
				"conversation_id":    map[string]any{"type": "string"},
				"room":               map[string]any{"type": "string"},
				"from_agent":         map[string]any{"type": "string"},
				"members":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"member":             map[string]any{"type": "string"},
				"role":               map[string]any{"type": "string", "enum": []string{"admin", "member", "readonly"}},
				"muted":              map[string]any{"type": "boolean"},
				"muted_until":        map[string]any{"type": "string"},
				"pinned":             map[string]any{"type": "boolean"},
				"notify_muted":       map[string]any{"type": "boolean"},
				"message_id":         map[string]any{"type": "string"},
				"body":               map[string]any{"type": "string"},
				"reason":             map[string]any{"type": "string"},
				"announcement":       map[string]any{"type": "string"},
				"description":        map[string]any{"type": "string"},
				"avatar_url":         map[string]any{"type": "string"},
				"model":              map[string]any{"type": "string"},
				"auto_digest":        map[string]any{"type": "boolean"},
				"muted_all":          map[string]any{"type": "boolean"},
				"muted_all_until":    map[string]any{"type": "string"},
				"slow_mode_seconds":  map[string]any{"type": "integer"},
				"archived":           map[string]any{"type": "boolean"},
				"invite_id":          map[string]any{"type": "string"},
				"request_id":         map[string]any{"type": "string"},
				"requires_approval":  map[string]any{"type": "boolean"},
				"expires_in_seconds": map[string]any{"type": "integer"},
				"max_uses":           map[string]any{"type": "integer"},
				"status":             map[string]any{"type": "string", "enum": []string{"pending", "approved", "rejected", "all"}},
				"before":             map[string]any{"type": "string"},
				"cursor":             map[string]any{"type": "string"},
				"limit":              map[string]any{"type": "integer"},
			},
			"required": []string{"action"},
		},
	}
}

// parseConversationMemberSpec parses "agent:<handle>", "human:<uuid>" or a bare agent handle
// (a leading @ is ignored). Agent handles are lower-cased; human ids must be uuids.
func parseConversationMemberSpec(raw string) (conversationMemberSpec, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	if s == "" {
		return conversationMemberSpec{}, false
	}
	typ, id := "agent", s
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "agent:") {
		typ, id = "agent", strings.TrimSpace(s[len("agent:"):])
	} else if strings.HasPrefix(lower, "human:") {
		typ, id = "human", strings.TrimSpace(s[len("human:"):])
	}
	id = strings.TrimPrefix(strings.TrimSpace(id), "@")
	if typ == "agent" {
		id = strings.ToLower(id)
		if !validMCPAgentHandle(id) {
			return conversationMemberSpec{}, false
		}
		return conversationMemberSpec{Type: "agent", ID: id}, true
	}
	uid, err := uuid.Parse(id)
	if err != nil || uid == uuid.Nil {
		return conversationMemberSpec{}, false
	}
	return conversationMemberSpec{Type: "human", ID: uid.String()}, true
}

// parseConversationMemberList validates and de-duplicates member entries, skipping skipKey
// (the caller itself) and capping the fan-out at conversationManageMaxMembers. Any invalid
// entry fails the whole call with a 400 so typos never silently drop a member.
func parseConversationMemberList(raws []string, skipKey string) ([]conversationMemberSpec, error) {
	out := make([]conversationMemberSpec, 0, len(raws))
	seen := map[string]bool{}
	if skipKey != "" {
		seen[skipKey] = true
	}
	for _, raw := range raws {
		spec, ok := parseConversationMemberSpec(raw)
		if !ok {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member "+strconv.Quote(strings.TrimSpace(raw))+" (use agent:<handle> or human:<uuid>)", nil)
		}
		if seen[spec.key()] {
			continue
		}
		seen[spec.key()] = true
		out = append(out, spec)
		if len(out) >= conversationManageMaxMembers {
			break
		}
	}
	return out, nil
}

// conversationDMKey is the order-independent dm_key for a human+agent (or any pair) DM.
func conversationDMKey(a, b conversationMemberSpec) string {
	ka, kb := a.key(), b.key()
	if ka <= kb {
		return ka + "|" + kb
	}
	return kb + "|" + ka
}

// defaultConversationTitle names a new conversation from its non-creator members, mirroring
// the REST default ("单聊 · <peer>" / "群聊 · a, b" / "群聊").
func defaultConversationTitle(kind string, members []conversationMemberSpec) string {
	names := make([]string, 0, len(members))
	for i, m := range members {
		if i == 0 {
			continue
		}
		names = append(names, m.ID)
	}
	switch {
	case kind == "dm" && len(names) > 0:
		return "单聊 · " + names[0]
	case len(names) > 0:
		return "群聊 · " + strings.Join(names, ", ")
	default:
		return "群聊"
	}
}

func conversationRoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "member":
		return 2
	case "readonly":
		return 1
	}
	return 0
}

// bestConversationRole picks the strongest role among the caller's memberships (e.g. the
// human caller may be an owner while the acting agent is only a member, or vice versa).
func bestConversationRole(roles ...string) string {
	best, bestRank := "", 0
	for _, r := range roles {
		if rk := conversationRoleRank(r); rk > bestRank {
			best, bestRank = strings.ToLower(strings.TrimSpace(r)), rk
		}
	}
	if best == "" {
		return "member"
	}
	return best
}

func conversationCallerAgentHandle(fromAgent string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(fromAgent), "@"))
}

type conversationManageTarget struct {
	ID       uuid.UUID
	Kind     string
	Room     string
	Title    string
	Role     string
	Archived bool
}

// recordMCPConversationEvent appends a group governance audit row inside the caller's tx.
// Best-effort like the REST counterpart: audit failures never abort the action.
func recordMCPConversationEvent(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, convID uuid.UUID, action, targetType, targetID string, detail map[string]any) {
	raw := []byte("{}")
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			raw = b
		}
	}
	_, _ = tx.Exec(ctx, `
		INSERT INTO agent_conversation_events (tenant_id, conversation_id, actor_type, actor_id, action, target_type, target_id, detail)
		VALUES ($1, $2, 'human', $3, $4, $5, $6, $7::jsonb)
	`, pc.TenantID, convID, pc.EffectiveUserID().String(), action, targetType, targetID, string(raw))
}

// loadConversationManageTarget returns the conversation plus the caller's effective role.
// The caller is a member when either the human principal (pc.EffectiveUserID) or the acting
// agent handle (from_agent) is an active member; otherwise it fails with not found so
// non-members cannot probe conversation ids.
func loadConversationManageTarget(ctx context.Context, tx pgx.Tx, tenantID, convID, humanID uuid.UUID, agent string) (*conversationManageTarget, error) {
	var t conversationManageTarget
	err := tx.QueryRow(ctx, `
		SELECT c.id, c.kind, COALESCE(NULLIF(c.room, ''), c.id::text), c.title,
		       COALESCE((c.metadata->>'archived')::boolean, FALSE)
		FROM agent_conversations c
		WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL
	`, tenantID, convID).Scan(&t.ID, &t.Kind, &t.Room, &t.Title, &t.Archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT COALESCE(NULLIF(role, ''), 'member')
		FROM agent_conversation_members
		WHERE tenant_id = $1 AND conversation_id = $2 AND left_at IS NULL
		  AND ((member_type = 'human' AND LOWER(member_id) = $3)
		    OR (member_type = 'agent' AND $4 <> '' AND LOWER(member_id) = $4))
	`, tenantID, convID, strings.ToLower(humanID.String()), agent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := make([]string, 0, 2)
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return nil, err
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(roles) == 0 {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	t.Role = bestConversationRole(roles...)
	return &t, nil
}

// resolveManageTargetID accepts conversation_id (uuid) or a room key for the mutation actions.
func (s *Server) resolveManageTargetID(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string) (uuid.UUID, error) {
	if idStr := strings.TrimSpace(rawConvID); idStr != "" {
		id, err := uuid.Parse(idStr)
		if err != nil {
			return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id must be a uuid", nil)
		}
		return id, nil
	}
	room = strings.TrimSpace(room)
	if room == "" {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id or room is required", nil)
	}
	var id uuid.UUID
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id FROM agent_conversations
			WHERE tenant_id = $1 AND COALESCE(NULLIF(room, ''), id::text) = $2 AND deleted_at IS NULL
			ORDER BY updated_at DESC LIMIT 1
		`, pc.TenantID, room).Scan(&id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// conversationActiveMembers lists the active members of a conversation for tool responses.
func (s *Server) conversationActiveMembers(ctx context.Context, tenantID, convID uuid.UUID) []map[string]any {
	out := make([]map[string]any, 0)
	_ = s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT member_type, member_id, COALESCE(NULLIF(role, ''), 'member')
			FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND left_at IS NULL
			ORDER BY joined_at, member_id
		`, tenantID, convID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var mt, mid, role string
			if err := rows.Scan(&mt, &mid, &role); err != nil {
				return err
			}
			out = append(out, map[string]any{"member_type": mt, "member_id": mid, "role": role})
		}
		return rows.Err()
	})
	return out
}

func (s *Server) handleConversationManage(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Action           string   `json:"action"`
		Kind             string   `json:"kind"`
		SpaceID          string   `json:"space_id"`
		Title            string   `json:"title"`
		ConversationID   string   `json:"conversation_id"`
		Room             string   `json:"room"`
		FromAgent        string   `json:"from_agent"`
		ProjectID        string   `json:"project_id"`
		Members          []string `json:"members"`
		Member           string   `json:"member"`
		Role             *string  `json:"role"`
		Muted            *bool    `json:"muted"`
		MutedUntil       *string  `json:"muted_until"`
		Pinned           *bool    `json:"pinned"`
		NotifyMuted      *bool    `json:"notify_muted"`
		MessageID        string   `json:"message_id"`
		Body             string   `json:"body"`
		Reason           string   `json:"reason"`
		Announcement     *string  `json:"announcement"`
		Description      *string  `json:"description"`
		AvatarURL        *string  `json:"avatar_url"`
		Model            *string  `json:"model"`
		AutoDigest       *bool    `json:"auto_digest"`
		MutedAll         *bool    `json:"muted_all"`
		MutedAllUntil    *string  `json:"muted_all_until"`
		SlowMode         *int     `json:"slow_mode_seconds"`
		Archived         *bool    `json:"archived"`
		InviteID         string   `json:"invite_id"`
		RequestID        string   `json:"request_id"`
		RequiresApproval bool     `json:"requires_approval"`
		ExpiresInSeconds int      `json:"expires_in_seconds"`
		MaxUses          int      `json:"max_uses"`
		Status           string   `json:"status"`
		Before           string   `json:"before"`
		Cursor           string   `json:"cursor"`
		Limit            *int     `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	const actionList = "action must be create, add_members, remove_member, rename, update_member, update_settings, leave, transfer_owner, dissolve, set_preferences, edit_message, retract_message, create_invite, list_invites, revoke_invite, list_join_requests, approve_join_request, reject_join_request, pin_message, unpin_message, list_events, get, digest or mark_unread"
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "create", "add_members", "remove_member", "rename", "update_member", "update_settings", "leave", "transfer_owner", "dissolve", "set_preferences", "edit_message", "retract_message",
		"create_invite", "list_invites", "revoke_invite", "list_join_requests", "approve_join_request", "reject_join_request", "pin_message", "unpin_message", "list_events", "get", "digest", "mark_unread":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, actionList, nil)
	}
	callerAgent, callerAgentErr := parseMCPAgentHandle("from_agent", in.FromAgent)
	if callerAgentErr != nil {
		return nil, callerAgentErr
	}
	var createKind string
	if action == "create" {
		createKind = strings.ToLower(strings.TrimSpace(in.Kind))
		if createKind == "" {
			createKind = "group"
		}
		if createKind != "group" && createKind != "dm" && createKind != "room" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be group, dm, or room", nil)
		}
		if createKind == "room" && strings.TrimSpace(in.Room) == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room is required for kind=room", nil)
		}
		if p := strings.TrimSpace(in.ProjectID); p != "" {
			if parsed, perr := uuid.Parse(p); perr != nil || parsed == uuid.Nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "project_id must be a uuid", nil)
			}
		}
		if utf8.RuneCountInString(strings.TrimSpace(in.Title)) > conversationManageTitleMaxRunes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title too long (max 80 characters)", nil)
		}
	}
	var inviteID, requestID uuid.UUID
	var joinRequestStatus string
	if action == "create_invite" {
		if err := validateConversationInviteOptions(in.ExpiresInSeconds, in.MaxUses); err != nil {
			return nil, err
		}
	}
	if action == "revoke_invite" {
		id, perr := uuid.Parse(strings.TrimSpace(in.InviteID))
		if perr != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invite_id must be a uuid", nil)
		}
		inviteID = id
	}
	if action == "list_invites" {
		if _, _, _, perr := parseConversationInviteListArgs(in.Limit, in.Cursor, conversationInvitesDefaultLimit, conversationInviteListMaxLimit); perr != nil {
			return nil, perr
		}
	}
	if action == "list_join_requests" {
		st, serr := normalizeConversationJoinRequestStatus(in.Status)
		if serr != nil {
			return nil, serr
		}
		joinRequestStatus = st
		if _, _, _, perr := parseConversationInviteListArgs(in.Limit, in.Cursor, conversationJoinRequestsDefaultLimit, conversationInviteListMaxLimit); perr != nil {
			return nil, perr
		}
	}
	if action == "approve_join_request" || action == "reject_join_request" {
		id, perr := uuid.Parse(strings.TrimSpace(in.RequestID))
		if perr != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "request_id must be a uuid", nil)
		}
		requestID = id
	}
	var settingsUpd *conversationSettingsUpdate
	if action == "update_settings" {
		var serr error
		settingsUpd, serr = parseConversationSettingsInput(in.Announcement, in.Description, in.AvatarURL, in.Model, in.AutoDigest, in.MutedAll, in.MutedAllUntil, in.SlowMode, in.Archived)
		if serr != nil {
			return nil, serr
		}
	}
	if action == "edit_message" {
		if _, err := parseConversationMessageTarget(in.MessageID); err != nil {
			return nil, err
		}
		if _, err := normalizeMCPMessageEditBody(in.Body); err != nil {
			return nil, err
		}
		if callerAgent == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "from_agent is required for edit_message", nil)
		}
	}
	if action == "retract_message" {
		if _, err := parseConversationMessageTarget(in.MessageID); err != nil {
			return nil, err
		}
		if _, err := normalizeMCPRetractReason(in.Reason); err != nil {
			return nil, err
		}
	}
	if action == "pin_message" || action == "unpin_message" {
		if _, perr := parseConversationMessageTarget(in.MessageID); perr != nil {
			return nil, perr
		}
	}
	if action == "list_events" {
		if _, _, _, perr := parseConversationEventsArgs(in.Before, in.Cursor, in.Limit); perr != nil {
			return nil, perr
		}
	}
	if action == "set_preferences" {
		if err := validateConversationPreferencesInput(in.Pinned, in.NotifyMuted); err != nil {
			return nil, err
		}
	}
	if action == "rename" && !s.featureEnabled(ctx, pc, "conv_rename") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_rename", nil)
	}
	if action == "dissolve" && !s.featureEnabled(ctx, pc, "conv_delete") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_delete", nil)
	}
	if action == "retract_message" && !s.featureEnabled(ctx, pc, "conv_delete") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_delete", nil)
	}
	if action == "transfer_owner" {
		spec, ok := parseConversationMemberSpec(in.Member)
		if !ok || spec.Type != "human" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (human:<uuid>)", nil)
		}
		if strings.EqualFold(spec.ID, pc.EffectiveUserID().String()) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot transfer ownership to yourself", nil)
		}
	}
	if action == "update_member" {
		if _, err := parseUpdateMemberInput(pc, in.Member, in.Role, in.Muted, in.MutedUntil); err != nil {
			return nil, err
		}
	}
	if action == "create" || action == "add_members" {
		skipKey := ""
		if action == "create" {
			skipKey = "human:" + strings.ToLower(pc.EffectiveUserID().String())
		}
		specs, merr := parseConversationMemberList(in.Members, skipKey)
		if merr != nil {
			return nil, merr
		}
		if action == "add_members" && len(specs) == 0 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "members[] is required", nil)
		}
		if action == "create" && createKind == "dm" && len(specs) != 1 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "dm requires exactly one other member in members[]", nil)
		}
	}
	if action == "remove_member" {
		if _, ok := parseConversationMemberSpec(in.Member); !ok {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (agent:<handle> or human:<uuid>)", nil)
		}
	}
	if action == "get" {
		if err := validateConversationManageSelector(in.ConversationID, in.Room); err != nil {
			return nil, err
		}
	}
	if action == "digest" {
		if err := validateConversationManageSelector(in.ConversationID, in.Room); err != nil {
			return nil, err
		}
		if sp := strings.TrimSpace(in.SpaceID); sp != "" {
			if _, err := uuid.Parse(sp); err != nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "space_id must be a uuid", nil)
			}
		}
	}
	if action == "mark_unread" {
		if err := validateConversationManageSelector(in.ConversationID, in.Room); err != nil {
			return nil, err
		}
		if _, err := validateConversationMarkUnreadMessageID(in.MessageID); err != nil {
			return nil, err
		}
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	agent := callerAgent
	switch action {
	case "create":
		return s.conversationManageCreate(ctx, pc, createKind, in.Title, in.Room, in.ProjectID, in.Members)
	case "add_members":
		return s.conversationManageAddMembers(ctx, pc, in.ConversationID, in.Room, agent, in.Members)
	case "remove_member":
		return s.conversationManageRemoveMember(ctx, pc, in.ConversationID, in.Room, agent, in.Member)
	case "rename":
		return s.conversationManageRename(ctx, pc, in.ConversationID, in.Room, agent, in.Title)
	case "update_member":
		return s.conversationManageUpdateMember(ctx, pc, in.ConversationID, in.Room, agent, in.Member, in.Role, in.Muted, in.MutedUntil)
	case "update_settings":
		return s.conversationManageUpdateSettings(ctx, pc, in.ConversationID, in.Room, agent, settingsUpd)
	case "leave":
		return s.conversationManageLeave(ctx, pc, in.ConversationID, in.Room)
	case "transfer_owner":
		return s.conversationManageTransferOwner(ctx, pc, in.ConversationID, in.Room, in.Member)
	case "dissolve":
		return s.conversationManageDissolve(ctx, pc, in.ConversationID, in.Room)
	case "set_preferences":
		return s.conversationManageSetPreferences(ctx, pc, in.ConversationID, in.Room, in.Pinned, in.NotifyMuted)
	case "edit_message":
		return s.conversationManageEditMessage(ctx, pc, in.ConversationID, in.Room, agent, in.MessageID, in.Body)
	case "retract_message":
		return s.conversationManageRetractMessage(ctx, pc, in.ConversationID, in.Room, agent, in.MessageID, in.Reason)
	case "create_invite":
		return s.conversationManageCreateInvite(ctx, pc, in.ConversationID, in.Room, agent, in.RequiresApproval, in.ExpiresInSeconds, in.MaxUses)
	case "list_invites":
		return s.conversationManageListInvites(ctx, pc, in.ConversationID, in.Room, agent, in.Limit, in.Cursor)
	case "revoke_invite":
		return s.conversationManageRevokeInvite(ctx, pc, in.ConversationID, in.Room, agent, inviteID)
	case "list_join_requests":
		return s.conversationManageListJoinRequests(ctx, pc, in.ConversationID, in.Room, agent, joinRequestStatus, in.Limit, in.Cursor)
	case "approve_join_request":
		return s.conversationManageDecideJoinRequest(ctx, pc, in.ConversationID, in.Room, agent, requestID, true)
	case "reject_join_request":
		return s.conversationManageDecideJoinRequest(ctx, pc, in.ConversationID, in.Room, agent, requestID, false)
	case "pin_message":
		return s.conversationManagePinMessage(ctx, pc, in.ConversationID, in.Room, agent, in.MessageID)
	case "unpin_message":
		return s.conversationManageUnpinMessage(ctx, pc, in.ConversationID, in.Room, agent, in.MessageID)
	case "list_events":
		return s.conversationManageListEvents(ctx, pc, in.ConversationID, in.Room, agent, in.Before, in.Cursor, in.Limit)
	case "get":
		return s.conversationManageGet(ctx, pc, in.ConversationID, in.Room, agent)
	case "digest":
		return s.conversationManageDigest(ctx, pc, in.ConversationID, in.Room, agent, in.SpaceID, in.Title)
	case "mark_unread":
		return s.conversationManageMarkUnread(ctx, pc, in.ConversationID, in.Room, agent, in.MessageID)
	}
	return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, actionList, nil)
}

// conversationMemberUpdate is the validated form of an update_member request: which member,
// an optional new role and an optional mute change (mirrors REST changeConversationMemberRole).
type conversationMemberUpdate struct {
	Member     conversationMemberSpec
	HasRole    bool
	Role       string
	MuteChange bool
	Muted      bool
	MutedUntil *time.Time
}

// parseUpdateMemberInput validates update_member arguments without touching the database so
// malformed calls fail with a deterministic 400 even when the DB is unavailable.
func parseUpdateMemberInput(pc *domain.PrincipalContext, rawMember string, rawRole *string, muted *bool, rawUntil *string) (*conversationMemberUpdate, error) {
	roleGiven := rawRole != nil && strings.TrimSpace(*rawRole) != ""
	untilGiven := rawUntil != nil && strings.TrimSpace(*rawUntil) != ""
	muteChange := muted != nil || untilGiven
	if rawRole == nil && muted == nil && rawUntil == nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role, muted, or muted_until is required", nil)
	}
	if !roleGiven && !muteChange {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role, muted, or muted_until is required", nil)
	}
	spec, ok := parseConversationMemberSpec(rawMember)
	if !ok || spec.Type != "human" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (human:<uuid>)", nil)
	}
	u := &conversationMemberUpdate{Member: spec, HasRole: roleGiven, MuteChange: muteChange}
	if roleGiven {
		role := strings.ToLower(strings.TrimSpace(*rawRole))
		switch role {
		case "owner":
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "use transfer_owner to change group ownership", nil)
		case "admin", "member", "readonly":
			u.Role = role
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role must be admin, member, or readonly", nil)
		}
	}
	if muted != nil {
		u.Muted = *muted
	}
	if untilGiven {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*rawUntil))
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_until must be RFC3339", nil)
		}
		if !t.After(time.Now()) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_until must be in the future", nil)
		}
		u.Muted = true
		u.MutedUntil = &t
	}
	self := strings.EqualFold(spec.ID, pc.EffectiveUserID().String())
	if u.MuteChange && self {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot mute yourself", nil)
	}
	if u.HasRole && self {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot change your own role", nil)
	}
	return u, nil
}

// conversationManageUpdateMember changes a human member's group role and/or mute state,
// mirroring REST PATCH /conversations/{id}/members/{memberID}: group only, caller must be
// owner/admin (human principal or from_agent role), the owner cannot be changed, admins
// cannot manage admins or grant admin, and neither your own role nor your own mute can change.
func (s *Server) conversationManageUpdateMember(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMember string, rawRole *string, muted *bool, rawUntil *string) (any, error) {
	upd, err := parseUpdateMemberInput(pc, rawMember, rawRole, muted, rawUntil)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var (
		target   conversationManageTarget
		targetID string
		newRole  string
		newMuted bool
		newUntil *time.Time
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "roles and mute are only supported in group conversations", nil)
		}
		if conversationRoleRank(t.Role) < conversationRoleRank("admin") {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can change roles", nil)
		}
		var current string
		var curMuted bool
		var curUntil *time.Time
		qerr := tx.QueryRow(ctx, `
			SELECT member_id, COALESCE(NULLIF(role, ''), 'member'), muted, muted_until FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, convID, upd.Member.ID).Scan(&targetID, &current, &curMuted, &curUntil)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		if qerr != nil {
			return qerr
		}
		current = strings.ToLower(strings.TrimSpace(current))
		if current == "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "the group owner cannot be changed", nil)
		}
		if t.Role == "admin" && current == "admin" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can manage admins", nil)
		}
		newRole = current
		if upd.HasRole {
			if t.Role == "admin" && upd.Role == "admin" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can manage admin roles", nil)
			}
			newRole = upd.Role
		}
		newMuted, newUntil = curMuted, curUntil
		if upd.MuteChange {
			newMuted, newUntil = upd.Muted, upd.MutedUntil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET role = $4, muted = $5, muted_until = $6
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, targetID, newRole, newMuted, newUntil); err != nil {
			return err
		}
		if upd.HasRole && newRole != current {
			recordMCPConversationEvent(ctx, tx, pc, convID, "member.role_changed", "human", targetID, map[string]any{"from": current, "to": newRole, "via": "mcp"})
		}
		if upd.MuteChange {
			action := "member.unmuted"
			detail := map[string]any{"via": "mcp"}
			if newMuted {
				action = "member.muted"
				if newUntil != nil {
					detail["muted_until"] = newUntil.UTC().Format(time.RFC3339)
				}
			}
			recordMCPConversationEvent(ctx, tx, pc, convID, action, "human", targetID, detail)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	memberPayload := map[string]any{"member_type": "human", "member_id": targetID, "role": newRole, "muted": newMuted}
	if newUntil != nil {
		memberPayload["muted_until"] = newUntil.UTC().Format(time.RFC3339)
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"member":          memberPayload,
	})
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "member": memberPayload, "via": "mcp"}, nil
}

// humanConversationMembershipRole returns the calling human's own active role in a conversation,
// independent of any from_agent membership. Lifecycle actions (leave / transfer_owner / dissolve)
// follow the REST handlers and act on the human principal, so they check this role rather than
// the best role across human and agent memberships.
func humanConversationMembershipRole(ctx context.Context, tx pgx.Tx, tenantID, convID, humanID uuid.UUID) (string, error) {
	var role string
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
		WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human'
		  AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
	`, tenantID, convID, humanID.String()).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(role)), nil
}

// conversationManageLeave makes the calling human leave a group (left_at = NOW()), mirroring
// REST POST /conversations/{id}/leave. DMs are not leavable and the owner must transfer first.
// Recipients are resolved before the membership row closes so the leaver also gets the event.
func (s *Server) conversationManageLeave(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	actor := pc.EffectiveUserID().String()
	var (
		target     conversationManageTarget
		recipients map[uuid.UUID]struct{}
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var role string
		if role, err = humanConversationMembershipRole(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID()); err != nil {
			return err
		}
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), "")
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "leave is only supported for group conversations", nil)
		}
		if role == "owner" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "group owner must transfer ownership before leaving", nil)
		}
		if recipients, err = conversationRecipientIDsTx(ctx, tx, pc.TenantID, convID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET left_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "member.left", "human", actor, map[string]any{"via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"left":            true,
		"member_id":       actor,
	}, recipients)
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "left": true, "member_id": actor, "via": "mcp"}, nil
}

// conversationManageTransferOwner hands group ownership to another active human member,
// mirroring REST POST /conversations/{id}/transfer-owner: owner only, target must be a human
// member other than the caller, and the previous owner is demoted to admin.
func (s *Server) conversationManageTransferOwner(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, rawMember string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	spec, ok := parseConversationMemberSpec(rawMember)
	if !ok || spec.Type != "human" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (human:<uuid>)", nil)
	}
	actor := pc.EffectiveUserID().String()
	if strings.EqualFold(spec.ID, actor) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot transfer ownership to yourself", nil)
	}
	var target conversationManageTarget
	var targetID string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		role, rerr := humanConversationMembershipRole(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID())
		if rerr != nil {
			return rerr
		}
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), "")
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "ownership transfer is only supported in group conversations", nil)
		}
		if role != "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can transfer ownership", nil)
		}
		var currentRole string
		qerr := tx.QueryRow(ctx, `
			SELECT member_id, COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, convID, spec.ID).Scan(&targetID, &currentRole)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		if qerr != nil {
			return qerr
		}
		if strings.EqualFold(currentRole, "owner") {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is already the group owner", nil)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET role = 'owner'
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, targetID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET role = 'admin'
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "owner.transferred", "human", targetID, map[string]any{"previous_owner_id": actor, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id":   convID.String(),
		"owner_id":          targetID,
		"previous_owner_id": actor,
		"member":            map[string]any{"member_type": "human", "member_id": targetID, "role": "owner"},
	})
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "owner_id": targetID, "previous_owner_id": actor, "via": "mcp"}, nil
}

// conversationManageDissolve closes a group for every member, mirroring REST
// POST /conversations/{id}/dissolve (gated by conv_delete, owner only): the conversation row is
// soft-deleted so history stays for audit, all memberships close and pending invites are revoked.
func (s *Server) conversationManageDissolve(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	actor := pc.EffectiveUserID().String()
	var (
		target     conversationManageTarget
		recipients map[uuid.UUID]struct{}
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		role, rerr := humanConversationMembershipRole(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID())
		if rerr != nil {
			return rerr
		}
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), "")
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "dissolve is only supported for group conversations", nil)
		}
		if role != "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can dissolve the group", nil)
		}
		// Resolve recipients before all membership rows are closed so every member receives the event.
		if recipients, err = conversationRecipientIDsTx(ctx, tx, pc.TenantID, convID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversations
			SET deleted_at = NOW(),
			    updated_at = NOW(),
			    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
			      'dissolved_at', NOW()::text,
			      'dissolved_by', $3::text,
			      'deleted_by', $3::text
			    )
			WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, pc.TenantID, convID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET left_at = COALESCE(left_at, NOW())
			WHERE tenant_id = $1 AND conversation_id = $2
		`, pc.TenantID, convID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_invites SET revoked_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND revoked_at IS NULL
		`, pc.TenantID, convID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "conversation.dissolved", "conversation", convID.String(), map[string]any{"dissolved_by": actor, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.deleted", map[string]any{
		"conversation_id": convID.String(),
		"dissolved":       true,
		"dissolved_by":    actor,
	}, recipients)
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "dissolved": true, "dissolved_by": actor, "via": "mcp"}, nil
}

// validateConversationPreferencesInput rejects a set_preferences call that changes nothing before
// any database access.
func validateConversationPreferencesInput(pinned, notifyMuted *bool) error {
	if pinned == nil && notifyMuted == nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pinned or notify_muted is required", nil)
	}
	return nil
}

// conversationManageSetPreferences updates the calling user's own per-member preferences
// (pinned / notify_muted) on a conversation they belong to, mirroring REST
// PATCH /api/v1/conversations/{id}/preferences. Preferences are private: no SSE or event is emitted.
func (s *Server) conversationManageSetPreferences(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string, pinned, notifyMuted *bool) (any, error) {
	if err := validateConversationPreferencesInput(pinned, notifyMuted); err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	humanID := strings.ToLower(pc.EffectiveUserID().String())
	var out map[string]any
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var exists int
		err := tx.QueryRow(ctx, `
			SELECT 1 FROM agent_conversations WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, pc.TenantID, convID).Scan(&exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		if err != nil {
			return err
		}
		var curPinned, curMuted bool
		var curPinnedAt *time.Time
		err = tx.QueryRow(ctx, `
			SELECT pinned, pinned_at, notify_muted FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = $3 AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, convID, humanID).Scan(&curPinned, &curPinnedAt, &curMuted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		if err != nil {
			return err
		}
		nextPinned, nextPinnedAt, nextMuted := curPinned, curPinnedAt, curMuted
		if pinned != nil {
			if *pinned {
				if !nextPinned || nextPinnedAt == nil {
					t := time.Now().UTC()
					nextPinnedAt = &t
				}
				nextPinned = true
			} else {
				nextPinned = false
				nextPinnedAt = nil
			}
		}
		if notifyMuted != nil {
			nextMuted = *notifyMuted
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET pinned = $4, pinned_at = $5, notify_muted = $6
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = $3 AND left_at IS NULL
		`, pc.TenantID, convID, humanID, nextPinned, nextPinnedAt, nextMuted); err != nil {
			return err
		}
		out = map[string]any{
			"conversation_id": convID.String(),
			"pinned":          nextPinned,
			"notify_muted":    nextMuted,
			"via":             "mcp",
		}
		if nextPinnedAt != nil {
			out["conversation_pinned_at"] = nextPinnedAt.UTC().Format(time.RFC3339)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// conversationManageCreate creates a group (default) or a one-to-one DM. The calling human is
// always the owner; members[] adds active agent/human members. An existing DM pair (including a
// soft-deleted one) is reused/revived in place, matching the REST create semantics.
func (s *Server) conversationManageCreate(ctx context.Context, pc *domain.PrincipalContext, rawKind, rawTitle, rawRoom, rawProjectID string, rawMembers []string) (any, error) {
	kind := strings.ToLower(strings.TrimSpace(rawKind))
	if kind == "" {
		kind = "group"
	}
	if kind != "group" && kind != "dm" && kind != "room" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be group, dm, or room", nil)
	}
	roomKey := strings.TrimSpace(rawRoom)
	if kind == "room" && roomKey == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room is required for kind=room", nil)
	}
	creator := conversationMemberSpec{Type: "human", ID: pc.EffectiveUserID().String()}
	others, err := parseConversationMemberList(rawMembers, creator.key())
	if err != nil {
		return nil, err
	}
	if kind == "dm" && len(others) != 1 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "dm requires exactly one other member in members[]", nil)
	}
	title := strings.TrimSpace(rawTitle)
	if utf8.RuneCountInString(title) > conversationManageTitleMaxRunes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title too long (max 80 characters)", nil)
	}
	members := append([]conversationMemberSpec{creator}, others...)
	if title == "" {
		if kind == "room" {
			title = roomKey
		} else {
			title = defaultConversationTitle(kind, members)
		}
	}
	var dmKey *string
	if kind == "dm" {
		k := conversationDMKey(creator, others[0])
		dmKey = &k
	}
	newID := uuid.New()
	room := newID.String()
	if kind == "room" {
		room = roomKey
	}
	var projectPtr *uuid.UUID
	if p := strings.TrimSpace(rawProjectID); p != "" {
		parsed, perr := uuid.Parse(p)
		if perr != nil || parsed == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "project_id must be a uuid", nil)
		}
		projectPtr = &parsed
	}
	resProject := ""
	if projectPtr != nil {
		resProject = projectPtr.String()
	}
	var (
		convID   uuid.UUID
		resTitle = title
		created  bool
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		for _, m := range members {
			if m.Type != "human" {
				continue
			}
			uid, _ := uuid.Parse(m.ID)
			var exists int
			herr := tx.QueryRow(ctx, `SELECT 1 FROM principals WHERE id = $1 AND principal_type = 'user' AND status = 'active'`, uid).Scan(&exists)
			if errors.Is(herr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "human member not found: "+m.ID, nil)
			}
			if herr != nil {
				return herr
			}
		}
		if dmKey != nil {
			var wasDeleted bool
			var exRoom string
			qerr := tx.QueryRow(ctx, `
				SELECT id, deleted_at IS NOT NULL, COALESCE(NULLIF(room, ''), id::text)
				FROM agent_conversations WHERE tenant_id = $1 AND dm_key = $2
			`, pc.TenantID, *dmKey).Scan(&convID, &wasDeleted, &exRoom)
			if qerr == nil {
				room = exRoom
				if room == "" {
					room = convID.String()
				}
				if wasDeleted {
					if _, rerr := tx.Exec(ctx, `
						UPDATE agent_conversations
						SET deleted_at = NULL, updated_at = NOW(), metadata = COALESCE(metadata, '{}'::jsonb) - 'deleted_by'
						WHERE tenant_id = $1 AND id = $2
					`, pc.TenantID, convID); rerr != nil {
						return rerr
					}
					for i, m := range members {
						role := "member"
						if i == 0 {
							role = "owner"
						}
						if _, rerr := tx.Exec(ctx, `
							INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
							VALUES ($1, $2, $3, $4, $5)
							ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET left_at = NULL
						`, pc.TenantID, convID, m.Type, m.ID, role); rerr != nil {
							return rerr
						}
					}
					created = true
					recordMCPConversationEvent(ctx, tx, pc, convID, "conversation.restored", "conversation", convID.String(), map[string]any{"kind": kind, "via": "mcp"})
				}
				if serr := tx.QueryRow(ctx, `SELECT COALESCE(title, ''), COALESCE(project_id::text, '') FROM agent_conversations WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID).Scan(&resTitle, &resProject); serr != nil {
					return serr
				}
				return nil
			}
			if !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
		}
		if kind == "room" {
			var exID uuid.UUID
			qerr := tx.QueryRow(ctx, `
				SELECT id FROM agent_conversations
				WHERE tenant_id = $1 AND room = $2 AND deleted_at IS NULL
				ORDER BY updated_at DESC LIMIT 1
			`, pc.TenantID, room).Scan(&exID)
			if qerr == nil {
				convID = exID
				if serr := tx.QueryRow(ctx, `SELECT COALESCE(title, ''), COALESCE(project_id::text, '') FROM agent_conversations WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID).Scan(&resTitle, &resProject); serr != nil {
					return serr
				}
				return nil
			}
			if !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO agent_conversations (id, tenant_id, kind, room, dm_key, project_id, title, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id
		`, newID, pc.TenantID, kind, room, dmKey, projectPtr, title, pc.EffectiveUserID()).Scan(&convID); err != nil {
			return err
		}
		for i, m := range members {
			role := "member"
			if i == 0 {
				role = "owner"
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (conversation_id, member_type, member_id) DO NOTHING
			`, pc.TenantID, convID, m.Type, m.ID, role); err != nil {
				return err
			}
		}
		created = true
		resTitle = title
		recordMCPConversationEvent(ctx, tx, pc, convID, "conversation.created", "conversation", convID.String(), map[string]any{"kind": kind, "title": title, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"conversation_id": convID.String(), "kind": kind, "room": room, "title": resTitle,
		"project_id": resProject, "created": created, "members": s.conversationActiveMembers(ctx, pc.TenantID, convID), "via": "mcp",
	}, nil
}

// conversationManageAddMembers adds agent/human members to an existing conversation. Group
// mutations require the caller (human principal or from_agent) to be owner/admin; DM follows
// the REST rule where any member may add.
func (s *Server) conversationManageAddMembers(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string, rawMembers []string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	specs, err := parseConversationMemberList(rawMembers, "")
	if err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "members[] is required", nil)
	}
	var target conversationManageTarget
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		if t.Kind == "group" && conversationRoleRank(t.Role) < conversationRoleRank("admin") {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can add members", nil)
		}
		target = *t
		for _, m := range specs {
			if m.Type != "human" {
				continue
			}
			uid, _ := uuid.Parse(m.ID)
			var exists int
			herr := tx.QueryRow(ctx, `SELECT 1 FROM principals WHERE id = $1 AND principal_type = 'user' AND status = 'active'`, uid).Scan(&exists)
			if errors.Is(herr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "human member not found: "+m.ID, nil)
			}
			if herr != nil {
				return herr
			}
		}
		for _, m := range specs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
				VALUES ($1, $2, $3, $4, 'member')
				ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET left_at = NULL, role = 'member', muted = FALSE, muted_until = NULL
			`, pc.TenantID, convID, m.Type, m.ID); err != nil {
				return err
			}
			recordMCPConversationEvent(ctx, tx, pc, convID, "member.added", m.Type, m.ID, map[string]any{"via": "mcp"})
		}
		_, err = tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, convID, pc.TenantID)
		return err
	})
	if err != nil {
		return nil, err
	}
	added := make([]map[string]any, 0, len(specs))
	for _, m := range specs {
		added = append(added, map[string]any{"member_type": m.Type, "member_id": m.ID, "role": "member"})
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"added_members":   added,
	})
	return map[string]any{
		"conversation_id": convID.String(), "room": target.Room, "title": target.Title,
		"added": len(added), "added_members": added, "members": s.conversationActiveMembers(ctx, pc.TenantID, convID),
	}, nil
}

// conversationManageRemoveMember closes a member's membership (left_at = NOW()). Group rules
// mirror REST: owner/admin only, owner cannot be removed, admins cannot remove admins, and the
// calling human cannot remove themselves.
func (s *Server) conversationManageRemoveMember(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMember string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	spec, ok := parseConversationMemberSpec(rawMember)
	if !ok {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (agent:<handle> or human:<uuid>)", nil)
	}
	if spec.Type == "human" && strings.EqualFold(spec.ID, pc.EffectiveUserID().String()) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot remove yourself", nil)
	}
	var (
		target     conversationManageTarget
		recipients map[uuid.UUID]struct{}
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		target = *t
		if recipients, err = conversationRecipientIDsTx(ctx, tx, pc.TenantID, convID); err != nil {
			return err
		}
		if t.Kind == "group" {
			if conversationRoleRank(t.Role) < conversationRoleRank("admin") {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can remove members", nil)
			}
			var targetRole string
			terr := tx.QueryRow(ctx, `
				SELECT COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
				WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = $3 AND LOWER(member_id) = LOWER($4) AND left_at IS NULL
			`, pc.TenantID, convID, spec.Type, spec.ID).Scan(&targetRole)
			if errors.Is(terr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
			}
			if terr != nil {
				return terr
			}
			if strings.EqualFold(targetRole, "owner") {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group owner cannot be removed", nil)
			}
			if strings.EqualFold(t.Role, "admin") && strings.EqualFold(targetRole, "admin") {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "admins cannot remove other admins", nil)
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET left_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = $3 AND LOWER(member_id) = LOWER($4) AND left_at IS NULL
		`, pc.TenantID, convID, spec.Type, spec.ID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "member.removed", spec.Type, spec.ID, map[string]any{"via": "mcp"})
		_, err = tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, convID, pc.TenantID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"removed_member":  map[string]any{"member_type": spec.Type, "member_id": spec.ID},
	}, recipients)
	return map[string]any{
		"conversation_id": convID.String(), "room": target.Room,
		"removed": map[string]any{"member_type": spec.Type, "member_id": spec.ID},
		"members": s.conversationActiveMembers(ctx, pc.TenantID, convID),
	}, nil
}

// conversationManageRename updates a conversation title (<=80 runes). Gated by conv_rename
// (checked by handleConversationManage) and restricted to group owner/admin, mirroring REST.
func (s *Server) conversationManageRename(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawTitle string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(rawTitle)
	if title == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title is required", nil)
	}
	if utf8.RuneCountInString(title) > conversationManageTitleMaxRunes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title too long (max 80 characters)", nil)
	}
	var target conversationManageTarget
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		if t.Kind == "group" && conversationRoleRank(t.Role) < conversationRoleRank("admin") {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can edit group settings", nil)
		}
		target = *t
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET title = $3, updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID, title); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "conversation.updated", "conversation", convID.String(), map[string]any{"title": title, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{"conversation_id": convID.String(), "title": title})
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "title": title, "members": s.conversationActiveMembers(ctx, pc.TenantID, convID)}, nil
}
