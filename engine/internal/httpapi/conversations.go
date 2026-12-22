package httpapi

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

type agentProfileRow struct {
	ID           uuid.UUID      `json:"id"`
	Handle       string         `json:"handle"`
	DisplayName  string         `json:"display_name"`
	AvatarURL    string         `json:"avatar_url,omitempty"`
	RuntimeKind  string         `json:"runtime_kind"`
	Capabilities map[string]any `json:"capabilities,omitempty"`
	Visibility   string         `json:"visibility"`
	Status       string         `json:"status"`
}

func (r *Router) listAgents(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	out := make([]agentProfileRow, 0)
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		q, err := tx.Query(req.Context(), `
			SELECT id, handle, display_name, avatar_url, runtime_kind, capabilities, visibility, status
			FROM agent_profiles
			WHERE tenant_id = $1 AND status = 'active'
			ORDER BY display_name, handle
		`, pc.TenantID)
		if err != nil {
			return err
		}
		defer q.Close()
		for q.Next() {
			var a agentProfileRow
			var caps []byte
			if err := q.Scan(&a.ID, &a.Handle, &a.DisplayName, &a.AvatarURL, &a.RuntimeKind, &caps, &a.Visibility, &a.Status); err != nil {
				return err
			}
			_ = json.Unmarshal(caps, &a.Capabilities)
			out = append(out, a)
		}
		return q.Err()
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

type conversationMemberInput struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type createConversationRequest struct {
	Kind      string                    `json:"kind"`
	Title     string                    `json:"title"`
	ProjectID string                    `json:"project_id"`
	Members   []conversationMemberInput `json:"members"`
	// MemberIDs is accepted as a shorthand; IDs are classified as agent when they match an agent handle.
	MemberIDs []string `json:"member_ids"`
}

type conversationMemberRow struct {
	Type string `json:"member_type"`
	ID   string `json:"member_id"`
	Role string `json:"role"`
}

type conversationRow struct {
	ID        uuid.UUID               `json:"id"`
	Kind      string                  `json:"kind"`
	Room      string                  `json:"room,omitempty"`
	ProjectID string                  `json:"project_id,omitempty"`
	Title     string                  `json:"title"`
	CreatedAt string                  `json:"created_at"`
	UpdatedAt string                  `json:"updated_at"`
	Members   []conversationMemberRow `json:"members"`
	LastBody  string                  `json:"last_message,omitempty"`
	LastFrom  string                  `json:"last_from,omitempty"`
	LastAt    string                  `json:"last_at,omitempty"`
	Unread    int                     `json:"unread"`
}

func normalizeMemberID(kind, id string) (string, bool) {
	id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), "@"))
	if id == "" {
		return "", false
	}
	if strings.HasPrefix(kind, "agent:") {
		id = strings.TrimSpace(strings.TrimPrefix(id, "agent:"))
		return id, id != ""
	}
	if strings.HasPrefix(kind, "human:") {
		id = strings.TrimSpace(strings.TrimPrefix(id, "human:"))
		return id, id != ""
	}
	return id, true
}

func dmKeyFor(a, b conversationMemberInput) string {
	ka := a.Type + ":" + strings.ToLower(a.ID)
	kb := b.Type + ":" + strings.ToLower(b.ID)
	if ka <= kb {
		return ka + "|" + kb
	}
	return kb + "|" + ka
}

func (r *Router) listConversations(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	userID := pc.EffectiveUserID().String()
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(req.Context(), `
			SELECT c.id, c.kind, COALESCE(c.room, ''), COALESCE(c.project_id::text, ''), c.title,
			       c.created_at::text, c.updated_at::text,
			       COALESCE(lm.body, ''), COALESCE(lm.from_agent, ''), COALESCE(lm.created_at::text, ''),
			       COALESCE((
			         SELECT COUNT(*) FROM agent_room_messages msg
			         LEFT JOIN agent_room_read_state rs
			           ON rs.tenant_id = msg.tenant_id AND rs.room = c.room AND rs.reader = 'user:' || $2
			         WHERE msg.conversation_id = c.id
			           AND COALESCE((msg.metadata->>'compacted')::boolean, FALSE) = FALSE
			           AND (rs.last_read_at IS NULL OR (msg.created_at, msg.id) > (rs.last_read_at, rs.last_read_id))
			       ), 0)
			FROM agent_conversations c
			JOIN agent_conversation_members m
			  ON m.conversation_id = c.id AND m.tenant_id = c.tenant_id
			 AND m.member_type = 'human' AND m.member_id = $2 AND m.left_at IS NULL
			LEFT JOIN LATERAL (
				SELECT body, from_agent, created_at FROM agent_room_messages
				WHERE tenant_id = c.tenant_id AND conversation_id = c.id
				ORDER BY created_at DESC, id DESC LIMIT 1
			) lm ON TRUE
			WHERE c.tenant_id = $1
			ORDER BY c.updated_at DESC, c.id DESC
			LIMIT 100
		`, pc.TenantID, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		list := make([]conversationRow, 0)
		for rows.Next() {
			var c conversationRow
			if err := rows.Scan(&c.ID, &c.Kind, &c.Room, &c.ProjectID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &c.LastBody, &c.LastFrom, &c.LastAt, &c.Unread); err != nil {
				return err
			}
			list = append(list, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json")
		return json.NewEncoder(w).Encode(map[string]any{"data": list})
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
	}
}

func (r *Router) createConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	var in createConversationRequest
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
		return
	}
	in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
	if in.Kind == "" {
		in.Kind = "group"
	}
	if in.Kind != "dm" && in.Kind != "group" && in.Kind != "room" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be dm, group, or room", nil))
		return
	}
	self := conversationMemberInput{ID: pc.EffectiveUserID().String(), Type: "human"}
	members := []conversationMemberInput{self}
	seen := map[string]bool{self.Type + ":" + strings.ToLower(self.ID): true}
	for _, m := range in.Members {
		typ := strings.ToLower(strings.TrimSpace(m.Type))
		if typ != "human" && typ != "agent" {
			typ = ""
		}
		if typ == "" {
			continue
		}
		id, ok := normalizeMemberID(typ+":", m.ID)
		if !ok {
			continue
		}
		key := typ + ":" + strings.ToLower(id)
		if seen[key] {
			continue
		}
		seen[key] = true
		members = append(members, conversationMemberInput{ID: id, Type: typ})
	}
	for _, raw := range in.MemberIDs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		typ := "human"
		if strings.HasPrefix(raw, "agent:") {
			typ = "agent"
		} else if strings.HasPrefix(raw, "human:") {
			typ = "human"
		}
		id, ok := normalizeMemberID(typ+":", raw)
		if !ok {
			continue
		}
		key := typ + ":" + strings.ToLower(id)
		if seen[key] {
			continue
		}
		seen[key] = true
		members = append(members, conversationMemberInput{ID: id, Type: typ})
	}
	if in.Kind == "dm" && len(members) != 2 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "dm requires exactly one other member", nil))
		return
	}
	var dmKey *string
	if in.Kind == "dm" {
		k := dmKeyFor(members[0], members[1])
		dmKey = &k
	}
	var conversationID uuid.UUID
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if dmKey != nil {
			err := tx.QueryRow(req.Context(), `
				SELECT id FROM agent_conversations WHERE tenant_id = $1 AND dm_key = $2
			`, pc.TenantID, *dmKey).Scan(&conversationID)
			if err == nil {
				return nil
			}
		}
		var projectPtr *uuid.UUID
		if p := strings.TrimSpace(in.ProjectID); p != "" {
			if parsed, perr := uuid.Parse(p); perr == nil {
				projectPtr = &parsed
			}
		}
		title := strings.TrimSpace(in.Title)
		if title == "" && in.Kind == "dm" {
			title = "单聊"
		}
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO agent_conversations (tenant_id, kind, dm_key, project_id, title, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id
		`, pc.TenantID, in.Kind, dmKey, projectPtr, title, pc.EffectiveUserID()).Scan(&conversationID); err != nil {
			return err
		}
		for i, m := range members {
			role := "member"
			if i == 0 {
				role = "owner"
			}
			if _, err := tx.Exec(req.Context(), `
				INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (conversation_id, member_type, member_id) DO NOTHING
			`, pc.TenantID, conversationID, m.Type, m.ID, role); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": conversationID, "kind": in.Kind})
}

// sortStrings is intentionally tiny; kept for future deterministic member ordering in tests.
func sortStrings(v []string) []string {
	sort.Strings(v)
	return v
}
