package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	roomMaxArtifacts        = 20
	roomMaxMessageIDs       = 20
	roomArtifactNameMaxLen  = 200
	roomArtifactPathMaxLen  = 1024
	roomWaitDefaultTimeoutS = 120
	roomWaitMaxTimeoutS     = 240
	roomWaitDefaultPoll     = 12 * time.Second
	roomOpenBlockersLimit   = 10
	roomUnreadHintIDsLimit  = 10
)

// roomArtifact 描述消息携带的结构化交付产物元信息，供复审与测试方机读校验。
type roomArtifact struct {
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Size   *int64 `json:"size,omitempty"`
}

// parseMCPArtifacts 校验并规范化 room_post / conversation_send 的 artifacts 列表。
// 任何越界或非法格式在访问数据库前以 400 拒绝。
func parseMCPArtifacts(in []roomArtifact) ([]roomArtifact, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > roomMaxArtifacts {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("artifacts must contain at most %d items", roomMaxArtifacts), nil)
	}
	out := make([]roomArtifact, 0, len(in))
	for i, item := range in {
		name := strings.TrimSpace(item.Name)
		if name == "" || utf8.RuneCountInString(name) > roomArtifactNameMaxLen || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("artifacts[%d].name is required and must be at most %d characters without control characters", i, roomArtifactNameMaxLen), nil)
		}
		path := strings.TrimSpace(item.Path)
		if utf8.RuneCountInString(path) > roomArtifactPathMaxLen || strings.IndexFunc(path, unicode.IsControl) >= 0 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("artifacts[%d].path must be at most %d characters without control characters", i, roomArtifactPathMaxLen), nil)
		}
		sha := strings.ToLower(strings.TrimSpace(item.SHA256))
		if sha != "" && !isHexSHA256(sha) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("artifacts[%d].sha256 must be a 64-character hex string", i), nil)
		}
		var sizeCopy *int64
		if item.Size != nil {
			if *item.Size < 0 {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("artifacts[%d].size must be non-negative", i), nil)
			}
			v := *item.Size
			sizeCopy = &v
		}
		out = append(out, roomArtifact{
			Name:   name,
			Path:   path,
			SHA256: sha,
			Size:   sizeCopy,
		})
	}
	return out, nil
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func marshalArtifactsJSON(items []roomArtifact) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func unmarshalArtifactsJSON(raw []byte) []roomArtifact {
	if len(raw) == 0 || string(raw) == "[]" || string(raw) == "null" {
		return nil
	}
	var out []roomArtifact
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

// parseMCPMessageIDs 严格解析按 ID 读取全文的消息 UUID 列表，去重并限制最多 20 条。
func parseMCPMessageIDs(raw []string) ([]uuid.UUID, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > roomMaxMessageIDs {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("message_ids must contain at most %d items", roomMaxMessageIDs), nil)
	}
	out := make([]uuid.UUID, 0, len(raw))
	seen := make(map[uuid.UUID]bool, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_ids must contain valid uuids", nil)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// parseMCPResolvesID 解析可选的 resolves_id UUID。
func parseMCPResolvesID(raw string) (uuid.UUID, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resolves_id must be a uuid", nil)
	}
	return id, nil
}

func parseMCPRoomStatus(raw string, def string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return def, nil
	}
	switch v {
	case "active", "closed", "archived":
		return v, nil
	default:
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be active, closed, or archived", nil)
	}
}

func loadRoomStatusTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string) (string, error) {
	var st string
	err := tx.QueryRow(ctx, `
		SELECT status FROM agent_room_state
		WHERE tenant_id = $1 AND room = $2
	`, tenantID, room).Scan(&st)
	if errors.Is(err, pgx.ErrNoRows) {
		return "active", nil
	}
	if err != nil {
		return "active", err
	}
	if st == "" {
		return "active", nil
	}
	return st, nil
}

func upsertRoomStatusTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room, status, byAgent, reason string) (time.Time, error) {
	var updatedAt time.Time
	var closedAt any
	if status == "closed" || status == "archived" {
		now := time.Now().UTC()
		closedAt = now
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO agent_room_state (tenant_id, room, status, closed_by, close_reason, closed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		ON CONFLICT (tenant_id, room) DO UPDATE
		SET status = EXCLUDED.status,
		    closed_by = CASE WHEN EXCLUDED.status = 'active' THEN '' ELSE EXCLUDED.closed_by END,
		    close_reason = CASE WHEN EXCLUDED.status = 'active' THEN '' ELSE EXCLUDED.close_reason END,
		    closed_at = CASE WHEN EXCLUDED.status = 'active' THEN NULL ELSE COALESCE(EXCLUDED.closed_at, agent_room_state.closed_at) END,
		    updated_at = NOW()
		RETURNING updated_at
	`, tenantID, room, status, byAgent, reason, closedAt).Scan(&updatedAt)
	return updatedAt, err
}

func loadLatestMessageIDTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string) (string, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT id FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2
		  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`, tenantID, room).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// loadOpenBlockersTx 返回房间内尚未闭环的 dispatch/handoff/question/review 摘要（最老优先，最多 10 条）与总数。
// 当传入 forAgent 时，仅返回面向该 Agent 或广播的消息，避免把别人的 blocker 误当自己的待办。
func loadOpenBlockersTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string, forAgent string) ([]map[string]any, int, error) {
	var total int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2
		  AND kind IN ('dispatch', 'handoff', 'question', 'review')
		  AND status IN ('open', 'claimed')
		  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		  AND ($3 = '' OR LOWER(to_agent) = LOWER($3) OR to_agent = '' OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($3)))
	`, tenantID, room, forAgent).Scan(&total); err != nil {
		return []map[string]any{}, 0, err
	}
	out := make([]map[string]any, 0)
	if total == 0 {
		return out, 0, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT id, kind, status, from_agent, to_agent, to_agents, body, claimed_by_node, created_at
		FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2
		  AND kind IN ('dispatch', 'handoff', 'question', 'review')
		  AND status IN ('open', 'claimed')
		  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		  AND ($3 = '' OR LOWER(to_agent) = LOWER($3) OR to_agent = '' OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($3)))
		ORDER BY created_at ASC, id ASC
		LIMIT $4
	`, tenantID, room, forAgent, roomOpenBlockersLimit)
	if err != nil {
		return out, total, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var kind, status, fromA, toA, body, claimedBy string
		var toAs []string
		var ts time.Time
		if rows.Scan(&id, &kind, &status, &fromA, &toA, &toAs, &body, &claimedBy, &ts) == nil {
			item := map[string]any{
				"id":         id,
				"kind":       kind,
				"status":     status,
				"from_agent": fromA,
				"summary":    truncateRunes(strings.ReplaceAll(body, "\n", " "), 120),
				"at":         ts.Format(time.RFC3339),
			}
			if toA != "" {
				item["to_agent"] = toA
			}
			if len(toAs) > 0 {
				item["to_agents"] = toAs
			}
			if claimedBy != "" {
				item["claimed_by_node"] = claimedBy
			}
			out = append(out, item)
		}
	}
	return out, total, rows.Err()
}

// loadSenderUnreadHintTx 在发帖前计算 from_agent 在该房间内遗留的未读消息数与最多 10 条 ID（最老优先）。
// 优先采用 agent:<from_agent> 已保存的读游标；若尚未初始化读游标，则退回到发送者上一条发言位置，避免把整间历史全算成未读。
func loadSenderUnreadHintTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room, fromAgent string, pc *domain.PrincipalContext) ([]string, int, error) {
	if fromAgent == "" || strings.EqualFold(fromAgent, "agent") {
		return nil, 0, nil
	}
	readerKey := resolveRoomReaderKey(pc, fromAgent, "")
	var anchorAt time.Time
	var anchorID uuid.UUID
	hasAnchor := false
	err := tx.QueryRow(ctx, `
		SELECT m.created_at, m.id
		FROM agent_room_read_state rs
		JOIN agent_room_messages m ON m.tenant_id = rs.tenant_id AND m.id = rs.last_read_id
		WHERE rs.tenant_id = $1 AND rs.room = $2 AND rs.reader = $3
	`, tenantID, room, readerKey).Scan(&anchorAt, &anchorID)
	if err == nil {
		hasAnchor = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, err
	}
	if !hasAnchor {
		err = tx.QueryRow(ctx, `
			SELECT created_at, id FROM agent_room_messages
			WHERE tenant_id = $1 AND room = $2 AND LOWER(from_agent) = LOWER($3)
			ORDER BY created_at DESC, id DESC
			LIMIT 1
		`, tenantID, room, fromAgent).Scan(&anchorAt, &anchorID)
		if err == nil {
			hasAnchor = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, err
		}
	}
	if !hasAnchor {
		return nil, 0, nil
	}
	var total int
	err = tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2
		  AND LOWER(from_agent) <> LOWER($3)
		  AND (LOWER(to_agent) = LOWER($3) OR (to_agent = '' AND cardinality(to_agents) = 0) OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($3)))
		  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		  AND (created_at, id) > ($4, $5)
	`, tenantID, room, fromAgent, anchorAt, anchorID).Scan(&total)
	if err != nil || total == 0 {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2
		  AND LOWER(from_agent) <> LOWER($3)
		  AND (LOWER(to_agent) = LOWER($3) OR (to_agent = '' AND cardinality(to_agents) = 0) OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($3)))
		  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		  AND (created_at, id) > ($4, $5)
		ORDER BY created_at ASC, id ASC
		LIMIT $6
	`, tenantID, room, fromAgent, anchorAt, anchorID, roomUnreadHintIDsLimit)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	ids := make([]string, 0, roomUnreadHintIDsLimit)
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			ids = append(ids, id.String())
		}
	}
	return ids, total, rows.Err()
}

// resolveRoomMessageTx 显式闭环同房间内的目标消息，写入 resolved_by_* 元数据并将 status 置为 done。
func resolveRoomMessageTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string, resolvesID, resolvedByID uuid.UUID, byAgent string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	tag, err := tx.Exec(ctx, `
		UPDATE agent_room_messages
		SET status = 'done',
		    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
		        'resolved_by_id', $4::text,
		        'resolved_by_agent', $5::text,
		        'resolved_at', $6::text
		    ),
		    updated_at = NOW()
		WHERE tenant_id = $1 AND room = $2 AND id = $3
	`, tenantID, room, resolvesID, resolvedByID.String(), byAgent, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "resolves_id message not found in this room", nil)
	}
	return nil
}

// roomReadMessageItem 将消息行组装为 room_read 返回项，按需附带引用、闭环 ID 与结构化产物。
func roomReadMessageItem(id uuid.UUID, fromA, toA string, toAs []string, kind, status string, docID *uuid.UUID, body string, full bool, maxBody int, claimedBy, tgtNode, clientMsgKey string, resolvesID *uuid.UUID, artifactsBytes, metaBytes []byte, ts time.Time) map[string]any {
	var metaMap map[string]any
	_ = json.Unmarshal(metaBytes, &metaMap)
	bodyOut := body
	bodyTruncated := false
	if !full && len([]rune(body)) > maxBody {
		bodyOut = truncateRunes(body, maxBody)
		bodyTruncated = true
	}
	item := map[string]any{
		"id":         id,
		"from_agent": fromA,
		"kind":       kind,
		"status":     status,
		"body":       bodyOut,
		"at":         ts.Format(time.RFC3339),
	}
	if bodyTruncated {
		item["truncated"] = true
	}
	if toA != "" {
		item["to_agent"] = toA
	}
	if len(toAs) > 0 {
		item["to_agents"] = toAs
	}
	if toA == "" && len(toAs) == 0 {
		item["broadcast"] = true
	}
	if tgtNode != "" {
		item["target_node"] = tgtNode
	}
	if claimedBy != "" {
		item["claimed_by_node"] = claimedBy
	}
	if resolvesID != nil && *resolvesID != uuid.Nil {
		item["resolves_id"] = resolvesID.String()
	}
	if arts := unmarshalArtifactsJSON(artifactsBytes); len(arts) > 0 {
		item["artifacts"] = arts
	}
	if metaMap != nil {
		for _, k := range []string{"session", "session_title", "native_session_id", "model", "effort", "snapshot_sha", "reply_to_id", "resolved_by_id", "resolved_by_agent", "resolved_at", "edited_at", "retract_batch_id"} {
			if v, ok := metaMap[k].(string); ok && v != "" {
				item[k] = v
			}
		}
		for _, k := range []string{"auto_attach", "retracted"} {
			if v, ok := metaMap[k].(bool); ok && v {
				item[k] = true
			}
		}
		for _, k := range []string{"turn_watermark", "edit_count"} {
			if v, ok := metaMap[k].(float64); ok && int(v) > 0 {
				item[k] = int(v)
			}
		}
		for _, k := range []string{"references", "sources"} {
			if v, ok := metaMap[k].([]any); ok && len(v) > 0 {
				item[k] = v
			}
		}
	}
	if clientMsgKey != "" {
		item["client_msg_id"] = clientMsgKey
	}
	if docID != nil {
		item["document_id"] = docID
	}
	return item
}

func (s *Server) roomReadByIDsTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string, ids []uuid.UUID, full bool, maxBody int) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, from_agent, to_agent, to_agents, kind, status, document_id, body, claimed_by_node, target_node,
		       metadata, created_at, COALESCE(client_msg_id, ''), resolves_id, COALESCE(artifacts, '[]'::jsonb)
		FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2 AND id = ANY($3::uuid[])
		ORDER BY created_at ASC, id ASC
	`, tenantID, room, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var fromA, toA, kind, status, body, claimedBy, tgtNode, clientMsgKey string
		var toAs []string
		var docID, resolvesID *uuid.UUID
		var metaBytes, artifactsBytes []byte
		var ts time.Time
		if rows.Scan(&id, &fromA, &toA, &toAs, &kind, &status, &docID, &body, &claimedBy, &tgtNode, &metaBytes, &ts, &clientMsgKey, &resolvesID, &artifactsBytes) == nil {
			out = append(out, roomReadMessageItem(id, fromA, toA, toAs, kind, status, docID, body, full, maxBody, claimedBy, tgtNode, clientMsgKey, resolvesID, artifactsBytes, metaBytes, ts))
		}
	}
	return out, rows.Err()
}

// closeRoomBlockersTx 房间关闭/归档时自动收口仍处于 open/claimed 的阻塞项（dispatch/handoff/question/review）。
func closeRoomBlockersTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string, resolvedByID uuid.UUID, byAgent, status string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	meta := map[string]any{
		"resolved_by_agent": byAgent,
		"resolved_at":       now,
		"resolved_reason":   "room_" + status,
	}
	if resolvedByID != uuid.Nil {
		meta["resolved_by_id"] = resolvedByID.String()
	}
	metaJSON, _ := json.Marshal(meta)
	tag, err := tx.Exec(ctx, `
		UPDATE agent_room_messages
		SET status = 'done',
		    metadata = COALESCE(metadata, '{}'::jsonb) || $3::jsonb,
		    updated_at = NOW()
		WHERE tenant_id = $1 AND room = $2
		  AND kind IN ('dispatch', 'handoff', 'question', 'review')
		  AND status IN ('open', 'claimed')
		  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
	`, tenantID, room, string(metaJSON))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// handleRoomClose 显式变更作战室生命周期状态（closed / archived / active），并可选写入一条收官消息。
func (s *Server) handleRoomClose(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		Room      string `json:"room"`
		Status    string `json:"status"`
		FromAgent string `json:"from_agent"`
		Reason    string `json:"reason"`
		Summary   string `json:"summary"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
	}
	status, stErr := parseMCPRoomStatus(in.Status, "closed")
	if stErr != nil {
		return nil, stErr
	}
	fromAgent, fromErr := parseMCPAgentHandle("from_agent", in.FromAgent)
	if fromErr != nil {
		return nil, fromErr
	}
	if fromAgent == "" {
		fromAgent = "agent"
	}
	reason, reasonErr := parseMCPBoundedText("reason", in.Reason, 500)
	if reasonErr != nil {
		return nil, reasonErr
	}
	summary := strings.TrimSpace(in.Summary)
	if len(summary) > roomPostBodyMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("summary must be at most %d bytes", roomPostBodyMaxBytes), nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	room := normalizeRoom(in.Room)
	var updatedAt time.Time
	var msgID uuid.UUID
	var boundConvID uuid.UUID
	var latestID string
	var closedBlockers int64
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Bound rooms follow the workspace ACL inside the same transaction so a non-member
		// cannot change room status or post a close summary before authorization completes.
		if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
			return aerr
		}
		postBody := summary
		if postBody == "" && (status == "closed" || status == "archived") {
			if reason != "" {
				postBody = reason
			} else {
				postBody = fmt.Sprintf("Room marked %s.", status)
			}
		}
		var convPtr *uuid.UUID
		if postBody != "" {
			var convID uuid.UUID
			qerr := tx.QueryRow(ctx, `
				SELECT id FROM agent_conversations
				WHERE tenant_id = $1 AND room = $2 AND deleted_at IS NULL
			`, pc.TenantID, room).Scan(&convID)
			if qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
			if convID != uuid.Nil {
				// The close summary is a conversation-bound room message: apply the same
				// archived/readonly/muted/muted-all/slow-mode gates as room_post. Rejection
				// rolls back the whole transaction, including the room status change.
				if gerr := enforceConversationPostGatesTx(ctx, tx, pc, convID, fromAgent); gerr != nil {
					return gerr
				}
				boundConvID = convID
				convPtr = &convID
			}
		}
		var uerr error
		updatedAt, uerr = upsertRoomStatusTx(ctx, tx, pc.TenantID, room, status, fromAgent, reason)
		if uerr != nil {
			return uerr
		}
		if postBody != "" {
			metaJSON, _ := json.Marshal(map[string]any{"room_status": status})
			if merr := tx.QueryRow(ctx, `
				INSERT INTO agent_room_messages (tenant_id, room, from_agent, to_agent, to_agents, mentions, target_node, kind, status, body, metadata, actor_id, conversation_id)
				VALUES ($1, $2, $3, '', '{}', '{}', '', 'close', 'done', $4, $5::jsonb, $6, $7)
				RETURNING id
			`, pc.TenantID, room, fromAgent, postBody, string(metaJSON), pc.ActorID, convPtr).Scan(&msgID); merr != nil {
				return merr
			}
			if convPtr != nil {
				if _, cerr := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, boundConvID); cerr != nil {
					return cerr
				}
			}
		}
		if status == "closed" || status == "archived" {
			var cerr error
			closedBlockers, cerr = closeRoomBlockersTx(ctx, tx, pc.TenantID, room, msgID, fromAgent, status)
			if cerr != nil {
				return cerr
			}
		}
		latestID, uerr = loadLatestMessageIDTx(ctx, tx, pc.TenantID, room)
		return uerr
	})
	if err != nil {
		return nil, err
	}
	if msgID != uuid.Nil && boundConvID != uuid.Nil {
		s.broadcastConversationEvent(ctx, pc, boundConvID, "conversation.message", map[string]any{
			"conversation_id": boundConvID.String(),
			"room":            room,
			"message_id":      msgID.String(),
			"kind":            "close",
			"from_agent":      fromAgent,
			"to_agent":        "",
			"to_agents":       []string{},
			"broadcast":       true,
			"at":              updatedAt,
		})
	}
	statusPayload := map[string]any{
		"room":        room,
		"room_status": status,
		"closed_by":   fromAgent,
		"reason":      reason,
	}
	if status == "closed" || status == "archived" {
		statusPayload["closed_blockers_count"] = closedBlockers
	}
	if s.sse != nil {
		s.broadcastRoomEvent(ctx, pc, room, warRoomStatusWebhookEvent, statusPayload)
	}
	s.notifyRoomWaiters(room)
	s.emitWarRoomEventWebhook(ctx, pc.TenantID, warRoomStatusWebhookEvent, msgID, statusPayload, updatedAt)
	out := map[string]any{
		"room":              room,
		"room_status":       status,
		"updated_by":        fromAgent,
		"updated_at":        updatedAt.UTC().Format(time.RFC3339),
		"latest_message_id": latestID,
	}
	if status == "closed" || status == "archived" {
		out["closed_blockers_count"] = closedBlockers
	}
	if reason != "" {
		out["reason"] = reason
	}
	if msgID != uuid.Nil {
		out["message_id"] = msgID.String()
	}
	return out, nil
}

// subscribeRoomWait 注册进程内按房间的门铃通知通道；返回只读通道与幂等取消函数。
func (s *Server) subscribeRoomWait(room string) (<-chan struct{}, func()) {
	key := strings.ToLower(normalizeRoom(room))
	ch := make(chan struct{}, 1)
	s.waitMu.Lock()
	if s.roomWaiters == nil {
		s.roomWaiters = make(map[string]map[chan struct{}]struct{})
	}
	bucket := s.roomWaiters[key]
	if bucket == nil {
		bucket = make(map[chan struct{}]struct{})
		s.roomWaiters[key] = bucket
	}
	bucket[ch] = struct{}{}
	s.waitMu.Unlock()
	unsub := func() {
		s.waitMu.Lock()
		if b := s.roomWaiters[key]; b != nil {
			delete(b, ch)
			if len(b) == 0 {
				delete(s.roomWaiters, key)
			}
		}
		s.waitMu.Unlock()
	}
	return ch, unsub
}

// notifyRoomWaiters 非阻塞唤醒同房间内挂起的 room_wait 监听者（零数据库轮询延迟）。
func (s *Server) notifyRoomWaiters(room string) {
	if s == nil {
		return
	}
	key := strings.ToLower(normalizeRoom(room))
	s.waitMu.Lock()
	bucket := s.roomWaiters[key]
	for ch := range bucket {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.waitMu.Unlock()
}

// NotifyRoomWaiters exposes the in-process room_wait doorbell to non-MCP write adapters (such as
// the A2A JSON-RPC endpoint) so a successful room post wakes blocked waiters like room_post does.
func (s *Server) NotifyRoomWaiters(room string) {
	s.notifyRoomWaiters(room)
}

// handleRoomWait 阻塞等待匹配 @for_agent 或广播的新消息（零轮询 token 消耗）。
// 若房间已收官（closed/archived）会立即退出；超时正常返回 timed_out=true 与空 messages，不抛错。
func (s *Server) handleRoomWait(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Room         string `json:"room"`
		ForAgent     string `json:"for_agent"`
		Reader       string `json:"reader"`
		After        string `json:"after"`
		Timeout      *int   `json:"timeout"`
		Limit        *int   `json:"limit"`
		MaxBodyChars *int   `json:"max_body_chars"`
		Full         bool   `json:"full"`
		MarkRead     bool   `json:"mark_read"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
	}
	timeoutS, tErr := parseMCPRange("timeout", in.Timeout, roomWaitDefaultTimeoutS, 1, roomWaitMaxTimeoutS)
	if tErr != nil {
		return nil, tErr
	}
	limit, lErr := parseMCPLimit(in.Limit, 15, 50)
	if lErr != nil {
		return nil, lErr
	}
	maxBody, mErr := parseMCPRange("max_body_chars", in.MaxBodyChars, 480, 1, 4000)
	if mErr != nil {
		return nil, mErr
	}
	forAgent, faErr := parseMCPAgentHandle("for_agent", in.ForAgent)
	if faErr != nil {
		return nil, faErr
	}
	readerName, rdErr := parseMCPReaderCursor(in.Reader)
	if rdErr != nil {
		return nil, rdErr
	}
	readerKey := resolveRoomReaderKey(pc, forAgent, readerName)
	room := normalizeRoom(in.Room)
	afterRaw := strings.TrimSpace(in.After)
	var explicitAfter uuid.UUID
	if afterRaw != "" {
		parsed, perr := uuid.Parse(afterRaw)
		if perr != nil || parsed == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "after must be a uuid", nil)
		}
		explicitAfter = parsed
	}
	if s.appPool == nil {
		return map[string]any{
			"room":              room,
			"timed_out":         true,
			"room_status":       "active",
			"latest_message_id": "",
			"messages":          []any{},
			"reader":            readerKey,
			"unread_remaining":  0,
			"waited_ms":         0,
		}, nil
	}
	if err := s.authorizeRoom(ctx, pc, room); err != nil {
		return nil, err
	}

	pollInterval := s.waitPollInterval
	if pollInterval <= 0 {
		pollInterval = roomWaitDefaultPoll
	}
	started := time.Now()
	deadline := started.Add(time.Duration(timeoutS) * time.Second)

	// 若未传 after 且未保存读游标，则以当前最新消息作为基线，避免把历史消息当成新通知立刻返回。
	var anchorAt time.Time
	var anchorID uuid.UUID
	hasAnchor := false
	baselineInit := false

	check := func() (map[string]any, bool, error) {
		var res map[string]any
		done := false
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			roomStatus, stErr := loadRoomStatusTx(ctx, tx, pc.TenantID, room)
			if stErr != nil {
				return stErr
			}
			latestID, latErr := loadLatestMessageIDTx(ctx, tx, pc.TenantID, room)
			if latErr != nil {
				return latErr
			}
			if !baselineInit {
				if explicitAfter != uuid.Nil {
					if cerr := tx.QueryRow(ctx, `
						SELECT created_at, id FROM agent_room_messages
						WHERE tenant_id = $1 AND room = $2 AND id = $3
					`, pc.TenantID, room, explicitAfter).Scan(&anchorAt, &anchorID); cerr != nil {
						return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "after cursor message not found in this room", nil)
					}
					hasAnchor = true
				} else {
					var storedID *uuid.UUID
					if rerr := tx.QueryRow(ctx, `
						SELECT m.created_at, m.id
						FROM agent_room_read_state rs
						JOIN agent_room_messages m ON m.tenant_id = rs.tenant_id AND m.id = rs.last_read_id
						WHERE rs.tenant_id = $1 AND rs.room = $2 AND rs.reader = $3
					`, pc.TenantID, room, readerKey).Scan(&anchorAt, &anchorID); rerr == nil {
						hasAnchor = true
						storedID = &anchorID
					} else if errors.Is(rerr, pgx.ErrNoRows) {
						if lerr := tx.QueryRow(ctx, `
							SELECT created_at, id FROM agent_room_messages
							WHERE tenant_id = $1 AND room = $2
							  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
							  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
							ORDER BY created_at DESC, id DESC
							LIMIT 1
						`, pc.TenantID, room).Scan(&anchorAt, &anchorID); lerr == nil {
							hasAnchor = true
						}
					} else {
						return rerr
					}
					_ = storedID
				}
				baselineInit = true
			}

			where := []string{
				"tenant_id = $1",
				"room = $2",
				"($3 = '' OR (LOWER(from_agent) <> LOWER($3) AND (LOWER(to_agent) = LOWER($3) OR (to_agent = '' AND cardinality(to_agents) = 0) OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($3)))))",
				"COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE",
				"COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE",
			}
			args := []any{pc.TenantID, room, forAgent}
			if hasAnchor {
				where = append(where, fmt.Sprintf("(created_at, id) > ($%d, $%d)", len(args)+1, len(args)+2))
				args = append(args, anchorAt, anchorID)
			}
			args = append(args, limit+1)
			rows, qerr := tx.Query(ctx, fmt.Sprintf(`
				SELECT id, from_agent, to_agent, to_agents, kind, status, document_id, body, claimed_by_node, target_node,
				       metadata, created_at, COALESCE(client_msg_id, ''), resolves_id, COALESCE(artifacts, '[]'::jsonb)
				FROM agent_room_messages
				WHERE %s
				ORDER BY created_at ASC, id ASC
				LIMIT $%d
			`, strings.Join(where, " AND "), len(args)), args...)
			if qerr != nil {
				return qerr
			}
			defer rows.Close()
			msgs := make([]map[string]any, 0)
			var newestID uuid.UUID
			for rows.Next() {
				var id uuid.UUID
				var fromA, toA, kind, status, body, claimedBy, tgtNode, clientMsgKey string
				var toAs []string
				var docID, resolvesID *uuid.UUID
				var metaBytes, artifactsBytes []byte
				var ts time.Time
				if rows.Scan(&id, &fromA, &toA, &toAs, &kind, &status, &docID, &body, &claimedBy, &tgtNode, &metaBytes, &ts, &clientMsgKey, &resolvesID, &artifactsBytes) == nil {
					msgs = append(msgs, roomReadMessageItem(id, fromA, toA, toAs, kind, status, docID, body, in.Full, maxBody, claimedBy, tgtNode, clientMsgKey, resolvesID, artifactsBytes, metaBytes, ts))
				}
			}
			rows.Close()

			hasMore := false
			if len(msgs) > limit {
				hasMore = true
				msgs = msgs[:limit]
			}
			if len(msgs) > 0 {
				newestID, _ = msgs[len(msgs)-1]["id"].(uuid.UUID)
				if in.MarkRead && newestID != uuid.Nil {
					_, _ = tx.Exec(ctx, `
						INSERT INTO agent_room_read_state (tenant_id, room, reader, last_read_at, last_read_id)
						SELECT $1, $2, $3, created_at, id FROM agent_room_messages WHERE id = $4
						ON CONFLICT (tenant_id, room, reader) DO UPDATE
						SET last_read_at = EXCLUDED.last_read_at, last_read_id = EXCLUDED.last_read_id, updated_at = NOW()
						WHERE EXCLUDED.last_read_at >= agent_room_read_state.last_read_at
					`, pc.TenantID, room, readerKey, newestID)
				}
			}
			roomClosed := roomStatus != "active"
			if len(msgs) > 0 || roomClosed {
				done = true
				readCursor := ""
				if in.MarkRead && newestID != uuid.Nil {
					readCursor = newestID.String()
				} else if hasAnchor && anchorID != uuid.Nil {
					readCursor = anchorID.String()
				}
				res = map[string]any{
					"room":              room,
					"timed_out":         false,
					"room_status":       roomStatus,
					"room_closed":       roomClosed,
					"latest_message_id": latestID,
					"total":             len(msgs),
					"has_more":          hasMore,
					"messages":          msgs,
					"reader":            readerKey,
					"read_cursor":       readCursor,
					"waited_ms":         time.Since(started).Milliseconds(),
				}
				return nil
			}
			res = map[string]any{
				"room":              room,
				"timed_out":         true,
				"room_status":       roomStatus,
				"room_closed":       false,
				"latest_message_id": latestID,
				"total":             0,
				"has_more":          false,
				"messages":          []map[string]any{},
				"reader":            readerKey,
				"read_cursor": func() string {
					if hasAnchor && anchorID != uuid.Nil {
						return anchorID.String()
					}
					return ""
				}(),
				"waited_ms": time.Since(started).Milliseconds(),
			}
			return nil
		})
		return res, done, err
	}

	// 先注册内存门铃再做首次查库，防止查库与阻塞之间的丢唤醒竞态。
	notifyCh, unsubWait := s.subscribeRoomWait(room)
	defer unsubWait()

	lastRes, done, err := check()
	if err != nil || done {
		return lastRes, err
	}
	timer := time.NewTimer(pollInterval)
	defer timer.Stop()
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			lastRes["waited_ms"] = time.Since(started).Milliseconds()
			return lastRes, nil
		}
		waitDur := pollInterval
		if remaining < waitDur {
			waitDur = remaining
		}
		timer.Reset(waitDur)
		select {
		case <-ctx.Done():
			lastRes["waited_ms"] = time.Since(started).Milliseconds()
			return lastRes, nil
		case <-notifyCh:
			nextRes, nextDone, nextErr := check()
			if nextErr != nil {
				return nil, nextErr
			}
			lastRes = nextRes
			if nextDone {
				return lastRes, nil
			}
		case <-timer.C:
			nextRes, nextDone, nextErr := check()
			if nextErr != nil {
				return nil, nextErr
			}
			lastRes = nextRes
			if nextDone {
				return lastRes, nil
			}
		}
	}
}
