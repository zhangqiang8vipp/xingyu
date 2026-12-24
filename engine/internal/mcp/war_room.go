package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Shared pooled HTTP client for outbound LLM calls (war room checkpoints, contradiction checks).
var mcpLLMHTTPClient = &http.Client{
	Timeout: 20 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	},
}

// supersedeRetractUpdateSQL retracts the message named by room_post's supersedes_id.
// Like explicit retraction it clears client_msg_id (releases the sender's idempotency key)
// so re-sending with that key after a supersede creates a new message rather than replaying
// the superseded tombstone (master plan §34).
const supersedeRetractUpdateSQL = `
	UPDATE agent_room_messages
	SET status = 'done',
	    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('retracted', true, 'superseded_by', $2::text),
	    client_msg_id = NULL,
	    updated_at = NOW()
	WHERE id = $1 AND room = $3
`

// room_post / conversation_send input bounds (master plan §147): mirror the REST send limits
// (body at most 64000 bytes) and cap the assembled metadata at 64 KiB so an MCP post cannot store
// a near-4 MiB row through the 4 MiB /mcp request cap. Both are checked before DB access.
const (
	roomPostBodyMaxBytes     = 64000
	roomPostMetadataMaxBytes = 64 * 1024
)

func normalizeRoom(room string) string {
	r := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(room), "#"))
	if r == "" {
		return "default"
	}
	return r
}

// resolveRoomRecipients 归一化作战室收件人：
// 合并 to_agent 与 to_agents，按逗号/空白拆分，去掉前导 @ 与空白并转小写去重；
// broadcast=true 时清空收件人（空收件人数组即广播）。
// 返回展示/兼容用的 to_agent（逗号连接；空字符串表示广播）与规范收件人数组。
func resolveRoomRecipients(toAgent string, toAgents []string, broadcast bool) (string, []string) {
	list := make([]string, 0, len(toAgents)+1)
	seen := map[string]bool{}
	add := func(raw string) {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '，' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
		}) {
			name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "@")))
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			list = append(list, name)
		}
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

// cleanEvidenceList trims, de-duplicates and bounds citations passed to room_post.
func cleanEvidenceList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" || len([]rune(v)) > 300 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
		if len(out) >= 20 {
			break
		}
	}
	return out
}

func (s *Server) handleRoomPost(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		Room                 string         `json:"room"`
		Session              string         `json:"session"`
		SessionTitle         string         `json:"session_title"`
		NativeSessionID      string         `json:"native_session_id"`
		AutoAttach           bool           `json:"auto_attach"`
		Model                string         `json:"model"`
		Effort               string         `json:"effort"`
		SnapshotSHA          string         `json:"snapshot_sha"`
		TurnWatermark        int            `json:"turn_watermark"`
		SupersedesID         string         `json:"supersedes_id"`
		RewindAckID          string         `json:"rewind_ack_id"`
		GitCommit            string         `json:"git_commit"`
		RejectedAlternatives []string       `json:"rejected_alternatives"`
		FromAgent            string         `json:"from_agent"`
		ToAgent              string         `json:"to_agent"`
		ToAgents             []string       `json:"to_agents"`
		Broadcast            bool           `json:"broadcast"`
		ToHuman              string         `json:"to_human"` // optional: human account (email or handle) assigned via a dispatch
		TargetNode           string         `json:"target_node"`
		ConfirmStale         bool           `json:"confirm_stale"`
		Kind                 string         `json:"kind"` // handoff | decision | question | status | review | dispatch | result
		DocumentID           string         `json:"document_id"`
		Body                 string         `json:"body"`
		ReplyToID            string         `json:"reply_to_id"`
		ResolvesID           string         `json:"resolves_id"`
		Artifacts            []roomArtifact `json:"artifacts"`
		References           []string       `json:"references"`
		Sources              []string       `json:"sources"`
		Metadata             map[string]any `json:"metadata"`
		ConversationID       string         `json:"conversation_id"`
		Mentions             []string       `json:"mentions"`
		ClientMsgID          string         `json:"client_msg_id"`
		DependsOn            []string       `json:"depends_on"`
		LeaseSeconds         *int           `json:"lease_seconds"`
		Priority             *int           `json:"priority"`
		DueAt                string         `json:"due_at"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body is required", nil)
	}
	if len(body) > roomPostBodyMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body too long", nil)
	}
	clientMsgID, cerr := mcpNormalizeClientMsgID(in.ClientMsgID)
	if cerr != nil {
		return nil, cerr
	}
	resolvesID, resErr := parseMCPResolvesID(in.ResolvesID)
	if resErr != nil {
		return nil, resErr
	}
	artifacts, artErr := parseMCPArtifacts(in.Artifacts)
	if artErr != nil {
		return nil, artErr
	}
	room := normalizeRoom(in.Room)
	fromAgent, fromAgentErr := parseMCPAgentHandle("from_agent", in.FromAgent)
	if fromAgentErr != nil {
		return nil, fromAgentErr
	}
	if fromAgent == "" {
		fromAgent = "agent"
	}
	// Pool addressing: "@all", "@idle" and "@<agent-type>" are resolved against online
	// relay nodes inside the transaction; explicit handles pass through unchanged.
	poolGroups := extractPoolDirectives(in.ToAgent, in.ToAgents, in.Broadcast)
	rawTo := in.ToAgent
	if poolDirectiveKind(rawTo) != "" {
		rawTo = ""
	}
	rawToList := make([]string, 0, len(in.ToAgents))
	for _, r := range in.ToAgents {
		if poolDirectiveKind(r) == "" {
			rawToList = append(rawToList, r)
		}
	}
	toAgentIn, toAgentsIn, recipientsErr := parseMCPRecipientHandles(rawTo, rawToList)
	if recipientsErr != nil {
		return nil, recipientsErr
	}
	toAgent, toAgents := resolveRoomRecipients(toAgentIn, toAgentsIn, in.Broadcast)
	humanTarget, toHumanErr := parseMCPToHuman(in.ToHuman)
	if toHumanErr != nil {
		return nil, toHumanErr
	}
	targetNode, targetNodeErr := parseMCPTargetNode(in.TargetNode)
	if targetNodeErr != nil {
		return nil, targetNodeErr
	}
	sessionTag, sessErr := parseMCPBoundedToken("session", in.Session, 128)
	if sessErr != nil {
		return nil, sessErr
	}
	sessionTitle, titleErr := parseMCPTextNoControl("session_title", in.SessionTitle, 200)
	if titleErr != nil {
		return nil, titleErr
	}
	nativeSessionID, nativeErr := parseMCPBoundedToken("native_session_id", in.NativeSessionID, 128)
	if nativeErr != nil {
		return nil, nativeErr
	}
	modelTag, mdlErr := parseMCPModel(in.Model)
	if mdlErr != nil {
		return nil, mdlErr
	}
	effortTag, effErr := parseMCPBoundedToken("effort", in.Effort, 32)
	if effErr != nil {
		return nil, effErr
	}
	snapshotSHA, shaErr := parseMCPBoundedToken("snapshot_sha", in.SnapshotSHA, 128)
	if shaErr != nil {
		return nil, shaErr
	}
	gitCommit, gcErr := parseMCPBoundedToken("git_commit", in.GitCommit, 128)
	if gcErr != nil {
		return nil, gcErr
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		if toAgent != "" || humanTarget != "" {
			kind = "dispatch"
		} else {
			kind = "status"
		}
	}
	switch kind {
	case "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint", "chat", "close":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be handoff, decision, question, status, review, dispatch, result, checkpoint, chat, or close", nil)
	}
	dependsOn, depsErr := parseTaskDependsOn(in.DependsOn)
	if depsErr != nil {
		return nil, depsErr
	}
	if len(dependsOn) > 0 && !isTaskKind(kind) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "depends_on is only supported for dispatch, handoff, or question task cards", nil)
	}
	if _, leaseErr := taskLeaseSeconds(in.LeaseSeconds); leaseErr != nil {
		return nil, leaseErr
	}
	taskPriority, hasTaskPriority, prioErr := NormalizeTaskPriority(in.Priority)
	if prioErr != nil {
		return nil, prioErr
	}
	taskDueAt, dueErr := NormalizeTaskDueAt(in.DueAt)
	if dueErr != nil {
		return nil, dueErr
	}
	if (hasTaskPriority || taskDueAt != "") && !isTaskKind(kind) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "priority and due_at are only supported for dispatch, handoff, or question task cards", nil)
	}
	meta := in.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	if hasTaskPriority {
		meta["priority"] = taskPriority
	}
	if taskDueAt != "" {
		meta["due_at"] = taskDueAt
	}
	if strings.TrimSpace(in.ReplyToID) != "" {
		meta["reply_to_id"] = strings.TrimSpace(in.ReplyToID)
	}
	if sessionTag != "" {
		meta["session"] = sessionTag
	}
	if sessionTitle != "" {
		meta["session_title"] = sessionTitle
	}
	if nativeSessionID != "" {
		meta["native_session_id"] = nativeSessionID
	}
	if in.AutoAttach {
		meta["auto_attach"] = true
	}
	if modelTag != "" {
		meta["model"] = modelTag
	}
	if effortTag != "" {
		meta["effort"] = effortTag
	}
	if snapshotSHA != "" {
		meta["snapshot_sha"] = snapshotSHA
	}
	if in.TurnWatermark > 0 {
		meta["turn_watermark"] = in.TurnWatermark
	}
	if sid := strings.TrimSpace(in.SupersedesID); sid != "" {
		meta["supersedes_id"] = sid
	}
	if gitCommit != "" {
		meta["git_commit"] = gitCommit
	}
	if len(in.RejectedAlternatives) > 0 {
		meta["rejected_alternatives"] = in.RejectedAlternatives
	}
	if refs := cleanEvidenceList(in.References); len(refs) > 0 {
		meta["references"] = refs
	}
	if srcs := cleanEvidenceList(in.Sources); len(srcs) > 0 {
		meta["sources"] = srcs
	}
	metaJSON, _ := json.Marshal(meta)
	if len(metaJSON) > roomPostMetadataMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "metadata is too large (max 65536 bytes)", nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if err := s.authorizeRoom(ctx, pc, room); err != nil {
		return nil, err
	}
	var docPtr *uuid.UUID
	if strings.TrimSpace(in.DocumentID) != "" {
		if d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID); err == nil {
			docPtr = &d.ID
		}
	}

	type relayCandidate struct {
		NodeID     string         `json:"node_id"`
		Branch     string         `json:"branch,omitempty"`
		HeadSHA    string         `json:"head_sha,omitempty"`
		HeadTS     int64          `json:"head_ts,omitempty"`
		HeadTime   string         `json:"head_time,omitempty"`
		DirtyFiles int            `json:"dirty_files,omitempty"`
		RawMeta    map[string]any `json:"-"`
	}
	var msgID uuid.UUID
	var convID uuid.UUID
	var createdAt time.Time
	var matchingNodes []string
	var availableOnRoom []string
	initialStatus := "open"
	var candidates []relayCandidate
	var assigneeID *uuid.UUID
	var humanAssigneeName string
	var storedMentions []string
	var mentionUsersOut []string
	var notifyTargets []uuid.UUID
	var notifyMentionAll bool
	var notifyConvTitle, notifyConvKind string
	var existingPost *roomPostExisting
	var senderUnreadIDs []string
	var senderUnreadCount int
	roomStatusOut := "active"
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Bind the message to its conversation. conversation_send passes conversation_id
		// explicitly; a bare room_post whose room key matches a live conversation is bound too,
		// otherwise agent replies would be invisible to REST timelines and unread counts.
		if cidRaw := strings.TrimSpace(in.ConversationID); cidRaw != "" {
			cid, perr := uuid.Parse(cidRaw)
			if perr != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id must be a uuid", nil)
			}
			if qerr := tx.QueryRow(ctx, `
				SELECT id FROM agent_conversations
				WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
			`, pc.TenantID, cid).Scan(&convID); errors.Is(qerr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
			} else if qerr != nil {
				return qerr
			}
		} else {
			if qerr := tx.QueryRow(ctx, `
				SELECT id FROM agent_conversations
				WHERE tenant_id = $1 AND room = $2 AND deleted_at IS NULL
			`, pc.TenantID, room).Scan(&convID); qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
		}
		// Idempotent send: a retry carrying the same client_msg_id returns the stored message
		// (deduplicated=true) before assignee/mention resolution and relay pre-flight checks,
		// so a relay that never saw the first response can safely replay the call.
		if clientMsgID != "" {
			if foundPost, found, ferr := findRoomPostByClientMsgID(ctx, tx, pc.TenantID, room, clientMsgID, fromAgent, pc.ActorID); ferr != nil {
				return ferr
			} else if found {
				existingPost = &foundPost
				return nil
			}
		}
		// Resolve pool directives (@all / @idle / @<agent-type>) against online relays.
		if len(poolGroups) > 0 && humanTarget == "" {
			single, multi, perr := resolvePoolDirectivesTx(ctx, tx, pc.TenantID, room, poolGroups)
			if perr != nil {
				return perr
			}
			merged := make([]string, 0, len(toAgents)+1+len(multi))
			seenLower := map[string]bool{}
			for _, a := range toAgents {
				if k := strings.ToLower(strings.TrimSpace(a)); k != "" && !seenLower[k] {
					seenLower[k] = true
					merged = append(merged, a)
				}
			}
			addRecipient := func(a string) {
				if k := strings.ToLower(strings.TrimSpace(a)); k != "" && !seenLower[k] {
					seenLower[k] = true
					merged = append(merged, a)
				}
			}
			if single != "" {
				addRecipient(single)
			}
			for _, a := range multi {
				addRecipient(a)
			}
			toAgents = merged
			if len(merged) == 1 {
				toAgent = merged[0]
			} else {
				toAgent = strings.Join(merged, ",")
			}
			meta["pool_groups"] = poolGroups
			metaJSON, _ = json.Marshal(meta)
		}
		// Conversation send gates (archived group, readonly/muted member, muted-all, slow mode)
		// mirror REST POST /conversations/{id}/messages and run after the idempotent replay.
		if convID != uuid.Nil {
			if gerr := enforceConversationPostGatesTx(ctx, tx, pc, convID, fromAgent); gerr != nil {
				return gerr
			}
		}
		// Human assignee: resolve the human account before the relay pre-flight checks.
		if humanTarget != "" {
			var pid uuid.UUID
			var handle, display string
			herr := tx.QueryRow(ctx, `
				SELECT id, COALESCE(handle, ''), display_name
				FROM principals
				WHERE (LOWER(email) = LOWER($1) OR LOWER(handle) = LOWER($1))
				  AND principal_type = 'user' AND status = 'active'
				LIMIT 1
			`, humanTarget).Scan(&pid, &handle, &display)
			if errors.Is(herr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "no human account matches "+humanTarget, nil)
			}
			if herr != nil {
				return herr
			}
			assigneeID = &pid
			humanAssigneeName = display
			if handle != "" {
				toAgent = handle
			} else {
				toAgent = display
			}
			toAgents = []string{toAgent}
		}
		// Conversation-bound messages resolve mentions[] and @handle/@显示名 tokens against
		// active members: agent mentions participate in routing and are stored in the
		// mentions column; human mentions produce conversation.mention notifications.
		if convID != uuid.Nil {
			mres, merr := s.resolveConversationMentions(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), body, in.Mentions)
			if merr != nil {
				return merr
			}
			storedMentions = mres.agentMentions
			mentionUsersOut = mres.mentionUsers
			notifyTargets = mres.notifyTargets
			notifyConvTitle = mres.convTitle
			notifyConvKind = mres.convKind
			if len(mres.agentMentions) > 0 && toAgent == "" && len(toAgents) == 0 && !in.Broadcast && humanTarget == "" {
				toAgent, toAgents = resolveRoomRecipients("", mres.agentMentions, false)
			}
			if len(mentionUsersOut) > 0 {
				meta["mention_users"] = mentionUsersOut
			}
			// broadcast=true addresses every member: notify every active human member (minus
			// the sender and muted members) with an @all-style conversation.mention, and mark
			// the stored metadata mention_all so REST ?mentions=me includes the message just
			// like a REST @全体成员.
			if in.Broadcast {
				notifyTargets = mres.broadcastNotifyTargets
				notifyMentionAll = len(notifyTargets) > 0
				meta["mention_all"] = true
			}
			if len(mentionUsersOut) > 0 || in.Broadcast {
				metaJSON, _ = json.Marshal(meta)
			}
		}
		// Pre-flight multi-PC safety checks for dispatch BEFORE inserting
		if kind == "dispatch" && assigneeID == nil {
			lowerRecipients := make([]string, 0, len(toAgents))
			for _, r := range toAgents {
				lowerRecipients = append(lowerRecipients, strings.ToLower(r))
			}
			rows, qerr := tx.Query(ctx, `
				SELECT node_id, rooms_meta FROM agent_relay_nodes
				WHERE status = 'online'
				  AND last_seen_at > NOW() - INTERVAL '90 seconds'
				  AND $1 = ANY(rooms)
				  AND (cardinality($2::text[]) = 0 OR EXISTS (SELECT 1 FROM unnest(agents) ag WHERE LOWER(ag) = ANY($2::text[])))
				ORDER BY last_seen_at DESC
			`, room, lowerRecipients)
			if qerr == nil {
				defer rows.Close()
				for rows.Next() {
					var nid string
					var metaBytes []byte
					if rows.Scan(&nid, &metaBytes) == nil {
						var allMeta map[string]map[string]any
						_ = json.Unmarshal(metaBytes, &allMeta)
						rm := allMeta[room]
						c := relayCandidate{NodeID: nid, RawMeta: rm}
						if rm != nil {
							if v, ok := rm["branch"].(string); ok {
								c.Branch = v
							}
							if v, ok := rm["head_sha"].(string); ok {
								c.HeadSHA = v
							}
							if v, ok := rm["head_ts"].(float64); ok && v > 0 {
								c.HeadTS = int64(v)
								c.HeadTime = time.Unix(int64(v), 0).UTC().Format(time.RFC3339)
							}
							if v, ok := rm["dirty_files"].(float64); ok {
								c.DirtyFiles = int(v)
							}
						}
						candidates = append(candidates, c)
						matchingNodes = append(matchingNodes, nid)
					}
				}
				rows.Close()
			}

			// If no node matched this specific agent, inspect what agents ARE actually online for this room
			if len(matchingNodes) == 0 && len(toAgents) > 0 {
				arows, aerr := tx.Query(ctx, `
					SELECT DISTINCT unnest(agents) FROM agent_relay_nodes
					WHERE status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds' AND $1 = ANY(rooms)
				`, room)
				if aerr == nil {
					defer arows.Close()
					for arows.Next() {
						var ag string
						if arows.Scan(&ag) == nil && ag != "" {
							availableOnRoom = append(availableOnRoom, ag)
						}
					}
					arows.Close()
				}
			}

			// Rule 1: Refuse blind racing when >=2 PCs are online for the same project and user didn't pick target_node
			if len(candidates) >= 2 && targetNode == "" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict,
					fmt.Sprintf("multiple PCs (%s) are online for room %q; ask the user which computer to run on and re-call with target_node", strings.Join(matchingNodes, ", "), room),
					map[string]any{"action_required": "ask_user_select_node", "room": room, "candidates": candidates})
			}

			// Rule 2: Anti-confusion guard — if user picked a PC that looks older than another online PC, ask to confirm!
			if targetNode != "" && !in.ConfirmStale && len(candidates) >= 2 {
				var chosen *relayCandidate
				var fresher *relayCandidate
				for i := range candidates {
					if strings.EqualFold(candidates[i].NodeID, targetNode) {
						chosen = &candidates[i]
					}
				}
				if chosen != nil {
					for i := range candidates {
						other := &candidates[i]
						if strings.EqualFold(other.NodeID, chosen.NodeID) {
							continue
						}
						isNewerCommit := other.HeadTS > 0 && chosen.HeadTS > 0 && other.HeadTS > chosen.HeadTS+60
						isDirtyAhead := other.DirtyFiles > 0 && chosen.DirtyFiles == 0 && other.HeadTS >= chosen.HeadTS
						if isNewerCommit || isDirtyAhead {
							if fresher == nil || other.HeadTS > fresher.HeadTS {
								fresher = other
							}
						}
					}
				}
				if chosen != nil && fresher != nil {
					return domain.NewError(http.StatusConflict, domain.ErrConflict,
						fmt.Sprintf("stale_node_confirmation_required: you selected %q (%s @ %s, dirty=%d), but %q appears newer (%s @ %s, dirty=%d). Ask the user to confirm; if confirmed, re-call with confirm_stale=true.",
							chosen.NodeID, chosen.Branch, chosen.HeadTime, chosen.DirtyFiles,
							fresher.NodeID, fresher.Branch, fresher.HeadTime, fresher.DirtyFiles),
						map[string]any{
							"action_required": "ask_user_confirm_stale_node",
							"chosen_node":     chosen,
							"fresher_node":    fresher,
							"candidates":      candidates,
						})
				}
			}
		}

		initialStatus = "open"
		switch kind {
		case "result", "status", "decision", "review", "checkpoint", "close":
			initialStatus = "done"
		}
		// Compute sender's unread backlog before inserting this post so concurrent replies
		// can warn callers instead of skipping earlier messages via after=<own_message_id>.
		senderUnreadIDs, senderUnreadCount, _ = loadSenderUnreadHintTx(ctx, tx, pc.TenantID, room, fromAgent, pc)
		// Dependencies: validate every depends_on id is a task card in this tenant and
		// decide whether the new task is immediately claimable (open) or blocked.
		if isTaskKind(kind) && len(dependsOn) > 0 {
			type depInfo struct{ kind, status string }
			found := map[uuid.UUID]depInfo{}
			rows, derr := tx.Query(ctx, `
				SELECT id, kind, status FROM agent_room_messages
				WHERE tenant_id = $1 AND id = ANY($2::uuid[])`, pc.TenantID, dependsOn)
			if derr != nil {
				return derr
			}
			for rows.Next() {
				var did uuid.UUID
				var dk, ds string
				if sErr := rows.Scan(&did, &dk, &ds); sErr != nil {
					rows.Close()
					return sErr
				}
				found[did] = depInfo{dk, ds}
			}
			if rErr := rows.Err(); rErr != nil {
				rows.Close()
				return rErr
			}
			rows.Close()
			allDone := true
			for _, dep := range dependsOn {
				info, ok := found[dep]
				if !ok {
					return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest,
						fmt.Sprintf("depends_on task %s not found", dep.String()), nil)
				}
				if !isTaskKind(info.kind) {
					return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest,
						fmt.Sprintf("depends_on %s is not a task card", dep.String()), nil)
				}
				if info.status != "done" {
					allDone = false
				}
			}
			if !allDone {
				initialStatus = "blocked"
			}
		}
		// Close parent message when replying with a result/review/decision/handoff/status, or when a human/coordinator answers an open [NEED_DECISION] question.
		// Closing a task settles its active dispatch attempt and unlocks dependent tasks.
		if rid, err := uuid.Parse(strings.TrimSpace(in.ReplyToID)); err == nil {
			closed := false
			if kind == "result" || kind == "review" || kind == "decision" || kind == "handoff" || kind == "status" {
				tag, uerr := tx.Exec(ctx, `
					UPDATE agent_room_messages
					SET status = 'done',
					    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('completed_by_agent', $2::text),
					    updated_at = NOW()
					WHERE id = $1 AND room = $3 AND kind IN ('dispatch', 'handoff', 'question') AND status IN ('open', 'claimed')
				`, rid, fromAgent, room)
				if uerr == nil && tag.RowsAffected() > 0 {
					closed = true
				}
			} else if kind == "dispatch" {
				tag, uerr := tx.Exec(ctx, `UPDATE agent_room_messages SET status = 'done', updated_at = NOW() WHERE id = $1 AND room = $2 AND kind = 'question' AND status IN ('open','blocked')`, rid, room)
				if uerr == nil && tag.RowsAffected() > 0 {
					closed = true
				}
			}
			if closed {
				_ = finalizeDispatchTx(ctx, tx, pc.TenantID, rid, "succeeded", "reply:"+kind)
				if _, uerr := unlockDependentsTx(ctx, tx, pc.TenantID, rid); uerr != nil {
					return uerr
				}
			}
		}
		var convPtr *uuid.UUID
		if convID != uuid.Nil {
			convPtr = &convID
		}
		var resolvesPtr *uuid.UUID
		if resolvesID != uuid.Nil {
			resolvesPtr = &resolvesID
		}
		if storedMentions == nil {
			storedMentions = []string{}
		}
		artifactsJSON := marshalArtifactsJSON(artifacts)
		if dependsOn == nil {
			dependsOn = []uuid.UUID{}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO agent_room_messages (tenant_id, room, from_agent, to_agent, to_agents, mentions, target_node, kind, status, document_id, body, metadata, actor_id, assignee_principal_id, conversation_id, client_msg_id, resolves_id, artifacts, depends_on)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, $13, $14, $15, NULLIF($16, ''), $17, $18::jsonb, $19)
			RETURNING id, created_at
		`, pc.TenantID, room, fromAgent, toAgent, toAgents, storedMentions, targetNode, kind, initialStatus, docPtr, body, string(metaJSON), pc.ActorID, assigneeID, convPtr, clientMsgID, resolvesPtr, artifactsJSON, dependsOn).Scan(&msgID, &createdAt); err != nil {
			return err
		}
		if resolvesID != uuid.Nil {
			if rerr := resolveRoomMessageTx(ctx, tx, pc.TenantID, room, resolvesID, msgID, fromAgent); rerr != nil {
				return rerr
			}
		}
		if kind == "close" {
			if _, serr := upsertRoomStatusTx(ctx, tx, pc.TenantID, room, "closed", fromAgent, truncateRunes(body, 200)); serr != nil {
				return serr
			}
			roomStatusOut = "closed"
		} else if curSt, serr := loadRoomStatusTx(ctx, tx, pc.TenantID, room); serr == nil {
			roomStatusOut = curSt
		}
		if convID != uuid.Nil {
			if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
				return err
			}
		}
		if supID, perr := uuid.Parse(strings.TrimSpace(in.SupersedesID)); perr == nil {
			_, _ = tx.Exec(ctx, supersedeRetractUpdateSQL, supID, msgID.String(), room)
		}
		if ackID, perr := uuid.Parse(strings.TrimSpace(in.RewindAckID)); perr == nil {
			_, _ = tx.Exec(ctx, `
				UPDATE agent_room_messages
				SET status = 'done',
				    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('local_executed_by', $2::text, 'local_ack_id', $3::text),
				    updated_at = NOW()
				WHERE id = $1 AND room = $4 AND kind = 'checkpoint'
			`, ackID, fromAgent, msgID.String(), room)
		}
		return nil
	})
	if err != nil {
		// Concurrent retry carrying the same client_msg_id: the partial unique index rejected
		// the duplicate INSERT, so return the message that won the race.
		if existingPost == nil && clientMsgID != "" && isMCPClientMsgIDUniqueViolation(err) {
			_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
				if foundPost, found, ferr := findRoomPostByClientMsgID(ctx, tx, pc.TenantID, room, clientMsgID, fromAgent, pc.ActorID); ferr == nil && found {
					existingPost = &foundPost
				}
				return nil
			})
		}
		if existingPost != nil {
			return roomPostDeduplicatedOutput(*existingPost), nil
		}
		return nil, err
	}
	if existingPost != nil {
		return roomPostDeduplicatedOutput(*existingPost), nil
	}
	out := map[string]any{
		"message_id":       msgID,
		"room":             room,
		"room_status":      roomStatusOut,
		"from_agent":       fromAgent,
		"to_agent":         toAgent,
		"to_agents":        toAgents,
		"broadcast":        len(toAgents) == 0,
		"kind":             kind,
		"status":           initialStatus,
		"created_at":       createdAt.Format(time.RFC3339),
		"unread_remaining": senderUnreadCount,
		"depends_on":       uuidStrings(dependsOn),
	}
	if len(poolGroups) > 0 {
		out["pool_groups"] = poolGroups
	}
	if len(senderUnreadIDs) > 0 {
		out["unread_ids"] = senderUnreadIDs
	}
	if resolvesID != uuid.Nil {
		out["resolves_id"] = resolvesID.String()
	}
	if len(artifacts) > 0 {
		out["artifacts"] = artifacts
	}
	if kind == "close" {
		statusPayload := map[string]any{
			"room":        room,
			"room_status": "closed",
			"closed_by":   fromAgent,
		}
		if s.sse != nil {
			s.broadcastRoomEvent(ctx, pc, room, warRoomStatusWebhookEvent, statusPayload)
		}
		s.emitWarRoomEventWebhook(ctx, pc.TenantID, warRoomStatusWebhookEvent, msgID, statusPayload, createdAt)
	}
	if targetNode != "" {
		out["target_node"] = targetNode
	}
	if sess := strings.TrimSpace(in.Session); sess != "" {
		out["session"] = sess
	}
	if st := strings.TrimSpace(in.SessionTitle); st != "" {
		out["session_title"] = st
	}
	if nsid := strings.TrimSpace(in.NativeSessionID); nsid != "" {
		out["native_session_id"] = nsid
	}
	if in.AutoAttach {
		out["auto_attach"] = true
	}
	if mdl := strings.TrimSpace(in.Model); mdl != "" {
		out["model"] = mdl
	}
	if eff := strings.TrimSpace(in.Effort); eff != "" {
		out["effort"] = eff
	}
	if assigneeID != nil {
		out["assignee_type"] = "human"
		out["assignee_id"] = *assigneeID
		out["assignee_name"] = humanAssigneeName
	} else if kind == "dispatch" {
		if matchingNodes == nil {
			matchingNodes = []string{}
		}
		out["online_relays"] = matchingNodes
		if len(matchingNodes) == 0 {
			if len(availableOnRoom) > 0 {
				out["available_agents"] = availableOnRoom
				out["warning"] = fmt.Sprintf("agent %q is not available on any online relay for room %q; actually connected CLIs on this room: %s", toAgent, room, strings.Join(availableOnRoom, ", "))
			} else {
				out["warning"] = fmt.Sprintf("no online relay node is currently listening on room %q for agent %q; task is queued until a relay connects", room, toAgent)
			}
		}
	}
	// Conversation-bound messages fan out through the member-scoped conversation.message
	// event below; the tenant-wide war_room.message is for real War Rooms only.
	if convID == uuid.Nil {
		wrPayload := warRoomMessageEventPayload(
			room, msgID, kind, initialStatus, roomStatusOut,
			fromAgent, toAgent, toAgents, body,
			strings.TrimSpace(in.ReplyToID), strings.TrimSpace(in.Session), strings.TrimSpace(in.Model),
			clientMsgID, resolvesID, artifacts, createdAt,
		)
		if s.sse != nil {
			s.broadcastRoomEvent(ctx, pc, room, warRoomMessageWebhookEvent, wrPayload)
		}
		s.emitWarRoomEventWebhook(ctx, pc.TenantID, warRoomMessageWebhookEvent, msgID, wrPayload, createdAt)
		if len(toAgents) > 0 {
			s.emitWarRoomEventWebhook(ctx, pc.TenantID, warRoomMentionWebhookEvent, msgID, wrPayload, createdAt)
		}
	}
	s.notifyRoomWaiters(room)
	if hasTaskPriority {
		out["priority"] = taskPriority
	}
	if taskDueAt != "" {
		out["due_at"] = taskDueAt
	}
	if convID != uuid.Nil {
		out["conversation_id"] = convID.String()
		if len(storedMentions) > 0 {
			out["mentions"] = storedMentions
		}
		if len(mentionUsersOut) > 0 {
			out["mention_users"] = mentionUsersOut
		}
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.message", map[string]any{
			"conversation_id": convID.String(),
			"room":            room,
			"message_id":      msgID.String(),
			"kind":            kind,
			"from_agent":      fromAgent,
			"to_agent":        toAgent,
			"to_agents":       toAgents,
			"broadcast":       toAgent == "" && len(toAgents) == 0,
			"at":              createdAt,
		})
		s.notifyConversationMentions(ctx, pc.TenantID, convID, notifyTargets, notifyMentionAll, fromAgent, notifyConvTitle, notifyConvKind, body)
		s.emitConversationMessageWebhook(ctx, pc.TenantID, convID, conversationWebhookMessage{
			Room:         room,
			ConvTitle:    notifyConvTitle,
			ConvKind:     notifyConvKind,
			MessageID:    msgID,
			FromAgent:    fromAgent,
			ToAgent:      toAgent,
			ToAgents:     toAgents,
			Mentions:     storedMentions,
			MentionUsers: mentionUsersOut,
			Kind:         kind,
			Status:       "open",
			Body:         body,
			CreatedAt:    createdAt,
			ReplyToID:    strings.TrimSpace(in.ReplyToID),
			Session:      strings.TrimSpace(in.Session),
			Model:        strings.TrimSpace(in.Model),
			ClientMsgID:  clientMsgID,
		})
	}
	return out, nil
}

// roomMentionPredicate builds the SQL predicate for mention=me, mirroring REST
// GET /api/v1/conversations/{id}/messages?mention=me. With forAgent the message must mention that
// agent handle (mentions[] column) or mention everyone (metadata.mention_all); without it the
// calling human principal must be listed in metadata.mention_users or the message mentions all.
// The returned pattern contains one %d placeholder for the parameter index when hasArg is true.
func roomMentionPredicate(mention, forAgent string, userID uuid.UUID) (pattern string, arg any, hasArg bool) {
	if strings.ToLower(strings.TrimSpace(mention)) != "me" {
		return "", nil, false
	}
	allClause := "COALESCE((metadata->>'mention_all')::boolean, FALSE) = TRUE"
	if handle := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(forAgent), "@"))); handle != "" {
		return "(" + allClause + " OR EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm) = $%d))", handle, true
	}
	if userID == uuid.Nil {
		return "(" + allClause + ")", nil, false
	}
	encoded, _ := json.Marshal([]string{userID.String()})
	return "(" + allClause + " OR COALESCE(metadata->'mention_users', '[]'::jsonb) @> $%d::jsonb)", string(encoded), true
}

// resolveRoomReaderKey picks the read-cursor key for room_read / conversation_read.
// An explicit reader wins; agents default to agent:<handle>; the calling human defaults to
// user:<uid>, the canonical key already used by REST /conversations/{id}/read, conversation_list,
// conversation_get and conversation_manage so an MCP read advances the same unread badge.
func resolveRoomReaderKey(pc *domain.PrincipalContext, forAgent, explicit string) string {
	key := strings.TrimSpace(explicit)
	if key == "" {
		if forAgent != "" {
			key = "agent:" + strings.ToLower(forAgent)
		} else if pc != nil && pc.EffectiveUserID() != uuid.Nil {
			key = "user:" + pc.EffectiveUserID().String()
		} else {
			key = "principal:" + uuid.Nil.String()
		}
	} else if !strings.Contains(key, ":") {
		key = "reader:" + key
	}
	if len(key) > 160 {
		key = key[:160]
	}
	return key
}

// legacyRoomReaderKey returns the pre-unification human cursor key (principal:<uid>) that older
// MCP clients stored for the calling human. It is only consulted as a fallback when the reader
// key is the caller's own canonical user:<uid>; agent, named and foreign cursors get no fallback.
func legacyRoomReaderKey(readerKey string, pc *domain.PrincipalContext) string {
	if pc == nil {
		return ""
	}
	uid := pc.EffectiveUserID()
	if uid == uuid.Nil {
		return ""
	}
	if readerKey == "user:"+uid.String() {
		return "principal:" + uid.String()
	}
	return ""
}

func (s *Server) handleRoomRead(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Room            string   `json:"room"`
		Session         string   `json:"session"` // optional: filter messages to a specific session thread within the room
		ForAgent        string   `json:"for_agent"`
		Mention         string   `json:"mention"` // optional: "me" keeps only messages that mention the reader or everyone
		Kind            string   `json:"kind"`
		OnlyOpen        bool     `json:"only_open"`
		ClaimFor        string   `json:"claim_for"`        // optional: atomically claim open dispatch/handoff via FOR UPDATE SKIP LOCKED
		NodeID          string   `json:"node_id"`          // machine identifier when claiming (prevents duplicate execution across multiple PCs)
		Compact         bool     `json:"compact"`          // optional: fold older messages into a single checkpoint summary
		Full            *bool    `json:"full"`             // optional: return untruncated bodies & all rooms_meta (defaults true with message_ids)
		MaxBodyChars    *int     `json:"max_body_chars"`   // optional: per-message rune cap when full=false (default 480)
		IncludeArchived bool     `json:"include_archived"` // optional: include compacted/archived messages
		IncludeRelays   bool     `json:"include_relays"`   // optional: include online_relays snapshot (default false to prevent payload bloat)
		MessageIDs      []string `json:"message_ids"`      // optional: fetch specific messages directly (defaults full=true)
		Limit           *int     `json:"limit"`
		Reader          string   `json:"reader"`        // optional named read cursor, e.g. "codex-main"
		Unread          bool     `json:"unread"`        // only messages newer than this reader's saved cursor (oldest first)
		After           string   `json:"after"`         // cursor message id: fetch messages newer than it (ascending)
		Before          string   `json:"before"`        // cursor message id: fetch messages older than it (descending)
		MarkRead        bool     `json:"mark_read"`     // advance this reader's saved cursor to the newest returned message
		LeaseSeconds    *int     `json:"lease_seconds"` // optional claim_for lease (30..86400, default 900)
	}
	_ = json.Unmarshal(raw, &in)
	mention := strings.ToLower(strings.TrimSpace(in.Mention))
	if mention != "" && mention != "me" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "mention must be me", nil)
	}
	kindFilter := strings.ToLower(strings.TrimSpace(in.Kind))
	if kindFilter != "" && kindFilter != "close" && !conversationSearchMessageKinds[kindFilter] {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be chat, handoff, decision, question, status, review, dispatch, result, checkpoint, or close", nil)
	}
	msgIDs, msgIDsErr := parseMCPMessageIDs(in.MessageIDs)
	if msgIDsErr != nil {
		return nil, msgIDsErr
	}
	full := false
	if in.Full != nil {
		full = *in.Full
	} else if len(msgIDs) > 0 {
		full = true
	}
	limit, limitErr := parseMCPLimit(in.Limit, 15, 50)
	if limitErr != nil {
		return nil, limitErr
	}
	maxBody, maxBodyErr := parseMCPRange("max_body_chars", in.MaxBodyChars, 480, 1, 4000)
	if maxBodyErr != nil {
		return nil, maxBodyErr
	}
	forAgent, forAgentErr := parseMCPAgentHandle("for_agent", in.ForAgent)
	if forAgentErr != nil {
		return nil, forAgentErr
	}
	claimFor, claimForErr := parseMCPAgentHandle("claim_for", in.ClaimFor)
	if claimForErr != nil {
		return nil, claimForErr
	}
	readerName, readerErr := parseMCPReaderCursor(in.Reader)
	if readerErr != nil {
		return nil, readerErr
	}
	readerKey := resolveRoomReaderKey(pc, forAgent, readerName)
	if s.appPool == nil {
		return map[string]any{
			"room":                "default",
			"room_status":         "active",
			"latest_message_id":   "",
			"open_blockers_count": 0,
			"open_blockers":       []any{},
			"messages":            []any{},
			"active_leases":       []any{},
			"reader":              readerKey,
		}, nil
	}
	room := normalizeRoom(in.Room)
	sessionFilter := strings.TrimSpace(in.Session)
	nodeID := strings.TrimSpace(in.NodeID)
	if nodeID == "" && claimFor != "" {
		nodeID = "unnamed-node"
	}
	leaseSec := defaultTaskLeaseSeconds
	if claimFor != "" {
		var leaseErr error
		leaseSec, leaseErr = taskLeaseSeconds(in.LeaseSeconds)
		if leaseErr != nil {
			return nil, leaseErr
		}
	}
	legacyReaderKey := legacyRoomReaderKey(readerKey, pc)
	useAscending := in.Unread || strings.TrimSpace(in.After) != ""
	cursorIDText := strings.TrimSpace(in.Before)
	if useAscending {
		cursorIDText = strings.TrimSpace(in.After)
	}

	var compactedCount int
	if in.Compact {
		compactedCount, _ = s.compactRoomMessages(ctx, pc, room, 5)
	}

	messages := make([]map[string]any, 0)
	leases := make([]map[string]any, 0)
	onlineRelays := make([]map[string]any, 0)
	pendingRewinds := make([]map[string]any, 0)
	openBlockers := make([]map[string]any, 0)
	openBlockersCount := 0
	roomStatus := "active"
	latestMessageID := ""
	var storedReadID *uuid.UUID
	var markedReadID uuid.UUID
	hasMore := false
	nextCursor := ""
	newestCursor := ""
	remainingUnread := 0
	remainingUnreadIDs := make([]string, 0)
	unreadCursorInitialized := false
	ascQuery := false

	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Bound rooms follow the project workspace ACL for reads/cursor writes/claims too; the
		// explicit check prevents non-members from reading a bound room or mutating its state.
		if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
			return aerr
		}
		if st, serr := loadRoomStatusTx(ctx, tx, pc.TenantID, room); serr == nil {
			roomStatus = st
		}
		if lid, lerr := loadLatestMessageIDTx(ctx, tx, pc.TenantID, room); lerr == nil {
			latestMessageID = lid
		}
		if len(msgIDs) > 0 {
			var ferr error
			messages, ferr = s.roomReadByIDsTx(ctx, tx, pc.TenantID, room, msgIDs, full, maxBody)
			return ferr
		}
		if claimFor != "" {
			// Lazy lease reclaim: return tasks whose dispatch lease expired to open/failed
			// before this claim pass, so a dead node's task can be picked up immediately.
			if _, rerr := reclaimStaleTasksTx(ctx, tx, pc.TenantID); rerr != nil {
				return rerr
			}
			// Atomic multi-PC safe claim: PG18 FOR UPDATE SKIP LOCKED guarantees at most ONE PC wins each task!
			rows, err := tx.Query(ctx, `
				WITH picked AS (
					SELECT id FROM agent_room_messages
					WHERE room = $1
					  AND (LOWER(to_agent) = LOWER($2) OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($2)))
					  AND kind IN ('dispatch', 'handoff')
					  AND ($3 = '' OR kind = $3)
					  AND status = 'open'
					  AND (target_node = '' OR LOWER(target_node) = LOWER($4))
					  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
					  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
					ORDER BY created_at ASC
					FOR UPDATE SKIP LOCKED
					LIMIT $5
				)
				UPDATE agent_room_messages m
				SET status = 'claimed', claimed_by_node = $4, claimed_at = NOW(), updated_at = NOW()
				FROM picked
				WHERE m.id = picked.id
				RETURNING m.id, m.from_agent, m.to_agent, m.to_agents, m.kind, m.status, m.document_id, m.body, m.claimed_by_node, m.metadata, m.created_at
			`, room, claimFor, kindFilter, nodeID, limit)
			if err != nil {
				return err
			}
			type claimedRef struct {
				id   uuid.UUID
				item map[string]any
			}
			claimedRefs := make([]claimedRef, 0)
			for rows.Next() {
				var id uuid.UUID
				var fromA, toA, kind, status, body, claimedBy string
				var toAs []string
				var docID *uuid.UUID
				var metaBytes []byte
				var ts time.Time
				if rows.Scan(&id, &fromA, &toA, &toAs, &kind, &status, &docID, &body, &claimedBy, &metaBytes, &ts) == nil {
					var metaMap map[string]any
					_ = json.Unmarshal(metaBytes, &metaMap)
					item := map[string]any{
						"id":              id,
						"from_agent":      fromA,
						"to_agent":        toA,
						"kind":            kind,
						"status":          status,
						"claimed_by_node": claimedBy,
						"body":            body,
						"at":              ts.Format(time.RFC3339),
					}
					if len(toAs) > 0 {
						item["to_agents"] = toAs
					}
					if toA == "" && len(toAs) == 0 {
						item["broadcast"] = true
					}
					if sess, ok := metaMap["session"].(string); ok && sess != "" {
						item["session"] = sess
					}
					if st, ok := metaMap["session_title"].(string); ok && st != "" {
						item["session_title"] = st
					}
					if nsid, ok := metaMap["native_session_id"].(string); ok && nsid != "" {
						item["native_session_id"] = nsid
					}
					if aa, ok := metaMap["auto_attach"].(bool); ok && aa {
						item["auto_attach"] = true
					}
					if mdl, ok := metaMap["model"].(string); ok && mdl != "" {
						item["model"] = mdl
					}
					if eff, ok := metaMap["effort"].(string); ok && eff != "" {
						item["effort"] = eff
					}
					if docID != nil {
						item["document_id"] = docID
					}
					messages = append(messages, item)
					claimedRefs = append(claimedRefs, claimedRef{id: id, item: item})
				}
			}
			rows.Close()
			if rows.Err() != nil {
				return rows.Err()
			}
			// Record one dispatch attempt per claimed task (with lease expiry) and mirror
			// dispatch_id / lease into the message metadata so stale retries are detectable.
			for _, ref := range claimedRefs {
				dispatchID, attemptNo, expires, derr := createDispatchAttemptTx(ctx, tx, pc.TenantID, ref.id, nil, claimFor, nodeID, "claim", leaseSec)
				if derr != nil {
					return derr
				}
				if _, uerr := tx.Exec(ctx, `
					UPDATE agent_room_messages
					SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
						'dispatch_id', $3::text, 'lease_seconds', $4::int, 'lease_expires_at', $5::text)
					WHERE tenant_id = $1 AND id = $2`, pc.TenantID, ref.id, dispatchID.String(), leaseSec, expires.UTC().Format(time.RFC3339)); uerr != nil {
					return uerr
				}
				ref.item["dispatch_id"] = dispatchID
				ref.item["attempt_no"] = attemptNo
				ref.item["lease_seconds"] = leaseSec
				ref.item["lease_expires_at"] = expires.UTC().Format(time.RFC3339)
			}
			return nil
		}

		// Read cursor: explicit After/Before wins; Unread resumes from this reader's saved cursor.
		cursorErr := tx.QueryRow(ctx, `SELECT last_read_id FROM agent_room_read_state WHERE tenant_id=$1 AND room=$2 AND reader=$3`, pc.TenantID, room, readerKey).Scan(&storedReadID)
		if cursorErr == nil && storedReadID != nil {
			unreadCursorInitialized = true
			if useAscending && strings.TrimSpace(in.After) == "" {
				cursorIDText = storedReadID.String()
			}
		} else if legacyReaderKey != "" {
			// Backward compatibility: older MCP builds stored human cursors as principal:<uid>.
			if lerr := tx.QueryRow(ctx, `SELECT last_read_id FROM agent_room_read_state WHERE tenant_id=$1 AND room=$2 AND reader=$3`, pc.TenantID, room, legacyReaderKey).Scan(&storedReadID); lerr == nil && storedReadID != nil {
				unreadCursorInitialized = true
				if useAscending && strings.TrimSpace(in.After) == "" {
					cursorIDText = storedReadID.String()
				}
			}
		}
		var cursorAt time.Time
		var cursorID uuid.UUID
		hasCursor := false
		if cursorIDText != "" {
			parsed, perr := uuid.Parse(cursorIDText)
			if perr != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor message id", nil)
			}
			if cerr := tx.QueryRow(ctx, `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND room=$2 AND id=$3`, pc.TenantID, room, parsed).Scan(&cursorAt, &cursorID); cerr == nil {
				hasCursor = true
			} else if in.After != "" || in.Before != "" {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cursor message not found in this room", nil)
			}
		}

		where := []string{
			"room = $1",
			"($2 = '' OR LOWER(to_agent) = LOWER($2) OR to_agent = '' OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($2)))",
			"($3 = '' OR kind = $3)",
			"($4 = FALSE OR status = 'open')",
			"($5 = TRUE OR COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE)",
			"($5 = TRUE OR COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE)",
			"($6 = '' OR COALESCE(metadata->>'session', '') = $6)",
		}
		params := []any{room, forAgent, kindFilter, in.OnlyOpen, in.IncludeArchived, sessionFilter}
		mentionPattern, mentionArg, mentionHasArg := roomMentionPredicate(mention, forAgent, pc.EffectiveUserID())
		if mentionPattern != "" {
			if mentionHasArg {
				params = append(params, mentionArg)
				where = append(where, fmt.Sprintf(mentionPattern, len(params)))
			} else {
				where = append(where, mentionPattern)
			}
		}
		ascQuery = useAscending && hasCursor
		if hasCursor {
			if ascQuery {
				where = append(where, fmt.Sprintf("(created_at, id) > ($%d, $%d)", len(params)+1, len(params)+2))
			} else {
				where = append(where, fmt.Sprintf("(created_at, id) < ($%d, $%d)", len(params)+1, len(params)+2))
			}
			params = append(params, cursorAt, cursorID)
		}
		order := "created_at DESC, id DESC"
		if ascQuery {
			order = "created_at ASC, id ASC"
		}
		params = append(params, limit+1)
		limitPlaceholder := fmt.Sprintf("$%d", len(params))
		rows, err := tx.Query(ctx, fmt.Sprintf(`
			SELECT id, from_agent, to_agent, to_agents, kind, status, document_id, body, claimed_by_node, target_node, metadata, created_at, COALESCE(client_msg_id, ''), resolves_id, COALESCE(artifacts, '[]'::jsonb)
			FROM agent_room_messages
			WHERE %s
			ORDER BY %s
			LIMIT %s
		`, strings.Join(where, " AND "), order, limitPlaceholder), params...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var fromA, toA, kind, status, body, claimedBy, tgtNode, clientMsgKey string
			var toAs []string
			var docID, resolvesID *uuid.UUID
			var metaBytes, artifactsBytes []byte
			var ts time.Time
			if rows.Scan(&id, &fromA, &toA, &toAs, &kind, &status, &docID, &body, &claimedBy, &tgtNode, &metaBytes, &ts, &clientMsgKey, &resolvesID, &artifactsBytes) == nil {
				messages = append(messages, roomReadMessageItem(id, fromA, toA, toAs, kind, status, docID, body, full, maxBody, claimedBy, tgtNode, clientMsgKey, resolvesID, artifactsBytes, metaBytes, ts))
			}
		}
		rows.Close()

		if len(messages) > limit {
			hasMore = true
			messages = messages[:limit]
		}
		if len(messages) > 0 {
			firstID, _ := messages[0]["id"].(uuid.UUID)
			lastID, _ := messages[len(messages)-1]["id"].(uuid.UUID)
			newestID, oldestID := firstID, lastID
			if ascQuery {
				newestID, oldestID = lastID, firstID
				nextCursor = newestID.String()
			} else {
				nextCursor = oldestID.String()
			}
			newestCursor = newestID.String()
			if in.MarkRead && newestID != uuid.Nil {
				_, _ = tx.Exec(ctx, `
					INSERT INTO agent_room_read_state (tenant_id, room, reader, last_read_at, last_read_id)
					SELECT $1, $2, $3, created_at, id FROM agent_room_messages WHERE id = $4
					ON CONFLICT (tenant_id, room, reader) DO UPDATE
					SET last_read_at = EXCLUDED.last_read_at, last_read_id = EXCLUDED.last_read_id, updated_at = NOW()
					WHERE EXCLUDED.last_read_at >= agent_room_read_state.last_read_at
				`, pc.TenantID, room, readerKey, newestID)
				if legacyReaderKey != "" {
					_, _ = tx.Exec(ctx, `DELETE FROM agent_room_read_state WHERE tenant_id=$1 AND room=$2 AND reader=$3`, pc.TenantID, room, legacyReaderKey)
				}
				storedReadID = &newestID
				markedReadID = newestID
			}
			if in.Unread || in.MarkRead {
				unreadArgs := []any{room, forAgent, kindFilter, in.OnlyOpen, in.IncludeArchived, sessionFilter, newestID}
				unreadWhere := `
					WHERE room = $1
					  AND ($2 = '' OR LOWER(to_agent) = LOWER($2) OR to_agent = '' OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($2)))
					  AND ($3 = '' OR kind = $3)
					  AND ($4 = FALSE OR status = 'open')
					  AND ($5 = TRUE OR COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE)
					  AND ($5 = TRUE OR COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE)
					  AND ($6 = '' OR COALESCE(metadata->>'session', '') = $6)
					  AND (created_at, id) > (SELECT created_at, id FROM agent_room_messages WHERE id = $7)`
				if mentionPattern != "" {
					if mentionHasArg {
						unreadArgs = append(unreadArgs, mentionArg)
						unreadWhere += fmt.Sprintf(" AND "+mentionPattern, len(unreadArgs))
					} else {
						unreadWhere += " AND " + mentionPattern
					}
				}
				_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM agent_room_messages `+unreadWhere, unreadArgs...).Scan(&remainingUnread)
				if remainingUnread > 0 {
					urows, uerr := tx.Query(ctx, `SELECT id FROM agent_room_messages `+unreadWhere+` ORDER BY created_at ASC, id ASC LIMIT 50`, unreadArgs...)
					if uerr == nil {
						for urows.Next() {
							var uid uuid.UUID
							if urows.Scan(&uid) == nil {
								remainingUnreadIDs = append(remainingUnreadIDs, uid.String())
							}
						}
						urows.Close()
					}
				}
			}
		}

		// 待本地 Relay 执行的代码与 CLI 会话检查点回退控制单
		if rwRows, rwErr := tx.Query(ctx, `
			SELECT id, room, metadata, created_at
			FROM agent_room_messages
			WHERE room = $1
			  AND kind = 'checkpoint'
			  AND status = 'open'
			  AND COALESCE((metadata->>'rewind_event')::boolean, FALSE) = TRUE
			ORDER BY created_at ASC LIMIT 10
		`, room); rwErr == nil {
			defer rwRows.Close()
			for rwRows.Next() {
				var rwid uuid.UUID
				var rwm string
				var rwMetaBytes []byte
				var rwAt time.Time
				if rwRows.Scan(&rwid, &rwm, &rwMetaBytes, &rwAt) == nil {
					var rwMeta map[string]any
					_ = json.Unmarshal(rwMetaBytes, &rwMeta)
					rwItem := map[string]any{
						"checkpoint_id": rwid,
						"room":          rwm,
						"at":            rwAt.Format(time.RFC3339),
					}
					for k, v := range rwMeta {
						rwItem[k] = v
					}
					pendingRewinds = append(pendingRewinds, rwItem)
				}
			}
			rwRows.Close()
		}

		// Fetch active (non-expired) resource leases in this room
		lrows, lerr := tx.Query(ctx, `
			SELECT resource_key, holder_agent, note, expires_at
			FROM agent_resource_leases
			WHERE room = $1 AND expires_at > NOW()
			ORDER BY updated_at DESC LIMIT 30
		`, room)
		if lerr == nil {
			defer lrows.Close()
			for lrows.Next() {
				var rk, holder, note string
				var exp time.Time
				if lrows.Scan(&rk, &holder, &note, &exp) == nil {
					leases = append(leases, map[string]any{
						"resource_key": rk,
						"holder_agent": holder,
						"note":         note,
						"expires_at":   exp.Format(time.RFC3339),
					})
				}
			}
			lrows.Close()
		}

		// Load open blockers summary (scoped to forAgent when provided) so sessions restore context in one call.
		if ob, cnt, obErr := loadOpenBlockersTx(ctx, tx, pc.TenantID, room, forAgent); obErr == nil {
			openBlockers = ob
			openBlockersCount = cnt
		}

		// Fetch online relay nodes only when explicitly requested (include_relays=true) to prevent payload bloat.
		if in.IncludeRelays {
			nrows, nerr := tx.Query(ctx, `
				SELECT node_id, rooms, agents, rooms_meta, worktree_mode, safe_mode, last_seen_at
				FROM agent_relay_nodes
				WHERE status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds'
				ORDER BY last_seen_at DESC LIMIT 20
			`)
			if nerr == nil {
				defer nrows.Close()
				for nrows.Next() {
					var nid string
					var rms, ags []string
					var metaBytes []byte
					var wt, sf bool
					var seen time.Time
					if nrows.Scan(&nid, &rms, &ags, &metaBytes, &wt, &sf, &seen) == nil {
						var rmeta map[string]any
						_ = json.Unmarshal(metaBytes, &rmeta)
						cleanMeta, agentStates := extractRelayAgentStates(rmeta)
						scopedMeta := cleanMeta
						if !full && len(cleanMeta) > 0 {
							if cur, ok := cleanMeta[room]; ok {
								if curMap, ok2 := cur.(map[string]any); ok2 {
									slim := make(map[string]any, len(curMap))
									for k, v := range curMap {
										if k == "recent_changed_files" {
											continue // omit 25 file paths on routine room_read; pass full=true or use knowledge_health
										}
										slim[k] = v
									}
									scopedMeta = map[string]any{room: slim}
								} else {
									scopedMeta = map[string]any{room: cur}
								}
							} else {
								scopedMeta = map[string]any{}
							}
						}
						relayItem := map[string]any{
							"node_id":       nid,
							"rooms":         rms,
							"rooms_meta":    scopedMeta,
							"agents":        ags,
							"worktree_mode": wt,
							"safe_mode":     sf,
							"last_seen_at":  seen.Format(time.RFC3339),
						}
						if len(agentStates) > 0 {
							relayItem["agent_states"] = agentStates
						}
						onlineRelays = append(onlineRelays, relayItem)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(msgIDs) > 0 {
		return map[string]any{
			"room":              room,
			"room_status":       roomStatus,
			"latest_message_id": latestMessageID,
			"total":             len(messages),
			"messages":          messages,
		}, nil
	}
	if markedReadID != uuid.Nil {
		s.announceHumanConversationRead(ctx, pc, room, readerKey, markedReadID, remainingUnread)
	}
	if claimFor != "" && s.sse != nil && len(messages) > 0 {
		for _, item := range messages {
			s.broadcastRoomEvent(ctx, pc, room, "war_room.message", map[string]any{
				"room":            room,
				"message_id":      item["id"],
				"kind":            item["kind"],
				"status":          "claimed",
				"claimed_by_node": nodeID,
			})
		}
	}
	storedCursor := ""
	if storedReadID != nil {
		storedCursor = storedReadID.String()
	}
	out := map[string]any{
		"room":                room,
		"room_status":         roomStatus,
		"latest_message_id":   latestMessageID,
		"open_blockers_count": openBlockersCount,
		"open_blockers":       openBlockers,
		"total":               len(messages),
		"compacted_count":     compactedCount,
		"messages":            messages,
		"active_leases":       leases,
		"pending_rewinds":     pendingRewinds,
		"reader":              readerKey,
		"read_cursor":         storedCursor,
		"cursor_initialized":  unreadCursorInitialized,
		"newest_cursor":       newestCursor,
		"next_cursor":         nextCursor,
		"has_more":            hasMore,
		"unread_remaining":    remainingUnread,
		"unread_ids":          remainingUnreadIDs,
		"order":               map[bool]string{true: "asc", false: "desc"}[ascQuery],
	}
	if in.IncludeRelays {
		out["online_relays"] = onlineRelays
	}
	if strings.TrimSpace(in.Room) == "" && len(messages) == 0 {
		out["hint"] = "room was omitted (defaulted to \"default\") and returned 0 messages; pass an explicit room name or list active rooms via GET /api/v1/war-room/rooms"
	} else if forAgent != "" && len(messages) == 0 {
		out["hint"] = "0 messages matched for_agent=\"" + forAgent + "\"; omit for_agent to inspect peer-to-peer messages addressed to other agents in this room"
	}
	truncIDs := make([]string, 0, 4)
	for _, m := range messages {
		if b, _ := m["body"].(string); strings.Contains(b, "...[truncated") {
			if idVal, ok := m["id"].(uuid.UUID); ok {
				truncIDs = append(truncIDs, idVal.String())
			} else if idStr, ok := m["id"].(string); ok && idStr != "" {
				truncIDs = append(truncIDs, idStr)
			}
		}
	}
	if len(truncIDs) > 0 {
		out["truncated_hint"] = map[string]any{
			"room":        room,
			"message_ids": truncIDs,
			"full":        true,
			"tip":         "call room_read with message_ids and full=true to read untruncated bodies",
		}
	}
	return out, nil
}

func extractRelayAgentStates(rmeta map[string]any) (map[string]any, map[string]any) {
	if len(rmeta) == 0 {
		return map[string]any{}, nil
	}
	clean := make(map[string]any, len(rmeta))
	var agentStates map[string]any
	for k, v := range rmeta {
		if k == "_agent_states" {
			if m, ok := v.(map[string]any); ok && len(m) > 0 {
				agentStates = m
			}
			continue
		}
		if strings.HasPrefix(k, "_") {
			continue
		}
		clean[k] = v
	}
	return clean, agentStates
}

// normalizeRelayRooms trims relay heartbeat room names, drops blanks and rejects any entry longer
// than mcpRoomArgMaxBytes (128 bytes) with 400 before the heartbeat row is written (§100).
func normalizeRelayRooms(rooms []string) ([]string, error) {
	out := make([]string, 0, len(rooms))
	for _, r := range rooms {
		t := strings.TrimSpace(r)
		if err := validateRoomKeyLength(t); err != nil {
			return nil, err
		}
		if t != "" {
			out = append(out, t)
		}
	}
	return out, nil
}

// relayNodeIDMaxBytes, relayAgentNameMaxBytes and relayRoomsMetaMaxBytes bound the relay
// heartbeat registration payload before it is written to agent_relay_nodes.
const (
	relayNodeIDMaxBytes    = 128
	relayAgentNameMaxBytes = 128
	relayRoomsMetaMaxBytes = 64 * 1024
)

// relayOnlineTTL matches the 90-second freshness window used by room roster queries.
const relayOnlineTTL = 90 * time.Second

// agentStatusChange is one agent online/offline transition caused by a relay heartbeat.
type agentStatusChange struct {
	Agent  string
	Status string // "online" or "offline"
}

// relayAgentStatusChanges computes agent.status transitions for a relay node heartbeat.
// prevOnline is the node's fresh online agent set before the heartbeat, nextOnline is its
// online set after, and onlineElsewhere holds agents still served by another fresh online node.
// Agents that remain online elsewhere are not reported offline, and agents already online on
// this node are not re-announced. Output is sorted by agent handle for deterministic events.
func relayAgentStatusChanges(prevOnline, nextOnline, onlineElsewhere map[string]bool) []agentStatusChange {
	changes := make([]agentStatusChange, 0)
	for agent := range nextOnline {
		if prevOnline[agent] || onlineElsewhere[agent] {
			continue
		}
		changes = append(changes, agentStatusChange{Agent: agent, Status: "online"})
	}
	for agent := range prevOnline {
		if nextOnline[agent] || onlineElsewhere[agent] {
			continue
		}
		changes = append(changes, agentStatusChange{Agent: agent, Status: "offline"})
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Agent != changes[j].Agent {
			return changes[i].Agent < changes[j].Agent
		}
		return changes[i].Status < changes[j].Status
	})
	return changes
}

// RelayHeartbeat registers or refreshes an active local relay machine's online status, mounted rooms, Git freshness, and CLI agents.
func (s *Server) RelayHeartbeat(ctx context.Context, pc *domain.PrincipalContext, nodeID string, rooms, agents []string, roomsMeta map[string]any, worktreeMode, safeMode bool, status string) (map[string]any, error) {
	nid := strings.TrimSpace(nodeID)
	if nid == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "node_id is required", nil)
	}
	if len(nid) > relayNodeIDMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "node_id must be at most 128 bytes", nil)
	}
	st := strings.ToLower(strings.TrimSpace(status))
	if st != "offline" {
		st = "online"
	}
	normAgents := make([]string, 0, len(agents))
	for _, a := range agents {
		t := strings.ToLower(strings.TrimSpace(a))
		if len(t) > relayAgentNameMaxBytes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "agent must be at most 128 bytes", nil)
		}
		if t != "" {
			normAgents = append(normAgents, t)
		}
	}
	normRooms, roomsErr := normalizeRelayRooms(rooms)
	if roomsErr != nil {
		return nil, roomsErr
	}
	if roomsMeta == nil {
		roomsMeta = map[string]any{}
	}
	metaJSON, _ := json.Marshal(roomsMeta)
	if len(metaJSON) > relayRoomsMetaMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "rooms_meta must be at most 65536 bytes", nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var seen time.Time
	var statusChanges []agentStatusChange
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		prevOnline := make(map[string]bool)
		var prevAgents []string
		var prevStatus string
		var prevFresh bool
		perr := tx.QueryRow(ctx, `
			SELECT agents, status, (last_seen_at > NOW() - INTERVAL '90 seconds')
			FROM agent_relay_nodes
			WHERE tenant_id = $1 AND node_id = $2
			FOR UPDATE
		`, pc.TenantID, nid).Scan(&prevAgents, &prevStatus, &prevFresh)
		if perr != nil && !errors.Is(perr, pgx.ErrNoRows) {
			return perr
		}
		if perr == nil && prevStatus == "online" && prevFresh {
			for _, a := range prevAgents {
				if key := strings.ToLower(strings.TrimSpace(a)); key != "" {
					prevOnline[key] = true
				}
			}
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO agent_relay_nodes (tenant_id, node_id, rooms, agents, rooms_meta, worktree_mode, safe_mode, status, last_seen_at)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, NOW())
			ON CONFLICT (tenant_id, node_id) DO UPDATE
			SET rooms = EXCLUDED.rooms, agents = EXCLUDED.agents, rooms_meta = EXCLUDED.rooms_meta,
			    worktree_mode = EXCLUDED.worktree_mode, safe_mode = EXCLUDED.safe_mode, status = EXCLUDED.status, last_seen_at = NOW()
			RETURNING last_seen_at
		`, pc.TenantID, nid, normRooms, normAgents, string(metaJSON), worktreeMode, safeMode, st).Scan(&seen); err != nil {
			return err
		}
		nextOnline := make(map[string]bool)
		if st == "online" {
			for _, a := range normAgents {
				nextOnline[a] = true
			}
		}
		candidates := make([]string, 0)
		seenCandidate := make(map[string]bool)
		for a := range nextOnline {
			if !prevOnline[a] && !seenCandidate[a] {
				seenCandidate[a] = true
				candidates = append(candidates, a)
			}
		}
		for a := range prevOnline {
			if !nextOnline[a] && !seenCandidate[a] {
				seenCandidate[a] = true
				candidates = append(candidates, a)
			}
		}
		onlineElsewhere := make(map[string]bool)
		if len(candidates) > 0 {
			rows, qerr := tx.Query(ctx, `
				SELECT DISTINCT LOWER(a)
				FROM agent_relay_nodes, LATERAL unnest(agents) AS a
				WHERE tenant_id = $1 AND node_id <> $2
				  AND status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds'
				  AND LOWER(a) = ANY($3)
			`, pc.TenantID, nid, candidates)
			if qerr != nil {
				return qerr
			}
			for rows.Next() {
				var a string
				if serr := rows.Scan(&a); serr != nil {
					rows.Close()
					return serr
				}
				onlineElsewhere[a] = true
			}
			if rerr := rows.Err(); rerr != nil {
				rows.Close()
				return rerr
			}
			rows.Close()
		}
		sort.Strings(candidates)
		statusChanges = relayAgentStatusChanges(prevOnline, nextOnline, onlineElsewhere)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.sse != nil {
		// §153: bound rooms are announced only to their project's members.
		s.broadcastRoomHeartbeat(ctx, pc, nid, st, normRooms)
		for _, ch := range statusChanges {
			s.sse.Broadcast(pc.TenantID, "agent.status", map[string]any{
				"agent":        ch.Agent,
				"status":       ch.Status,
				"node_id":      nid,
				"last_seen_at": seen.UTC().Format(time.RFC3339),
			})
		}
	}
	return map[string]any{
		"node_id":      nid,
		"status":       st,
		"rooms":        normRooms,
		"agents":       normAgents,
		"last_seen_at": seen.Format(time.RFC3339),
	}, nil
}

// compactRoomMessages folds older non-compacted messages per session (keeping the latest keepRecent per session)
// into session-scoped checkpoint summaries so unrelated topics in the same room never bleed together.
func (s *Server) compactRoomMessages(ctx context.Context, pc *domain.PrincipalContext, room string, keepRecent int) (int, error) {
	if s.appPool == nil {
		return 0, nil
	}
	type rawMsg struct {
		ID      uuid.UUID
		Session string
		From    string
		To      string
		Kind    string
		Body    string
	}
	var all []rawMsg
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
			return aerr
		}
		rows, e := tx.Query(ctx, `
			SELECT id, from_agent, to_agent, kind, body, COALESCE(metadata->>'session', '')
			FROM agent_room_messages
			WHERE tenant_id = $1 AND room = $2 AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			ORDER BY created_at ASC
			LIMIT 200
		`, pc.TenantID, room)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var m rawMsg
			if rows.Scan(&m.ID, &m.From, &m.To, &m.Kind, &m.Body, &m.Session) == nil {
				all = append(all, m)
			}
		}
		return nil
	})
	if err != nil || len(all) <= keepRecent+1 {
		return 0, err
	}
	// Group by session so separate topics inside one room never mix inside a single checkpoint.
	order := make([]string, 0, 4)
	groups := make(map[string][]rawMsg)
	for _, m := range all {
		sess := strings.TrimSpace(m.Session)
		if _, ok := groups[sess]; !ok {
			order = append(order, sess)
		}
		groups[sess] = append(groups[sess], m)
	}
	type foldBatch struct {
		session string
		ids     []uuid.UUID
		summary string
	}
	batches := make([]foldBatch, 0, len(order))
	totalFolded := 0
	for _, sess := range order {
		items := groups[sess]
		if len(items) <= keepRecent+1 {
			continue
		}
		toFold := items[:len(items)-keepRecent]
		var lines []string
		var foldIDs []uuid.UUID
		for _, m := range toFold {
			foldIDs = append(foldIDs, m.ID)
			target := ""
			if m.To != "" {
				target = " -> @" + m.To
			}
			lines = append(lines, fmt.Sprintf("- [%s] %s%s: %s", m.Kind, m.From, target, truncateRunes(m.Body, 180)))
		}
		header := fmt.Sprintf("Checkpoint (%d messages compacted):", len(toFold))
		if sess != "" {
			header = fmt.Sprintf("Checkpoint [session=%s] (%d messages compacted):", sess, len(toFold))
		}
		summary := header + "\n" + strings.Join(lines, "\n")
		if s.llmBaseURL != "" && s.llmAPIKey != "" {
			scope := room
			if sess != "" {
				scope = room + " (session=" + sess + ")"
			}
			if aiSum, lerr := s.summarizeRoomWithLLM(ctx, scope, strings.Join(lines, "\n")); lerr == nil && strings.TrimSpace(aiSum) != "" {
				summary = header + "\n" + strings.TrimSpace(aiSum)
			}
		}
		batches = append(batches, foldBatch{session: sess, ids: foldIDs, summary: summary})
		totalFolded += len(foldIDs)
	}
	if len(batches) == 0 {
		return 0, nil
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
			return aerr
		}
		for _, b := range batches {
			for _, id := range b.ids {
				if _, uerr := tx.Exec(ctx, `
					UPDATE agent_room_messages
					SET status = 'done', metadata = metadata || '{"compacted":true}'::jsonb, updated_at = NOW()
					WHERE tenant_id = $1 AND id = $2 AND room = $3
				`, pc.TenantID, id, room); uerr != nil {
					return uerr
				}
			}
			metaMap := map[string]any{"folded_count": len(b.ids)}
			if b.session != "" {
				metaMap["session"] = b.session
			}
			metaBytes, _ := json.Marshal(metaMap)
			if _, e := tx.Exec(ctx, `
				INSERT INTO agent_room_messages (tenant_id, room, from_agent, to_agent, kind, status, body, metadata, actor_id)
				VALUES ($1, $2, 'xingyu-compactor', '', 'checkpoint', 'open', $3, $4::jsonb, $5)
			`, pc.TenantID, room, b.summary, string(metaBytes), pc.ActorID); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return totalFolded, nil
}

func (s *Server) summarizeRoomWithLLM(ctx context.Context, room, transcript string) (string, error) {
	model := s.llmModel
	if model == "" {
		model = "gpt-4o-mini"
	}
	reqBody := map[string]any{
		"model":       model,
		"temperature": 0,
		"messages": []map[string]string{
			{"role": "system", "content": "Compress this multi-agent war room transcript into a tight bulleted checkpoint (<= 220 words): Decisions made, Files/Artifacts changed, Open tasks/blockers. Omit chatter."},
			{"role": "user", "content": fmt.Sprintf("Room: %s\n\n%s", room, transcript)},
		},
	}
	b, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.llmBaseURL, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.llmAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := mcpLLMHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("llm %d", resp.StatusCode)
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", fmt.Errorf("empty llm summary")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (s *Server) handleRoomLease(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		Room        string `json:"room"`
		ResourceKey string `json:"resource_key"`
		AgentName   string `json:"agent_name"`
		Action      string `json:"action"` // acquire | renew | release
		TTLMinutes  int    `json:"ttl_minutes"`
		Note        string `json:"note"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	room := normalizeRoom(in.Room)
	rk := strings.TrimSpace(in.ResourceKey)
	agentName := strings.TrimSpace(in.AgentName)
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if rk == "" || agentName == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resource_key and agent_name are required", nil)
	}
	if action == "" {
		action = "acquire"
	}
	switch action {
	case "acquire", "renew", "release":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be acquire, renew or release", nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	ttl := in.TTLMinutes
	if ttl <= 0 {
		ttl = 15
	}
	if ttl > 120 {
		ttl = 120
	}

	if action == "release" {
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
				return aerr
			}
			_, e := tx.Exec(ctx, `DELETE FROM agent_resource_leases WHERE tenant_id = $1 AND room = $2 AND resource_key = $3 AND LOWER(holder_agent) = LOWER($4)`, pc.TenantID, room, rk, agentName)
			return e
		})
		if err == nil && s.sse != nil {
			s.broadcastRoomEvent(ctx, pc, room, "war_room.lease", map[string]any{"room": room, "resource_key": rk, "released": true})
		}
		return map[string]any{"room": room, "resource_key": rk, "released": true}, err
	}

	var expiresAt time.Time
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
			return aerr
		}
		// Check if someone else holds an unexpired lease
		var existingHolder string
		var existingExp time.Time
		qerr := tx.QueryRow(ctx, `
			SELECT holder_agent, expires_at FROM agent_resource_leases
			WHERE tenant_id = $1 AND room = $2 AND resource_key = $3 AND expires_at > NOW()
		`, pc.TenantID, room, rk).Scan(&existingHolder, &existingExp)
		if qerr == nil && !strings.EqualFold(existingHolder, agentName) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, fmt.Sprintf("resource %q is currently leased by %s until %s", rk, existingHolder, existingExp.Format(time.RFC3339)), nil)
		}
		return tx.QueryRow(ctx, `
			INSERT INTO agent_resource_leases (tenant_id, room, resource_key, holder_agent, note, expires_at)
			VALUES ($1, $2, $3, $4, $5, NOW() + ($6 || ' minutes')::interval)
			ON CONFLICT (tenant_id, room, resource_key) DO UPDATE
			SET holder_agent = EXCLUDED.holder_agent, note = EXCLUDED.note, expires_at = EXCLUDED.expires_at, updated_at = NOW()
			RETURNING expires_at
		`, pc.TenantID, room, rk, agentName, strings.TrimSpace(in.Note), fmt.Sprintf("%d", ttl)).Scan(&expiresAt)
	})
	if err != nil {
		return nil, err
	}
	if s.sse != nil {
		s.broadcastRoomEvent(ctx, pc, room, "war_room.lease", map[string]any{
			"room":         room,
			"resource_key": rk,
			"holder_agent": agentName,
			"leased":       true,
		})
	}
	return map[string]any{
		"room":         room,
		"resource_key": rk,
		"holder_agent": agentName,
		"expires_at":   expiresAt.Format(time.RFC3339),
		"leased":       true,
	}, nil
}

// WarRoomOverview returns a single compact Human-in-the-Loop snapshot: online PCs, active rooms, pending [NEED_DECISION]
// questions, active leases, recent ADR decisions, and knowledge health (including drifted docs).
func (s *Server) WarRoomOverview(ctx context.Context, pc *domain.PrincipalContext, room string) (map[string]any, error) {
	if s.appPool == nil {
		return map[string]any{"active_rooms": []any{}, "online_relays": []any{}, "pending_decisions": []any{}, "active_leases": []any{}, "recent_decisions": []any{}, "live_streams": s.ActiveWarRoomStreams(pc, room)}, nil
	}
	roomFilter := strings.TrimSpace(room)
	activeRooms := make([]string, 0)
	onlineRelays := make([]map[string]any, 0)
	pendingDecisions := make([]map[string]any, 0)
	activeLeases := make([]map[string]any, 0)
	recentDecisions := make([]map[string]any, 0)
	onlineHumans := make([]map[string]any, 0)
	boundRooms := map[string]bool{}
	allowedRooms := map[string]bool{}
	roomProjects := map[string]map[string]any{}

	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Project membership: rooms bound to a workspace are only visible to its members.
		if pc.ActorType == "user" {
			if brows, berr := tx.Query(ctx, `
				SELECT b.room, w.id, w.name,
				       0,
				       (w.owner_principal_id = $1 OR EXISTS (
				          SELECT 1 FROM acl_grants g
				          WHERE g.resource_type = 'workspace' AND g.resource_id = b.workspace_id
				            AND g.subject_type = 'user' AND g.subject_id = $1
				            AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
				            AND (g.expires_at IS NULL OR g.expires_at > NOW())
				       ))
				FROM agent_room_projects b JOIN workspaces w ON w.id = b.workspace_id
			`, pc.EffectiveUserID()); berr == nil {
				defer brows.Close()
				for brows.Next() {
					var rm, wsName string
					var wsID uuid.UUID
					var spaceCount int
					var ok bool
					if brows.Scan(&rm, &wsID, &wsName, &spaceCount, &ok) == nil {
						boundRooms[rm] = true
						allowedRooms[rm] = ok
						if ok {
							roomProjects[rm] = map[string]any{
								"workspace_id":   wsID.String(),
								"workspace_name": wsName,
								"space_count":    spaceCount,
							}
						}
					}
				}
				brows.Close()
			}
			if roomFilter != "" && boundRooms[roomFilter] && !allowedRooms[roomFilter] {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "not a member of this room's project", nil)
			}
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT DISTINCT room
			FROM agent_room_messages
			WHERE COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND ($1 = '' OR room = $1)
			ORDER BY room LIMIT 50
		`, roomFilter); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var rm string
				if rows.Scan(&rm) == nil && rm != "" {
					activeRooms = append(activeRooms, rm)
				}
			}
			rows.Close()
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT node_id, rooms, agents, rooms_meta, worktree_mode, safe_mode, last_seen_at
			FROM agent_relay_nodes
			WHERE status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds'
			ORDER BY last_seen_at DESC LIMIT 20
		`); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var nid string
				var rms, ags []string
				var mb []byte
				var wt, sf bool
				var seen time.Time
				if rows.Scan(&nid, &rms, &ags, &mb, &wt, &sf, &seen) == nil {
					var rm map[string]any
					_ = json.Unmarshal(mb, &rm)
					cleanMeta, agentStates := extractRelayAgentStates(rm)
					relayItem := map[string]any{
						"node_id": nid, "rooms": rms, "agents": ags, "rooms_meta": cleanMeta,
						"worktree_mode": wt, "safe_mode": sf, "last_seen_at": seen.Format(time.RFC3339),
					}
					if len(agentStates) > 0 {
						relayItem["agent_states"] = agentStates
					}
					onlineRelays = append(onlineRelays, relayItem)
				}
			}
			rows.Close()
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT id, room, from_agent, to_agent, body, created_at
			FROM agent_room_messages
			WHERE kind = 'question' AND status = 'open'
			  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND ($1 = '' OR room = $1)
			ORDER BY created_at DESC LIMIT 20
		`, roomFilter); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var rm, fromA, toA, body string
				var ts time.Time
				if rows.Scan(&id, &rm, &fromA, &toA, &body, &ts) == nil {
					pendingDecisions = append(pendingDecisions, map[string]any{
						"id": id, "room": rm, "from_agent": fromA, "to_agent": toA,
						"body": truncateRunes(body, 400), "at": ts.Format(time.RFC3339),
					})
				}
			}
			rows.Close()
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT room, resource_key, holder_agent, note, expires_at
			FROM agent_resource_leases
			WHERE expires_at > NOW() AND ($1 = '' OR room = $1)
			ORDER BY updated_at DESC LIMIT 30
		`, roomFilter); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var rm, rk, holder, note string
				var exp time.Time
				if rows.Scan(&rm, &rk, &holder, &note, &exp) == nil {
					activeLeases = append(activeLeases, map[string]any{
						"room": rm, "resource_key": rk, "holder_agent": holder, "note": note, "expires_at": exp.Format(time.RFC3339),
					})
				}
			}
			rows.Close()
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT id, room, from_agent, body, metadata, created_at
			FROM agent_room_messages
			WHERE kind = 'decision'
			  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND ($1 = '' OR room = $1)
			ORDER BY created_at DESC LIMIT 10
		`, roomFilter); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var rm, fromA, body string
				var mb []byte
				var ts time.Time
				if rows.Scan(&id, &rm, &fromA, &body, &mb, &ts) == nil {
					var mm map[string]any
					_ = json.Unmarshal(mb, &mm)
					item := map[string]any{"id": id, "room": rm, "from_agent": fromA, "body": truncateRunes(body, 220), "at": ts.Format(time.RFC3339)}
					if gc, ok := mm["git_commit"].(string); ok && gc != "" {
						item["git_commit"] = gc
					}
					if rej, ok := mm["rejected_alternatives"]; ok && rej != nil {
						item["rejected_alternatives"] = rej
					}
					recentDecisions = append(recentDecisions, item)
				}
			}
			rows.Close()
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, ''), pr.room, pr.status, pr.last_seen_at
			FROM agent_room_presence pr
			JOIN principals p ON p.id = pr.principal_id
			WHERE pr.last_seen_at > NOW() - INTERVAL '45 seconds' AND p.status = 'active'
			  AND ($1 = '' OR pr.room = $1)
			ORDER BY pr.last_seen_at DESC
			LIMIT 20
		`, roomFilter); qerr == nil {
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var name, handle, email, prRoom, prStatus string
				var seen time.Time
				if rows.Scan(&id, &name, &handle, &email, &prRoom, &prStatus, &seen) == nil {
					onlineHumans = append(onlineHumans, map[string]any{
						"id": id, "display_name": name, "handle": handle, "email": email,
						"room": prRoom, "status": prStatus, "online": true,
						"last_seen_at": seen.UTC().Format(time.RFC3339),
					})
				}
			}
			rows.Close()
		}
		// 项目知识空间在「作战实验室」空间树里按项目归属（与工作区绑定无关），
		// 合并进 room_projects，前端据此提示可同时删除的知识空间数量与文档数。
		if knowMap, kerr := s.projectKnowledgeMapTx(ctx, tx); kerr == nil {
			seenPk := map[*projectKnowledge]bool{}
			for _, pk := range knowMap {
				if seenPk[pk] {
					continue
				}
				seenPk[pk] = true
				entry := map[string]any{
					"workspace_id":   pk.WorkspaceID.String(),
					"workspace_name": pk.WorkspaceName,
					"space_count":    pk.SpaceCount,
					"document_count": pk.DocumentCount,
					"spaces":         pk.Spaces,
				}
				matched := false
				for existingKey, existing := range roomProjects {
					if pk.hasKey(existingKey) {
						for kk, vv := range entry {
							existing[kk] = vv
						}
						matched = true
					}
				}
				if !matched && len(pk.RoomKeys) > 0 && pk.RoomKeys[0] != "" {
					roomProjects[pk.RoomKeys[0]] = entry
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Hide rooms bound to projects the caller cannot access.
	canSee := func(rm string) bool { return !boundRooms[rm] || allowedRooms[rm] }
	if len(boundRooms) > 0 {
		rooms := activeRooms[:0]
		for _, rm := range activeRooms {
			if canSee(rm) {
				rooms = append(rooms, rm)
			}
		}
		activeRooms = rooms
		relays := onlineRelays[:0]
		for _, relay := range onlineRelays {
			if rms, ok := relay["rooms"].([]string); ok {
				vis := make([]string, 0, len(rms))
				for _, rm := range rms {
					if canSee(rm) {
						vis = append(vis, rm)
					}
				}
				if len(rms) > 0 && len(vis) == 0 {
					continue
				}
				relay["rooms"] = vis
			}
			relays = append(relays, relay)
		}
		onlineRelays = relays
		filterByRoom := func(items []map[string]any) []map[string]any {
			kept := items[:0]
			for _, it := range items {
				if rm, _ := it["room"].(string); canSee(rm) {
					kept = append(kept, it)
				}
			}
			return kept
		}
		pendingDecisions = filterByRoom(pendingDecisions)
		activeLeases = filterByRoom(activeLeases)
		recentDecisions = filterByRoom(recentDecisions)
		humans := onlineHumans[:0]
		for _, h := range onlineHumans {
			if rm, _ := h["room"].(string); canSee(rm) {
				humans = append(humans, h)
			}
		}
		onlineHumans = humans
	}
	health, _ := s.buildKnowledgeHealth(ctx, pc, 10)
	liveStreams := s.ActiveWarRoomStreams(pc, roomFilter)
	if len(boundRooms) > 0 {
		visibleStreams := liveStreams[:0]
		for _, st := range liveStreams {
			if canSee(st.Room) {
				visibleStreams = append(visibleStreams, st)
			}
		}
		liveStreams = visibleStreams
	}
	return map[string]any{
		"room_filter":       roomFilter,
		"room_projects":     roomProjects,
		"active_rooms":      activeRooms,
		"online_relays":     onlineRelays,
		"online_humans":     onlineHumans,
		"pending_decisions": pendingDecisions,
		"active_leases":     activeLeases,
		"recent_decisions":  recentDecisions,
		"knowledge_health":  health,
		"live_streams":      liveStreams,
	}, nil
}
