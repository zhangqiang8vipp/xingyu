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
		Name:        "conversation_manage",
		Title:       "管理会话（查看详情/建群/建单聊、加人、移人、改标题/群设置、改角色/禁言、退群/转让群主/解散、置顶/免打扰、编辑/撤回/置顶消息、群邀请与入群审批、审计事件、会话沉淀、标记未读）",
		Profile:     "writer",
		Toolset:     "rooms",
		Description: "Use to manage Agent Desk conversations/groups: create/add_members/remove_member/rename/update_member/update_settings/leave/transfer_owner/dissolve/set_preferences/edit_message/retract_message/create_invite/list_invites/revoke_invite/list_join_requests/approve_join_request/reject_join_request/pin_message/unpin_message/list_events/get/digest/mark_unread. 支持 conversation_id 或 room；@handle / human:<uuid> 成员规则、from_agent 角色、权限门禁、limit/cursor 与错误码详见 xingyu://guide/product-manual。Returns conversation_id, room and active members.",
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
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.member", conversationMemberEventPayload(convID, target.Room, "added", added, pc.EffectiveUserID()))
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
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.member", conversationMemberEventPayload(convID, target.Room, "removed", []map[string]any{{"member_type": spec.Type, "member_id": spec.ID}}, pc.EffectiveUserID()), recipients)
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
