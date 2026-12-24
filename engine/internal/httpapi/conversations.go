package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
)

type agentProfileRow struct {
	ID               uuid.UUID      `json:"id,omitempty"`
	Handle           string         `json:"handle"`
	DisplayName      string         `json:"display_name"`
	AvatarURL        string         `json:"avatar_url,omitempty"`
	RuntimeKind      string         `json:"runtime_kind"`
	Capabilities     map[string]any `json:"capabilities,omitempty"`
	Visibility       string         `json:"visibility"`
	Status           string         `json:"status"`
	OwnerPrincipalID string         `json:"owner_principal_id,omitempty"`
	OwnerName        string         `json:"owner_name,omitempty"`
	Scope            string         `json:"scope"`
	Online           bool           `json:"online"`
	Nodes            []string       `json:"nodes,omitempty"`
	Rooms            []string       `json:"rooms,omitempty"`
	LastSeenAt       string         `json:"last_seen_at,omitempty"`
	Source           string         `json:"source,omitempty"`
}

func (r *Router) tenantReadOK(w http.ResponseWriter, pc *domain.PrincipalContext, scope string) bool {
	if pc.TenantID == uuid.Nil || !pc.HasScope(scope) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, scope+" scope required", nil))
		return false
	}
	return true
}

// listAgents merges declared agent profiles, live relay registrations and historical
// message senders so the Agent 台 can show the caller's own agents and the rest of the
// organization's agents (workspace-visible profiles owned by other members + shared relay nodes).
// Profiles and relays go through loadMergedAgentsAndRelays with listAgentsLoadLimits so both
// streams are capped by a probe row and report truncation instead of reading the whole tenant.
func (r *Router) listAgents(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	scopeFilter := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("scope")))
	if scopeFilter == "all" {
		scopeFilter = ""
	}
	if scopeFilter != "" && scopeFilter != "mine" && scopeFilter != "org" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "scope must be all, mine, or org", nil))
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	byHandle := map[string]*agentProfileRow{}
	order := make([]string, 0)
	put := func(row *agentProfileRow) *agentProfileRow {
		key := strings.ToLower(row.Handle)
		if existing, ok := byHandle[key]; ok {
			return existing
		}
		if row.Scope == "" {
			row.Scope = "org"
		}
		byHandle[key] = row
		order = append(order, key)
		return row
	}
	profilesTruncated := false
	relaysTruncated := false
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		agents, _, profilesCut, relaysCut, err := r.loadMergedAgentsAndRelays(req.Context(), tx, pc, listAgentsLoadLimits)
		if err != nil {
			return err
		}
		profilesTruncated = profilesCut
		relaysTruncated = relaysCut
		for _, a := range agents {
			put(a)
		}

		hq, err := tx.Query(req.Context(), `
			SELECT DISTINCT from_agent FROM agent_room_messages
			WHERE tenant_id = $1 AND from_agent <> '' AND LOWER(from_agent) NOT IN ('human', 'orchestrator', 'system', 'xingyu-compactor', 'xingyu-engine')
			LIMIT 200
		`, pc.TenantID)
		if err != nil {
			return err
		}
		for hq.Next() {
			var h string
			if err := hq.Scan(&h); err != nil {
				hq.Close()
				return err
			}
			h = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(h), "@"))
			if h == "" || strings.ContainsAny(h, " :") {
				continue
			}
			if _, ok := byHandle[strings.ToLower(h)]; !ok {
				put(&agentProfileRow{
					Handle: h, DisplayName: h, RuntimeKind: "cli",
					Visibility: "workspace", Status: "active", Source: "history",
				})
			}
		}
		hq.Close()
		return hq.Err()
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	counts := map[string]int{"mine": 0, "org": 0}
	out := make([]*agentProfileRow, 0, len(order))
	for _, k := range order {
		row := byHandle[k]
		sort.Strings(row.Nodes)
		sort.Strings(row.Rooms)
		if row.Scope == "mine" {
			counts["mine"]++
		} else {
			row.Scope = "org"
			counts["org"]++
		}
		if scopeFilter != "" && row.Scope != scopeFilter {
			continue
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope == "mine"
		}
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":               out,
		"total":              len(out),
		"counts":             counts,
		"scope":              scopeFilter,
		"profiles_truncated": profilesTruncated,
		"relays_truncated":   relaysTruncated,
	})
}

type agentProfileInput struct {
	Handle       string         `json:"handle"`
	DisplayName  string         `json:"display_name"`
	AvatarURL    string         `json:"avatar_url"`
	RuntimeKind  string         `json:"runtime_kind"`
	Capabilities map[string]any `json:"capabilities"`
	Visibility   string         `json:"visibility"`
}

type agentProfilePatch struct {
	DisplayName  *string          `json:"display_name"`
	AvatarURL    *string          `json:"avatar_url"`
	RuntimeKind  *string          `json:"runtime_kind"`
	Capabilities *json.RawMessage `json:"capabilities"`
	Visibility   *string          `json:"visibility"`
	Status       *string          `json:"status"`
}

func normalizeAgentHandle(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
}

func validAgentHandle(handle string) bool {
	if len(handle) < 1 || len(handle) > 32 {
		return false
	}
	for i, r := range handle {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		if i > 0 && (r == '.' || r == '_' || r == '-') {
			continue
		}
		return false
	}
	return true
}

func normalizeRuntimeKind(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "cli", true
	}
	switch v {
	case "cli", "remote", "relay":
		return v, true
	default:
		return "", false
	}
}

func normalizeVisibility(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "workspace", true
	}
	if v == "private" || v == "workspace" {
		return v, true
	}
	return "", false
}

func (r *Router) createAgentProfile(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in agentProfileInput
	if err := decodeRequiredJSONBody(req.Body, 1<<20, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	handle := normalizeAgentHandle(in.Handle)
	if !validAgentHandle(handle) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "handle must be 1-32 lowercase letters, digits, or . _ - (not starting with punctuation)", nil))
		return
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = handle
	}
	if utf8.RuneCountInString(displayName) > 80 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "display_name is too long", nil))
		return
	}
	runtimeKind, ok := normalizeRuntimeKind(in.RuntimeKind)
	if !ok {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "runtime_kind must be cli, remote, or relay", nil))
		return
	}
	visibility, ok := normalizeVisibility(in.Visibility)
	if !ok {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "visibility must be private or workspace", nil))
		return
	}
	caps := []byte("{}")
	if in.Capabilities != nil {
		var err error
		caps, err = json.Marshal(in.Capabilities)
		if err != nil || len(caps) > 4096 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "capabilities must be a JSON object under 4KB", nil))
			return
		}
	}
	me := pc.EffectiveUserID()
	row := &agentProfileRow{
		Handle: handle, DisplayName: displayName, AvatarURL: strings.TrimSpace(in.AvatarURL),
		RuntimeKind: runtimeKind, Capabilities: in.Capabilities, Visibility: visibility,
		Status: "active", Source: "profile", Scope: "mine",
	}
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(req.Context(), `
			INSERT INTO agent_profiles (tenant_id, handle, display_name, avatar_url, runtime_kind, capabilities, owner_principal_id, visibility)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8)
			ON CONFLICT DO NOTHING
			RETURNING id
		`, pc.TenantID, handle, displayName, row.AvatarURL, runtimeKind, caps, me, visibility).Scan(&row.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "agent handle already exists", nil)
		}
		if err != nil {
			return err
		}
		row.OwnerPrincipalID = me.String()
		_ = tx.QueryRow(req.Context(), `SELECT display_name FROM principals WHERE id = $1`, me).Scan(&row.OwnerName)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"data": row})
}

// updateAgentProfile updates a profile owned by the caller. Other members can
// discover workspace-visible profiles but cannot edit someone else's agent.
func (r *Router) updateAgentProfile(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in agentProfilePatch
	if err := decodeRequiredJSONBody(req.Body, 1<<20, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	handle := normalizeAgentHandle(req.PathValue("handle"))
	if !validAgentHandle(handle) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid agent handle", nil))
		return
	}
	me := pc.EffectiveUserID()
	var out *agentProfileRow
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var row agentProfileRow
		var capsJSON []byte
		err := tx.QueryRow(req.Context(), `
			SELECT a.id, a.handle, a.display_name, a.avatar_url, a.runtime_kind, a.capabilities, a.visibility, a.status,
			       COALESCE(a.owner_principal_id::text, ''), COALESCE(p.display_name, '')
			FROM agent_profiles a
			LEFT JOIN principals p ON p.id = a.owner_principal_id
			WHERE a.tenant_id = $1 AND LOWER(a.handle) = $2
		`, pc.TenantID, handle).Scan(&row.ID, &row.Handle, &row.DisplayName, &row.AvatarURL, &row.RuntimeKind, &capsJSON, &row.Visibility, &row.Status, &row.OwnerPrincipalID, &row.OwnerName)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "agent profile not found", nil)
		}
		if err != nil {
			return err
		}
		if row.OwnerPrincipalID == "" || !strings.EqualFold(row.OwnerPrincipalID, me.String()) {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the owner can update this agent profile", nil)
		}
		_ = json.Unmarshal(capsJSON, &row.Capabilities)
		if in.DisplayName != nil {
			dn := strings.TrimSpace(*in.DisplayName)
			if dn == "" {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "display_name cannot be empty", nil)
			}
			if utf8.RuneCountInString(dn) > 80 {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "display_name is too long", nil)
			}
			row.DisplayName = dn
		}
		if in.AvatarURL != nil {
			row.AvatarURL = strings.TrimSpace(*in.AvatarURL)
		}
		if in.RuntimeKind != nil {
			rk, ok := normalizeRuntimeKind(*in.RuntimeKind)
			if !ok {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "runtime_kind must be cli, remote, or relay", nil)
			}
			row.RuntimeKind = rk
		}
		if in.Visibility != nil {
			vis, ok := normalizeVisibility(*in.Visibility)
			if !ok {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "visibility must be private or workspace", nil)
			}
			row.Visibility = vis
		}
		if in.Status != nil {
			st := strings.ToLower(strings.TrimSpace(*in.Status))
			if st != "active" && st != "disabled" {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be active or disabled", nil)
			}
			row.Status = st
		}
		if in.Capabilities != nil {
			if len(*in.Capabilities) > 4096 {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "capabilities must be a JSON object under 4KB", nil)
			}
			var caps map[string]any
			if err := json.Unmarshal(*in.Capabilities, &caps); err != nil || caps == nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "capabilities must be a JSON object under 4KB", nil)
			}
			capsJSON = *in.Capabilities
			row.Capabilities = caps
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_profiles
			SET display_name = $3, avatar_url = $4, runtime_kind = $5, capabilities = $6::jsonb,
			    visibility = $7, status = $8, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, row.ID, row.DisplayName, row.AvatarURL, row.RuntimeKind, capsJSON, row.Visibility, row.Status); err != nil {
			return err
		}
		row.Source = "profile"
		row.Scope = "mine"
		out = &row
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (r *Router) disableAgentProfile(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	handle := normalizeAgentHandle(req.PathValue("handle"))
	if !validAgentHandle(handle) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid agent handle", nil))
		return
	}
	me := pc.EffectiveUserID().String()
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var ownerID string
		err := tx.QueryRow(req.Context(), `SELECT COALESCE(owner_principal_id::text, '') FROM agent_profiles WHERE tenant_id = $1 AND LOWER(handle) = $2`, pc.TenantID, handle).Scan(&ownerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "agent profile not found", nil)
		}
		if err != nil {
			return err
		}
		if ownerID == "" || !strings.EqualFold(ownerID, me) {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the owner can disable this agent profile", nil)
		}
		_, err = tx.Exec(req.Context(), `UPDATE agent_profiles SET status = 'disabled', updated_at = NOW() WHERE tenant_id = $1 AND LOWER(handle) = $2`, pc.TenantID, handle)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "handle": handle, "status": "disabled"})
}

func appendUnique(dst []string, items ...string) []string {
	seen := map[string]bool{}
	for _, v := range dst {
		seen[strings.ToLower(v)] = true
	}
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		dst = append(dst, v)
	}
	return dst
}

type conversationMemberInput struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type createConversationRequest struct {
	Kind           string                    `json:"kind"`
	Title          string                    `json:"title"`
	Room           string                    `json:"room"`
	ProjectID      string                    `json:"project_id"`
	OrganizationID string                    `json:"organization_id"`
	Members        []conversationMemberInput `json:"members"`
	// MemberIDs is accepted as a shorthand; IDs are classified as agent when they match an agent handle.
	MemberIDs []string `json:"member_ids"`
}

type conversationMemberRow struct {
	Type        string     `json:"member_type"`
	ID          string     `json:"member_id"`
	Role        string     `json:"role"`
	DisplayName string     `json:"display_name,omitempty"`
	Handle      string     `json:"handle,omitempty"`
	Muted       bool       `json:"muted,omitempty"`
	MutedUntil  *time.Time `json:"muted_until,omitempty"`
}

type conversationRow struct {
	ID             uuid.UUID `json:"id"`
	Kind           string    `json:"kind"`
	Room           string    `json:"room"`
	ProjectID      string    `json:"project_id,omitempty"`
	OrganizationID string    `json:"organization_id,omitempty"`
	Title          string    `json:"title"`
	CreatedAt      string    `json:"created_at"`
	UpdatedAt      string    `json:"updated_at"`
	// UpdatedAtRaw keeps sub-second precision for keyset cursors (updated_at is RFC3339 text in JSON).
	UpdatedAtRaw    time.Time               `json:"-"`
	Members         []conversationMemberRow `json:"members"`
	MyRole          string                  `json:"my_role,omitempty"`
	MyMemberID      string                  `json:"my_member_id,omitempty"`
	LastBody        string                  `json:"last_message,omitempty"`
	LastFrom        string                  `json:"last_from,omitempty"`
	LastAt          string                  `json:"last_at,omitempty"`
	Unread          int                     `json:"unread"`
	AutoDigest      bool                    `json:"auto_digest"`
	Announcement    string                  `json:"announcement,omitempty"`
	Description     string                  `json:"description,omitempty"`
	AvatarURL       string                  `json:"avatar_url,omitempty"`
	Model           string                  `json:"model,omitempty"`
	MutedAll        bool                    `json:"muted_all,omitempty"`
	MutedAllUntil   string                  `json:"muted_all_until,omitempty"`
	SlowModeSeconds int                     `json:"slow_mode_seconds,omitempty"`
	PinnedMessageID string                  `json:"pinned_message_id,omitempty"`
	PinnedBy        string                  `json:"pinned_by,omitempty"`
	PinnedAt        string                  `json:"pinned_at,omitempty"`
	PinnedBody      string                  `json:"pinned_body,omitempty"`
	PinnedFrom      string                  `json:"pinned_from,omitempty"`
	Archived        bool                    `json:"archived,omitempty"`
	// Pinned / ConversationPinnedAt / NotifyMuted are per-member preferences of the calling user.
	// The timestamp is named conversation_pinned_at so it never collides with the group's
	// pinned-message fields (pinned_message_id / pinned_by / pinned_at / pinned_body).
	Pinned               bool   `json:"pinned"`
	ConversationPinnedAt string `json:"conversation_pinned_at,omitempty"`
	NotifyMuted          bool   `json:"notify_muted"`
}

type conversationMessage struct {
	ID             uuid.UUID       `json:"id"`
	ConversationID uuid.UUID       `json:"conversation_id"`
	Room           string          `json:"room"`
	Kind           string          `json:"kind"`
	Status         string          `json:"status"`
	From           string          `json:"from_agent"`
	SenderID       string          `json:"sender_id,omitempty"`
	To             string          `json:"to_agent,omitempty"`
	ToAgents       []string        `json:"to_agents,omitempty"`
	Broadcast      bool            `json:"broadcast,omitempty"`
	Mentions       []string        `json:"mentions,omitempty"`
	ClientMsgID    string          `json:"client_msg_id,omitempty"`
	Body           string          `json:"body"`
	TargetNode     string          `json:"target_node,omitempty"`
	ClaimedBy      string          `json:"claimed_by_node,omitempty"`
	At             time.Time       `json:"at"`
	ReplyTo        *string         `json:"reply_to_id,omitempty"`
	References     []string        `json:"references,omitempty"`
	Sources        []string        `json:"sources,omitempty"`
	Session        *string         `json:"session,omitempty"`
	Title          *string         `json:"session_title,omitempty"`
	Model          *string         `json:"model,omitempty"`
	Effort         *string         `json:"effort,omitempty"`
	Retracted      bool            `json:"retracted,omitempty"`
	EditedAt       string          `json:"edited_at,omitempty"`
	EditCount      int             `json:"edit_count,omitempty"`
	Priority       int             `json:"priority,omitempty"`
	DueAt          string          `json:"due_at,omitempty"`
	Overdue        bool            `json:"overdue,omitempty"`
	Handoff        json.RawMessage `json:"handoff,omitempty"`
	Usage          json.RawMessage `json:"usage,omitempty"`
	Canceled       bool            `json:"canceled,omitempty"`
	RetryCount     int             `json:"retry_count,omitempty"`
	RetryAfter     string          `json:"retry_after,omitempty"`
}

// validConversationAgentHandle reports whether h (already trimmed, '@'-stripped and
// lower-cased) is a well-formed agent handle: non-empty, at most 64 bytes, no whitespace or
// control characters (the same rule as for_agent/from_agent and MCP member entries).
func validConversationAgentHandle(h string) bool {
	if h == "" || len(h) > conversationAgentHandleMaxBytes {
		return false
	}
	return strings.IndexFunc(h, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func invalidConversationMemberError(raw string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member "+strconv.Quote(strings.TrimSpace(raw))+" (use agent:<handle> or human:<uuid>)", nil)
}

func normalizeMemberID(kind, id string) (string, bool) {
	id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), "@"))
	if id == "" {
		return "", false
	}
	if strings.HasPrefix(kind, "agent:") {
		if len(id) > len("agent:") && strings.EqualFold(id[:len("agent:")], "agent:") {
			id = strings.TrimSpace(id[len("agent:"):])
		}
		id = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(id), "@"))
		if !validConversationAgentHandle(id) {
			return "", false
		}
		return id, true
	}
	if strings.HasPrefix(kind, "human:") {
		if len(id) > len("human:") && strings.EqualFold(id[:len("human:")], "human:") {
			id = strings.TrimSpace(id[len("human:"):])
		}
		id = strings.TrimPrefix(strings.TrimSpace(id), "@")
		uid, err := uuid.Parse(id)
		if err != nil || uid == uuid.Nil {
			return "", false
		}
		return uid.String(), true
	}
	return id, true
}

// humanMemberQuerier is the subset of pgx.Tx used by requireActiveHumanMembers.
type humanMemberQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// requireActiveHumanMembers verifies that every human member refers to an active user
// principal, mirroring MCP conversation_manage (create / add_members). REST create previously
// wrote arbitrary human UUIDs into agent_conversation_members, so a group or DM could carry a
// member that can never sign in or receive notifications. Agent handles need no lookup here.
func requireActiveHumanMembers(ctx context.Context, q humanMemberQuerier, members []conversationMemberInput) error {
	for _, m := range members {
		if m.Type != "human" {
			continue
		}
		humanID, err := uuid.Parse(m.ID)
		if err != nil || humanID == uuid.Nil {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid human member id", nil)
		}
		var exists int
		err = q.QueryRow(ctx, `SELECT 1 FROM principals WHERE id = $1 AND principal_type = 'user' AND status = 'active'`, humanID).Scan(&exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "human member not found: "+m.ID, nil)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func dmKeyFor(a, b conversationMemberInput) string {
	ka := a.Type + ":" + strings.ToLower(a.ID)
	kb := b.Type + ":" + strings.ToLower(b.ID)
	if ka <= kb {
		return ka + "|" + kb
	}
	return kb + "|" + ka
}

// encodeConversationCursor encodes the keyset position (pinned, updated_at, id) of the last
// conversation in a page. Conversations are ordered pinned-first, then by updated_at DESC, id DESC.
// Format: base64url("v2|<pinned>|<RFC3339Nano>|<uuid>").
func encodeConversationCursor(pinned bool, at time.Time, id uuid.UUID) string {
	flag := "0"
	if pinned {
		flag = "1"
	}
	return base64.RawURLEncoding.EncodeToString([]byte("v2|" + flag + "|" + at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

// decodeConversationCursor accepts the v2 cursor above and the legacy v1 form
// ("<RFC3339Nano>|<uuid>", unpinned) so cursors issued before the pinned-first ordering stay valid.
// conversationCursorMaxBytes bounds the opaque conversation list cursor (a legit v2 cursor is
// ~80 bytes); longer values are rejected before base64 decoding (400 invalid cursor).
const conversationCursorMaxBytes = 256

func decodeConversationCursor(raw string) (bool, time.Time, uuid.UUID, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > conversationCursorMaxBytes {
		return false, time.Time{}, uuid.Nil, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return false, time.Time{}, uuid.Nil, false
	}
	text := string(b)
	pinned := false
	if strings.HasPrefix(text, "v2|") {
		rest := strings.TrimPrefix(text, "v2|")
		flag, tail, ok := strings.Cut(rest, "|")
		if !ok || (flag != "0" && flag != "1") {
			return false, time.Time{}, uuid.Nil, false
		}
		pinned = flag == "1"
		text = tail
	}
	ts, idPart, ok := strings.Cut(text, "|")
	if !ok {
		return false, time.Time{}, uuid.Nil, false
	}
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return false, time.Time{}, uuid.Nil, false
	}
	id, err := uuid.Parse(idPart)
	if err != nil {
		return false, time.Time{}, uuid.Nil, false
	}
	return pinned, at, id, true
}

func conversationRoom(room string, id uuid.UUID) string {
	if r := strings.TrimSpace(room); r != "" {
		return r
	}
	return id.String()
}

const conversationSelectCols = `
	c.id, c.kind, COALESCE(NULLIF(c.room, ''), c.id::text), COALESCE(c.project_id::text, ''), c.title,
	c.created_at, c.updated_at,
	COALESCE(lm.body, ''), COALESCE(lm.from_agent, ''), COALESCE(lm.created_at::text, ''),
	COALESCE((
		SELECT COUNT(*) FROM agent_room_messages msg
		LEFT JOIN agent_room_read_state rs
		  ON rs.tenant_id = msg.tenant_id
		 AND rs.room = COALESCE(NULLIF(c.room, ''), c.id::text)
		 AND rs.reader = 'user:' || $2
		WHERE msg.conversation_id = c.id
		  AND COALESCE((msg.metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((msg.metadata->>'retracted')::boolean, FALSE) = FALSE
		  AND (rs.last_read_at IS NULL OR (msg.created_at, msg.id) > (rs.last_read_at, rs.last_read_id))
	), 0),
	COALESCE((c.metadata->>'auto_digest')::boolean, FALSE),
	COALESCE(c.metadata->>'announcement', ''),
	COALESCE(c.metadata->>'description', ''),
	COALESCE(c.metadata->>'avatar_url', ''),
	COALESCE(c.metadata->>'model', ''),
	COALESCE(c.metadata->>'organization_id', ''),
	COALESCE((c.metadata->>'muted_all')::boolean, FALSE),
	COALESCE(c.metadata->>'muted_all_until', ''),
	COALESCE((c.metadata->>'slow_mode_seconds')::int, 0),
	COALESCE(c.metadata->>'pinned_message_id', ''),
	COALESCE(c.metadata->>'pinned_by', ''),
	COALESCE(c.metadata->>'pinned_at', ''),
	COALESCE(pm.body, ''),
	COALESCE(pm.from_agent, ''),
	COALESCE((c.metadata->>'archived')::boolean, FALSE),
	COALESCE(NULLIF(m.role, ''), 'member'),
	m.member_id,
	m.pinned,
	m.pinned_at,
	m.notify_muted`

func (r *Router) loadConversations(req *http.Request, tx pgx.Tx, tenantID uuid.UUID, userID, extraWhere string, args ...any) ([]conversationRow, error) {
	allArgs := append([]any{tenantID, userID}, args...)
	query := fmt.Sprintf(`
		SELECT %s
		FROM agent_conversations c
		JOIN agent_conversation_members m
		  ON m.conversation_id = c.id AND m.tenant_id = c.tenant_id
		 AND m.member_type = 'human' AND m.member_id = $2 AND m.left_at IS NULL
		LEFT JOIN LATERAL (
			SELECT body, from_agent, created_at FROM agent_room_messages
			WHERE tenant_id = c.tenant_id AND conversation_id = c.id
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			ORDER BY created_at DESC, id DESC LIMIT 1
		) lm ON TRUE
		LEFT JOIN LATERAL (
			SELECT body, from_agent FROM agent_room_messages
			WHERE tenant_id = c.tenant_id AND conversation_id = c.id
			  AND id::text = COALESCE(c.metadata->>'pinned_message_id', '')
			LIMIT 1
		) pm ON TRUE
		WHERE c.tenant_id = $1 AND c.deleted_at IS NULL %s
	`, conversationSelectCols, extraWhere)
	rows, err := tx.Query(req.Context(), query, allArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]conversationRow, 0)
	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var c conversationRow
		var createdAt, updatedAt time.Time
		var pinnedAt *time.Time
		if err := rows.Scan(&c.ID, &c.Kind, &c.Room, &c.ProjectID, &c.Title, &createdAt, &updatedAt,
			&c.LastBody, &c.LastFrom, &c.LastAt, &c.Unread, &c.AutoDigest, &c.Announcement, &c.Description, &c.AvatarURL, &c.Model, &c.OrganizationID, &c.MutedAll, &c.MutedAllUntil, &c.SlowModeSeconds,
			&c.PinnedMessageID, &c.PinnedBy, &c.PinnedAt, &c.PinnedBody, &c.PinnedFrom, &c.Archived, &c.MyRole, &c.MyMemberID,
			&c.Pinned, &pinnedAt, &c.NotifyMuted); err != nil {
			return nil, err
		}
		if pinnedAt != nil {
			c.ConversationPinnedAt = pinnedAt.UTC().Format(time.RFC3339)
		}
		c.CreatedAt = createdAt.UTC().Format(time.RFC3339)
		c.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
		c.UpdatedAtRaw = updatedAt
		c.Members = []conversationMemberRow{}
		list = append(list, c)
		ids = append(ids, c.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return list, nil
	}
	index := map[uuid.UUID]int{}
	for i := range list {
		index[list[i].ID] = i
	}
	mq, err := tx.Query(req.Context(), `
		SELECT m.conversation_id, m.member_type, m.member_id, m.role,
		       COALESCE(p.display_name, ''), COALESCE(p.handle, ''), m.muted, m.muted_until
		FROM agent_conversation_members m
		LEFT JOIN principals p ON m.member_type = 'human' AND p.id::text = m.member_id
		WHERE m.tenant_id = $1 AND m.conversation_id = ANY($2) AND m.left_at IS NULL
		ORDER BY m.joined_at, m.member_id
	`, tenantID, ids)
	if err != nil {
		return nil, err
	}
	defer mq.Close()
	for mq.Next() {
		var cid uuid.UUID
		var m conversationMemberRow
		if err := mq.Scan(&cid, &m.Type, &m.ID, &m.Role, &m.DisplayName, &m.Handle, &m.Muted, &m.MutedUntil); err != nil {
			return nil, err
		}
		if i, ok := index[cid]; ok {
			list[i].Members = append(list[i].Members, m)
		}
	}
	return list, mq.Err()
}

func (r *Router) listConversations(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	userID := pc.EffectiveUserID().String()
	q := req.URL.Query()
	kind := strings.ToLower(strings.TrimSpace(q.Get("kind")))
	if kind != "" && kind != "dm" && kind != "group" && kind != "room" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be dm, group, or room", nil))
		return
	}
	projectID := strings.TrimSpace(q.Get("project_id"))
	if projectID != "" {
		pid, perr := uuid.Parse(projectID)
		if perr != nil || pid == uuid.Nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "project_id must be a uuid", nil))
			return
		}
		projectID = pid.String()
	}
	search, searchQueryErr := trimConversationQuery(q.Get("q"))
	if searchQueryErr != nil {
		domain.WriteError(w, pc.RequestID, searchQueryErr)
		return
	}
	limit, lerr := parseConversationLimit(q.Get("limit"), 50)
	if lerr != nil {
		domain.WriteError(w, pc.RequestID, lerr)
		return
	}
	pinnedFilter := strings.ToLower(strings.TrimSpace(q.Get("pinned")))
	switch pinnedFilter {
	case "", "true", "false", "1", "0":
	default:
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pinned must be true or false", nil))
		return
	}
	where := "AND ($3 = '' OR c.kind = $3) AND ($4 = '' OR c.project_id::text = $4) AND ($5 = '' OR c.title ILIKE '%' || $5 || '%')"
	where += " AND ($6 = '' OR m.pinned = ($6 IN ('true', '1')))"
	args := []any{kind, projectID, search, pinnedFilter}
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		pinned, at, id, ok := decodeConversationCursor(raw)
		if !ok {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil))
			return
		}
		where += " AND (m.pinned, c.updated_at, c.id) < ($7, $8, $9)"
		args = append(args, pinned, at, id)
	}
	args = append(args, limit+1)
	// loadConversations prepends two bound params (tenant, user), so args[k] binds to $k+3.
	// Pinned conversations sort first; within each group the most recently updated comes first.
	where += fmt.Sprintf(" ORDER BY m.pinned DESC, c.updated_at DESC, c.id DESC LIMIT $%d", len(args)+2)
	var list []conversationRow
	hasMore := false
	nextCursor := ""
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var err error
		list, err = r.loadConversations(req, tx, pc.TenantID, userID, where, args...)
		if err != nil {
			return err
		}
		if len(list) > limit {
			hasMore = true
			list = list[:limit]
			last := list[limit-1]
			nextCursor = encodeConversationCursor(last.Pinned, last.UpdatedAtRaw, last.ID)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": list, "has_more": hasMore, "next_cursor": nextCursor, "order": "desc",
	})
}

func (r *Router) createConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	var in createConversationRequest
	if err := decodeRequiredJSONBody(req.Body, 64*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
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
	var projectPtr *uuid.UUID
	if p := strings.TrimSpace(in.ProjectID); p != "" {
		parsed, perr := uuid.Parse(p)
		if perr != nil || parsed == uuid.Nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "project_id must be a uuid", nil))
			return
		}
		projectPtr = &parsed
	}
	if utf8.RuneCountInString(strings.TrimSpace(in.Title)) > 80 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title too long", nil))
		return
	}
	self := conversationMemberInput{ID: pc.EffectiveUserID().String(), Type: "human"}
	members := []conversationMemberInput{self}
	seen := map[string]bool{self.Type + ":" + strings.ToLower(self.ID): true}
	for _, m := range in.Members {
		typ := strings.ToLower(strings.TrimSpace(m.Type))
		if typ != "human" && typ != "agent" {
			domain.WriteError(w, pc.RequestID, invalidConversationMemberError(m.ID))
			return
		}
		id, ok := normalizeMemberID(typ+":", m.ID)
		if !ok {
			domain.WriteError(w, pc.RequestID, invalidConversationMemberError(m.ID))
			return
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
		lowerRaw := strings.ToLower(raw)
		if strings.HasPrefix(lowerRaw, "agent:") {
			typ = "agent"
		} else if strings.HasPrefix(lowerRaw, "human:") {
			typ = "human"
		}
		id, ok := normalizeMemberID(typ+":", raw)
		if !ok {
			domain.WriteError(w, pc.RequestID, invalidConversationMemberError(raw))
			return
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
	if in.Kind == "room" && strings.TrimSpace(in.Room) == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room is required for kind=room", nil))
		return
	}
	if in.Kind == "room" {
		if _, roomErr := parseRoomQueryParam(in.Room); roomErr != nil {
			domain.WriteError(w, pc.RequestID, roomErr)
			return
		}
	}
	var dmKey *string
	if in.Kind == "dm" {
		k := dmKeyFor(members[0], members[1])
		dmKey = &k
	}
	newID := uuid.New()
	room := conversationRoom(in.Room, newID)
	if in.Kind == "dm" || in.Kind == "group" {
		room = newID.String()
	}
	var conversationID uuid.UUID
	created := false
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if err := requireActiveHumanMembers(req.Context(), tx, members); err != nil {
			return err
		}
		if dmKey != nil {
			// The unique (tenant_id, dm_key) index covers soft-deleted rows too, so a DM that was
			// deleted earlier is revived in place instead of returning an inaccessible 404 id.
			var wasDeleted bool
			err := tx.QueryRow(req.Context(), `
				SELECT id, deleted_at IS NOT NULL FROM agent_conversations WHERE tenant_id = $1 AND dm_key = $2
			`, pc.TenantID, *dmKey).Scan(&conversationID, &wasDeleted)
			if err == nil {
				if wasDeleted {
					if _, rerr := tx.Exec(req.Context(), `
						UPDATE agent_conversations
						SET deleted_at = NULL, updated_at = NOW(), metadata = metadata - 'deleted_by'
						WHERE tenant_id = $1 AND id = $2
					`, pc.TenantID, conversationID); rerr != nil {
						return rerr
					}
					for i, m := range members {
						role := "member"
						if i == 0 {
							role = "owner"
						}
						if _, rerr := tx.Exec(req.Context(), `
							INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
							VALUES ($1, $2, $3, $4, $5)
							ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET left_at = NULL
						`, pc.TenantID, conversationID, m.Type, m.ID, role); rerr != nil {
							return rerr
						}
					}
					created = true
					r.recordConversationEvent(req.Context(), tx, pc.TenantID, conversationID, pc, "conversation.restored", "conversation", conversationID.String(), map[string]any{"kind": in.Kind})
				}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if in.Kind == "room" {
			err := tx.QueryRow(req.Context(), `
				SELECT id FROM agent_conversations WHERE tenant_id = $1 AND room = $2
			`, pc.TenantID, room).Scan(&conversationID)
			if err == nil {
				return nil
			}
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			names := make([]string, 0, len(members))
			for _, m := range members[1:] {
				names = append(names, m.ID)
			}
			switch {
			case in.Kind == "dm" && len(names) > 0:
				title = "单聊 · " + names[0]
			case in.Kind == "room":
				title = room
			case len(names) > 0:
				title = "群聊 · " + strings.Join(names, ", ")
			default:
				title = "群聊"
			}
		}
		orgID, ok := normalizeOrgIDTag(in.OrganizationID)
		if !ok {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid organization_id", nil)
		}
		metaJSON := "{}"
		if orgID != "" {
			if b, merr := json.Marshal(map[string]any{"organization_id": orgID}); merr == nil {
				metaJSON = string(b)
			}
		}
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO agent_conversations (id, tenant_id, kind, room, dm_key, project_id, title, created_by, metadata)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb)
			RETURNING id
		`, newID, pc.TenantID, in.Kind, room, dmKey, projectPtr, title, pc.EffectiveUserID(), metaJSON).Scan(&conversationID); err != nil {
			return err
		}
		created = true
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
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, conversationID, pc, "conversation.created", "conversation", conversationID.String(), map[string]any{"kind": in.Kind, "title": title})
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	var out conversationRow
	if err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		list, err := r.loadConversations(req, tx, pc.TenantID, pc.EffectiveUserID().String(), "AND c.id = $3", conversationID)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			out = list[0]
		}
		return nil
	}); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	// An existing DM is revived/reused in place, so its stored room key wins over the freshly
	// generated one; otherwise callers would get a room key that matches no conversation.
	respRoom := room
	if out.Room != "" {
		respRoom = out.Room
	}
	domain.WriteJSON(w, status, map[string]any{
		"id": conversationID, "kind": in.Kind, "room": respRoom, "title": out.Title, "created": created, "conversation": out,
	})
}

type conversationScope struct {
	ID              uuid.UUID
	Kind            string
	Room            string
	Title           string
	AutoDigest      bool
	Announcement    string
	Model           string
	MutedAll        bool
	MutedAllUntil   *time.Time
	SlowModeSeconds int
	Archived        bool
	// Role is the caller's membership role: owner, admin, member, or readonly.
	Role       string
	Muted      bool
	MutedUntil *time.Time
}

func validConversationRole(role string) bool {
	switch role {
	case "owner", "admin", "member", "readonly":
		return true
	}
	return false
}

// canManageGroup reports whether the caller's role may administer a group
// (members, title, announcement, retracting others' messages).
func (c *conversationScope) canManageGroup() bool {
	return c.Kind == "group" && (c.Role == "owner" || c.Role == "admin")
}

func normalizeConversationRole(role string) string {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		return "member"
	}
	return role
}

func (r *Router) requireConversationMember(req *http.Request, tx pgx.Tx, pc *domain.PrincipalContext, rawID string) (*conversationScope, error) {
	id, err := uuid.Parse(strings.TrimSpace(rawID))
	if err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid conversation id", nil)
	}
	return r.requireConversationMemberByID(req.Context(), tx, pc, id)
}

func (r *Router) requireConversationMemberByID(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, id uuid.UUID) (*conversationScope, error) {
	var c conversationScope
	err := tx.QueryRow(ctx, `
		SELECT c.id, c.kind, COALESCE(NULLIF(c.room, ''), c.id::text), c.title,
		       COALESCE((c.metadata->>'auto_digest')::boolean, FALSE),
		       COALESCE(c.metadata->>'announcement', ''),
		       COALESCE(c.metadata->>'model', ''),
		       COALESCE((c.metadata->>'muted_all')::boolean, FALSE), NULLIF(c.metadata->>'muted_all_until', '')::timestamptz,
		       COALESCE((c.metadata->>'slow_mode_seconds')::int, 0),
		       COALESCE((c.metadata->>'archived')::boolean, FALSE),
		       COALESCE(NULLIF(m.role, ''), 'member'), m.muted, m.muted_until
		FROM agent_conversations c
		JOIN agent_conversation_members m
		  ON m.conversation_id = c.id AND m.tenant_id = c.tenant_id
		 AND m.member_type = 'human' AND m.member_id = $3 AND m.left_at IS NULL
		WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL
	`, pc.TenantID, id, pc.EffectiveUserID().String()).Scan(&c.ID, &c.Kind, &c.Room, &c.Title, &c.AutoDigest, &c.Announcement, &c.Model, &c.MutedAll, &c.MutedAllUntil, &c.SlowModeSeconds, &c.Archived, &c.Role, &c.Muted, &c.MutedUntil)
	if err == pgx.ErrNoRows {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	if err != nil {
		return nil, err
	}
	c.Role = normalizeConversationRole(c.Role)
	return &c, nil
}

func (r *Router) getConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var out conversationRow
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		list, err := r.loadConversations(req, tx, pc.TenantID, pc.EffectiveUserID().String(), "AND c.id = $3", c.ID)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			out = list[0]
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

const conversationMessageCols = `
	id, conversation_id, room, kind, status, from_agent, CASE WHEN from_agent = 'human' THEN COALESCE(metadata->>'sender_id', actor_id::text, '') ELSE '' END, to_agent, to_agents, mentions, body,
	target_node, claimed_by_node, created_at,
	metadata->>'reply_to_id', metadata->>'session', metadata->>'session_title', metadata->>'model', metadata->>'effort',
	COALESCE((metadata->>'retracted')::boolean, FALSE),
	ARRAY(SELECT jsonb_array_elements_text(COALESCE(metadata->'references', '[]'::jsonb))),
	ARRAY(SELECT jsonb_array_elements_text(COALESCE(metadata->'sources', '[]'::jsonb))),
	COALESCE(client_msg_id, ''),
	COALESCE(metadata->>'edited_at', ''), COALESCE((metadata->>'edit_count')::int, 0),
	CASE WHEN kind IN ('dispatch','handoff','question') THEN (CASE WHEN COALESCE(metadata->>'priority','') ~ '^[1-5]$' THEN (metadata->>'priority')::int ELSE 3 END) ELSE 0 END,
	CASE WHEN kind IN ('dispatch','handoff','question') THEN COALESCE(metadata->>'due_at','') ELSE '' END,
	metadata->'handoff', metadata->'usage',
	COALESCE((metadata->>'canceled')::boolean, FALSE),
	COALESCE((metadata->>'retry_count')::int, 0), COALESCE(metadata->>'retry_after_epoch', '')`

func scanConversationMessage(row pgx.Row) (conversationMessage, error) {
	var m conversationMessage
	var handoffRaw, usageRaw []byte
	var retryAfterEpoch string
	err := row.Scan(&m.ID, &m.ConversationID, &m.Room, &m.Kind, &m.Status, &m.From, &m.SenderID, &m.To, &m.ToAgents, &m.Mentions, &m.Body,
		&m.TargetNode, &m.ClaimedBy, &m.At, &m.ReplyTo, &m.Session, &m.Title, &m.Model, &m.Effort, &m.Retracted,
		&m.References, &m.Sources, &m.ClientMsgID, &m.EditedAt, &m.EditCount,
		&m.Priority, &m.DueAt, &handoffRaw, &usageRaw, &m.Canceled, &m.RetryCount, &retryAfterEpoch)
	if err == nil {
		if m.To == "" && len(m.ToAgents) == 0 {
			m.Broadcast = true
		}
		if len(handoffRaw) > 0 {
			m.Handoff = json.RawMessage(append([]byte(nil), handoffRaw...))
		}
		if len(usageRaw) > 0 {
			m.Usage = json.RawMessage(append([]byte(nil), usageRaw...))
		}
		if epoch, perr := strconv.ParseInt(strings.TrimSpace(retryAfterEpoch), 10, 64); perr == nil && epoch > 0 {
			m.RetryAfter = time.Unix(epoch, 0).UTC().Format(time.RFC3339)
		}
		if m.DueAt != "" && (m.Status == "open" || m.Status == "blocked" || m.Status == "claimed") {
			if t, perr := time.Parse(time.RFC3339, m.DueAt); perr == nil && t.Before(time.Now().UTC()) {
				m.Overdue = true
			}
		}
	}
	return m, err
}

func (r *Router) listConversationMessages(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	before := strings.TrimSpace(q.Get("before"))
	after := strings.TrimSpace(q.Get("after"))
	mention := strings.TrimSpace(q.Get("mention"))
	if mention != "" && mention != "me" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "mention must be me", nil))
		return
	}
	kindFilter, kerr := parseConversationSearchKind(q.Get("kind"))
	if kerr != nil {
		domain.WriteError(w, pc.RequestID, kerr)
		return
	}
	onlyOpen, oerr := parseConversationOnlyOpen(q.Get("only_open"))
	if oerr != nil {
		domain.WriteError(w, pc.RequestID, oerr)
		return
	}
	forAgent, ferr := parseConversationForAgent(q.Get("for_agent"))
	if ferr != nil {
		domain.WriteError(w, pc.RequestID, ferr)
		return
	}
	limit, lerr := parseConversationLimit(q.Get("limit"), 50)
	if lerr != nil {
		domain.WriteError(w, pc.RequestID, lerr)
		return
	}
	readerKey := roomUserReaderKey(pc)
	if forAgent != "" {
		readerKey = "agent:" + forAgent
	}
	messages := make([]conversationMessage, 0)
	hasMore := false
	nextCursor := ""
	unread := 0
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		where := "tenant_id = $1 AND conversation_id = $2"
		args := []any{pc.TenantID, c.ID}
		ascMode := false
		if before != "" && after != "" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before and after are mutually exclusive", nil)
		}
		if after != "" {
			cur, err := uuid.Parse(after)
			if err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid after cursor", nil)
			}
			var at time.Time
			var id uuid.UUID
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, c.ID, cur).Scan(&at, &id); err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "after cursor message not found", nil)
			}
			where += " AND (created_at, id) > ($3, $4)"
			args = append(args, at, id)
			ascMode = true
		} else if before != "" {
			cur, err := uuid.Parse(before)
			if err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid before cursor", nil)
			}
			var at time.Time
			var id uuid.UUID
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, c.ID, cur).Scan(&at, &id); err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
			}
			where += " AND (created_at, id) < ($3, $4)"
			args = append(args, at, id)
		}
		if forAgent != "" {
			// Agent inbox view: keep messages addressed to the agent (to_agent/to_agents) or broadcast.
			args = append(args, forAgent)
			where += fmt.Sprintf(" AND ((COALESCE(to_agent, '') = '' AND cardinality(to_agents) = 0) OR LOWER(to_agent) = $%[1]d OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = $%[1]d))", len(args))
		}
		if mention == "me" {
			if forAgent != "" {
				// @me view for an agent: mention_all or the agent handle listed in mentions[].
				args = append(args, forAgent)
				where += fmt.Sprintf(" AND (COALESCE((metadata->>'mention_all')::boolean, FALSE) = TRUE OR EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm) = $%d))", len(args))
			} else {
				// @me view: messages that mention all members or explicitly name the caller.
				args = append(args, fmt.Sprintf(`["%s"]`, pc.EffectiveUserID().String()))
				where += fmt.Sprintf(" AND (COALESCE((metadata->>'mention_all')::boolean, FALSE) = TRUE OR COALESCE(metadata->'mention_users', '[]'::jsonb) @> $%d::jsonb)", len(args))
			}
		}
		if kindFilter != "" {
			args = append(args, kindFilter)
			where += fmt.Sprintf(" AND kind = $%d", len(args))
		}
		if onlyOpen {
			// Mirror MCP room_read/conversation_read: only_open keeps messages whose task status is open.
			where += " AND status = 'open'"
		}
		order := "DESC"
		if ascMode {
			order = "ASC"
		}
		args = append(args, limit+1)
		rows, err := tx.Query(req.Context(), fmt.Sprintf(`
			SELECT %s FROM agent_room_messages
			WHERE %s AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			ORDER BY created_at %s, id %s LIMIT $%d
		`, conversationMessageCols, where, order, order, len(args)), args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			m, err := scanConversationMessage(rows)
			if err != nil {
				rows.Close()
				return err
			}
			messages = append(messages, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(messages) > limit {
			hasMore = true
			messages = messages[:limit]
		}
		if ascMode {
			// ASC page returned oldest-first; flip to the standard newest-first shape.
			for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
				messages[i], messages[j] = messages[j], messages[i]
			}
		}
		if len(messages) > 0 {
			nextCursor = messages[len(messages)-1].ID.String()
			if ascMode {
				nextCursor = messages[0].ID.String()
			}
		}
		// Unread count under the caller's read cursor (user:<uuid>), or agent:<handle> for the
		// for_agent view where only messages addressed to the agent or broadcast are counted,
		// narrowed by the same kind/only_open/mention=me filters applied to the page.
		unreadSQL := `
			SELECT COUNT(*) FROM agent_room_messages msg
			LEFT JOIN agent_room_read_state rs
			  ON rs.tenant_id = msg.tenant_id AND rs.room = $2 AND rs.reader = $3
			WHERE msg.tenant_id = $1 AND msg.conversation_id = $4
			  AND COALESCE((msg.metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((msg.metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND (rs.last_read_at IS NULL OR (msg.created_at, msg.id) > (rs.last_read_at, rs.last_read_id))`
		unreadArgs := []any{pc.TenantID, c.Room, readerKey, c.ID}
		if forAgent != "" {
			unreadArgs = append(unreadArgs, forAgent)
			unreadSQL += fmt.Sprintf(" AND ((COALESCE(msg.to_agent, '') = '' AND cardinality(msg.to_agents) = 0) OR LOWER(msg.to_agent) = $%[1]d OR EXISTS (SELECT 1 FROM unnest(msg.to_agents) ta WHERE LOWER(ta) = $%[1]d))", len(unreadArgs))
			if kindFilter != "" {
				unreadArgs = append(unreadArgs, kindFilter)
				unreadSQL += fmt.Sprintf(" AND msg.kind = $%d", len(unreadArgs))
			}
			if onlyOpen {
				unreadSQL += " AND msg.status = 'open'"
			}
			if mention == "me" {
				unreadArgs = append(unreadArgs, forAgent)
				unreadSQL += fmt.Sprintf(" AND (COALESCE((msg.metadata->>'mention_all')::boolean, FALSE) = TRUE OR EXISTS (SELECT 1 FROM unnest(msg.mentions) mm WHERE LOWER(mm) = $%d))", len(unreadArgs))
			}
		}
		_ = tx.QueryRow(req.Context(), unreadSQL, unreadArgs...).Scan(&unread)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": messages, "messages": messages, "has_more": hasMore, "next_cursor": nextCursor,
		"order": "desc", "unread": unread, "kind": kindFilter, "only_open": onlyOpen,
		"for_agent": forAgent, "reader": readerKey,
	})
}

// escapeLikePattern escapes LIKE wildcards in user-supplied search input so queries are literal.
func escapeLikePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// trimConversationQuery trims and length-checks a q keyword filter (conversation lists and
// message search, REST and MCP): more than 200 runes is 400 "q must be at most 200 characters".
// It shares the bounded-query rule with the other list endpoints (see trimBoundedQuery).
func trimConversationQuery(raw string) (string, error) {
	return trimBoundedQuery(raw)
}

// conversationSearchFilterMax bounds how many conversation ids one cross-conversation search may filter on.
const conversationSearchFilterMax = 50

// parseConversationSearchFilter parses the optional conversation_ids query filter of the
// cross-conversation message search. Values may repeat and/or be comma-separated; entries are
// trimmed, dropped when empty, parsed as UUIDs (nil UUID rejected) and de-duplicated in first-seen
// order. An empty result means "no filter". Invalid ids or more than 50 distinct ids are 400.
func parseConversationSearchFilter(values []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(values))
	seen := make(map[uuid.UUID]bool, len(values))
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			v := strings.TrimSpace(part)
			if v == "" {
				continue
			}
			id, err := uuid.Parse(v)
			if err != nil || id == uuid.Nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids entries must be uuids", nil)
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) > conversationSearchFilterMax {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids supports at most 50 ids", nil)
	}
	return out, nil
}

// uuidStrings renders a UUID slice as lowercase strings for JSON output.
func uuidStrings(in []uuid.UUID) []string {
	out := make([]string, 0, len(in))
	for _, id := range in {
		out = append(out, id.String())
	}
	return out
}

// parseConversationLimit parses the optional limit query value of the conversation list,
// message list and message search endpoints strictly: empty falls back to def; any explicit
// value must be a base-10 integer between 1 and 100, otherwise 400 limit must be between 1 and 100.
func parseConversationLimit(raw string, def int) (int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100 {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 100", nil)
	}
	return n, nil
}

// conversationSearchKindError is the shared 400 message for the optional kind filter on both
// conversation message search endpoints (aligned with conversationMessageKinds).
const conversationSearchKindError = "kind must be chat, handoff, decision, question, status, review, dispatch, result, or checkpoint"

// parseConversationSearchKind normalizes the optional kind filter shared by the scoped and
// all-conversations message search endpoints; an unrecognized kind is 400 before any DB access.
func parseConversationSearchKind(raw string) (string, error) {
	kind := strings.ToLower(strings.TrimSpace(raw))
	if kind == "" {
		return "", nil
	}
	if !conversationMessageKinds[kind] {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, conversationSearchKindError, nil)
	}
	return kind, nil
}

// parseConversationOnlyOpen parses the optional only_open filter of conversation message
// lists: true/1 keeps only messages whose task status is open; false/0/empty disables it.
func parseConversationOnlyOpen(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0":
		return false, nil
	case "true", "1":
		return true, nil
	}
	return false, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "only_open must be true or false", nil)
}

// conversationAgentHandleMaxBytes bounds agent handles accepted by conversation query filters
// (for_agent, from_agent): 64 bytes after trimming and stripping one leading '@'.
const conversationAgentHandleMaxBytes = 64

// parseConversationAgentHandle normalizes an optional agent handle query parameter (for_agent or
// from_agent): trimmed, lowercase, one leading '@' stripped. Absent means no filter. A
// present-but-empty, oversized or whitespace-containing handle is 400
// "<param> must be an agent handle" so a typo cannot silently widen or narrow the result set.
func parseConversationAgentHandle(param, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	h := strings.ToLower(strings.TrimPrefix(raw, "@"))
	if h == "" || len(h) > conversationAgentHandleMaxBytes || strings.ContainsAny(h, " \t\r\n") {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, param+" must be an agent handle", nil)
	}
	return h, nil
}

// parseConversationSearchSender parses the optional from_agent (message sender) filter with the
// same handle rules as for_agent: trimmed, lowercase, leading '@' stripped, <=64 bytes, no
// whitespace; anything else is 400 "from_agent must be an agent handle". Empty = no filter.
func parseConversationSearchSender(raw string) (string, error) {
	return parseConversationAgentHandle("from_agent", raw)
}

// parseConversationRecipients validates explicit conversation message recipients (to_agent and
// to_agents) with the same agent handle rule as for_agent: trimmed, lowercase, one leading '@'
// stripped, at most 64 bytes, no whitespace; blank array items are dropped. Anything else is 400
// "to_agent must be an agent handle" / "to_agents must be an agent handle".
func parseConversationRecipients(toAgent string, toAgents []string) (string, []string, error) {
	one, err := parseConversationAgentHandle("to_agent", toAgent)
	if err != nil {
		return "", nil, err
	}
	list := make([]string, 0, len(toAgents))
	for _, raw := range toAgents {
		h, herr := parseConversationAgentHandle("to_agents", raw)
		if herr != nil {
			return "", nil, herr
		}
		if h != "" {
			list = append(list, h)
		}
	}
	return one, list, nil
}

// parseConversationForAgent parses the optional for_agent view of the message list / task list:
// an active agent handle (optional leading @, case-insensitive). Absent means the caller's human
// view. Present-but-empty handles, oversized handles and handles with whitespace are 400 so a
// typo cannot silently fall back to the human view.
func parseConversationForAgent(raw string) (string, error) {
	return parseConversationAgentHandle("for_agent", raw)
}

func (r *Router) searchConversationMessages(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvSearch) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	query, queryErr := trimConversationQuery(q.Get("q"))
	if queryErr != nil {
		domain.WriteError(w, pc.RequestID, queryErr)
		return
	}
	if query == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "q is required", nil))
		return
	}
	limit, lerr := parseConversationLimit(q.Get("limit"), 30)
	if lerr != nil {
		domain.WriteError(w, pc.RequestID, lerr)
		return
	}
	before := strings.TrimSpace(q.Get("before"))
	kind, kerr := parseConversationSearchKind(q.Get("kind"))
	if kerr != nil {
		domain.WriteError(w, pc.RequestID, kerr)
		return
	}
	fromAgent, fromErr := parseConversationSearchSender(q.Get("from_agent"))
	if fromErr != nil {
		domain.WriteError(w, pc.RequestID, fromErr)
		return
	}
	messages := make([]conversationMessage, 0)
	hasMore := false
	nextCursor := ""
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		where := `tenant_id = $1 AND conversation_id = $2
			AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			AND body ILIKE $3 ESCAPE '\'`
		args := []any{pc.TenantID, c.ID, "%" + escapeLikePattern(query) + "%"}
		if kind != "" {
			where += fmt.Sprintf(" AND kind = $%d", len(args)+1)
			args = append(args, kind)
		}
		if fromAgent != "" {
			where += fmt.Sprintf(" AND LOWER(from_agent) = LOWER($%d)", len(args)+1)
			args = append(args, fromAgent)
		}
		if before != "" {
			cur, err := uuid.Parse(before)
			if err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid before cursor", nil)
			}
			var at time.Time
			var id uuid.UUID
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, c.ID, cur).Scan(&at, &id); err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
			}
			where += fmt.Sprintf(" AND (created_at, id) < ($%d, $%d)", len(args)+1, len(args)+2)
			args = append(args, at, id)
		}
		args = append(args, limit+1)
		rows, err := tx.Query(req.Context(), fmt.Sprintf(`
			SELECT %s FROM agent_room_messages WHERE %s
			ORDER BY created_at DESC, id DESC LIMIT $%d
		`, conversationMessageCols, where, len(args)), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			m, err := scanConversationMessage(rows)
			if err != nil {
				return err
			}
			messages = append(messages, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(messages) > limit {
			hasMore = true
			messages = messages[:limit]
		}
		if len(messages) > 0 {
			nextCursor = messages[len(messages)-1].ID.String()
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	resp := map[string]any{
		"data": messages, "messages": messages, "q": query, "has_more": hasMore, "next_cursor": nextCursor,
	}
	if kind != "" {
		resp["kind"] = kind
	}
	if fromAgent != "" {
		resp["from_agent"] = fromAgent
	}
	domain.WriteJSON(w, http.StatusOK, resp)
}

// searchAllConversationMessages searches message bodies across every conversation the caller belongs to.
func (r *Router) searchAllConversationMessages(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvSearch) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	query, queryErr := trimConversationQuery(q.Get("q"))
	if queryErr != nil {
		domain.WriteError(w, pc.RequestID, queryErr)
		return
	}
	if query == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "q is required", nil))
		return
	}
	limit, lerr := parseConversationLimit(q.Get("limit"), 30)
	if lerr != nil {
		domain.WriteError(w, pc.RequestID, lerr)
		return
	}
	before := strings.TrimSpace(q.Get("before"))
	kind, kerr := parseConversationSearchKind(q.Get("kind"))
	if kerr != nil {
		domain.WriteError(w, pc.RequestID, kerr)
		return
	}
	fromAgent, fromErr := parseConversationSearchSender(q.Get("from_agent"))
	if fromErr != nil {
		domain.WriteError(w, pc.RequestID, fromErr)
		return
	}
	convFilter, err := parseConversationSearchFilter(q["conversation_ids"])
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	items := make([]map[string]any, 0)
	hasMore := false
	nextCursor := ""
	userID := pc.EffectiveUserID().String()
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		where := `m.tenant_id = $1 AND m.body ILIKE $2 ESCAPE '\'
			AND COALESCE((m.metadata->>'compacted')::boolean, FALSE) = FALSE
			AND COALESCE((m.metadata->>'retracted')::boolean, FALSE) = FALSE`
		args := []any{pc.TenantID, "%" + escapeLikePattern(query) + "%"}
		if len(convFilter) > 0 {
			where += fmt.Sprintf(" AND m.conversation_id = ANY($%d::uuid[])", len(args)+1)
			args = append(args, convFilter)
		}
		if kind != "" {
			where += fmt.Sprintf(" AND m.kind = $%d", len(args)+1)
			args = append(args, kind)
		}
		if fromAgent != "" {
			where += fmt.Sprintf(" AND LOWER(m.from_agent) = LOWER($%d)", len(args)+1)
			args = append(args, fromAgent)
		}
		if before != "" {
			cur, err := uuid.Parse(before)
			if err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid before cursor", nil)
			}
			var at time.Time
			var id uuid.UUID
			if err := tx.QueryRow(req.Context(), `
				SELECT m.created_at, m.id FROM agent_room_messages m
				JOIN agent_conversation_members mem ON mem.conversation_id = m.conversation_id AND mem.tenant_id = m.tenant_id
				WHERE m.tenant_id=$1 AND m.id=$2 AND mem.member_type='human' AND mem.member_id=$3 AND mem.left_at IS NULL
			`, pc.TenantID, cur, userID).Scan(&at, &id); err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
			}
			where += fmt.Sprintf(" AND (m.created_at, m.id) < ($%d, $%d)", len(args)+1, len(args)+2)
			args = append(args, at, id)
		}
		args = append(args, userID, limit+1)
		rows, err := tx.Query(req.Context(), fmt.Sprintf(`
			SELECT m.id, m.conversation_id, m.room, m.kind, m.status, m.from_agent, CASE WHEN m.from_agent = 'human' THEN COALESCE(m.metadata->>'sender_id', m.actor_id::text, '') ELSE '' END, m.to_agent, m.to_agents, m.mentions, m.body,
			       m.target_node, m.claimed_by_node, m.created_at,
			       m.metadata->>'reply_to_id', m.metadata->>'session', m.metadata->>'session_title', m.metadata->>'model', m.metadata->>'effort',
			       COALESCE((m.metadata->>'retracted')::boolean, FALSE),
			       COALESCE(m.metadata->>'edited_at', ''), COALESCE((m.metadata->>'edit_count')::int, 0),
			       COALESCE(c.title, ''), c.kind
			FROM agent_room_messages m
			JOIN agent_conversations c ON c.id = m.conversation_id AND c.tenant_id = m.tenant_id AND c.deleted_at IS NULL
			JOIN agent_conversation_members mem
			  ON mem.conversation_id = c.id AND mem.tenant_id = c.tenant_id
			 AND mem.member_type = 'human' AND mem.member_id = $%d AND mem.left_at IS NULL
			WHERE %s
			ORDER BY m.created_at DESC, m.id DESC LIMIT $%d
		`, len(args)-1, where, len(args)), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m conversationMessage
			var title, convKind string
			if err := rows.Scan(&m.ID, &m.ConversationID, &m.Room, &m.Kind, &m.Status, &m.From, &m.SenderID, &m.To, &m.ToAgents, &m.Mentions, &m.Body,
				&m.TargetNode, &m.ClaimedBy, &m.At, &m.ReplyTo, &m.Session, &m.Title, &m.Model, &m.Effort, &m.Retracted, &m.EditedAt, &m.EditCount, &title, &convKind); err != nil {
				return err
			}
			if m.To == "" && len(m.ToAgents) == 0 {
				m.Broadcast = true
			}
			items = append(items, map[string]any{"message": m, "conversation_id": m.ConversationID, "conversation_title": title, "conversation_kind": convKind})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(items) > limit {
			hasMore = true
			items = items[:limit]
		}
		if len(items) > 0 {
			if msg, ok := items[len(items)-1]["message"].(conversationMessage); ok {
				nextCursor = msg.ID.String()
			}
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	resp := map[string]any{
		"data": items, "results": items, "q": query, "has_more": hasMore, "next_cursor": nextCursor,
	}
	if len(convFilter) > 0 {
		resp["conversation_ids"] = uuidStrings(convFilter)
	}
	if kind != "" {
		resp["kind"] = kind
	}
	if fromAgent != "" {
		resp["from_agent"] = fromAgent
	}
	domain.WriteJSON(w, http.StatusOK, resp)
}

type postConversationMessageRequest struct {
	Body        string   `json:"body"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	ToAgent     string   `json:"to_agent"`
	ToAgents    []string `json:"to_agents"`
	Broadcast   bool     `json:"broadcast"`
	Mentions    []string `json:"mentions"`
	ReplyToID   string   `json:"reply_to_id"`
	Session     string   `json:"session"`
	Title       string   `json:"session_title"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"`
	TargetNode  string   `json:"target_node"`
	References  []string `json:"references"`
	Sources     []string `json:"sources"`
	ClientMsgID string   `json:"client_msg_id"`
	Priority    *int     `json:"priority"`
	DueAt       string   `json:"due_at"`
}

var conversationMessageKinds = map[string]bool{
	"chat": true, "handoff": true, "decision": true, "question": true,
	"status": true, "review": true, "dispatch": true, "result": true, "checkpoint": true,
}

// normalizeMentions trims '@', drops empties and de-duplicates case-insensitively.
func normalizeMentions(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
}

// normalizeEvidenceList trims, de-duplicates and bounds message references/sources
// (document ids, knowledge chunk pointers, URLs) so metadata stays small and safe.
func normalizeEvidenceList(field string, in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len([]rune(v)) > 300 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, field+" item too long (max 300 chars)", nil)
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
		if len(out) > 20 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, field+" supports at most 20 items", nil)
		}
	}
	return out, nil
}

// extractMentions finds @handle tokens in body that match known agent handles.
func extractMentions(body string, handles []string) []string {
	if body == "" || len(handles) == 0 {
		return nil
	}
	known := map[string]string{}
	for _, h := range handles {
		h = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(h), "@"))
		if h != "" {
			known[strings.ToLower(h)] = h
		}
	}
	out := make([]string, 0)
	seen := map[string]bool{}
	for i := 0; i < len(body); i++ {
		if body[i] != '@' {
			continue
		}
		j := i + 1
		for j < len(body) {
			ch := body[j]
			if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' {
				j++
				continue
			}
			break
		}
		if j == i+1 {
			continue
		}
		token := strings.ToLower(body[i+1 : j])
		if canonical, ok := known[token]; ok && !seen[token] {
			seen[token] = true
			out = append(out, canonical)
		}
		i = j - 1
	}
	return out
}

// extractHumanDisplayNameMentions matches literal @显示名 tokens, including
// non-ASCII names that the handle-only token parser cannot scan.
func extractHumanDisplayNameMentions(body string, nameToIDs map[string][]string) []string {
	if body == "" || len(nameToIDs) == 0 {
		return nil
	}
	out := make([]string, 0)
	for i := 0; i < len(body); i++ {
		if body[i] != '@' {
			continue
		}
		if i > 0 {
			if prev, _ := utf8.DecodeLastRuneInString(body[:i]); isMentionWordRune(prev) {
				continue
			}
		}
		for name, ids := range nameToIDs {
			if name == "" {
				continue
			}
			end := i + 1 + len(name)
			if end > len(body) || !strings.EqualFold(body[i+1:end], name) {
				continue
			}
			if end < len(body) {
				if next, _ := utf8.DecodeRuneInString(body[end:]); isMentionWordRune(next) {
					continue
				}
			}
			out = append(out, ids...)
		}
	}
	return out
}

func isMentionWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// isMentionAllToken reports whether a mention token addresses every member.
func isMentionAllToken(raw string) bool {
	v := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
	switch v {
	case "all", "全体", "全体成员", "所有人":
		return true
	}
	return false
}

func dropMentionAllTokens(in []string) []string {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		if isMentionAllToken(raw) {
			continue
		}
		out = append(out, raw)
	}
	return out
}

// mentionsAll checks both explicit mention entries and @all / @全体成员 tokens in the body.
func mentionsAll(body string, mentions []string) bool {
	for _, m := range mentions {
		if isMentionAllToken(m) {
			return true
		}
	}
	lower := strings.ToLower(body)
	for i := 0; i < len(lower); i++ {
		if lower[i] != '@' {
			continue
		}
		rest := lower[i+1:]
		for _, tok := range []string{"all", "全体成员", "所有人", "全体"} {
			if !strings.HasPrefix(rest, tok) {
				continue
			}
			if tok == "all" && len(rest) > 3 {
				ch := rest[3]
				if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' {
					continue
				}
			}
			return true
		}
	}
	return false
}

// restrictMentionsToMembers keeps only handles that are active agent members of
// the conversation (case-insensitive), returning the member's canonical ID.
// Explicit mentions supplied in the request body must not route to non-members.
func restrictMentionsToMembers(in []string, handles []string) []string {
	known := map[string]string{}
	for _, h := range handles {
		h = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(h), "@"))
		if h != "" {
			known[strings.ToLower(h)] = h
		}
	}
	if len(known) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range normalizeMentions(in) {
		key := strings.ToLower(raw)
		canonical, ok := known[key]
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, canonical)
	}
	return out
}

// resolveRoomRecipients mirrors mcp.resolveRoomRecipients: merge to_agent + to_agents,
// trim '@', de-duplicate case-insensitively; broadcast clears the list (empty = everyone).
func resolveRoomRecipients(toAgent string, toAgents []string, broadcast bool) (string, []string) {
	list := make([]string, 0, len(toAgents)+1)
	seen := map[string]bool{}
	add := func(raw string) {
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		list = append(list, name)
	}
	add(toAgent)
	for _, r := range toAgents {
		add(r)
	}
	if broadcast {
		list = list[:0]
	}
	if len(list) == 0 {
		return "", list
	}
	return strings.Join(list, ","), list
}

// resolveConversationRecipients decides routing for a conversation message:
// explicit recipients/broadcast win; otherwise @mentions address agents; a DM defaults to its agent peer.
func resolveConversationRecipients(kind string, toAgent string, toAgents []string, broadcast bool, mentions []string, members []conversationMemberRow) (string, []string) {
	if strings.TrimSpace(toAgent) != "" || len(toAgents) > 0 || broadcast {
		return resolveRoomRecipients(toAgent, toAgents, broadcast)
	}
	if len(mentions) > 0 {
		return resolveRoomRecipients("", mentions, false)
	}
	if kind == "dm" {
		agents := make([]string, 0, 1)
		for _, m := range members {
			if m.Type == "agent" {
				agents = append(agents, m.ID)
			}
		}
		if len(agents) > 0 {
			return resolveRoomRecipients("", agents, false)
		}
	}
	return resolveRoomRecipients("", nil, true)
}

func (r *Router) postConversationMessage(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	if r.convPostLimiter != nil && !r.convPostLimiter.Allow(pc.TenantID.String()+":"+pc.ActorID.String()) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "发送过于频繁，请稍后再试", nil))
		return
	}
	var in postConversationMessageRequest
	if err := decodeRequiredJSONBody(req.Body, 256*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body is required", nil))
		return
	}
	if len(body) > 64000 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body too long", nil))
		return
	}
	clientMsgID, cerr := normalizeClientMsgID(in.ClientMsgID)
	if cerr != nil {
		domain.WriteError(w, pc.RequestID, cerr)
		return
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = "chat"
	}
	if !conversationMessageKinds[kind] {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unsupported kind", nil))
		return
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "claimed" && status != "done" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be open, claimed, or done", nil))
		return
	}
	toAgentIn, toAgentsIn, recipientsErr := parseConversationRecipients(in.ToAgent, in.ToAgents)
	if recipientsErr != nil {
		domain.WriteError(w, pc.RequestID, recipientsErr)
		return
	}
	// P2 scheduling controls: priority (1..5) and due_at (RFC3339) are only valid on task
	// cards so chat/status messages cannot silently carry scheduling metadata.
	taskPriority, hasTaskPriority, prioErr := mcp.NormalizeTaskPriority(in.Priority)
	if prioErr != nil {
		domain.WriteError(w, pc.RequestID, prioErr)
		return
	}
	taskDueAt, dueErr := mcp.NormalizeTaskDueAt(in.DueAt)
	if dueErr != nil {
		domain.WriteError(w, pc.RequestID, dueErr)
		return
	}
	if (hasTaskPriority || taskDueAt != "") && kind != "dispatch" && kind != "handoff" && kind != "question" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "priority and due_at are only supported for dispatch, handoff, or question task cards", nil))
		return
	}
	var created conversationMessage
	var dedup *conversationMessage
	autoDigest := false
	// Captured from the send transaction so the notification centre can be fed after commit.
	var notifyTargets []uuid.UUID
	var notifyMentionAll bool
	var notifySenderName, notifyConvTitle, notifyConvKind string
	// Captured for the outbound conversation.message webhook (sent after commit).
	var msgConvTitle, msgConvKind string
	var msgMentionUsers []string
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		// Idempotent send: a retry carrying the same client_msg_id returns the original
		// message (200, deduplicated=true) before mute / slow-mode / archive checks, so a
		// client that lost the first response can safely replay the request.
		if clientMsgID != "" {
			existing, found, lerr := findConversationMessageByClientMsgID(req.Context(), tx, pc.TenantID, c.Room, clientMsgID, conversationMessageSender, pc.ActorID)
			if lerr != nil {
				return lerr
			}
			if found {
				dedup = &existing
				return nil
			}
		}
		autoDigest = c.AutoDigest
		msgConvTitle, msgConvKind = c.Title, c.Kind
		if c.Kind == "group" && c.Archived {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is archived", nil)
		}
		if c.Role == "readonly" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "readonly members cannot send messages", nil)
		}
		if c.Muted && (c.MutedUntil == nil || c.MutedUntil.After(time.Now())) {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "you are muted in this conversation", nil)
		}
		if c.Kind == "group" && c.Role != "owner" && c.Role != "admin" && c.MutedAll && (c.MutedAllUntil == nil || c.MutedAllUntil.After(time.Now())) {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is muted by an admin", nil)
		}
		if c.Kind == "group" && c.Role != "owner" && c.Role != "admin" && c.SlowModeSeconds > 0 {
			var elapsed float64
			qerr := tx.QueryRow(req.Context(), `
				SELECT COALESCE(EXTRACT(EPOCH FROM (NOW() - MAX(created_at))), 1000000)::float8
				FROM agent_room_messages
				WHERE tenant_id = $1 AND conversation_id = $2 AND from_agent = 'human' AND actor_id = $3
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			`, pc.TenantID, c.ID, pc.ActorID).Scan(&elapsed)
			if qerr != nil {
				return qerr
			}
			if elapsed < float64(c.SlowModeSeconds) {
				wait := int(float64(c.SlowModeSeconds) - elapsed)
				if wait < 1 {
					wait = 1
				}
				return domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, fmt.Sprintf("slow mode: wait %ds", wait), nil)
			}
		}
		rows, err := tx.Query(req.Context(), `
			SELECT member_type, member_id, role, notify_muted FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND left_at IS NULL
		`, pc.TenantID, c.ID)
		if err != nil {
			return err
		}
		members := make([]conversationMemberRow, 0)
		agentHandles := make([]string, 0)
		humanIDs := make([]uuid.UUID, 0)
		mutedNotify := map[uuid.UUID]bool{}
		for rows.Next() {
			var m conversationMemberRow
			var notifyMuted bool
			if err := rows.Scan(&m.Type, &m.ID, &m.Role, &notifyMuted); err != nil {
				rows.Close()
				return err
			}
			members = append(members, m)
			if m.Type == "agent" {
				agentHandles = append(agentHandles, m.ID)
			} else if m.Type == "human" {
				if uid, uerr := uuid.Parse(m.ID); uerr == nil {
					humanIDs = append(humanIDs, uid)
					if notifyMuted {
						mutedNotify[uid] = true
					}
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// Human members are addressable by @handle or their display name for the "@me" filter.
		humanHandles := make([]string, 0)
		humanHandleToID := map[string]string{}
		humanNameToIDs := map[string][]string{}
		humanIDSet := map[string]bool{}
		if len(humanIDs) > 0 {
			hrows, herr := tx.Query(req.Context(), `
				SELECT id, COALESCE(handle, ''), COALESCE(display_name, '') FROM principals
				WHERE id = ANY($1) AND principal_type = 'user' AND status = 'active'
			`, humanIDs)
			if herr != nil {
				return herr
			}
			for hrows.Next() {
				var hid uuid.UUID
				var handle, displayName string
				if err := hrows.Scan(&hid, &handle, &displayName); err != nil {
					hrows.Close()
					return err
				}
				id := hid.String()
				humanIDSet[id] = true
				if h := strings.ToLower(strings.TrimSpace(handle)); h != "" {
					humanHandleToID[h] = id
					humanHandles = append(humanHandles, h)
				}
				if n := strings.ToLower(strings.TrimSpace(displayName)); n != "" {
					humanNameToIDs[n] = append(humanNameToIDs[n], id)
				}
			}
			hrows.Close()
			if err := hrows.Err(); err != nil {
				return err
			}
		}
		mentions := normalizeMentions(append([]string{}, in.Mentions...))
		for _, m := range extractMentions(body, agentHandles) {
			mentions = append(mentions, m)
		}
		mentionAll := mentionsAll(body, mentions)
		mentions = dropMentionAllTokens(mentions)
		mentionAllActive := false
		if mentionAll && c.Kind == "group" {
			if c.Role != "owner" && c.Role != "admin" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner and admins can mention all members", nil)
			}
			mentions = append(mentions, agentHandles...)
			mentionAllActive = true
		}
		if r.featureOnFor(req.Context(), pc, FeatureConvMentionGuard) {
			mentions = restrictMentionsToMembers(mentions, agentHandles)
		}
		// Resolve human mentions separately so they never become agent recipients.
		mentionUsers := make([]string, 0)
		seenMentionUser := map[string]bool{}
		addMentionUser := func(id string) {
			if id != "" && !seenMentionUser[id] {
				seenMentionUser[id] = true
				mentionUsers = append(mentionUsers, id)
			}
		}
		for _, raw := range in.Mentions {
			v := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
			if id, ok := humanHandleToID[v]; ok {
				addMentionUser(id)
			}
			for _, id := range humanNameToIDs[v] {
				addMentionUser(id)
			}
			if humanIDSet[v] {
				addMentionUser(v)
			}
		}
		for _, h := range extractMentions(body, humanHandles) {
			if id, ok := humanHandleToID[strings.ToLower(h)]; ok {
				addMentionUser(id)
			}
		}
		for _, id := range extractHumanDisplayNameMentions(body, humanNameToIDs) {
			addMentionUser(id)
		}
		toAgent, toAgents := resolveConversationRecipients(c.Kind, toAgentIn, toAgentsIn, in.Broadcast, mentions, members)
		// Mentioned humans (or every active human member on @all, minus the sender) get an
		// in-app notification after the message commits.
		notifyTargets = excludeMutedNotifyTargets(conversationMentionNotifyTargets(pc.EffectiveUserID(), mentionUsers, mentionAllActive, humanIDs), mutedNotify)
		msgMentionUsers = mentionUsers
		if len(notifyTargets) > 0 {
			notifyMentionAll = mentionAllActive
			notifyConvTitle = c.Title
			notifyConvKind = c.Kind
			_ = tx.QueryRow(req.Context(), `
				SELECT COALESCE(NULLIF(display_name, ''), NULLIF(handle, ''), '')
				FROM principals WHERE id = $1
			`, pc.EffectiveUserID()).Scan(&notifySenderName)
		}
		replyTo := strings.TrimSpace(in.ReplyToID)
		meta := map[string]any{"sender_id": pc.EffectiveUserID().String()}
		if mentionAllActive {
			meta["mention_all"] = true
		}
		if len(mentionUsers) > 0 {
			meta["mention_users"] = mentionUsers
		}
		if replyTo != "" {
			meta["reply_to_id"] = replyTo
		}
		if v := strings.TrimSpace(in.Session); v != "" {
			meta["session"] = v
		}
		if v := strings.TrimSpace(in.Title); v != "" {
			meta["session_title"] = v
		}
		model := strings.TrimSpace(in.Model)
		if model == "" {
			model = strings.TrimSpace(c.Model)
		}
		if model != "" {
			meta["model"] = model
		}
		if v := strings.TrimSpace(in.Effort); v != "" {
			meta["effort"] = v
		}
		refs, err := normalizeEvidenceList("references", in.References)
		if err != nil {
			return err
		}
		sources, err := normalizeEvidenceList("sources", in.Sources)
		if err != nil {
			return err
		}
		if len(refs) > 0 {
			meta["references"] = refs
		}
		if len(sources) > 0 {
			meta["sources"] = sources
		}
		if hasTaskPriority {
			meta["priority"] = taskPriority
		}
		if taskDueAt != "" {
			meta["due_at"] = taskDueAt
		}
		metaJSON, _ := json.Marshal(meta)
		if toAgents == nil {
			toAgents = []string{}
		}
		if mentions == nil {
			mentions = []string{}
		}
		var msgID uuid.UUID
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO agent_room_messages
			  (tenant_id, conversation_id, room, from_agent, to_agent, to_agents, mentions, target_node, kind, status, body, metadata, actor_id, client_msg_id)
			VALUES ($1, $2, $3, 'human', $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, NULLIF($13, ''))
			RETURNING id
		`, pc.TenantID, c.ID, c.Room, toAgent, toAgents, mentions, strings.TrimSpace(in.TargetNode), kind, status, body, string(metaJSON), pc.ActorID, clientMsgID).Scan(&msgID); err != nil {
			return err
		}
		if replyTo != "" {
			if rid, perr := uuid.Parse(replyTo); perr == nil {
				if kind == "result" || kind == "review" || kind == "decision" || kind == "handoff" {
					_, _ = tx.Exec(req.Context(), `UPDATE agent_room_messages SET status = 'done', updated_at = NOW() WHERE id = $1 AND conversation_id = $2 AND kind IN ('dispatch', 'handoff', 'question') AND status IN ('open', 'claimed')`, rid, c.ID)
				} else {
					_, _ = tx.Exec(req.Context(), `UPDATE agent_room_messages SET status = 'done', updated_at = NOW() WHERE id = $1 AND conversation_id = $2 AND kind = 'question' AND status = 'open'`, rid, c.ID)
				}
			}
		}
		if _, err := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, c.ID, pc.TenantID); err != nil {
			return err
		}
		created, err = scanConversationMessage(tx.QueryRow(req.Context(), `
			SELECT `+conversationMessageCols+` FROM agent_room_messages WHERE id = $1 AND tenant_id = $2
		`, msgID, pc.TenantID))
		return err
	})
	if err != nil {
		// Concurrent retry carrying the same client_msg_id: the partial unique index rejected
		// the duplicate INSERT, so return the message that won the race.
		if dedup == nil && clientMsgID != "" && isClientMsgIDUniqueViolation(err) {
			_ = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
				c, cerr := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
				if cerr != nil {
					return cerr
				}
				existing, found, lerr := findConversationMessageByClientMsgID(req.Context(), tx, pc.TenantID, c.Room, clientMsgID, conversationMessageSender, pc.ActorID)
				if lerr != nil {
					return lerr
				}
				if found {
					dedup = &existing
				}
				return nil
			})
		}
		if dedup == nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
	}
	if dedup != nil {
		domain.WriteJSON(w, http.StatusOK, map[string]any{"data": dedup, "id": dedup.ID, "at": dedup.At, "deduplicated": true})
		return
	}
	// Fan out a lightweight tenant-scoped event so Agent Desk clients can replace polling
	// with incremental refresh. The payload is intentionally small: clients re-fetch the
	// message page on receipt, keeping message bodies and unread counts on the REST path.
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, created.ConversationID, "conversation.message", map[string]any{
			"conversation_id": created.ConversationID.String(),
			"room":            created.Room,
			"message_id":      created.ID.String(),
			"kind":            created.Kind,
			"from_agent":      created.From,
			"to_agent":        created.To,
			"to_agents":       created.ToAgents,
			"broadcast":       created.Broadcast,
			"at":              created.At,
		})
	}
	r.notifyConversationMentions(req.Context(), pc.TenantID, created.ConversationID, notifyTargets, notifyMentionAll, notifySenderName, notifyConvTitle, notifyConvKind, body)
	r.emitConversationMessageWebhook(req.Context(), pc.TenantID, created, msgConvTitle, msgConvKind, msgMentionUsers, pc.EffectiveUserID().String())
	resp := map[string]any{"data": created, "id": created.ID, "at": created.At}
	// Per-conversation auto_digest switch: milestone messages (decision/result) are
	// distilled into the knowledge base without a manual click. Failures are non-fatal
	// (e.g. no readable space yet) so posting a message still succeeds.
	if autoDigest && (created.Kind == "decision" || created.Kind == "result") {
		if digestRes, derr := r.createConversationDigest(req.Context(), pc, created.ConversationID, uuid.Nil, ""); derr == nil {
			resp["digest"] = digestRes
			if r.svc.SSE != nil {
				r.broadcastConversationEvent(req.Context(), pc.TenantID, created.ConversationID, "conversation.updated", map[string]any{
					"conversation_id": created.ConversationID.String(),
					"digest":          digestRes,
				})
			}
		} else {
			slog.Warn("auto digest failed", "conversation_id", created.ConversationID.String(), "error", derr)
		}
	}
	domain.WriteJSON(w, http.StatusCreated, resp)
}

// retractConversationMessage withdraws a message from normal views. Senders may retract their
// own human messages; a group owner may retract any message. The row is kept as a tombstone.
func (r *Router) retractConversationMessage(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvDelete) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	msgID, err := uuid.Parse(strings.TrimSpace(req.PathValue("messageID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil))
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decodeOptionalJSONBody(req.Body, messageRetractBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(reason) > 200 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "reason too long", nil))
		return
	}
	var convID uuid.UUID
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		convID = c.ID
		var fromAgent string
		var actorID *uuid.UUID
		var retracted bool
		err = tx.QueryRow(req.Context(), `
			SELECT from_agent, actor_id, COALESCE((metadata->>'retracted')::boolean, FALSE)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, c.ID, msgID).Scan(&fromAgent, &actorID, &retracted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if err != nil {
			return err
		}
		if retracted {
			return nil
		}
		userID := pc.EffectiveUserID()
		self := fromAgent == "human" && actorID != nil && *actorID == userID
		owner := c.Kind == "group" && (c.Role == "owner" || c.Role == "admin")
		if !self && !owner {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the sender, group owner, or admin can retract this message", nil)
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_room_messages
			SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
				'retracted', true,
				'retracted_by', $4::text,
				'retracted_at', to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
				'retract_reason', $5::text
			), client_msg_id = NULL, updated_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
		`, pc.TenantID, c.ID, msgID, userID.String(), reason); err != nil {
			return err
		}
		detail := map[string]any{}
		if reason != "" {
			detail["reason"] = reason
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "message.retracted", "message", msgID.String(), detail)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.message", map[string]any{
			"conversation_id": convID.String(),
			"message_id":      msgID.String(),
			"retracted":       true,
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": msgID.String(), "retracted": true})
}

// normalizeEditedMessageBody trims and validates a replacement body for a message edit. It
// mirrors the send path limits: non-empty after trimming, at most 64000 bytes.
func normalizeEditedMessageBody(raw string) (string, error) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body is required", nil)
	}
	if len(body) > 64000 {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body too long", nil)
	}
	return body, nil
}

// editConversationMessage replaces the body of a message the caller originally sent. Only the
// human sender may edit; retracted messages are rejected (409), archived groups and readonly
// members are rejected (403). Editing keeps created_at, client_msg_id and the routing/mention
// metadata untouched (mentions are not re-parsed, so no notification or webhook is re-emitted),
// stamps metadata.edited_at/edit_count and broadcasts a lightweight SSE conversation.message
// event with edited=true. Re-sending the stored body is a no-op (200, edited=false).
func (r *Router) editConversationMessage(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	msgID, err := uuid.Parse(strings.TrimSpace(req.PathValue("messageID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil))
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := decodeRequiredJSONBody(req.Body, 256*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	body, nerr := normalizeEditedMessageBody(in.Body)
	if nerr != nil {
		domain.WriteError(w, pc.RequestID, nerr)
		return
	}
	var convID uuid.UUID
	var updated conversationMessage
	changed := false
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		convID = c.ID
		if c.Kind == "group" && c.Archived {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is archived", nil)
		}
		if c.Role == "readonly" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "readonly members cannot edit messages", nil)
		}
		var fromAgent, currentBody string
		var actorID *uuid.UUID
		var retracted bool
		var editCount int
		err = tx.QueryRow(req.Context(), `
			SELECT from_agent, actor_id, COALESCE((metadata->>'retracted')::boolean, FALSE), body,
			       COALESCE((metadata->>'edit_count')::int, 0)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, c.ID, msgID).Scan(&fromAgent, &actorID, &retracted, &currentBody, &editCount)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if err != nil {
			return err
		}
		userID := pc.EffectiveUserID()
		self := fromAgent == "human" && actorID != nil && *actorID == userID
		if !self {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the sender can edit this message", nil)
		}
		if retracted {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "retracted message cannot be edited", nil)
		}
		if currentBody != body {
			editedAt := time.Now().UTC().Format(time.RFC3339)
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET body = $4,
				    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
				        'edited', true,
				        'edited_at', $5::text,
				        'edit_count', $6::int
				    ),
				    updated_at = NOW()
				WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			`, pc.TenantID, c.ID, msgID, body, editedAt, editCount+1); err != nil {
				return err
			}
			changed = true
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "message.edited", "message", msgID.String(), map[string]any{"edit_count": editCount + 1})
		}
		updated, err = scanConversationMessage(tx.QueryRow(req.Context(), `
			SELECT `+conversationMessageCols+` FROM agent_room_messages WHERE id = $1 AND tenant_id = $2
		`, msgID, pc.TenantID))
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if changed && r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.message", map[string]any{
			"conversation_id": convID.String(),
			"message_id":      msgID.String(),
			"edited":          true,
			"edit_count":      updated.EditCount,
			"edited_at":       updated.EditedAt,
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":       updated,
		"id":         updated.ID,
		"at":         updated.At,
		"edited":     changed,
		"edited_at":  updated.EditedAt,
		"edit_count": updated.EditCount,
	})
}

// pinConversationMessage pins one message in a conversation (stored in conversation metadata).
// Group owner/admin may pin; in a DM any member may pin. The message must exist and not be retracted.
func (r *Router) pinConversationMessage(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	msgID, err := uuid.Parse(strings.TrimSpace(req.PathValue("messageID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil))
		return
	}
	var convID uuid.UUID
	pinnedAt := time.Now().UTC().Format(time.RFC3339)
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind == "group" && !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can pin messages", nil)
		}
		convID = c.ID
		var retracted bool
		err = tx.QueryRow(req.Context(), `
			SELECT COALESCE((metadata->>'retracted')::boolean, FALSE)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, c.ID, msgID).Scan(&retracted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if err != nil {
			return err
		}
		if retracted {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "retracted message cannot be pinned", nil)
		}
		_, err = tx.Exec(req.Context(), `
			UPDATE agent_conversations
			SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
				'pinned_message_id', $3::text,
				'pinned_by', $4::text,
				'pinned_at', $5::text
			), updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, c.ID, msgID.String(), pc.EffectiveUserID().String(), pinnedAt)
		if err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "message.pinned", "message", msgID.String(), nil)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
			"conversation_id":   convID.String(),
			"pinned_message_id": msgID.String(),
			"pinned_by":         pc.EffectiveUserID().String(),
			"pinned_at":         pinnedAt,
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"ok": true, "pinned_message_id": msgID.String(),
		"pinned_by": pc.EffectiveUserID().String(), "pinned_at": pinnedAt,
	})
}

// unpinConversationMessage clears the pinned message when it matches the current pin.
func (r *Router) unpinConversationMessage(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	msgID, err := uuid.Parse(strings.TrimSpace(req.PathValue("messageID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil))
		return
	}
	var convID uuid.UUID
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind == "group" && !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can unpin messages", nil)
		}
		convID = c.ID
		var current string
		err = tx.QueryRow(req.Context(), `
			SELECT COALESCE(metadata->>'pinned_message_id', '')
			FROM agent_conversations
			WHERE tenant_id = $1 AND id = $2
			FOR UPDATE
		`, pc.TenantID, c.ID).Scan(&current)
		if err != nil {
			return err
		}
		if current == "" || !strings.EqualFold(current, msgID.String()) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message is not pinned", nil)
		}
		_, err = tx.Exec(req.Context(), `
			UPDATE agent_conversations
			SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
				'pinned_message_id', '',
				'pinned_by', '',
				'pinned_at', ''
			), updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, c.ID)
		if err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "message.unpinned", "message", msgID.String(), nil)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
			"conversation_id":   convID.String(),
			"pinned_message_id": "",
			"pinned_by":         "",
			"pinned_at":         "",
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pinned_message_id": ""})
}

// conversationTaskKinds are the message kinds that participate in the claim → done → retry lifecycle.
var conversationTaskKinds = map[string]bool{"dispatch": true, "handoff": true, "question": true}

// parseConversationTaskLimit mirrors MCP conversation_task list: absent defaults to 50; an
// explicit value must be an integer in [1, 200] (same strict rule as list_events).
func parseConversationTaskLimit(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 50, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 200 {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 200", nil)
	}
	return n, nil
}

// parseConversationTaskBefore parses the optional keyset cursor of the task card list: a
// message_id from the same conversation (the previous page's next_cursor).
func parseConversationTaskBefore(raw string) (uuid.UUID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before must be a uuid", nil)
	}
	return id, nil
}

// listConversationTasks returns task cards (dispatch/handoff/question) in a conversation.
// Optional ?status=open|claimed|done filters by task state; ?for_agent restricts to cards
// addressed to or mentioning that agent (broadcast cards included, same semantics as MCP
// conversation_task for_agent); ?before=<message_id> pages older cards (keyset on
// (created_at, id)); ?limit= defaults to 50 (must be 1..200). Newest first; response echoes
// limit/has_more/next_cursor so clients can page without re-reading all tasks.
func (r *Router) listConversationTasks(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	status := strings.TrimSpace(q.Get("status"))
	if status != "" && status != "open" && status != "blocked" && status != "claimed" && status != "done" && status != "failed" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid status (open|blocked|claimed|done|failed)", nil))
		return
	}
	limit, limErr := parseConversationTaskLimit(q.Get("limit"))
	if limErr != nil {
		domain.WriteError(w, pc.RequestID, limErr)
		return
	}
	beforeID, berr := parseConversationTaskBefore(q.Get("before"))
	if berr != nil {
		domain.WriteError(w, pc.RequestID, berr)
		return
	}
	forAgent, forErr := parseConversationForAgent(q.Get("for_agent"))
	if forErr != nil {
		domain.WriteError(w, pc.RequestID, forErr)
		return
	}
	tasks := make([]conversationMessage, 0)
	hasMore := false
	nextCursor := ""
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		var beforeAt time.Time
		if beforeID != uuid.Nil {
			cerr := tx.QueryRow(req.Context(), `
				SELECT created_at FROM agent_room_messages
				WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			`, pc.TenantID, c.ID, beforeID).Scan(&beforeAt)
			if errors.Is(cerr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
			}
			if cerr != nil {
				return cerr
			}
		}
		where := "tenant_id = $1 AND conversation_id = $2 AND kind IN ('dispatch','handoff','question') AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE"
		args := []any{pc.TenantID, c.ID}
		if status != "" {
			where += fmt.Sprintf(" AND status = $%d", len(args)+1)
			args = append(args, status)
		}
		if forAgent != "" {
			n := fmt.Sprintf("$%d", len(args)+1)
			where += fmt.Sprintf(" AND ((COALESCE(to_agent,'')='' AND cardinality(to_agents)=0) OR LOWER(to_agent)=%[1]s OR EXISTS (SELECT 1 FROM unnest(to_agents) a WHERE LOWER(a)=%[1]s) OR EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm)=%[1]s))", n)
			args = append(args, forAgent)
		}
		if beforeID != uuid.Nil {
			where += fmt.Sprintf(" AND (created_at, id) < ($%d, $%d)", len(args)+1, len(args)+2)
			args = append(args, beforeAt, beforeID)
		}
		args = append(args, limit+1)
		rows, err := tx.Query(req.Context(), fmt.Sprintf(`
			SELECT %s FROM agent_room_messages
			WHERE %s ORDER BY created_at DESC, id DESC LIMIT $%d
		`, conversationMessageCols, where, len(args)), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			m, err := scanConversationMessage(rows)
			if err != nil {
				return err
			}
			tasks = append(tasks, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(tasks) > limit {
			hasMore = true
			tasks = tasks[:limit]
		}
		if len(tasks) > 0 {
			nextCursor = tasks[len(tasks)-1].ID.String()
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": tasks, "tasks": tasks, "limit": limit, "has_more": hasMore, "next_cursor": nextCursor,
		"status": status, "for_agent": forAgent,
	})
}

// conversationTaskAction implements POST .../messages/{messageID}/{claim|complete|retry}.
// Transitions are row-locked so concurrent claims cannot both succeed.
func (r *Router) conversationTaskAction(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext, action string) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	msgID, err := uuid.Parse(strings.TrimSpace(req.PathValue("messageID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil))
		return
	}
	var body conversationTaskActionBody
	if cerr := decodeOptionalJSONBody(req.Body, conversationTaskActionBodyMaxBytes, &body); cerr != nil {
		domain.WriteError(w, pc.RequestID, cerr)
		return
	}
	act, actErr := validateConversationTaskActionBody(action, body)
	if actErr != nil {
		domain.WriteError(w, pc.RequestID, actErr)
		return
	}
	extra := map[string]any{}
	var updated conversationMessage
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		var kind, status string
		var retracted, canceled bool
		err = tx.QueryRow(req.Context(), `
			SELECT kind, status, COALESCE((metadata->>'retracted')::boolean, FALSE), COALESCE((metadata->>'canceled')::boolean, FALSE)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, c.ID, msgID).Scan(&kind, &status, &retracted, &canceled)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if err != nil {
			return err
		}
		if retracted || !conversationTaskKinds[kind] {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message is not a task card", nil)
		}
		idempotentCancel := false
		switch action {
		case "update":
			if status == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
			}
		case "cancel":
			if status == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
			}
			if status == "failed" && canceled {
				idempotentCancel = true
			}
		case "claim":
			if status == "claimed" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already claimed", nil)
			}
			if status == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
			}
			if status == "blocked" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is blocked on dependencies or gates", nil)
			}
			if status == "failed" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task has failed; retry it before claiming", nil)
			}
		case "complete":
			if status == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
			}
			if status == "blocked" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is blocked on dependencies or gates", nil)
			}
		case "fail":
			if status != "claimed" && status != "failed" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is not claimed", nil)
			}
		case "retry":
			if status == "open" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already open", nil)
			}
			if status == "blocked" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is blocked on dependencies or gates", nil)
			}
		default:
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unsupported task action", nil)
		}
		displayName := ""
		if !idempotentCancel {
			_ = tx.QueryRow(req.Context(), `SELECT display_name FROM principals WHERE id = $1`, pc.EffectiveUserID()).Scan(&displayName)
		}
		if displayName == "" {
			displayName = pc.EffectiveUserID().String()
		}
		switch action {
		case "update":
			metaExpr := "COALESCE(metadata, '{}'::jsonb)"
			args := []any{pc.TenantID, msgID}
			builds := make([]string, 0, 2)
			if act.HasPriority {
				args = append(args, act.Priority)
				builds = append(builds, fmt.Sprintf("'priority', $%d::int", len(args)))
				extra["priority"] = act.Priority
			}
			if act.HasDueAt && act.DueAt != "" {
				args = append(args, act.DueAt)
				builds = append(builds, fmt.Sprintf("'due_at', $%d::text", len(args)))
				extra["due_at"] = act.DueAt
			}
			if act.HasDueAt && act.DueAt == "" {
				metaExpr = "(" + metaExpr + " - 'due_at')"
				extra["due_at"] = ""
			}
			if len(builds) > 0 {
				metaExpr = "COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(" + strings.Join(builds, ", ") + ")"
			}
			_, err = tx.Exec(req.Context(), `UPDATE agent_room_messages SET updated_at = NOW(), metadata = `+metaExpr+` WHERE tenant_id = $1 AND id = $2`, args...)
		case "cancel":
			if idempotentCancel {
				extra["canceled"] = true
				extra["idempotent"] = true
				break
			}
			if _, cerr := tx.Exec(req.Context(), `
				UPDATE agent_task_dispatches
				SET status = 'released', outcome = 'canceled', finished_at = NOW()
				WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'
			`, pc.TenantID, msgID); cerr != nil {
				return cerr
			}
			if _, cerr := tx.Exec(req.Context(), `
				UPDATE agent_task_gates
				SET status = 'resolved', resolution = 'canceled', resolved_by = $3, resolved_at = NOW()
				WHERE tenant_id = $1 AND task_id = $2 AND status = 'open'
			`, pc.TenantID, msgID, pc.EffectiveUserID()); cerr != nil {
				return cerr
			}
			_, err = tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET status = 'failed', updated_at = NOW(), claimed_by_node = '', claimed_at = NULL,
				    metadata = ((COALESCE(metadata, '{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'dispatch_id' - 'lease_seconds' - 'lease_expires_at' - 'retry_after_epoch' - 'retry_backoff_seconds')
				      || jsonb_build_object('canceled', true, 'canceled_by_human', $2::text, 'canceled_at', NOW()::text, 'last_error', 'canceled'))
				WHERE tenant_id = $1 AND id = $3
			`, pc.TenantID, pc.EffectiveUserID().String(), msgID)
			extra["canceled"] = true
			extra["outcome"] = "canceled"
		case "claim":
			if _, derr := tx.Exec(req.Context(), `
				UPDATE agent_task_dispatches
				SET status = 'released', outcome = 'superseded', finished_at = NOW()
				WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'
			`, pc.TenantID, msgID); derr != nil {
				return derr
			}
			var dispatchID uuid.UUID
			var attemptNo int
			var leaseExpires time.Time
			if derr := tx.QueryRow(req.Context(), `
				INSERT INTO agent_task_dispatches (tenant_id, task_id, conversation_id, attempt_no, mode, agent, node_id, lease_seconds, lease_expires_at)
				SELECT $1, $2, $3,
				       COALESCE((SELECT MAX(attempt_no) FROM agent_task_dispatches WHERE tenant_id = $1 AND task_id = $2), 0) + 1,
				       'claim', $4, '', $5, NOW() + make_interval(secs => $5::int)
				RETURNING id, attempt_no, lease_expires_at
			`, pc.TenantID, msgID, c.ID, pc.EffectiveUserID().String(), act.LeaseSeconds).Scan(&dispatchID, &attemptNo, &leaseExpires); derr != nil {
				return derr
			}
			_, err = tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET status = 'claimed', updated_at = NOW(), claimed_by_node = '',
				    metadata = ((COALESCE(metadata, '{}'::jsonb) - 'completed_by_human' - 'completed_by_name' - 'completed_at' - 'last_error' - 'retry_after_epoch' - 'retry_backoff_seconds')
				      || jsonb_build_object(
				        'claimed_by_human', $2::text, 'claimed_by_name', $3::text, 'claimed_at', NOW()::text,
				        'dispatch_id', $5::text, 'lease_seconds', $6::int, 'lease_expires_at', (NOW() + make_interval(secs => $6::int))::text))
				WHERE tenant_id = $1 AND id = $4
			`, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, dispatchID.String(), act.LeaseSeconds)
			extra["dispatch_id"] = dispatchID.String()
			extra["attempt_no"] = attemptNo
			extra["lease_seconds"] = act.LeaseSeconds
			extra["lease_expires_at"] = leaseExpires.UTC().Format(time.RFC3339)
			if act.LeaseOverride {
				extra["lease_overridden"] = true
			}
		case "complete":
			if act.HasDispatchID {
				var activeID uuid.UUID
				aerr := tx.QueryRow(req.Context(), `
					SELECT id FROM agent_task_dispatches
					WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'
				`, pc.TenantID, msgID).Scan(&activeID)
				if errors.Is(aerr, pgx.ErrNoRows) {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "no active dispatch for this task", nil)
				}
				if aerr != nil {
					return aerr
				}
				if activeID != act.DispatchID {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "dispatch is stale: active dispatch is "+activeID.String(), map[string]any{"active_dispatch_id": activeID.String()})
				}
			}
			finalOutcome := act.Outcome
			if finalOutcome == "" {
				finalOutcome = "succeeded"
			}
			if _, ferr := tx.Exec(req.Context(), `
				UPDATE agent_task_dispatches
				SET status = 'succeeded', outcome = $3, finished_at = NOW()
				WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'
			`, pc.TenantID, msgID, finalOutcome); ferr != nil {
				return ferr
			}
			extra["outcome"] = finalOutcome
			_, err = tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET status = 'done', updated_at = NOW(),
				    metadata = (COALESCE(metadata, '{}'::jsonb) - 'retry_at' - 'retry_after_epoch' - 'retry_backoff_seconds') || jsonb_build_object(
				      'completed_by_human', $2::text, 'completed_by_name', $3::text, 'completed_at', NOW()::text)
				WHERE tenant_id = $1 AND id = $4
			`, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID)
			if err == nil {
				var unlocked int
				if err = tx.QueryRow(req.Context(), `
					WITH unlocked AS (
						UPDATE agent_room_messages d
						SET status = 'open', updated_at = NOW()
						WHERE d.tenant_id = $1 AND d.status = 'blocked'
						  AND d.kind IN ('dispatch', 'handoff', 'question')
						  AND d.depends_on @> ARRAY[$2]::uuid[]
						  AND NOT EXISTS (
						      SELECT 1 FROM unnest(d.depends_on) AS dep(id)
						      LEFT JOIN agent_room_messages t ON t.id = dep.id AND t.tenant_id = $1
						      WHERE t.id IS NULL OR t.status <> 'done'
						  )
						  AND NOT EXISTS (SELECT 1 FROM agent_task_gates g WHERE g.task_id = d.id AND g.status = 'open')
						RETURNING d.id
					)
					SELECT COUNT(*) FROM unlocked
				`, pc.TenantID, msgID).Scan(&unlocked); err != nil {
					return err
				}
				extra["unlocked"] = unlocked
			}
			if err == nil && (act.Handoff != nil || act.Usage != nil) {
				if err = attachRESTTaskBundleTx(req.Context(), tx, pc.TenantID, c.ID, msgID, act.Handoff, act.Usage); err == nil {
					if act.Handoff != nil {
						extra["handoff"] = act.Handoff
					}
					if act.Usage != nil {
						extra["usage"] = act.Usage
					}
				}
			}
		case "fail":
			finalOutcome := act.Outcome
			if finalOutcome == "" {
				finalOutcome = "failed"
			}
			if _, ferr := tx.Exec(req.Context(), `
				UPDATE agent_task_dispatches
				SET status = 'failed', outcome = $3, finished_at = NOW()
				WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'
			`, pc.TenantID, msgID, finalOutcome); ferr != nil {
				return ferr
			}
			_, err = tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET status = 'failed', updated_at = NOW(),
				    metadata = ((COALESCE(metadata, '{}'::jsonb) - 'retry_after_epoch' - 'retry_backoff_seconds') || jsonb_build_object(
				      'failed_by_human', $2::text, 'failed_by_name', $3::text, 'failed_at', NOW()::text, 'last_error', $5::text))
				WHERE tenant_id = $1 AND id = $4
			`, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, finalOutcome)
			extra["outcome"] = finalOutcome
			if err == nil && act.Usage != nil {
				if err = attachRESTTaskBundleTx(req.Context(), tx, pc.TenantID, c.ID, msgID, nil, act.Usage); err == nil {
					extra["usage"] = act.Usage
				}
			}
		case "retry":
			if _, rerr := tx.Exec(req.Context(), `
				UPDATE agent_task_dispatches
				SET status = 'released', outcome = 'retried', finished_at = NOW()
				WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'
			`, pc.TenantID, msgID); rerr != nil {
				return rerr
			}
			_, err = tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET status = 'open', updated_at = NOW(), claimed_by_node = '', claimed_at = NULL,
				    metadata = ((COALESCE(metadata, '{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at'
				      - 'completed_by_human' - 'completed_by_name' - 'completed_at' - 'dispatch_id' - 'lease_seconds' - 'lease_expires_at' - 'last_error'
				      - 'retry_after_epoch' - 'retry_backoff_seconds')
				      || jsonb_build_object('retry_count', COALESCE((metadata->>'retry_count')::int, 0) + 1, 'retried_at', NOW()::text))
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, msgID)
			if err == nil {
				_, err = tx.Exec(req.Context(), `
					UPDATE agent_room_messages m
					SET status = CASE WHEN
					        EXISTS (
					            SELECT 1 FROM unnest(m.depends_on) AS dep(id)
					            LEFT JOIN agent_room_messages t ON t.id = dep.id AND t.tenant_id = $1
					            WHERE t.id IS NULL OR t.status <> 'done'
					        )
					        OR EXISTS (SELECT 1 FROM agent_task_gates g WHERE g.task_id = m.id AND g.status = 'open')
					    THEN 'blocked' ELSE 'open' END
					WHERE m.tenant_id = $1 AND m.id = $2 AND m.status IN ('open', 'blocked')
				`, pc.TenantID, msgID)
			}
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, c.ID, pc.TenantID); err != nil {
			return err
		}
		updated, err = scanConversationMessage(tx.QueryRow(req.Context(), `
			SELECT `+conversationMessageCols+` FROM agent_room_messages WHERE id = $1 AND tenant_id = $2
		`, msgID, pc.TenantID))
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, updated.ConversationID, "conversation.task", map[string]any{
			"conversation_id": updated.ConversationID.String(),
			"room":            updated.Room,
			"message_id":      updated.ID.String(),
			"kind":            updated.Kind,
			"status":          updated.Status,
			"action":          action,
			"at":              updated.At,
		})
	}
	resp := map[string]any{"data": updated, "status": updated.Status}
	for k, v := range extra {
		resp[k] = v
	}
	domain.WriteJSON(w, http.StatusOK, resp)
}

func (r *Router) claimConversationTask(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.conversationTaskAction(w, req, pc, "claim")
}

func (r *Router) completeConversationTask(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.conversationTaskAction(w, req, pc, "complete")
}

func (r *Router) failConversationTask(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.conversationTaskAction(w, req, pc, "fail")
}

func (r *Router) retryConversationTask(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.conversationTaskAction(w, req, pc, "retry")
}

func (r *Router) updateConversationTask(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.conversationTaskAction(w, req, pc, "update")
}

func (r *Router) cancelConversationTask(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.conversationTaskAction(w, req, pc, "cancel")
}

// attachRESTTaskBundleTx mirrors mcp.attachTaskBundleTx for the REST task action handlers.
func attachRESTTaskBundleTx(ctx context.Context, tx pgx.Tx, tenantID, convID, msgID uuid.UUID, handoff, usage map[string]any) error {
	bundle := map[string]any{}
	now := time.Now().UTC().Format(time.RFC3339)
	if handoff != nil {
		bundle["handoff"] = handoff
		bundle["handoff_at"] = now
	}
	if usage != nil {
		bundle["usage"] = usage
		bundle["usage_reported_at"] = now
	}
	if len(bundle) == 0 {
		return nil
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE agent_room_messages
		SET updated_at = NOW(), metadata = COALESCE(metadata, '{}'::jsonb) || $4::jsonb
		WHERE tenant_id = $1 AND id = $2 AND conversation_id = $3`, tenantID, msgID, convID, string(raw))
	return err
}

// batchClaimConversationTasks implements POST /api/v1/conversations/{id}/tasks/claim.
// Body: {"message_ids": [uuid...] (optional, 1..50 explicit open tasks), "limit": N
// (optional, 1..50, default 1 when auto-draining), "for_agent": handle (optional, filters
// broadcast/addressed open tasks and is recorded as the dispatch assignee),
// "lease_seconds": 30..86400 (default 900)}. Without message_ids it drains the oldest open
// tasks with FOR UPDATE SKIP LOCKED so parallel workers never double-claim.
func (r *Router) batchClaimConversationTasks(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	in, decodeErr := decodeConversationTasksClaimBody(req.Body)
	if decodeErr != nil {
		domain.WriteError(w, pc.RequestID, decodeErr)
		return
	}
	explicitIDs, idsErr := mcp.ParseTaskMessageIDs(in.MessageIDs)
	if idsErr != nil {
		domain.WriteError(w, pc.RequestID, idsErr)
		return
	}
	forAgent, forErr := parseConversationForAgent(in.ForAgent)
	if forErr != nil {
		domain.WriteError(w, pc.RequestID, forErr)
		return
	}
	limit := 1
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > 50 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 50", nil))
			return
		}
		limit = *in.Limit
	}
	leaseSec, leaseErr := mcp.TaskLeaseSeconds(in.LeaseSeconds)
	if leaseErr != nil {
		domain.WriteError(w, pc.RequestID, leaseErr)
		return
	}
	waitSec := 0
	if in.WaitSeconds != nil {
		if *in.WaitSeconds < 0 || *in.WaitSeconds > 25 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "wait_seconds must be between 0 and 25", nil))
			return
		}
		if len(explicitIDs) > 0 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "wait_seconds is only supported for batch claim without message_id or message_ids", nil))
			return
		}
		waitSec = *in.WaitSeconds
	}
	var convID uuid.UUID
	var convRoom string
	claimed := make([]map[string]any, 0)
	var reclaimed int
	waitStart := time.Now()
	waitDeadline := waitStart.Add(time.Duration(waitSec) * time.Second)
	var err error
	for {
		claimed = make([]map[string]any, 0)
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
			if err != nil {
				return err
			}
			convID, convRoom = c.ID, c.Room
			if reclaimed, err = mcp.ReclaimStaleTasksTx(req.Context(), tx, pc.TenantID); err != nil {
				return err
			}
			displayName := ""
			_ = tx.QueryRow(req.Context(), `SELECT display_name FROM principals WHERE id = $1`, pc.EffectiveUserID()).Scan(&displayName)
			if displayName == "" {
				displayName = pc.EffectiveUserID().String()
			}
			claimed, err = mcp.ClaimNextOpenTasksTx(req.Context(), tx, pc.TenantID, c.ID, forAgent, limit, pc.EffectiveUserID(), displayName, leaseSec, explicitIDs)
			if err != nil {
				return err
			}
			if len(claimed) > 0 {
				if _, uerr := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, c.ID, pc.TenantID); uerr != nil {
					return uerr
				}
			}
			return nil
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if len(claimed) > 0 || waitSec == 0 {
			break
		}
		if !time.Now().Before(waitDeadline) {
			break
		}
		select {
		case <-req.Context().Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
	timedOut := waitSec > 0 && len(claimed) == 0 && !time.Now().Before(waitDeadline)
	for _, it := range claimed {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.task", map[string]any{
			"conversation_id": convID.String(),
			"room":            convRoom,
			"message_id":      it["message_id"],
			"status":          "claimed",
			"action":          "claim",
			"at":              time.Now().UTC().Format(time.RFC3339),
		})
	}
	resp := map[string]any{
		"data": claimed, "tasks": claimed, "claimed": len(claimed),
		"lease_seconds": leaseSec, "reclaimed": reclaimed,
		"waited_seconds": math.Round(time.Since(waitStart).Seconds()*1000) / 1000,
	}
	if timedOut {
		resp["timed_out"] = true
	}
	domain.WriteJSON(w, http.StatusOK, resp)
}

// conversationTaskStats implements GET /api/v1/conversations/{id}/tasks/stats: scheduling
// KPIs (queue depth by status, backlog, oldest open age, dispatch latency avg/p50/p95,
// throughput last hour, lease reclaims, expiring leases, gate counters).
func (r *Router) conversationTaskStats(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var out map[string]any
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if _, err := mcp.ReclaimStaleTasksTx(req.Context(), tx, pc.TenantID); err != nil {
			return err
		}
		stats, err := mcp.TaskStatsTx(req.Context(), tx, pc.TenantID, c.ID)
		if err != nil {
			return err
		}
		stats["room"] = c.Room
		out = stats
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, out)
}

// conversationTaskDispatches implements GET /api/v1/conversations/{id}/tasks/{messageID}/dispatches:
// the dispatch attempt history of one task card, newest first (limit 1..200 default 50).
func (r *Router) conversationTaskDispatches(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	msgID, err := uuid.Parse(strings.TrimSpace(req.PathValue("messageID")))
	if err != nil || msgID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil))
		return
	}
	limit, limErr := parseConversationTaskLimit(req.URL.Query().Get("limit"))
	if limErr != nil {
		domain.WriteError(w, pc.RequestID, limErr)
		return
	}
	items := make([]map[string]any, 0)
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		var kind string
		serr := tx.QueryRow(req.Context(), `
			SELECT kind FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
		`, pc.TenantID, c.ID, msgID).Scan(&kind)
		if errors.Is(serr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if serr != nil {
			return serr
		}
		if !conversationTaskKinds[kind] {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message is not a task card", nil)
		}
		if _, err := mcp.ReclaimStaleTasksTx(req.Context(), tx, pc.TenantID); err != nil {
			return err
		}
		items, err = mcp.ListTaskDispatchesTx(req.Context(), tx, pc.TenantID, c.ID, msgID, limit)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": items, "dispatches": items, "task_id": msgID.String(), "total": len(items), "limit": limit,
	})
}

func (r *Router) conversationMarkRead(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in struct {
		MessageID string `json:"message_id"`
	}
	if err := decodeOptionalJSONBody(req.Body, optionalJSONBodyDefaultBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	reader := roomUserReaderKey(pc)
	var readAt time.Time
	var readID uuid.UUID
	var room string
	var convID uuid.UUID
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		room = c.Room
		convID = c.ID
		if mid := strings.TrimSpace(in.MessageID); mid != "" {
			parsed, perr := uuid.Parse(mid)
			if perr != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message_id", nil)
			}
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, c.ID, parsed).Scan(&readAt, &readID); err != nil {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found in conversation", nil)
			}
		} else {
			if err := tx.QueryRow(req.Context(), `
				SELECT created_at, id FROM agent_room_messages
				WHERE tenant_id=$1 AND conversation_id=$2
				  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
				ORDER BY created_at DESC, id DESC LIMIT 1
			`, pc.TenantID, c.ID).Scan(&readAt, &readID); err != nil {
				if err == pgx.ErrNoRows {
					return nil
				}
				return err
			}
		}
		_, err = tx.Exec(req.Context(), `
			INSERT INTO agent_room_read_state (tenant_id, room, reader, last_read_at, last_read_id)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, room, reader) DO UPDATE
			SET last_read_at = EXCLUDED.last_read_at, last_read_id = EXCLUDED.last_read_id, updated_at = NOW()
			WHERE EXCLUDED.last_read_at >= agent_room_read_state.last_read_at
		`, pc.TenantID, room, reader, readAt, readID)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	res := map[string]any{"ok": true, "room": room, "reader": reader, "unread": 0}
	if readID != uuid.Nil {
		res["last_read_at"] = readAt.UTC().Format(time.RFC3339)
		res["last_read_id"] = readID.String()
	}
	// Announce the advanced cursor to the reader's own SSE connections only (multi-device unread sync).
	if r.svc.SSE != nil {
		if recipients := selfRecipients(pc); recipients != nil {
			if payload := conversationReadPayload(convID, room, reader, readID, readAt, 0, "rest"); payload != nil {
				r.svc.SSE.BroadcastScoped(pc.TenantID, "conversation.read", payload, recipients)
			}
		}
	}
	domain.WriteJSON(w, http.StatusOK, res)
}

// parseConversationMarkUnreadFrom parses the optional ?from=<message_id> query of
// DELETE /api/v1/conversations/{id}/read: empty disables the target (full reset), a valid
// non-nil UUID keeps messages from that message onward unread, anything else is 400.
func parseConversationMarkUnreadFrom(raw string) (uuid.UUID, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message_id", nil)
	}
	return id, nil
}

// conversationMarkUnread handles DELETE /api/v1/conversations/{id}/read: it resets the calling
// user's read cursor on this conversation so the messages become unread again. Without ?from it
// clears the cursor entirely (every visible message counts as unread); with ?from=<message_id>
// it moves the cursor to the message just before that one, so that message and newer are unread.
// The response echoes the resulting cursor (when one remains) and the new unread count, and the
// reader's own SSE connections receive conversation.read with reset=true for multi-device sync.
func (r *Router) conversationMarkUnread(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	fromID, ferr := parseConversationMarkUnreadFrom(req.URL.Query().Get("from"))
	if ferr != nil {
		domain.WriteError(w, pc.RequestID, ferr)
		return
	}
	reader := roomUserReaderKey(pc)
	var (
		room   string
		convID uuid.UUID
		readAt time.Time
		readID uuid.UUID
		unread int
	)
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		room = c.Room
		convID = c.ID
		if fromID != uuid.Nil {
			var targetAt time.Time
			var targetID uuid.UUID
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, c.ID, fromID).Scan(&targetAt, &targetID); err != nil {
				if err == pgx.ErrNoRows {
					return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found in conversation", nil)
				}
				return err
			}
			if err := tx.QueryRow(req.Context(), `
				SELECT created_at, id FROM agent_room_messages
				WHERE tenant_id=$1 AND conversation_id=$2 AND (created_at, id) < ($3, $4)
				ORDER BY created_at DESC, id DESC LIMIT 1
			`, pc.TenantID, c.ID, targetAt, targetID).Scan(&readAt, &readID); err != nil && err != pgx.ErrNoRows {
				return err
			}
		}
		if readID == uuid.Nil {
			if _, err := tx.Exec(req.Context(), `DELETE FROM agent_room_read_state WHERE tenant_id=$1 AND room=$2 AND reader=$3`, pc.TenantID, room, reader); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(req.Context(), `
				INSERT INTO agent_room_read_state (tenant_id, room, reader, last_read_at, last_read_id)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (tenant_id, room, reader) DO UPDATE
				SET last_read_at = EXCLUDED.last_read_at, last_read_id = EXCLUDED.last_read_id, updated_at = NOW()
			`, pc.TenantID, room, reader, readAt, readID); err != nil {
				return err
			}
		}
		return tx.QueryRow(req.Context(), `
			SELECT COUNT(*) FROM agent_room_messages msg
			LEFT JOIN agent_room_read_state rs
			  ON rs.tenant_id = msg.tenant_id AND rs.room = $2 AND rs.reader = $3
			WHERE msg.tenant_id = $1 AND msg.conversation_id = $4
			  AND COALESCE((msg.metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((msg.metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND (rs.last_read_at IS NULL OR (msg.created_at, msg.id) > (rs.last_read_at, rs.last_read_id))
		`, pc.TenantID, room, reader, convID).Scan(&unread)
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	res := map[string]any{"ok": true, "room": room, "reader": reader, "reset": true, "unread": unread}
	payload := map[string]any{
		"conversation_id": convID.String(), "room": room, "reader": reader,
		"last_read_id": "", "last_read_at": "", "unread": unread, "source": "rest", "reset": true,
	}
	if readID != uuid.Nil {
		readAtText := readAt.UTC().Format(time.RFC3339)
		res["last_read_at"] = readAtText
		res["last_read_id"] = readID.String()
		payload["last_read_at"] = readAtText
		payload["last_read_id"] = readID.String()
	}
	// Announce the reset cursor to the reader's own SSE connections only (multi-device unread sync).
	if r.svc.SSE != nil {
		if recipients := selfRecipients(pc); recipients != nil {
			r.svc.SSE.BroadcastScoped(pc.TenantID, "conversation.read", payload, recipients)
		}
	}
	domain.WriteJSON(w, http.StatusOK, res)
}

type conversationMembersRequest struct {
	Members    []conversationMemberInput `json:"members"`
	MemberType string                    `json:"member_type"`
	MemberID   string                    `json:"member_id"`
	ID         string                    `json:"id"`
}

func (r *Router) addConversationMembers(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in conversationMembersRequest
	if err := decodeRequiredJSONBody(req.Body, 32*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if len(in.Members) == 0 && strings.TrimSpace(in.MemberID) != "" {
		typ := strings.ToLower(strings.TrimSpace(in.MemberType))
		if typ == "" {
			typ = "agent"
		}
		if typ != "human" && typ != "agent" {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member_type must be human or agent", nil))
			return
		}
		in.Members = append(in.Members, conversationMemberInput{ID: in.MemberID, Type: typ})
	}
	if len(in.Members) == 0 && strings.TrimSpace(in.ID) != "" {
		in.Members = append(in.Members, conversationMemberInput{ID: in.ID, Type: "agent"})
	}
	clean := make([]conversationMemberInput, 0, len(in.Members))
	for _, m := range in.Members {
		typ := strings.ToLower(strings.TrimSpace(m.Type))
		if typ != "human" && typ != "agent" {
			domain.WriteError(w, pc.RequestID, invalidConversationMemberError(m.ID))
			return
		}
		id, ok := normalizeMemberID(typ+":", m.ID)
		if !ok {
			domain.WriteError(w, pc.RequestID, invalidConversationMemberError(m.ID))
			return
		}
		clean = append(clean, conversationMemberInput{ID: id, Type: typ})
	}
	if len(clean) == 0 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "no valid members", nil))
		return
	}
	var convID uuid.UUID
	var convRoom string
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind == "group" && !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can add members", nil)
		}
		convID = c.ID
		convRoom = c.Room
		if err := requireActiveHumanMembers(req.Context(), tx, clean); err != nil {
			return err
		}
		for _, m := range clean {
			if _, err := tx.Exec(req.Context(), `
				INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
				VALUES ($1, $2, $3, $4, 'member')
				ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET left_at = NULL, role = 'member', muted = FALSE, muted_until = NULL
			`, pc.TenantID, c.ID, m.Type, m.ID); err != nil {
				return err
			}
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "member.added", m.Type, m.ID, nil)
		}
		_, err = tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, c.ID, pc.TenantID)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	membersPayload := make([]map[string]any, 0, len(clean))
	for _, m := range clean {
		membersPayload = append(membersPayload, map[string]any{"member_type": m.Type, "member_id": m.ID, "role": "member"})
	}
	r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.member", conversationMemberPayload(convID, convRoom, "added", membersPayload, pc.EffectiveUserID()))
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
			"conversation_id": convID.String(),
			"added_members":   membersPayload,
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "added": len(clean)})
}

func (r *Router) removeConversationMember(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	typ := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("type")))
	if typ != "human" {
		typ = "agent"
	}
	memberID, ok := normalizeMemberID(typ+":", req.PathValue("memberID"))
	if !ok {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
		return
	}
	if typ == "human" && strings.EqualFold(memberID, pc.EffectiveUserID().String()) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot remove yourself", nil))
		return
	}
	var convID uuid.UUID
	var convRoom string
	var recipients map[uuid.UUID]struct{}
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		convID = c.ID
		convRoom = c.Room
		// Resolve recipients before the row is closed so the removed member receives the event too.
		if recipients, err = conversationEventRecipientsTx(req.Context(), tx, pc.TenantID, c.ID); err != nil {
			return err
		}
		if c.Kind == "group" {
			if !c.canManageGroup() {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can remove members", nil)
			}
			var targetRole string
			terr := tx.QueryRow(req.Context(), `
				SELECT COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
				WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = $3 AND LOWER(member_id) = LOWER($4) AND left_at IS NULL
			`, pc.TenantID, c.ID, typ, memberID).Scan(&targetRole)
			if errors.Is(terr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
			}
			if terr != nil {
				return terr
			}
			if targetRole == "owner" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group owner cannot be removed", nil)
			}
			if c.Role == "admin" && targetRole == "admin" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "admins cannot remove other admins", nil)
			}
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET left_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = $3 AND LOWER(member_id) = LOWER($4) AND left_at IS NULL
		`, pc.TenantID, c.ID, typ, memberID); err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "member.removed", typ, memberID, nil)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	removedMember := map[string]any{"member_type": typ, "member_id": memberID}
	r.broadcastConversationEventToRecipients(req.Context(), pc.TenantID, convID, "conversation.member", conversationMemberPayload(convID, convRoom, "removed", []map[string]any{removedMember}, pc.EffectiveUserID()), recipients)
	r.broadcastConversationEventToRecipients(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"removed_member":  removedMember,
	}, recipients)
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": memberID})
}

// changeConversationMemberRole updates a human group member's role. The group
// owner may promote/demote admins and members; admins may only toggle
// member/readonly. Ownership transfer is intentionally not supported yet.
func (r *Router) changeConversationMemberRole(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	memberType := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("type")))
	if memberType == "" {
		memberType = "human"
	}
	if memberType != "human" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "only human member roles can be changed", nil))
		return
	}
	memberID, ok := normalizeMemberID("human:", req.PathValue("memberID"))
	if !ok {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
		return
	}
	var in struct {
		Role       *string `json:"role"`
		Muted      *bool   `json:"muted"`
		MutedUntil *string `json:"muted_until"`
	}
	if err := decodeRequiredJSONBody(req.Body, 4*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if in.Role == nil && in.Muted == nil && in.MutedUntil == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role, muted, or muted_until is required", nil))
		return
	}
	role := ""
	if in.Role != nil {
		role = strings.ToLower(strings.TrimSpace(*in.Role))
		if !validConversationRole(role) {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role must be owner, admin, member, or readonly", nil))
			return
		}
		if role == "owner" {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "ownership transfer is not supported yet", nil))
			return
		}
	}
	muteChange := in.Muted != nil || in.MutedUntil != nil
	muted := false
	if in.Muted != nil {
		muted = *in.Muted
	}
	var until *time.Time
	if in.MutedUntil != nil && strings.TrimSpace(*in.MutedUntil) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*in.MutedUntil))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_until must be RFC3339", nil))
			return
		}
		if !t.After(time.Now()) {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_until must be in the future", nil))
			return
		}
		muted = true
		until = &t
	}
	if muteChange && strings.EqualFold(memberID, pc.EffectiveUserID().String()) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot mute yourself", nil))
		return
	}
	if in.Role != nil && strings.EqualFold(memberID, pc.EffectiveUserID().String()) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot change your own role", nil))
		return
	}
	var convID uuid.UUID
	var newRole string
	var newMuted bool
	var newUntil *time.Time
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "roles and mute are only supported in group conversations", nil)
		}
		if !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can change roles", nil)
		}
		convID = c.ID
		var current string
		var curMuted bool
		var curUntil *time.Time
		err = tx.QueryRow(req.Context(), `
			SELECT COALESCE(NULLIF(role, ''), 'member'), muted, muted_until FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, c.ID, memberID).Scan(&current, &curMuted, &curUntil)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		if err != nil {
			return err
		}
		if current == "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "the group owner cannot be changed", nil)
		}
		if c.Role == "admin" && current == "admin" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can manage admins", nil)
		}
		newRole = current
		if in.Role != nil {
			if c.Role == "admin" && role == "admin" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can manage admin roles", nil)
			}
			newRole = role
		}
		newMuted, newUntil = curMuted, curUntil
		if muteChange {
			newMuted, newUntil = muted, until
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET role = $4, muted = $5, muted_until = $6
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, c.ID, memberID, newRole, newMuted, newUntil); err != nil {
			return err
		}
		if in.Role != nil && newRole != current {
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "member.role_changed", "human", memberID, map[string]any{"from": current, "to": newRole})
		}
		if muteChange {
			action := "member.unmuted"
			detail := map[string]any{}
			if newMuted {
				action = "member.muted"
				if newUntil != nil {
					detail["muted_until"] = newUntil.UTC().Format(time.RFC3339)
				}
			}
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, action, "human", memberID, detail)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	memberPayload := map[string]any{"member_type": "human", "member_id": memberID, "role": newRole, "muted": newMuted}
	if newUntil != nil {
		memberPayload["muted_until"] = newUntil.UTC().Format(time.RFC3339)
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
			"conversation_id": convID.String(),
			"member":          memberPayload,
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"member": memberPayload,
	})
}

func (r *Router) renameConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvRename) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	var in struct {
		Title           *string `json:"title"`
		AutoDigest      *bool   `json:"auto_digest"`
		Announcement    *string `json:"announcement"`
		Description     *string `json:"description"`
		AvatarURL       *string `json:"avatar_url"`
		Model           *string `json:"model"`
		OrganizationID  *string `json:"organization_id"`
		MutedAll        *bool   `json:"muted_all"`
		MutedAllUntil   *string `json:"muted_all_until"`
		SlowModeSeconds *int    `json:"slow_mode_seconds"`
		Archived        *bool   `json:"archived"`
	}
	if err := decodeRequiredJSONBody(req.Body, 16*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if in.Title == nil && in.AutoDigest == nil && in.Announcement == nil && in.Description == nil && in.AvatarURL == nil && in.Model == nil && in.OrganizationID == nil && in.MutedAll == nil && in.MutedAllUntil == nil && in.SlowModeSeconds == nil && in.Archived == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title, auto_digest, announcement, description, avatar_url, model, organization_id, muted_all, slow_mode_seconds, or archived is required", nil))
		return
	}
	if in.SlowModeSeconds != nil && (*in.SlowModeSeconds < 0 || *in.SlowModeSeconds > 300) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slow_mode_seconds must be between 0 and 300", nil))
		return
	}
	var parsedUntil *time.Time
	if in.MutedAllUntil != nil {
		if v := strings.TrimSpace(*in.MutedAllUntil); v != "" {
			t, perr := time.Parse(time.RFC3339, v)
			if perr != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_all_until must be RFC3339", nil))
				return
			}
			if !t.After(time.Now()) {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_all_until must be in the future", nil))
				return
			}
			parsedUntil = &t
		}
	}
	muteSet := in.MutedAll != nil || in.MutedAllUntil != nil
	groupMuted := false
	groupMutedUntil := ""
	if muteSet {
		if in.MutedAll != nil {
			groupMuted = *in.MutedAll
		} else {
			groupMuted = true
		}
		if groupMuted && parsedUntil != nil {
			groupMutedUntil = parsedUntil.UTC().Format(time.RFC3339)
		}
	}
	var title string
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
		if title == "" {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title is required", nil))
			return
		}
		if utf8.RuneCountInString(title) > 80 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title too long", nil))
			return
		}
	}
	var announcement string
	if in.Announcement != nil {
		announcement = strings.TrimSpace(*in.Announcement)
		if utf8.RuneCountInString(announcement) > 1000 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "announcement too long", nil))
			return
		}
	}
	var description string
	if in.Description != nil {
		description = strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(description) > 500 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "description too long", nil))
			return
		}
	}
	var avatarURL string
	if in.AvatarURL != nil {
		avatarURL = strings.TrimSpace(*in.AvatarURL)
		if utf8.RuneCountInString(avatarURL) > 500 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "avatar_url too long", nil))
			return
		}
		if avatarURL != "" {
			u, perr := url.Parse(avatarURL)
			if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "avatar_url must be an http(s) URL", nil))
				return
			}
		}
	}
	var convModel string
	if in.Model != nil {
		convModel = strings.TrimSpace(*in.Model)
		if utf8.RuneCountInString(convModel) > 64 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "model must be at most 64 characters", nil))
			return
		}
		for _, r := range convModel {
			if r < 0x21 || r > 0x7e {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "model must be printable ASCII without spaces", nil))
				return
			}
		}
	}
	var orgTag string
	if in.OrganizationID != nil {
		var ok bool
		orgTag, ok = normalizeOrgIDTag(*in.OrganizationID)
		if !ok {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid organization_id", nil))
			return
		}
	}
	var convID uuid.UUID
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind == "group" && !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can edit group settings", nil)
		}
		if muteSet && c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_all is only supported for group conversations", nil)
		}
		if in.SlowModeSeconds != nil && c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slow_mode_seconds is only supported for group conversations", nil)
		}
		if in.Archived != nil && c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "archived is only supported for group conversations", nil)
		}
		if in.Description != nil && c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "description is only supported for group conversations", nil)
		}
		if in.AvatarURL != nil && c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "avatar_url is only supported for group conversations", nil)
		}
		convID = c.ID
		if in.Title != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations SET title = $3
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, title); err != nil {
				return err
			}
		}
		if in.AutoDigest != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('auto_digest', $3::boolean)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, *in.AutoDigest); err != nil {
				return err
			}
		}
		if in.Announcement != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('announcement', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, announcement); err != nil {
				return err
			}
		}
		if in.Description != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('description', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, description); err != nil {
				return err
			}
		}
		if in.AvatarURL != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('avatar_url', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, avatarURL); err != nil {
				return err
			}
		}
		if in.Model != nil {
			if convModel == "" {
				if _, err := tx.Exec(req.Context(), `
					UPDATE agent_conversations
					SET metadata = COALESCE(metadata, '{}'::jsonb) - 'model'
					WHERE tenant_id = $1 AND id = $2
				`, pc.TenantID, c.ID); err != nil {
					return err
				}
			} else if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('model', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, convModel); err != nil {
				return err
			}
		}
		if in.OrganizationID != nil {
			if orgTag == "" {
				if _, err := tx.Exec(req.Context(), `
					UPDATE agent_conversations
					SET metadata = COALESCE(metadata, '{}'::jsonb) - 'organization_id'
					WHERE tenant_id = $1 AND id = $2
				`, pc.TenantID, c.ID); err != nil {
					return err
				}
			} else if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('organization_id', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, orgTag); err != nil {
				return err
			}
		}
		if muteSet {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('muted_all', $3::boolean, 'muted_all_until', $4::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, groupMuted, groupMutedUntil); err != nil {
				return err
			}
		}
		if in.SlowModeSeconds != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('slow_mode_seconds', $3::int)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, *in.SlowModeSeconds); err != nil {
				return err
			}
		}
		if in.Archived != nil {
			if _, err := tx.Exec(req.Context(), `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('archived', $3::boolean, 'archived_at', CASE WHEN $3::boolean THEN NOW()::text ELSE '' END)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, c.ID, *in.Archived); err != nil {
				return err
			}
		}
		detail := map[string]any{}
		if in.Title != nil {
			detail["title"] = title
		}
		if in.AutoDigest != nil {
			detail["auto_digest"] = *in.AutoDigest
		}
		if in.Announcement != nil {
			detail["announcement"] = announcement
		}
		if in.Description != nil {
			detail["description"] = description
		}
		if in.AvatarURL != nil {
			detail["avatar_url"] = avatarURL
		}
		if in.Model != nil {
			detail["model"] = convModel
		}
		if in.OrganizationID != nil {
			detail["organization_id"] = orgTag
		}
		if muteSet {
			detail["muted_all"] = groupMuted
			if groupMutedUntil != "" {
				detail["muted_all_until"] = groupMutedUntil
			}
		}
		if in.SlowModeSeconds != nil {
			detail["slow_mode_seconds"] = *in.SlowModeSeconds
		}
		if in.Archived != nil {
			detail["archived"] = *in.Archived
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "conversation.updated", "conversation", c.ID.String(), detail)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	data := map[string]any{"id": convID.String()}
	if in.Title != nil {
		data["title"] = title
	}
	if in.AutoDigest != nil {
		data["auto_digest"] = *in.AutoDigest
	}
	if in.Announcement != nil {
		data["announcement"] = announcement
	}
	if in.Description != nil {
		data["description"] = description
	}
	if in.AvatarURL != nil {
		data["avatar_url"] = avatarURL
	}
	if in.Model != nil {
		data["model"] = convModel
	}
	if in.OrganizationID != nil {
		data["organization_id"] = orgTag
	}
	if muteSet {
		data["muted_all"] = groupMuted
		data["muted_all_until"] = groupMutedUntil
	}
	if in.SlowModeSeconds != nil {
		data["slow_mode_seconds"] = *in.SlowModeSeconds
	}
	if in.Archived != nil {
		data["archived"] = *in.Archived
	}
	if r.svc.SSE != nil {
		payload := map[string]any{"conversation_id": convID.String()}
		if in.Title != nil {
			payload["title"] = title
		}
		if in.AutoDigest != nil {
			payload["auto_digest"] = *in.AutoDigest
		}
		if in.Announcement != nil {
			payload["announcement"] = announcement
		}
		if in.Description != nil {
			payload["description"] = description
		}
		if in.AvatarURL != nil {
			payload["avatar_url"] = avatarURL
		}
		if in.Model != nil {
			payload["model"] = convModel
		}
		if in.OrganizationID != nil {
			payload["organization_id"] = orgTag
		}
		if muteSet {
			payload["muted_all"] = groupMuted
			payload["muted_all_until"] = groupMutedUntil
		}
		if in.SlowModeSeconds != nil {
			payload["slow_mode_seconds"] = *in.SlowModeSeconds
		}
		if in.Archived != nil {
			payload["archived"] = *in.Archived
		}
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", payload)
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (r *Router) transferConversationOwner(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	var in struct {
		MemberID string `json:"member_id"`
	}
	if err := decodeRequiredJSONBody(req.Body, 4*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if strings.TrimSpace(in.MemberID) == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member_id is required", nil))
		return
	}
	target, ok := normalizeMemberID("human:", in.MemberID)
	if !ok {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
		return
	}
	actor := pc.EffectiveUserID().String()
	if strings.EqualFold(target, actor) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot transfer ownership to yourself", nil))
		return
	}
	var convID uuid.UUID
	var targetID string
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "ownership transfer is only supported in group conversations", nil)
		}
		if c.Role != "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can transfer ownership", nil)
		}
		convID = c.ID
		var currentRole string
		err = tx.QueryRow(req.Context(), `
			SELECT member_id, COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, c.ID, target).Scan(&targetID, &currentRole)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		if err != nil {
			return err
		}
		if currentRole == "owner" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is already the group owner", nil)
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET role = 'owner'
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, c.ID, targetID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET role = 'admin'
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, c.ID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, c.ID); err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "owner.transferred", "human", targetID, map[string]any{"previous_owner_id": actor})
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
			"conversation_id":   convID.String(),
			"owner_id":          targetID,
			"previous_owner_id": actor,
			"member":            map[string]any{"member_type": "human", "member_id": targetID, "role": "owner"},
		})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "owner_id": targetID, "previous_owner_id": actor})
}

func (r *Router) leaveConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	actor := pc.EffectiveUserID().String()
	var convID uuid.UUID
	var convRoom string
	var recipients map[uuid.UUID]struct{}
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "leave is only supported for group conversations", nil)
		}
		if c.Role == "owner" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "group owner must transfer ownership before leaving", nil)
		}
		convID = c.ID
		convRoom = c.Room
		// Resolve recipients before the membership row is closed so the leaver receives the event too.
		if recipients, err = conversationEventRecipientsTx(req.Context(), tx, pc.TenantID, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET left_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, c.ID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, c.ID); err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "member.left", "human", actor, nil)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	r.broadcastConversationEventToRecipients(req.Context(), pc.TenantID, convID, "conversation.member", conversationMemberPayload(convID, convRoom, "left", []map[string]any{{"member_type": "human", "member_id": actor}}, pc.EffectiveUserID()), recipients)
	r.broadcastConversationEventToRecipients(req.Context(), pc.TenantID, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"left":            true,
		"member_id":       actor,
	}, recipients)
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "left": true, "conversation_id": convID.String()})
}

// dissolveConversation permanently closes a group for every member: only the
// group owner may dissolve, and the row is soft-deleted so history is retained
// for audit/backups while disappearing from lists and rejecting further access.
func (r *Router) dissolveConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvDelete) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	actor := pc.EffectiveUserID().String()
	var convID uuid.UUID
	var recipients map[uuid.UUID]struct{}
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "dissolve is only supported for group conversations", nil)
		}
		if c.Role != "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can dissolve the group", nil)
		}
		convID = c.ID
		// Resolve recipients before all membership rows are closed so every member receives the event.
		if recipients, err = conversationEventRecipientsTx(req.Context(), tx, pc.TenantID, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversations
			SET deleted_at = NOW(),
			    updated_at = NOW(),
			    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
			      'dissolved_at', NOW()::text,
			      'dissolved_by', $3::text,
			      'deleted_by', $3::text
			    )
			WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, pc.TenantID, c.ID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_members SET left_at = COALESCE(left_at, NOW())
			WHERE tenant_id = $1 AND conversation_id = $2
		`, pc.TenantID, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			UPDATE agent_conversation_invites SET revoked_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND revoked_at IS NULL
		`, pc.TenantID, c.ID); err != nil {
			return err
		}
		r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "conversation.dissolved", "conversation", c.ID.String(), map[string]any{"dissolved_by": actor})
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	r.broadcastConversationEventToRecipients(req.Context(), pc.TenantID, convID, "conversation.deleted", map[string]any{
		"conversation_id": convID.String(),
		"dissolved":       true,
		"dissolved_by":    actor,
	}, recipients)
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "dissolved": true, "conversation_id": convID.String()})
}

func (r *Router) deleteConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvDelete) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	var convID uuid.UUID
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		convID = c.ID
		var createdBy *uuid.UUID
		if err := tx.QueryRow(req.Context(), `
			SELECT created_by FROM agent_conversations WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, c.ID).Scan(&createdBy); err != nil {
			return err
		}
		if createdBy != nil && *createdBy != pc.EffectiveUserID() {
			return domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "only conversation creator can delete", nil)
		}
		_, err = tx.Exec(req.Context(), `
			UPDATE agent_conversations
			SET deleted_at = NOW(), metadata = metadata || jsonb_build_object('deleted_by', $3::text)
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, c.ID, pc.EffectiveUserID().String())
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.deleted", map[string]any{"conversation_id": convID.String()})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": convID.String()})
}

// sortStrings is intentionally tiny; kept for future deterministic member ordering in tests.
func sortStrings(v []string) []string {
	sort.Strings(v)
	return v
}
