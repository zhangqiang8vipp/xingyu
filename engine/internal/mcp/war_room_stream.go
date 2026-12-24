package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const liveStreamTTL = 45 * time.Second

// Live stream input bounds and per-tenant memory cap (§152).
//
// HandleWarRoomStreamPost (REST POST /api/v1/war-room/stream, no MCP tool) used to dereference pc
// before any nil guard, pass session/agent/phase/task_id/reply_to_id/model/effort/node_id straight
// into the tenant in-memory stream map and the tenant-wide war_room.stream SSE broadcast without
// any length or token check (the REST body allows up to 256 KiB per request), never ran
// authorizeRoom for rooms bound to a workspace project, and let a single writer add unlimited map
// entries inside the 45 s TTL window. Now every string field is bounded (or clipped) with 400
// before the map is touched, bound rooms follow the workspace ACL, and each tenant keeps at most
// warRoomStreamMaxPerTenant entries: expired entries are pruned first, then the entry closest to
// expiry is evicted to make room for a new key.
const (
	warRoomStreamMaxPerTenant    = 256
	warRoomStreamSessionMaxBytes = 128
	warRoomStreamAgentMaxBytes   = 64
	warRoomStreamPhaseMaxBytes   = 32
	warRoomStreamTaskIDMaxBytes  = 128
	warRoomStreamReplyToMaxBytes = 128
	warRoomStreamEffortMaxBytes  = 32
	warRoomStreamNodeIDMaxBytes  = 128
)

// LiveAgentStream 保存多端协作中正在执行任务的内存流式快照，不落库、超时自动过期。
type LiveAgentStream struct {
	TaskID        string   `json:"task_id,omitempty"`
	ReplyToID     string   `json:"reply_to_id,omitempty"`
	Room          string   `json:"room"`
	Session       string   `json:"session"`
	Agent         string   `json:"agent"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
	NodeID        string   `json:"node_id,omitempty"`
	Phase         string   `json:"phase"`
	CurrentAction string   `json:"current_action"`
	ThoughtTail   string   `json:"thought_tail,omitempty"`
	OutputTail    string   `json:"output_tail,omitempty"`
	RecentSteps   []string `json:"recent_steps,omitempty"`
	FilesTouched  []string `json:"files_touched,omitempty"`
	CommandsRun   int      `json:"commands_run,omitempty"`
	ElapsedS      float64  `json:"elapsed_s"`
	UpdatedAt     string   `json:"updated_at"`
	expiresAt     time.Time
}

func clipTailRunes(s string, maxRunes int) string {
	trimmed := strings.TrimSpace(s)
	r := []rune(trimmed)
	if len(r) <= maxRunes {
		return trimmed
	}
	return "…" + string(r[len(r)-maxRunes:])
}

func clipStringSlice(items []string, maxItems, maxRunes int) []string {
	if len(items) == 0 {
		return nil
	}
	start := 0
	if len(items) > maxItems {
		start = len(items) - maxItems
	}
	out := make([]string, 0, len(items)-start)
	for _, it := range items[start:] {
		if t := truncateRunes(it, maxRunes); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func liveStreamKey(room, session, agent string) string {
	return strings.ToLower(room) + ":" + strings.ToLower(session) + ":" + strings.ToLower(agent)
}

// HandleWarRoomStreamPost 接收本地 CLI 的实时进度并更新租户内存流表，同时通过 SSEHub 毫秒级广播（零落库）。
// §152: nil principal 401 -> writer profile 403 -> stream JSON and field bounds 400 -> bound-room
// workspace ACL -> capped per-tenant in-memory update.
func (s *Server) HandleWarRoomStreamPost(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (map[string]any, error) {
	if pc == nil {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	if s == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "stream service unavailable", nil)
	}
	var in LiveAgentStream
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid stream JSON", nil)
	}
	if err := validateRoomKeyLength(in.Room); err != nil {
		return nil, err
	}
	in.Room = normalizeRoom(in.Room)

	session, err := parseMCPBoundedToken("session", in.Session, warRoomStreamSessionMaxBytes)
	if err != nil {
		return nil, err
	}
	if session == "" {
		session = "default"
	}
	in.Session = session

	agent, err := parseMCPBoundedToken("agent", strings.ToLower(strings.TrimSpace(in.Agent)), warRoomStreamAgentMaxBytes)
	if err != nil {
		return nil, err
	}
	if agent == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "agent is required", nil)
	}
	in.Agent = agent

	phase, err := parseMCPBoundedToken("phase", strings.ToLower(strings.TrimSpace(in.Phase)), warRoomStreamPhaseMaxBytes)
	if err != nil {
		return nil, err
	}
	if phase == "" {
		phase = "working"
	}
	in.Phase = phase

	if in.TaskID, err = parseMCPBoundedToken("task_id", in.TaskID, warRoomStreamTaskIDMaxBytes); err != nil {
		return nil, err
	}
	if in.ReplyToID, err = parseMCPBoundedToken("reply_to_id", in.ReplyToID, warRoomStreamReplyToMaxBytes); err != nil {
		return nil, err
	}
	if in.Model, err = parseMCPModel(in.Model); err != nil {
		return nil, err
	}
	if in.Effort, err = parseMCPBoundedToken("effort", in.Effort, warRoomStreamEffortMaxBytes); err != nil {
		return nil, err
	}
	if in.NodeID, err = parseMCPBoundedToken("node_id", in.NodeID, warRoomStreamNodeIDMaxBytes); err != nil {
		return nil, err
	}

	in.CurrentAction = truncateRunes(in.CurrentAction, 140)
	in.ThoughtTail = clipTailRunes(in.ThoughtTail, 600)
	in.OutputTail = clipTailRunes(in.OutputTail, 1500)
	in.RecentSteps = clipStringSlice(in.RecentSteps, 8, 120)
	in.FilesTouched = clipStringSlice(in.FilesTouched, 20, 160)

	if err := s.authorizeRoom(ctx, pc, in.Room); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	in.UpdatedAt = now.Format(time.RFC3339)
	in.expiresAt = now.Add(liveStreamTTL)

	key := liveStreamKey(in.Room, in.Session, in.Agent)
	isDone := in.Phase == "done" || in.Phase == "aborted"

	s.streamMu.Lock()
	if s.liveStreams == nil {
		s.liveStreams = make(map[uuid.UUID]map[string]LiveAgentStream)
	}
	bucket := s.liveStreams[pc.TenantID]
	if bucket == nil {
		bucket = make(map[string]LiveAgentStream)
		s.liveStreams[pc.TenantID] = bucket
	}
	for k, v := range bucket {
		if now.After(v.expiresAt) {
			delete(bucket, k)
		}
	}
	if isDone {
		delete(bucket, key)
	} else {
		if _, exists := bucket[key]; !exists {
			for len(bucket) >= warRoomStreamMaxPerTenant {
				oldestKey := ""
				var oldest time.Time
				for k, v := range bucket {
					if oldestKey == "" || v.expiresAt.Before(oldest) {
						oldestKey, oldest = k, v.expiresAt
					}
				}
				if oldestKey == "" {
					break
				}
				delete(bucket, oldestKey)
			}
		}
		bucket[key] = in
	}
	s.streamMu.Unlock()

	// §153: bound rooms fan out only to the project's workspace members (see broadcastRoomEvent).
	if s.sse != nil {
		s.broadcastRoomEvent(ctx, pc, in.Room, "war_room.stream", map[string]any{
			"done":   isDone,
			"stream": in,
		})
	}
	return map[string]any{
		"ok":         true,
		"done":       isDone,
		"room":       in.Room,
		"session":    in.Session,
		"agent":      in.Agent,
		"phase":      in.Phase,
		"updated_at": in.UpdatedAt,
	}, nil
}

// ActiveWarRoomStreams 返回当前租户内未过期的全部实时执行流快照。
func (s *Server) ActiveWarRoomStreams(pc *domain.PrincipalContext, room string) []LiveAgentStream {
	out := make([]LiveAgentStream, 0)
	if pc == nil {
		return out
	}
	roomFilter := strings.TrimSpace(room)
	now := time.Now().UTC()

	s.streamMu.RLock()
	bucket := s.liveStreams[pc.TenantID]
	for _, st := range bucket {
		if now.After(st.expiresAt) {
			continue
		}
		if roomFilter != "" && !strings.EqualFold(st.Room, roomFilter) {
			continue
		}
		out = append(out, st)
	}
	s.streamMu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Room != out[j].Room {
			return out[i].Room < out[j].Room
		}
		if out[i].Agent != out[j].Agent {
			return out[i].Agent < out[j].Agent
		}
		return out[i].Session < out[j].Session
	})
	return out
}

// VisibleWarRoomStreams returns the live streams a caller may see (§152). A specific room bound to
// a workspace project requires a workspace role (403 "not a member of this room's project" for
// non-members); the unfiltered tenant-wide list hides streams of bound rooms the caller cannot
// access, mirroring WarRoomOverview. Legacy unbound rooms, non-user principals and a nil pool keep
// the tenant-wide behaviour.
func (s *Server) VisibleWarRoomStreams(ctx context.Context, pc *domain.PrincipalContext, room string) ([]LiveAgentStream, error) {
	if pc == nil || s == nil {
		return []LiveAgentStream{}, nil
	}
	roomFilter := strings.TrimSpace(room)
	if s.appPool == nil || pc.ActorType != "user" || pc.TenantID == uuid.Nil {
		return s.ActiveWarRoomStreams(pc, roomFilter), nil
	}
	if roomFilter != "" {
		if err := s.authorizeRoom(ctx, pc, roomFilter); err != nil {
			return nil, err
		}
		return s.ActiveWarRoomStreams(pc, roomFilter), nil
	}
	out := s.ActiveWarRoomStreams(pc, "")
	if len(out) == 0 {
		return out, nil
	}
	bound := map[string]bool{}
	allowed := map[string]bool{}
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			SELECT b.room,
			       (w.owner_principal_id = $1 OR EXISTS (
			          SELECT 1 FROM acl_grants g
			          WHERE g.resource_type = 'workspace' AND g.resource_id = b.workspace_id
			            AND g.subject_type = 'user' AND g.subject_id = $1
			            AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
			            AND (g.expires_at IS NULL OR g.expires_at > NOW())
			       ))
			FROM agent_room_projects b JOIN workspaces w ON w.id = b.workspace_id
		`, pc.EffectiveUserID())
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var rm string
			var ok bool
			if rows.Scan(&rm, &ok) == nil {
				bound[rm] = true
				allowed[rm] = ok
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	visible := out[:0]
	for _, st := range out {
		if !bound[st.Room] || allowed[st.Room] {
			visible = append(visible, st)
		}
	}
	return visible, nil
}
