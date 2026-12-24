package httpapi

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	// contactListDefaultLimit and contactListMaxLimit bound GET /api/v1/contacts
	// when a section is requested. Without a section the legacy aggregate shape
	// is kept, but each section is still capped at contactListMaxLimit rows.
	contactListDefaultLimit = 50
	contactListMaxLimit     = 200
	// contactListCursorMaxBytes bounds the opaque contact list cursor. A
	// legitimate cursor is base64url("v1|<section>|<0|1>|<unix_nano>|<uuid>").
	contactListCursorMaxBytes = 1024
	// contactPageAgentsMax and contactPageRelaysMax cap the enrichment loads
	// (agent profiles + relay nodes) attached to one contacts response.
	contactPageAgentsMax = 200
	contactPageRelaysMax = 200

	contactSectionFriends  = "friends"
	contactSectionIncoming = "incoming"
	contactSectionOutgoing = "outgoing"
	contactSectionDevices  = "devices"
)

// contactPageAgentLoadLimits keeps the per-response agent/relay enrichment of
// listContacts bounded (probe row LIMIT max+1, truncation surfaced).
var contactPageAgentLoadLimits = agentLoadLimits{profiles: contactPageAgentsMax, relays: contactPageRelaysMax}

// contactListSections is the fixed order used by the legacy aggregate mode.
var contactListSections = []string{contactSectionFriends, contactSectionIncoming, contactSectionOutgoing, contactSectionDevices}

// contactListQuery is the parsed query of GET /api/v1/contacts. An empty
// section selects the legacy aggregate response (friends / incoming_requests /
// outgoing_requests / devices + counts), with each section capped at 200 rows.
// A non-empty section selects keyset pagination for that single section.
type contactListQuery struct {
	section string
	limit   int
	cursor  *contactListCursor
}

// contactListCursor is the keyset position of the last contact row returned in
// a page. Every section is ordered (starred DESC, updated_at DESC, id DESC).
type contactListCursor struct {
	section   string
	starred   bool
	updatedAt time.Time
	id        uuid.UUID
}

func contactSectionOK(s string) bool {
	switch s {
	case contactSectionFriends, contactSectionIncoming, contactSectionOutgoing, contactSectionDevices:
		return true
	}
	return false
}

// contactSectionFilter maps a response section to the user_contacts kind and
// status filter it exposes. Device rows ignore status (mirrors the legacy
// bucketing, which routed every kind=device row to devices before looking at
// status), so devices return an empty status filter.
func contactSectionFilter(section string) (kind, status string) {
	switch section {
	case contactSectionFriends:
		return "human", "accepted"
	case contactSectionIncoming:
		return "human", "pending_incoming"
	case contactSectionOutgoing:
		return "human", "pending_outgoing"
	default:
		return "device", ""
	}
}

// encodeContactListCursor formats the keyset position as
// base64url("v1|<section>|<0|1>|<unix_nano>|<uuid>").
func encodeContactListCursor(c contactListCursor) string {
	star := "0"
	if c.starred {
		star = "1"
	}
	raw := "v1|" + c.section + "|" + star + "|" + strconv.FormatInt(c.updatedAt.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeContactListCursor parses a cursor produced by encodeContactListCursor
// and verifies it belongs to the requested section. Any malformed, oversized or
// cross-section value reports ok=false so callers reject it with 400 invalid
// cursor.
func decodeContactListCursor(raw, section string) (contactListCursor, bool) {
	var out contactListCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > contactListCursorMaxBytes || !contactSectionOK(section) {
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
	sec, rest, ok := strings.Cut(rest, "|")
	if !ok || sec != section {
		return out, false
	}
	star, rest, ok := strings.Cut(rest, "|")
	if !ok || (star != "0" && star != "1") {
		return out, false
	}
	nanosPart, rest, ok := strings.Cut(rest, "|")
	if !ok {
		return out, false
	}
	nanos, err := strconv.ParseInt(nanosPart, 10, 64)
	if err != nil || nanos <= 0 {
		return out, false
	}
	id, err := uuid.Parse(rest)
	if err != nil || id == uuid.Nil {
		return out, false
	}
	out.section = sec
	out.starred = star == "1"
	out.updatedAt = time.Unix(0, nanos).UTC()
	out.id = id
	return out, true
}

// parseContactListQuery validates the section / limit / cursor query values
// before any database access. limit and cursor require a section; without a
// section the legacy aggregate mode is selected.
func parseContactListQuery(q url.Values) (contactListQuery, error) {
	section := strings.TrimSpace(q.Get("section"))
	rawLimit := q.Get("limit")
	rawCursor := q.Get("cursor")
	if section == "" {
		if strings.TrimSpace(rawLimit) != "" || strings.TrimSpace(rawCursor) != "" {
			return contactListQuery{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "section is required when limit or cursor is provided", nil)
		}
		return contactListQuery{}, nil
	}
	if !contactSectionOK(section) {
		return contactListQuery{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "section must be one of friends, incoming, outgoing, devices", nil)
	}
	limit, err := parseBoundedLimit(rawLimit, contactListDefaultLimit, contactListMaxLimit)
	if err != nil {
		return contactListQuery{}, err
	}
	var cursor *contactListCursor
	if strings.TrimSpace(rawCursor) != "" {
		c, ok := decodeContactListCursor(rawCursor, section)
		if !ok {
			return contactListQuery{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		cursor = &c
	}
	return contactListQuery{section: section, limit: limit, cursor: cursor}, nil
}

// contactListPage is one keyset page of a contact section plus the total and
// starred totals for that section (both counted in SQL, independent of the
// page size) and the cursor of the next page (empty when hasMore is false).
type contactListPage struct {
	rows       []contactRow
	total      int
	starred    int
	hasMore    bool
	nextCursor string
}

// queryContactSection returns one keyset page of the caller's contacts in the
// requested section. It fetches limit+1 rows as a probe so has_more is reported
// without a second page scan; the count query supplies the section totals even
// when the page is truncated.
func (r *Router) queryContactSection(ctx context.Context, tx pgx.Tx, tenantID, me uuid.UUID, section string, limit int, cursor *contactListCursor) (contactListPage, error) {
	kind, status := contactSectionFilter(section)
	var total, starred int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE c.starred)
		FROM user_contacts c
		WHERE c.tenant_id = $1 AND c.owner_principal_id = $2
		  AND c.kind = $3 AND ($4 = '' OR c.status = $4)
	`, tenantID, me, kind, status).Scan(&total, &starred); err != nil {
		if isUndefinedTableErr(err) {
			return contactListPage{rows: []contactRow{}}, nil
		}
		return contactListPage{}, err
	}
	hasCursor := cursor != nil
	curStarred := false
	curUpdated := time.Unix(0, 0).UTC()
	curID := uuid.Nil
	if cursor != nil {
		curStarred, curUpdated, curID = cursor.starred, cursor.updatedAt, cursor.id
	}
	rows, err := tx.Query(ctx, `
		SELECT c.id, c.kind, c.status, COALESCE(c.contact_principal_id::text, ''),
		       COALESCE(p.display_name, ''), COALESCE(p.handle, ''), COALESCE(p.email, ''),
		       c.peer_node_id, c.peer_address, c.alias, c.note, c.starred, c.tags,
		       c.created_at, c.updated_at
		FROM user_contacts c
		LEFT JOIN principals p ON p.id = c.contact_principal_id
		WHERE c.tenant_id = $1 AND c.owner_principal_id = $2
		  AND c.kind = $3 AND ($4 = '' OR c.status = $4)
		  AND (NOT $8::boolean
		       OR c.starred < $5
		       OR (c.starred = $5 AND c.updated_at < $6)
		       OR (c.starred = $5 AND c.updated_at = $6 AND c.id < $7))
		ORDER BY c.starred DESC, c.updated_at DESC, c.id DESC
		LIMIT $9
	`, tenantID, me, kind, status, curStarred, curUpdated, curID, hasCursor, limit+1)
	if err != nil {
		if isUndefinedTableErr(err) {
			return contactListPage{rows: []contactRow{}}, nil
		}
		return contactListPage{}, err
	}
	defer rows.Close()
	out := make([]contactRow, 0, limit)
	hasMore := false
	var last contactListCursor
	for rows.Next() {
		var cr contactRow
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&cr.ID, &cr.Kind, &cr.Status, &cr.ContactPrincipalID,
			&cr.DisplayName, &cr.Handle, &cr.Email,
			&cr.PeerNodeID, &cr.PeerAddress, &cr.Alias, &cr.Note, &cr.Starred, &cr.Tags,
			&createdAt, &updatedAt); err != nil {
			return contactListPage{}, err
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		cr.CreatedAt = createdAt.UTC().Format(time.RFC3339)
		cr.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
		cr.Agents = []contactAgentSummary{}
		out = append(out, cr)
		last = contactListCursor{section: section, starred: cr.Starred, updatedAt: updatedAt.UTC(), id: cr.ID}
	}
	if err := rows.Err(); err != nil {
		return contactListPage{}, err
	}
	page := contactListPage{rows: out, total: total, starred: starred, hasMore: hasMore}
	if hasMore && len(out) > 0 {
		page.nextCursor = encodeContactListCursor(last)
	}
	return page, nil
}

// contactEnricher holds the per-response enrichment lookups (agent summaries
// by owner, relay nodes by node id, human presence by principal id) built for
// the rows on the current page(s) only.
type contactEnricher struct {
	agentsByOwner map[string][]contactAgentSummary
	relayByNode   map[string]directoryRelayOverview
	presence      map[string]humanPresenceEntry
}

// buildContactEnricher loads the agent profiles, relay nodes and human presence
// needed to decorate the rows already returned by queryContactSection. Agent
// and relay loads are capped by contactPageAgentLoadLimits and report
// truncation; presence is scoped to the principal ids present on the page(s).
func (r *Router) buildContactEnricher(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, pages []*contactListPage) (*contactEnricher, bool, bool, error) {
	agents, relays, agentsTruncated, relaysTruncated, err := r.loadMergedAgentsAndRelays(ctx, tx, pc, contactPageAgentLoadLimits)
	if err != nil {
		return nil, false, false, err
	}
	enr := &contactEnricher{
		agentsByOwner: map[string][]contactAgentSummary{},
		relayByNode:   map[string]directoryRelayOverview{},
	}
	for _, a := range agents {
		if a.OwnerPrincipalID != "" {
			k := strings.ToLower(a.OwnerPrincipalID)
			enr.agentsByOwner[k] = append(enr.agentsByOwner[k], toAgentSummary(a))
		}
	}
	for _, rel := range relays {
		enr.relayByNode[strings.ToLower(rel.NodeID)] = rel
	}
	ids := make([]uuid.UUID, 0)
	seen := map[uuid.UUID]bool{}
	for _, p := range pages {
		for _, cr := range p.rows {
			if cr.Kind == "device" || cr.ContactPrincipalID == "" {
				continue
			}
			pid, err := uuid.Parse(cr.ContactPrincipalID)
			if err != nil || seen[pid] {
				continue
			}
			seen[pid] = true
			ids = append(ids, pid)
		}
	}
	presence, err := r.loadHumanPresenceFor(ctx, tx, pc.TenantID, ids)
	if err != nil {
		return nil, false, false, err
	}
	enr.presence = presence
	return enr, agentsTruncated, relaysTruncated, nil
}

// applyContactEnrichment decorates the contact rows in place with display-name
// fallbacks, relay status for devices, human presence and owned agents. It
// mirrors the legacy listContacts loop so the aggregate response keeps the same
// per-row values.
func applyContactEnrichment(pages []*contactListPage, enr *contactEnricher) {
	for _, p := range pages {
		for i := range p.rows {
			cr := &p.rows[i]
			cr.Agents = []contactAgentSummary{}
			if cr.Kind == "device" {
				if cr.DisplayName == "" {
					cr.DisplayName = cr.Alias
				}
				if cr.DisplayName == "" {
					cr.DisplayName = cr.PeerNodeID
				}
				if rel, ok := enr.relayByNode[strings.ToLower(cr.PeerNodeID)]; ok {
					cr.Online = rel.Online
					cr.LastSeenAt = rel.LastSeenAt
					if len(rel.Rooms) > 0 {
						cr.LastRoom = rel.Rooms[0]
					}
					for _, h := range rel.Agents {
						cr.Agents = append(cr.Agents, contactAgentSummary{Handle: h, DisplayName: h, RuntimeKind: "relay", Online: rel.Online, Nodes: []string{rel.NodeID}, Scope: "org"})
					}
				}
				continue
			}
			if cr.DisplayName == "" {
				cr.DisplayName = cr.Handle
			}
			pk := strings.ToLower(cr.ContactPrincipalID)
			if pr, ok := enr.presence[pk]; ok {
				cr.Online = pr.online
				cr.LastRoom = pr.room
				cr.LastSeenAt = pr.seenAt
			}
			if ags, ok := enr.agentsByOwner[pk]; ok {
				cr.Agents = ags
			}
		}
	}
}
