package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

const liveStreamTTL = 45 * time.Second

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
func (s *Server) HandleWarRoomStreamPost(_ context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (map[string]any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in LiveAgentStream
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid stream JSON", nil)
	}
	if err := validateRoomKeyLength(in.Room); err != nil {
		return nil, err
	}
	in.Room = normalizeRoom(in.Room)
	in.Session = strings.TrimSpace(in.Session)
	if in.Session == "" {
		in.Session = "default"
	}
	in.Agent = strings.ToLower(strings.TrimSpace(in.Agent))
	if in.Agent == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "agent is required", nil)
	}
	in.Phase = strings.ToLower(strings.TrimSpace(in.Phase))
	if in.Phase == "" {
		in.Phase = "working"
	}
	in.CurrentAction = truncateRunes(in.CurrentAction, 140)
	in.ThoughtTail = clipTailRunes(in.ThoughtTail, 600)
	in.OutputTail = clipTailRunes(in.OutputTail, 1500)
	in.RecentSteps = clipStringSlice(in.RecentSteps, 8, 120)
	in.FilesTouched = clipStringSlice(in.FilesTouched, 20, 160)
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
		bucket[key] = in
	}
	s.streamMu.Unlock()

	if s.sse != nil {
		s.sse.Broadcast(pc.TenantID, "war_room.stream", map[string]any{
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
