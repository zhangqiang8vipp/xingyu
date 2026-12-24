package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

type contactAgentSummary struct {
	Handle       string         `json:"handle"`
	DisplayName  string         `json:"display_name"`
	RuntimeKind  string         `json:"runtime_kind"`
	Capabilities map[string]any `json:"capabilities,omitempty"`
	Models       []string       `json:"models,omitempty"`
	Online       bool           `json:"online"`
	Nodes        []string       `json:"nodes,omitempty"`
	Rooms        []string       `json:"rooms,omitempty"`
	Scope        string         `json:"scope"`
	LastSeenAt   string         `json:"last_seen_at,omitempty"`
}

type contactRow struct {
	ID                 uuid.UUID             `json:"id"`
	Kind               string                `json:"kind"`
	Status             string                `json:"status"`
	ContactPrincipalID string                `json:"contact_principal_id,omitempty"`
	DisplayName        string                `json:"display_name"`
	Handle             string                `json:"handle,omitempty"`
	Email              string                `json:"email,omitempty"`
	PeerNodeID         string                `json:"peer_node_id,omitempty"`
	PeerAddress        string                `json:"peer_address,omitempty"`
	Alias              string                `json:"alias,omitempty"`
	Note               string                `json:"note,omitempty"`
	Starred            bool                  `json:"starred"`
	Tags               []string              `json:"tags,omitempty"`
	Online             bool                  `json:"online"`
	LastRoom           string                `json:"last_room,omitempty"`
	LastSeenAt         string                `json:"last_seen_at,omitempty"`
	Agents             []contactAgentSummary `json:"agents"`
	CreatedAt          string                `json:"created_at"`
	UpdatedAt          string                `json:"updated_at"`
}

type directoryHumanOverview struct {
	ID            string                `json:"id"`
	DisplayName   string                `json:"display_name"`
	Handle        string                `json:"handle"`
	Email         string                `json:"email"`
	OrgIDs        []string              `json:"org_ids"`
	UnitNames     []string              `json:"unit_names"`
	TeamNames     []string              `json:"team_names"`
	Roles         []string              `json:"roles"`
	IsMe          bool                  `json:"is_me"`
	IsFriend      bool                  `json:"is_friend"`
	ContactID     string                `json:"contact_id,omitempty"`
	ContactStatus string                `json:"contact_status,omitempty"`
	Alias         string                `json:"alias,omitempty"`
	Starred       bool                  `json:"starred"`
	Online        bool                  `json:"online"`
	LastRoom      string                `json:"last_room,omitempty"`
	LastSeenAt    string                `json:"last_seen_at,omitempty"`
	Agents        []contactAgentSummary `json:"agents"`
}

type directoryOrgUnit struct {
	ID           string  `json:"id"`
	ParentUnitID *string `json:"parent_unit_id,omitempty"`
	Name         string  `json:"name"`
	Description  string  `json:"description,omitempty"`
}

type directoryOrgTeam struct {
	ID          string  `json:"id"`
	UnitID      *string `json:"unit_id,omitempty"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
}

type directoryOrgMember struct {
	ID          string                `json:"id"`
	PrincipalID string                `json:"principal_id,omitempty"`
	UnitID      *string               `json:"unit_id,omitempty"`
	TeamID      *string               `json:"team_id,omitempty"`
	Email       string                `json:"email"`
	DisplayName string                `json:"display_name"`
	Handle      string                `json:"handle,omitempty"`
	Role        string                `json:"role"`
	Status      string                `json:"status"`
	Online      bool                  `json:"online"`
	IsFriend    bool                  `json:"is_friend"`
	Agents      []contactAgentSummary `json:"agents"`
}

type directoryOrgOverview struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Slug        string               `json:"slug"`
	Description string               `json:"description,omitempty"`
	Units       []directoryOrgUnit   `json:"units"`
	Teams       []directoryOrgTeam   `json:"teams"`
	Members     []directoryOrgMember `json:"members"`
}

type directoryRelayOverview struct {
	NodeID       string   `json:"node_id"`
	Agents       []string `json:"agents"`
	Rooms        []string `json:"rooms"`
	Status       string   `json:"status"`
	Online       bool     `json:"online"`
	WorktreeMode bool     `json:"worktree_mode"`
	LastSeenAt   string   `json:"last_seen_at"`
}

func isUndefinedTableErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42P01"
}

func normalizeOrgIDTag(raw string) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", true
	}
	if utf8.RuneCountInString(v) > 64 {
		return "", false
	}
	for _, r := range v {
		if r < 0x21 || r > 0x7e {
			return "", false
		}
	}
	return v, true
}

func extractAgentModels(caps map[string]any) []string {
	if caps == nil {
		return nil
	}
	out := make([]string, 0)
	add := func(s string) {
		v := strings.TrimSpace(s)
		if v == "" {
			return
		}
		for _, ex := range out {
			if strings.EqualFold(ex, v) {
				return
			}
		}
		out = append(out, v)
	}
	if rawList, ok := caps["models"].([]any); ok {
		for _, item := range rawList {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	}
	if rawStr, ok := caps["model"].(string); ok {
		add(rawStr)
	}
	if rawDef, ok := caps["default_model"].(string); ok {
		add(rawDef)
	}
	return out
}

func contactRequestTransition(existingIncoming bool) (myStatus, peerStatus string) {
	if existingIncoming {
		return "accepted", "accepted"
	}
	return "pending_outgoing", "pending_incoming"
}

const (
	contactAliasMaxRunes       = 64
	contactNoteMaxRunes        = 240
	contactPeerAddressMaxRunes = 120
	contactTagMaxRunes         = 24
	contactTagMaxCount         = 12
)

// trimmedPtr trims an optional JSON string field; nil stays nil so COALESCE
// in SQL leaves the stored value untouched.
func trimmedPtr(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	return &s
}

// validateContactLabels enforces the shared contact alias/note/peer_address
// length limits on both create and update paths.
func validateContactLabels(alias, note, peerAddress *string) error {
	if alias != nil && utf8.RuneCountInString(*alias) > contactAliasMaxRunes {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "alias or note too long", nil)
	}
	if note != nil && utf8.RuneCountInString(*note) > contactNoteMaxRunes {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "alias or note too long", nil)
	}
	if peerAddress != nil && utf8.RuneCountInString(*peerAddress) > contactPeerAddressMaxRunes {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "peer_address too long", nil)
	}
	return nil
}

// contactLabelText renders an optional label into the non-null column value
// stored on insert paths (nil becomes the empty string).
func contactLabelText(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// contactAcceptedNeedsRefresh reports whether re-submitting an already
// accepted contact should update the stored row. Any explicitly supplied field
// counts, including an explicit empty alias/note (which clears the label),
// while omitted fields leave the stored value untouched.
func contactAcceptedNeedsRefresh(alias, note *string, starred bool, tags []string) bool {
	return alias != nil || note != nil || starred || tags != nil
}

// validateContactTags normalizes contact tags (trim, preserve first spelling)
// and rejects empty, overlong, duplicate, or excessive entries instead of
// silently dropping them. A nil input stays nil so PATCH can distinguish
// "leave tags untouched" from an explicit empty list.
func validateContactTags(tags []string) ([]string, error) {
	if tags == nil {
		return nil, nil
	}
	if len(tags) > contactTagMaxCount {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "at most 12 tags", nil)
	}
	out := make([]string, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "tag must not be empty", nil)
		}
		if utf8.RuneCountInString(t) > contactTagMaxRunes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "tag must be at most 24 characters", nil)
		}
		k := strings.ToLower(t)
		if seen[k] {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "duplicate tag: "+t, nil)
		}
		seen[k] = true
		out = append(out, t)
	}
	return out, nil
}

// loadMergedAgentsAndRelays merges agent profiles and relay registrations into
// one deduplicated list. limits caps each query with a probe row (LIMIT max+1);
// a zero field keeps the stream unbounded. The returned truncated flags report
// whether a probe row was dropped, so callers can surface partial results.
func (r *Router) loadMergedAgentsAndRelays(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, limits agentLoadLimits) ([]*agentProfileRow, []directoryRelayOverview, bool, bool, error) {
	myID := strings.ToLower(pc.EffectiveUserID().String())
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
	profilesSQL := `
		SELECT a.id, a.handle, a.display_name, a.avatar_url, a.runtime_kind, a.capabilities, a.visibility, a.status,
		       COALESCE(a.owner_principal_id::text, ''), COALESCE(p.display_name, '')
		FROM agent_profiles a
		LEFT JOIN principals p ON p.id = a.owner_principal_id
		WHERE a.tenant_id = $1 AND a.status = 'active'
		  AND (a.visibility = 'workspace' OR a.owner_principal_id IS NULL OR LOWER(a.owner_principal_id::text) = $2)
		ORDER BY a.display_name, a.handle`
	profileArgs := []any{pc.TenantID, myID}
	if limits.profiles > 0 {
		profilesSQL += "\n\t\tLIMIT $3"
		profileArgs = append(profileArgs, limits.profiles+1)
	}
	q, err := tx.Query(ctx, profilesSQL, profileArgs...)
	if err != nil {
		return nil, nil, false, false, err
	}
	profileBudget := agentLoadBudget{max: limits.profiles}
	for q.Next() {
		if !profileBudget.accept() {
			break
		}
		var a agentProfileRow
		var caps []byte
		if err := q.Scan(&a.ID, &a.Handle, &a.DisplayName, &a.AvatarURL, &a.RuntimeKind, &caps, &a.Visibility, &a.Status, &a.OwnerPrincipalID, &a.OwnerName); err != nil {
			q.Close()
			return nil, nil, false, false, err
		}
		_ = json.Unmarshal(caps, &a.Capabilities)
		a.Source = "profile"
		if a.OwnerPrincipalID != "" && strings.EqualFold(a.OwnerPrincipalID, myID) {
			a.Scope = "mine"
		} else {
			a.Scope = "org"
		}
		put(&a)
	}
	q.Close()
	if err := q.Err(); err != nil {
		return nil, nil, false, false, err
	}

	relaysSQL := `
		SELECT node_id, agents, rooms, status, COALESCE(worktree_mode, FALSE), last_seen_at
		FROM agent_relay_nodes
		WHERE tenant_id = $1
		ORDER BY last_seen_at DESC`
	relayArgs := []any{pc.TenantID}
	if limits.relays > 0 {
		relaysSQL += "\n\t\tLIMIT $2"
		relayArgs = append(relayArgs, limits.relays+1)
	}
	nq, err := tx.Query(ctx, relaysSQL, relayArgs...)
	if err != nil {
		return nil, nil, false, false, err
	}
	relays := make([]directoryRelayOverview, 0)
	relayBudget := agentLoadBudget{max: limits.relays}
	for nq.Next() {
		if !relayBudget.accept() {
			break
		}
		var n directoryRelayOverview
		var seen time.Time
		if err := nq.Scan(&n.NodeID, &n.Agents, &n.Rooms, &n.Status, &n.WorktreeMode, &seen); err != nil {
			nq.Close()
			return nil, nil, false, false, err
		}
		n.Online = n.Status == "online" && time.Since(seen) < 5*time.Minute
		n.LastSeenAt = seen.UTC().Format(time.RFC3339)
		if n.Agents == nil {
			n.Agents = []string{}
		}
		if n.Rooms == nil {
			n.Rooms = []string{}
		}
		relays = append(relays, n)
	}
	nq.Close()
	if err := nq.Err(); err != nil {
		return nil, nil, false, false, err
	}

	for _, n := range relays {
		for _, raw := range n.Agents {
			h := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
			if h == "" {
				continue
			}
			key := strings.ToLower(h)
			row, ok := byHandle[key]
			if !ok {
				row = put(&agentProfileRow{
					Handle: h, DisplayName: h, RuntimeKind: "relay",
					Visibility: "workspace", Status: "active", Source: "relay",
				})
			}
			row.Online = row.Online || n.Online
			row.Nodes = appendUnique(row.Nodes, n.NodeID)
			row.Rooms = appendUnique(row.Rooms, n.Rooms...)
			if n.Online && row.LastSeenAt == "" {
				row.LastSeenAt = n.LastSeenAt
			}
		}
	}

	agents := make([]*agentProfileRow, 0, len(order))
	for _, k := range order {
		a := byHandle[k]
		sort.Strings(a.Nodes)
		sort.Strings(a.Rooms)
		agents = append(agents, a)
	}
	sort.SliceStable(agents, func(i, j int) bool {
		if agents[i].Scope != agents[j].Scope {
			return agents[i].Scope == "mine"
		}
		if agents[i].Online != agents[j].Online {
			return agents[i].Online
		}
		return strings.ToLower(agents[i].DisplayName) < strings.ToLower(agents[j].DisplayName)
	})
	return agents, relays, profileBudget.truncated, relayBudget.truncated, nil
}

func toAgentSummary(a *agentProfileRow) contactAgentSummary {
	return contactAgentSummary{
		Handle:       a.Handle,
		DisplayName:  a.DisplayName,
		RuntimeKind:  a.RuntimeKind,
		Capabilities: a.Capabilities,
		Models:       extractAgentModels(a.Capabilities),
		Online:       a.Online,
		Nodes:        a.Nodes,
		Rooms:        a.Rooms,
		Scope:        a.Scope,
		LastSeenAt:   a.LastSeenAt,
	}
}

// humanPresenceEntry is one row of agent_room_presence keyed by principal id.
type humanPresenceEntry struct {
	online bool
	room   string
	seenAt string
}

// loadHumanPresence loads every presence row in the tenant. Callers that render
// a bounded set of principals should prefer loadHumanPresenceFor.
func (r *Router) loadHumanPresence(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (map[string]humanPresenceEntry, error) {
	out := map[string]humanPresenceEntry{}
	rows, err := tx.Query(ctx, `
		SELECT principal_id::text, COALESCE(room, ''), status, last_seen_at
		FROM agent_room_presence
		WHERE tenant_id = $1
	`, tenantID)
	if err != nil {
		if isUndefinedTableErr(err) {
			return out, nil
		}
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid, room, status string
		var seen time.Time
		if err := rows.Scan(&pid, &room, &status, &seen); err != nil {
			return nil, err
		}
		out[strings.ToLower(pid)] = humanPresenceEntry{
			online: status == "online" && time.Since(seen) < 5*time.Minute,
			room:   room,
			seenAt: seen.UTC().Format(time.RFC3339),
		}
	}
	return out, rows.Err()
}

// loadHumanPresenceFor restricts the presence lookup to the principals the
// caller is about to render (for example one human directory page), so the
// query never scans the whole tenant. An empty id set skips the query.
func (r *Router) loadHumanPresenceFor(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, principalIDs []uuid.UUID) (map[string]humanPresenceEntry, error) {
	out := map[string]humanPresenceEntry{}
	if len(principalIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT principal_id::text, COALESCE(room, ''), status, last_seen_at
		FROM agent_room_presence
		WHERE tenant_id = $1 AND principal_id = ANY($2::uuid[])
	`, tenantID, principalIDs)
	if err != nil {
		if isUndefinedTableErr(err) {
			return out, nil
		}
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid, room, status string
		var seen time.Time
		if err := rows.Scan(&pid, &room, &status, &seen); err != nil {
			return nil, err
		}
		out[strings.ToLower(pid)] = humanPresenceEntry{
			online: status == "online" && time.Since(seen) < 5*time.Minute,
			room:   room,
			seenAt: seen.UTC().Format(time.RFC3339),
		}
	}
	return out, rows.Err()
}

func (r *Router) listContacts(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	me := pc.EffectiveUserID()
	friends := make([]contactRow, 0)
	incoming := make([]contactRow, 0)
	outgoing := make([]contactRow, 0)
	devices := make([]contactRow, 0)
	starred := 0

	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		agents, relays, _, _, err := r.loadMergedAgentsAndRelays(req.Context(), tx, pc, agentLoadLimits{})
		if err != nil {
			return err
		}
		agentsByOwner := map[string][]contactAgentSummary{}
		for _, a := range agents {
			if a.OwnerPrincipalID != "" {
				k := strings.ToLower(a.OwnerPrincipalID)
				agentsByOwner[k] = append(agentsByOwner[k], toAgentSummary(a))
			}
		}
		relayByNode := map[string]directoryRelayOverview{}
		for _, rel := range relays {
			relayByNode[strings.ToLower(rel.NodeID)] = rel
		}
		presence, err := r.loadHumanPresence(req.Context(), tx, pc.TenantID)
		if err != nil {
			return err
		}

		rows, err := tx.Query(req.Context(), `
			SELECT c.id, c.kind, c.status, COALESCE(c.contact_principal_id::text, ''),
			       COALESCE(p.display_name, ''), COALESCE(p.handle, ''), COALESCE(p.email, ''),
			       c.peer_node_id, c.peer_address, c.alias, c.note, c.starred, c.tags,
			       c.created_at, c.updated_at
			FROM user_contacts c
			LEFT JOIN principals p ON p.id = c.contact_principal_id
			WHERE c.tenant_id = $1 AND c.owner_principal_id = $2
			ORDER BY c.starred DESC, c.updated_at DESC
		`, pc.TenantID, me)
		if err != nil {
			if isUndefinedTableErr(err) {
				return nil
			}
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var cr contactRow
			var createdAt, updatedAt time.Time
			if err := rows.Scan(&cr.ID, &cr.Kind, &cr.Status, &cr.ContactPrincipalID,
				&cr.DisplayName, &cr.Handle, &cr.Email,
				&cr.PeerNodeID, &cr.PeerAddress, &cr.Alias, &cr.Note, &cr.Starred, &cr.Tags,
				&createdAt, &updatedAt); err != nil {
				return err
			}
			cr.CreatedAt = createdAt.UTC().Format(time.RFC3339)
			cr.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
			cr.Agents = []contactAgentSummary{}
			if cr.Kind == "device" {
				if cr.DisplayName == "" {
					cr.DisplayName = cr.Alias
				}
				if cr.DisplayName == "" {
					cr.DisplayName = cr.PeerNodeID
				}
				if rel, ok := relayByNode[strings.ToLower(cr.PeerNodeID)]; ok {
					cr.Online = rel.Online
					cr.LastSeenAt = rel.LastSeenAt
					if len(rel.Rooms) > 0 {
						cr.LastRoom = rel.Rooms[0]
					}
					for _, h := range rel.Agents {
						cr.Agents = append(cr.Agents, contactAgentSummary{Handle: h, DisplayName: h, RuntimeKind: "relay", Online: rel.Online, Nodes: []string{rel.NodeID}, Scope: "org"})
					}
				}
				devices = append(devices, cr)
				continue
			}
			if cr.DisplayName == "" {
				cr.DisplayName = cr.Handle
			}
			pk := strings.ToLower(cr.ContactPrincipalID)
			if pr, ok := presence[pk]; ok {
				cr.Online = pr.online
				cr.LastRoom = pr.room
				cr.LastSeenAt = pr.seenAt
			}
			if ags, ok := agentsByOwner[pk]; ok {
				cr.Agents = ags
			}
			switch cr.Status {
			case "pending_incoming":
				incoming = append(incoming, cr)
			case "pending_outgoing":
				outgoing = append(outgoing, cr)
			case "accepted":
				if cr.Starred {
					starred++
				}
				friends = append(friends, cr)
			}
		}
		return rows.Err()
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"friends":           friends,
		"incoming_requests": incoming,
		"outgoing_requests": outgoing,
		"devices":           devices,
		"counts": map[string]int{
			"friends":  len(friends),
			"starred":  starred,
			"incoming": len(incoming),
			"outgoing": len(outgoing),
			"devices":  len(devices),
		},
	})
}

func (r *Router) createContactRequest(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in struct {
		PrincipalID string   `json:"principal_id"`
		Handle      string   `json:"handle"`
		Email       string   `json:"email"`
		PeerNodeID  string   `json:"peer_node_id"`
		PeerAddress string   `json:"peer_address"`
		Alias       *string  `json:"alias"`
		Note        *string  `json:"note"`
		Starred     bool     `json:"starred"`
		Tags        []string `json:"tags"`
	}
	if err := decodeRequiredJSONBody(req.Body, 16*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	alias := trimmedPtr(in.Alias)
	note := trimmedPtr(in.Note)
	if err := validateContactLabels(alias, note, nil); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	aliasVal := contactLabelText(alias)
	noteVal := contactLabelText(note)
	tags, err := validateContactTags(in.Tags)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	me := pc.EffectiveUserID()
	peerNode := strings.TrimSpace(in.PeerNodeID)
	peerAddr := strings.TrimSpace(in.PeerAddress)

	// Device / LAN peer contact.
	if peerNode != "" && strings.TrimSpace(in.PrincipalID) == "" && strings.TrimSpace(in.Handle) == "" && strings.TrimSpace(in.Email) == "" {
		if utf8.RuneCountInString(peerNode) > 80 || utf8.RuneCountInString(peerAddr) > 120 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "peer_node_id or peer_address too long", nil))
			return
		}
		var cid uuid.UUID
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			err := tx.QueryRow(req.Context(), `
				INSERT INTO user_contacts (tenant_id, owner_principal_id, peer_node_id, peer_address, kind, status, alias, note, starred, tags)
				VALUES ($1, $2, $3, $4, 'device', 'accepted', $5, $6, $7, $8)
				ON CONFLICT (tenant_id, owner_principal_id, LOWER(peer_node_id)) WHERE contact_principal_id IS NULL AND peer_node_id <> ''
				DO UPDATE SET peer_address = EXCLUDED.peer_address, alias = EXCLUDED.alias, note = EXCLUDED.note, starred = EXCLUDED.starred, tags = EXCLUDED.tags, updated_at = NOW()
				RETURNING id
			`, pc.TenantID, me, peerNode, peerAddr, aliasVal, noteVal, in.Starred, tags).Scan(&cid)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if r.svc.SSE != nil {
			r.svc.SSE.Broadcast(pc.TenantID, "contact.updated", map[string]any{"contact_id": cid.String(), "kind": "device", "status": "accepted"})
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": cid, "kind": "device", "status": "accepted", "peer_node_id": peerNode})
		return
	}

	// Human friend request resolved inside caller's tenant directory only.
	targetQuery, terr := parseContactTarget(in.PrincipalID, in.Handle, in.Email)
	if terr != nil {
		domain.WriteError(w, pc.RequestID, terr)
		return
	}
	if targetQuery.empty() {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "principal_id, handle, email, or peer_node_id is required", nil))
		return
	}
	target, err := r.findHumanDirectoryTarget(req.Context(), pc, targetQuery.PrincipalID, targetQuery.Handle, targetQuery.Email)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if target == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "contact user not found in tenant", nil))
		return
	}
	if target.ID == me {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot add yourself as a contact", nil))
		return
	}

	var myID uuid.UUID
	finalStatus := "pending_outgoing"
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var existingStatus string
		qerr := tx.QueryRow(req.Context(), `
			SELECT id, status FROM user_contacts
			WHERE tenant_id = $1 AND owner_principal_id = $2 AND contact_principal_id = $3
		`, pc.TenantID, me, target.ID).Scan(&myID, &existingStatus)
		if qerr == nil && existingStatus == "accepted" {
			finalStatus = "accepted"
			if contactAcceptedNeedsRefresh(alias, note, in.Starred, in.Tags) {
				// Explicit "" clears the stored label; omitted (NULL) keeps it,
				// mirroring PATCH /contacts/{id}.
				_, _ = tx.Exec(req.Context(), `
					UPDATE user_contacts SET alias = COALESCE($2::text, alias), note = COALESCE($3::text, note), starred = $4, tags = COALESCE($5, tags), updated_at = NOW()
					WHERE id = $1
				`, myID, alias, note, in.Starred, tags)
			}
			return nil
		}
		hasIncoming := qerr == nil && existingStatus == "pending_incoming"
		mySt, peerSt := contactRequestTransition(hasIncoming)
		finalStatus = mySt
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO user_contacts (tenant_id, owner_principal_id, contact_principal_id, kind, status, alias, note, starred, tags)
			VALUES ($1, $2, $3, 'human', $4, COALESCE($5::text, ''), COALESCE($6::text, ''), $7, $8)
			ON CONFLICT (tenant_id, owner_principal_id, contact_principal_id) WHERE contact_principal_id IS NOT NULL
			DO UPDATE SET status = EXCLUDED.status, alias = COALESCE($5::text, user_contacts.alias), note = COALESCE($6::text, user_contacts.note), starred = EXCLUDED.starred, tags = EXCLUDED.tags, updated_at = NOW()
			RETURNING id
		`, pc.TenantID, me, target.ID, mySt, alias, note, in.Starred, tags).Scan(&myID); err != nil {
			return err
		}
		if _, err := tx.Exec(req.Context(), `
			INSERT INTO user_contacts (tenant_id, owner_principal_id, contact_principal_id, kind, status, note)
			VALUES ($1, $2, $3, 'human', $4, $5)
			ON CONFLICT (tenant_id, owner_principal_id, contact_principal_id) WHERE contact_principal_id IS NOT NULL
			DO UPDATE SET status = EXCLUDED.status, updated_at = NOW()
		`, pc.TenantID, target.ID, me, peerSt, noteVal); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.svc.SSE.Broadcast(pc.TenantID, "contact.updated", map[string]any{
			"contact_id": myID.String(),
			"target_id":  target.ID.String(),
			"status":     finalStatus,
		})
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{
		"id":                   myID,
		"kind":                 "human",
		"status":               finalStatus,
		"contact_principal_id": target.ID,
		"display_name":         target.DisplayName,
	})
}

func (r *Router) acceptContactRequest(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.decideContactRequest(w, req, pc, true)
}

func (r *Router) rejectContactRequest(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	r.decideContactRequest(w, req, pc, false)
}

func (r *Router) decideContactRequest(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext, accept bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	cid, err := uuid.Parse(strings.TrimSpace(req.PathValue("id")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid contact id", nil))
		return
	}
	me := pc.EffectiveUserID()
	var targetID *uuid.UUID
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var status string
		qerr := tx.QueryRow(req.Context(), `
			SELECT contact_principal_id, status FROM user_contacts
			WHERE tenant_id = $1 AND id = $2 AND owner_principal_id = $3
			FOR UPDATE
		`, pc.TenantID, cid, me).Scan(&targetID, &status)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "contact request not found", nil)
		}
		if qerr != nil {
			return qerr
		}
		if status != "pending_incoming" {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "contact request is not pending approval", nil)
		}
		if accept {
			if _, err := tx.Exec(req.Context(), `UPDATE user_contacts SET status = 'accepted', updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, cid); err != nil {
				return err
			}
			if targetID != nil {
				if _, err := tx.Exec(req.Context(), `
					INSERT INTO user_contacts (tenant_id, owner_principal_id, contact_principal_id, kind, status)
					VALUES ($1, $2, $3, 'human', 'accepted')
					ON CONFLICT (tenant_id, owner_principal_id, contact_principal_id) WHERE contact_principal_id IS NOT NULL
					DO UPDATE SET status = 'accepted', updated_at = NOW()
				`, pc.TenantID, *targetID, me); err != nil {
					return err
				}
			}
			return nil
		}
		if _, err := tx.Exec(req.Context(), `DELETE FROM user_contacts WHERE tenant_id = $1 AND id = $2`, pc.TenantID, cid); err != nil {
			return err
		}
		if targetID != nil {
			_, _ = tx.Exec(req.Context(), `
				DELETE FROM user_contacts
				WHERE tenant_id = $1 AND owner_principal_id = $2 AND contact_principal_id = $3 AND status = 'pending_outgoing'
			`, pc.TenantID, *targetID, me)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	st := "rejected"
	if accept {
		st = "accepted"
	}
	if r.svc.SSE != nil {
		r.svc.SSE.Broadcast(pc.TenantID, "contact.updated", map[string]any{"contact_id": cid.String(), "status": st})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": cid, "status": st})
}

func (r *Router) updateContact(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	cid, err := uuid.Parse(strings.TrimSpace(req.PathValue("id")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid contact id", nil))
		return
	}
	var in struct {
		Alias       *string  `json:"alias"`
		Note        *string  `json:"note"`
		Starred     *bool    `json:"starred"`
		PeerAddress *string  `json:"peer_address"`
		Tags        []string `json:"tags"`
	}
	if err := decodeRequiredJSONBody(req.Body, 16*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	me := pc.EffectiveUserID()
	// Mirror createContactRequest limits so PATCH cannot store labels that
	// POST would have rejected. nil keeps the stored column untouched.
	alias := trimmedPtr(in.Alias)
	note := trimmedPtr(in.Note)
	peerAddr := trimmedPtr(in.PeerAddress)
	if err := validateContactLabels(alias, note, peerAddr); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	tags, err := validateContactTags(in.Tags)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		tag, qerr := tx.Exec(req.Context(), `
			UPDATE user_contacts
			SET alias        = COALESCE($4, alias),
			    note         = COALESCE($5, note),
			    starred      = COALESCE($6, starred),
			    peer_address = COALESCE($7, peer_address),
			    tags         = COALESCE($8, tags),
			    updated_at   = NOW()
			WHERE tenant_id = $1 AND id = $2 AND owner_principal_id = $3
		`, pc.TenantID, cid, me, alias, note, in.Starred, peerAddr, tags)
		if qerr != nil {
			return qerr
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "contact not found", nil)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": cid})
}

func (r *Router) deleteContact(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	cid, err := uuid.Parse(strings.TrimSpace(req.PathValue("id")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid contact id", nil))
		return
	}
	me := pc.EffectiveUserID()
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var kind string
		var targetID *uuid.UUID
		qerr := tx.QueryRow(req.Context(), `
			DELETE FROM user_contacts
			WHERE tenant_id = $1 AND id = $2 AND owner_principal_id = $3
			RETURNING kind, contact_principal_id
		`, pc.TenantID, cid, me).Scan(&kind, &targetID)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "contact not found", nil)
		}
		if qerr != nil {
			return qerr
		}
		if kind == "human" && targetID != nil {
			_, _ = tx.Exec(req.Context(), `
				DELETE FROM user_contacts
				WHERE tenant_id = $1 AND owner_principal_id = $2 AND contact_principal_id = $3 AND kind = 'human'
			`, pc.TenantID, *targetID, me)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.SSE != nil {
		r.svc.SSE.Broadcast(pc.TenantID, "contact.updated", map[string]any{"contact_id": cid.String(), "status": "deleted"})
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": cid})
}

// directoryOverview returns a single aggregated payload powering the unified
// Multi-Org Address Book (Friends + Org Tree + Agents + Relays) and the 3-column @ cascade.
func (r *Router) directoryOverview(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	me := pc.EffectiveUserID()
	myIDStr := strings.ToLower(me.String())
	q, qerr := trimBoundedQuery(req.URL.Query().Get("q"))
	if qerr != nil {
		domain.WriteError(w, pc.RequestID, qerr)
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), humanDirectoryMaxLimit, humanDirectoryMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseHumanDirectoryCursor(req.URL.Query().Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AdminPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}

	humanPage, err := r.queryHumanDirectory(req.Context(), pc, humanDirectoryPattern(q), limit, cursor)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	dirHumans, humansHasMore, humansNextCursor := humanPage.humans, humanPage.hasMore, humanPage.nextCursor
	humanIDs := make([]uuid.UUID, 0, len(dirHumans))
	for _, dh := range dirHumans {
		humanIDs = append(humanIDs, dh.ID)
	}

	orgs := make([]directoryOrgOverview, 0)
	orgTreeTruncated := false
	agentsTruncated := false
	relaysTruncated := false
	humans := make([]directoryHumanOverview, 0, len(dirHumans))
	agentsOut := make([]*agentProfileRow, 0)
	relaysOut := make([]directoryRelayOverview, 0)

	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		agentsOut, relaysOut, agentsTruncated, relaysTruncated, err = r.loadMergedAgentsAndRelays(req.Context(), tx, pc, directoryOverviewAgentLoadLimits)
		if err != nil {
			return err
		}
		agentsByOwner := map[string][]contactAgentSummary{}
		for _, a := range agentsOut {
			if a.OwnerPrincipalID != "" {
				k := strings.ToLower(a.OwnerPrincipalID)
				agentsByOwner[k] = append(agentsByOwner[k], toAgentSummary(a))
			}
		}
		presence, err := r.loadHumanPresenceFor(req.Context(), tx, pc.TenantID, humanIDs)
		if err != nil {
			return err
		}

		// Load caller's contact annotations (graceful if migration 0027 hasn't been applied yet).
		// Only annotations for the humans on this page are ever read, so the
		// query is scoped to humanIDs instead of loading every contact row.
		type cAnn struct {
			id      string
			status  string
			alias   string
			starred bool
		}
		contactMap := map[string]cAnn{}
		if len(humanIDs) > 0 {
			cq, err := tx.Query(req.Context(), `
				SELECT id::text, contact_principal_id::text, status, alias, starred
				FROM user_contacts
				WHERE tenant_id = $1 AND owner_principal_id = $2 AND contact_principal_id IS NOT NULL
				  AND contact_principal_id = ANY($3::uuid[])
			`, pc.TenantID, me, humanIDs)
			if err == nil {
				for cq.Next() {
					var pid string
					var ann cAnn
					if cq.Scan(&ann.id, &pid, &ann.status, &ann.alias, &ann.starred) == nil {
						contactMap[strings.ToLower(pid)] = ann
					}
				}
				cq.Close()
			} else if !isUndefinedTableErr(err) {
				return err
			}
		}

		humanByID := map[string]*directoryHumanOverview{}
		humanByEmail := map[string]*directoryHumanOverview{}
		for _, dh := range dirHumans {
			idStr := dh.ID.String()
			k := strings.ToLower(idStr)
			ho := directoryHumanOverview{
				ID:          idStr,
				DisplayName: dh.DisplayName,
				Handle:      dh.Handle,
				Email:       dh.Email,
				OrgIDs:      []string{},
				UnitNames:   []string{},
				TeamNames:   []string{},
				Roles:       []string{},
				IsMe:        k == myIDStr,
				Agents:      []contactAgentSummary{},
			}
			if ags, ok := agentsByOwner[k]; ok {
				ho.Agents = ags
			}
			if pr, ok := presence[k]; ok {
				ho.Online = pr.online
				ho.LastRoom = pr.room
				ho.LastSeenAt = pr.seenAt
			}
			if ann, ok := contactMap[k]; ok {
				ho.ContactID = ann.id
				ho.ContactStatus = ann.status
				ho.Alias = ann.alias
				ho.Starred = ann.starred
				ho.IsFriend = ann.status == "accepted"
			}
			humans = append(humans, ho)
		}
		for i := range humans {
			h := &humans[i]
			humanByID[strings.ToLower(h.ID)] = h
			if h.Email != "" {
				humanByEmail[strings.ToLower(h.Email)] = h
			}
		}

		// Load organizations, units, teams, and members.
		orgBudget := newOrgTreeRowBudget(directoryOverviewOrgTreeMax)
		oq, err := tx.Query(req.Context(), `
			SELECT id::text, name, slug, COALESCE(description, '')
			FROM organizations
			WHERE tenant_id = $1
			ORDER BY created_at ASC, id ASC
			LIMIT $2
		`, pc.TenantID, directoryOverviewOrgTreeMax+1)
		if err != nil {
			if isUndefinedTableErr(err) {
				return nil
			}
			return err
		}
		orgIdx := map[string]int{}
		for oq.Next() {
			if !orgBudget.accept() {
				break
			}
			var o directoryOrgOverview
			if oq.Scan(&o.ID, &o.Name, &o.Slug, &o.Description) == nil {
				o.Units = []directoryOrgUnit{}
				o.Teams = []directoryOrgTeam{}
				o.Members = []directoryOrgMember{}
				orgIdx[o.ID] = len(orgs)
				orgs = append(orgs, o)
			}
		}
		oq.Close()

		unitNameByID := map[string]string{}
		unitBudget := newOrgTreeRowBudget(directoryOverviewOrgTreeMax)
		uq, err := tx.Query(req.Context(), `
			SELECT id::text, organization_id::text, parent_unit_id::text, name, COALESCE(description, '')
			FROM organization_units
			WHERE tenant_id = $1
			ORDER BY created_at ASC, id ASC
			LIMIT $2
		`, pc.TenantID, directoryOverviewOrgTreeMax+1)
		if err == nil {
			for uq.Next() {
				if !unitBudget.accept() {
					break
				}
				var u directoryOrgUnit
				var oid string
				if uq.Scan(&u.ID, &oid, &u.ParentUnitID, &u.Name, &u.Description) == nil {
					unitNameByID[u.ID] = u.Name
					if idx, ok := orgIdx[oid]; ok {
						orgs[idx].Units = append(orgs[idx].Units, u)
					}
				}
			}
			uq.Close()
		}

		teamNameByID := map[string]string{}
		teamBudget := newOrgTreeRowBudget(directoryOverviewOrgTreeMax)
		tq, err := tx.Query(req.Context(), `
			SELECT id::text, organization_id::text, unit_id::text, name, COALESCE(description, '')
			FROM organization_teams
			WHERE tenant_id = $1
			ORDER BY created_at ASC, id ASC
			LIMIT $2
		`, pc.TenantID, directoryOverviewOrgTreeMax+1)
		if err == nil {
			for tq.Next() {
				if !teamBudget.accept() {
					break
				}
				var t directoryOrgTeam
				var oid string
				if tq.Scan(&t.ID, &oid, &t.UnitID, &t.Name, &t.Description) == nil {
					teamNameByID[t.ID] = t.Name
					if idx, ok := orgIdx[oid]; ok {
						orgs[idx].Teams = append(orgs[idx].Teams, t)
					}
				}
			}
			tq.Close()
		}

		memberBudget := newOrgTreeRowBudget(directoryOverviewOrgTreeMax)
		mq, err := tx.Query(req.Context(), `
			SELECT id::text, organization_id::text, unit_id::text, team_id::text, email, display_name, role, status
			FROM organization_members
			WHERE tenant_id = $1
			ORDER BY created_at ASC, id ASC
			LIMIT $2
		`, pc.TenantID, directoryOverviewOrgTreeMax+1)
		if err == nil {
			for mq.Next() {
				if !memberBudget.accept() {
					break
				}
				var m directoryOrgMember
				var oid string
				if mq.Scan(&m.ID, &oid, &m.UnitID, &m.TeamID, &m.Email, &m.DisplayName, &m.Role, &m.Status) == nil {
					m.Agents = []contactAgentSummary{}
					if h, ok := humanByEmail[strings.ToLower(m.Email)]; ok {
						m.PrincipalID = h.ID
						m.Handle = h.Handle
						m.Online = h.Online
						m.IsFriend = h.IsFriend
						m.Agents = h.Agents
						h.OrgIDs = appendUnique(h.OrgIDs, oid)
						if m.UnitID != nil {
							if un := unitNameByID[*m.UnitID]; un != "" {
								h.UnitNames = appendUnique(h.UnitNames, un)
							}
						}
						if m.TeamID != nil {
							if tn := teamNameByID[*m.TeamID]; tn != "" {
								h.TeamNames = appendUnique(h.TeamNames, tn)
							}
						}
						h.Roles = appendUnique(h.Roles, m.Role)
					}
					if idx, ok := orgIdx[oid]; ok {
						orgs[idx].Members = append(orgs[idx].Members, m)
					}
				}
			}
			mq.Close()
		}
		orgTreeTruncated = orgBudget.truncated || unitBudget.truncated || teamBudget.truncated || memberBudget.truncated
		_ = humanByID
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}

	sort.SliceStable(humans, func(i, j int) bool {
		if humans[i].IsMe != humans[j].IsMe {
			return humans[i].IsMe
		}
		if humans[i].Starred != humans[j].Starred {
			return humans[i].Starred
		}
		if humans[i].Online != humans[j].Online {
			return humans[i].Online
		}
		return strings.ToLower(humans[i].DisplayName) < strings.ToLower(humans[j].DisplayName)
	})

	friendCnt := 0
	onlineRelayCnt := 0
	for _, h := range humans {
		if h.IsFriend {
			friendCnt++
		}
	}
	for _, rel := range relaysOut {
		if rel.Online {
			onlineRelayCnt++
		}
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"me_id":                   me.String(),
		"organizations":           orgs,
		"organizations_truncated": orgTreeTruncated,
		"agents_truncated":        agentsTruncated,
		"relays_truncated":        relaysTruncated,
		"humans":                  humans,
		"agents":                  agentsOut,
		"relays":                  relaysOut,
		"has_more":                humansHasMore,
		"next_cursor":             humansNextCursor,
		"counts": map[string]int{
			"organizations": len(orgs),
			"humans":        len(humans),
			"friends":       friendCnt,
			"agents":        len(agentsOut),
			"relays":        len(relaysOut),
			"online_relays": onlineRelayCnt,
		},
	})
}
