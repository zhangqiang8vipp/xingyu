package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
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
// REST endpoints (create conversation, add/remove members, rename). It lets an agent spin up
// a group or DM that loops in humans and other agents, and keep membership tidy, without the UI.
func conversationManageTool() ToolDef {
	return ToolDef{
		Name:    "conversation_manage",
		Title:   "管理会话（建群/建单聊、加人、移人、改标题）",
		Profile: "writer",
		Toolset: "rooms",
		Description: "Use to create an Agent Desk group or DM and manage its members without the Web UI. " +
			"action=create makes a group (kind=group, default) or a dm (kind=dm, exactly one other member in members[]) owned by the calling user and adds members[] (\"agent:<handle>\" or \"human:<uuid>\"; bare values are agent handles); an existing DM pair is reused instead of duplicated. " +
			"action=add_members adds members[] to conversation_id (or room); action=remove_member removes member (\"agent:<handle>\" or \"human:<uuid>\"); action=rename sets title (<=80 chars, gated by conv_rename). " +
			"Group owner/admin may add, remove and rename; for agents pass from_agent (its agent role counts too); non-members get conversation not found. Returns conversation_id, room and the active members.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action":          map[string]any{"type": "string", "enum": []string{"create", "add_members", "remove_member", "rename"}},
				"kind":            map[string]any{"type": "string", "enum": []string{"group", "dm"}},
				"title":           map[string]any{"type": "string"},
				"conversation_id": map[string]any{"type": "string"},
				"room":            map[string]any{"type": "string"},
				"from_agent":      map[string]any{"type": "string"},
				"members":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"member":          map[string]any{"type": "string"},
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
		if id == "" || utf8.RuneCountInString(id) > 128 || strings.ContainsAny(id, " \t\r\n") {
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
	ID    uuid.UUID
	Kind  string
	Room  string
	Title string
	Role  string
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
		SELECT c.id, c.kind, COALESCE(NULLIF(c.room, ''), c.id::text), c.title
		FROM agent_conversations c
		WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL
	`, tenantID, convID).Scan(&t.ID, &t.Kind, &t.Room, &t.Title)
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
		Action         string   `json:"action"`
		Kind           string   `json:"kind"`
		Title          string   `json:"title"`
		ConversationID string   `json:"conversation_id"`
		Room           string   `json:"room"`
		FromAgent      string   `json:"from_agent"`
		Members        []string `json:"members"`
		Member         string   `json:"member"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action != "create" && action != "add_members" && action != "remove_member" && action != "rename" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be create, add_members, remove_member or rename", nil)
	}
	if action == "rename" && !s.featureEnabled(ctx, pc, "conv_rename") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_rename", nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	agent := conversationCallerAgentHandle(in.FromAgent)
	switch action {
	case "create":
		return s.conversationManageCreate(ctx, pc, in.Kind, in.Title, in.Members)
	case "add_members":
		return s.conversationManageAddMembers(ctx, pc, in.ConversationID, in.Room, agent, in.Members)
	case "remove_member":
		return s.conversationManageRemoveMember(ctx, pc, in.ConversationID, in.Room, agent, in.Member)
	case "rename":
		return s.conversationManageRename(ctx, pc, in.ConversationID, in.Room, agent, in.Title)
	}
	return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be create, add_members, remove_member or rename", nil)
}

// conversationManageCreate creates a group (default) or a one-to-one DM. The calling human is
// always the owner; members[] adds active agent/human members. An existing DM pair (including a
// soft-deleted one) is reused/revived in place, matching the REST create semantics.
func (s *Server) conversationManageCreate(ctx context.Context, pc *domain.PrincipalContext, rawKind, rawTitle string, rawMembers []string) (any, error) {
	kind := strings.ToLower(strings.TrimSpace(rawKind))
	if kind == "" {
		kind = "group"
	}
	if kind != "group" && kind != "dm" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be group or dm", nil)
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
		title = defaultConversationTitle(kind, members)
	}
	var dmKey *string
	if kind == "dm" {
		k := conversationDMKey(creator, others[0])
		dmKey = &k
	}
	newID := uuid.New()
	var (
		convID   uuid.UUID
		room     = newID.String()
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
				if serr := tx.QueryRow(ctx, `SELECT COALESCE(title, '') FROM agent_conversations WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID).Scan(&resTitle); serr != nil {
					return serr
				}
				return nil
			}
			if !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO agent_conversations (id, tenant_id, kind, room, dm_key, title, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, newID, pc.TenantID, kind, room, dmKey, title, pc.EffectiveUserID()).Scan(&convID); err != nil {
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
		"created": created, "members": s.conversationActiveMembers(ctx, pc.TenantID, convID), "via": "mcp",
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
	if s.sse != nil && recipients != nil {
		s.sse.BroadcastScoped(pc.TenantID, "conversation.updated", map[string]any{
			"conversation_id": convID.String(),
			"removed_member":  map[string]any{"member_type": spec.Type, "member_id": spec.ID},
		}, recipients)
	}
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
