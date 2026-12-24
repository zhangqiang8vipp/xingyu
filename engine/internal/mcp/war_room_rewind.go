package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

type RewindRequest struct {
	Room        string `json:"room"`
	Session     string `json:"session"`
	Action      string `json:"action"` // rewind_to | retract_one | restore
	ToMessageID string `json:"to_message_id"`
	RetractID   string `json:"retract_id"`
	BatchID     string `json:"batch_id"`
	Mode        string `json:"mode"` // full | messages_and_docs | messages
	Reason      string `json:"reason"`
}

// rewindRetractUpdateSQL marks the messages retracted by room_rewind (rewind_to / retract_one).
// It also clears client_msg_id so the sender's idempotency key is released: a later send that
// reuses the key creates a fresh message instead of replaying the retracted tombstone
// (same rule as REST/MCP message retraction, master plan §24/§34).
const rewindRetractUpdateSQL = `
	UPDATE agent_room_messages
	SET status = 'done',
	    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
	        'retracted', true,
	        'prev_status', status,
	        'retract_batch_id', $2::text,
	        'retract_mode', $3::text,
	        'retracted_to_id', $4::text,
	        'retracted_at', NOW()
	    ),
	    client_msg_id = NULL,
	    updated_at = NOW()
	WHERE id = ANY($1::uuid[])
`

func slugifyRoomSQL(room string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(room)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= 0x4e00 && r <= 0x9fff) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "project"
	}
	return res
}

// Bounds applied by room_rewind before any DB access or message scan:
//   - rewindMaxRetractMessages caps how many messages one rewind_to / retract_one call may
//     retract; a larger rewind is rejected with 400 instead of loading an unbounded id array
//     and writing one giant checkpoint row;
//   - rewindReasonMaxChars caps the optional free-text reason stored on the checkpoint card;
//   - rewindBatchIDMaxBytes caps the restore batch_id (generated ids look like "rw-1a2b3c4d").
const (
	rewindMaxRetractMessages = 2000
	rewindReasonMaxChars     = 500
	rewindBatchIDMaxBytes    = 64
)

// HandleRoomRewind 实现多端协作“检查点撤回 / 时间旅行回退”与一键恢复：
//   - rewind_to  : 保留 to_message_id，将同房间同会话其后全部消息软作废，并联动回滚文档/下发本地 Relay 快照恢复单；
//   - retract_one: 撤回单条消息及挂靠其上的未闭合子消息；
//   - restore    : 按 batch_id 一键撤销回退（恢复被作废消息与文档版本）。
//
// 纯参数校验（room/session/reason/batch_id/action/mode）先于数据库可用性检查执行，畸形输入一律 400。
func (s *Server) HandleRoomRewind(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in RewindRequest
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.WrapError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", err)
	}
	if err := validateRoomKeyLength(in.Room); err != nil {
		return nil, err
	}
	sessArg, err := parseMCPBoundedToken("session", in.Session, 128)
	if err != nil {
		return nil, err
	}
	reasonArg, err := parseMCPTextNoControl("reason", in.Reason, rewindReasonMaxChars)
	if err != nil {
		return nil, err
	}
	in.Session = sessArg
	in.Reason = reasonArg
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		if strings.TrimSpace(in.BatchID) != "" && strings.TrimSpace(in.ToMessageID) == "" && strings.TrimSpace(in.RetractID) == "" {
			action = "restore"
		} else if strings.TrimSpace(in.RetractID) != "" && strings.TrimSpace(in.ToMessageID) == "" {
			action = "retract_one"
		} else {
			action = "rewind_to"
		}
	}
	if action != "rewind_to" && action != "retract_one" && action != "restore" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be rewind_to, retract_one, or restore", nil)
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	switch mode {
	case "", "full":
		mode = "full"
	case "messages_and_docs", "messages":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "mode must be full, messages_and_docs, or messages", nil)
	}
	batchArg := strings.TrimSpace(in.BatchID)
	if action == "restore" {
		if batchArg == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "batch_id is required for action=restore", nil)
		}
		if badBoundToken(batchArg, rewindBatchIDMaxBytes) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "batch_id must be at most 64 bytes without whitespace or control characters", nil)
		}
	} else if batchArg != "" && badBoundToken(batchArg, rewindBatchIDMaxBytes) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "batch_id must be at most 64 bytes without whitespace or control characters", nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if action == "restore" {
		return s.handleRoomRewindRestore(ctx, pc, batchArg, strings.TrimSpace(in.Room))
	}

	anchorRaw := strings.TrimSpace(in.ToMessageID)
	if action == "retract_one" {
		anchorRaw = strings.TrimSpace(in.RetractID)
	}
	anchorID, err := uuid.Parse(anchorRaw)
	if err != nil {
		return nil, domain.WrapError(http.StatusBadRequest, domain.ErrBadRequest, "valid to_message_id or retract_id UUID is required", err)
	}

	batchID := "rw-" + uuid.NewString()[:8]
	var room, sess, targetAgent, snapshotSHA, nativeSID string
	var turnWatermark int
	var cutoffTime time.Time
	var retractIDs []uuid.UUID
	var docIDs []uuid.UUID
	docSeen := map[uuid.UUID]bool{}
	var targetAnchorMeta map[string]any

	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var aRoom, aFrom, aTo string
		var aDocID *uuid.UUID
		var aMetaBytes []byte
		var aCreated time.Time
		qerr := tx.QueryRow(ctx, `
			SELECT room, from_agent, to_agent, document_id, metadata, created_at
			FROM agent_room_messages
			WHERE id = $1
		`, anchorID).Scan(&aRoom, &aFrom, &aTo, &aDocID, &aMetaBytes, &aCreated)
		if qerr != nil {
			if qerr == pgx.ErrNoRows {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "target message not found", nil)
			}
			return qerr
		}
		_ = json.Unmarshal(aMetaBytes, &targetAnchorMeta)
		room = strings.TrimSpace(in.Room)
		if room == "" {
			room = aRoom
		} else if room != aRoom {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "target message does not belong to specified room", nil)
		}
		// Bound rooms follow the workspace ACL: a writer-profile caller outside the room's
		// project must not be able to retract messages, rewind history or roll back documents.
		if aerr := s.authorizeRoomTx(ctx, tx, pc, room); aerr != nil {
			return aerr
		}

		sess = strings.TrimSpace(in.Session)
		if sess == "" && targetAnchorMeta != nil {
			if sv, ok := targetAnchorMeta["session"].(string); ok {
				sess = strings.TrimSpace(sv)
			}
		}

		extractCheckpoint := func(meta map[string]any, fallbackFrom, fallbackTo string) {
			if meta != nil {
				if v, ok := meta["snapshot_sha"].(string); ok && strings.TrimSpace(v) != "" {
					snapshotSHA = strings.TrimSpace(v)
				}
				if v, ok := meta["native_session_id"].(string); ok && strings.TrimSpace(v) != "" {
					nativeSID = strings.TrimSpace(v)
				}
				if v, ok := meta["turn_watermark"].(float64); ok && int(v) > 0 {
					turnWatermark = int(v)
				}
			}
			if targetAgent == "" {
				if fallbackFrom != "" && fallbackFrom != "human" && fallbackFrom != "orchestrator" {
					targetAgent = fallbackFrom
				} else if fallbackTo != "" && fallbackTo != "human" && fallbackTo != "orchestrator" {
					targetAgent = fallbackTo
				}
			}
		}

		if action == "rewind_to" {
			cutoffTime = aCreated
			extractCheckpoint(targetAnchorMeta, aFrom, aTo)
			rows, rerr := tx.Query(ctx, `
				SELECT id, document_id, from_agent, to_agent, metadata
				FROM agent_room_messages
				WHERE room = $1
				  AND ($2 = '' OR COALESCE(metadata->>'session', '') = $2)
				  AND created_at > $3
				  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
				  AND COALESCE((metadata->>'rewind_event')::boolean, FALSE) = FALSE
				ORDER BY created_at ASC, id ASC
				LIMIT $4
			`, room, sess, cutoffTime, rewindMaxRetractMessages+1)
			if rerr != nil {
				return rerr
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var dID *uuid.UUID
				var fA, tA string
				var mb []byte
				if rows.Scan(&id, &dID, &fA, &tA, &mb) == nil {
					retractIDs = append(retractIDs, id)
					if dID != nil && !docSeen[*dID] {
						docSeen[*dID] = true
						docIDs = append(docIDs, *dID)
					}
					if targetAgent == "" {
						if fA != "" && fA != "human" && fA != "orchestrator" {
							targetAgent = fA
						} else if tA != "" && tA != "human" && tA != "orchestrator" {
							targetAgent = tA
						}
					}
				}
			}
			rows.Close()
		} else {
			// retract_one: 撤回目标单条消息及其直属 reply_to_id 派生子消息，锚点时间回到其紧邻前驱
			cutoffTime = aCreated.Add(-time.Millisecond)
			var pFrom, pTo string
			var pMetaBytes []byte
			var pCreated time.Time
			if tx.QueryRow(ctx, `
				SELECT from_agent, to_agent, metadata, created_at
				FROM agent_room_messages
				WHERE room = $1
				  AND ($2 = '' OR COALESCE(metadata->>'session', '') = $2)
				  AND created_at < $3
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
				  AND COALESCE((metadata->>'rewind_event')::boolean, FALSE) = FALSE
				ORDER BY created_at DESC
				LIMIT 1
			`, room, sess, aCreated).Scan(&pFrom, &pTo, &pMetaBytes, &pCreated) == nil {
				var pMeta map[string]any
				_ = json.Unmarshal(pMetaBytes, &pMeta)
				cutoffTime = pCreated
				extractCheckpoint(pMeta, pFrom, pTo)
			} else {
				extractCheckpoint(nil, aFrom, aTo)
			}

			rows, rerr := tx.Query(ctx, `
				SELECT id, document_id
				FROM agent_room_messages
				WHERE room = $1
				  AND (id = $2 OR metadata->>'reply_to_id' = $3)
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
				  AND COALESCE((metadata->>'rewind_event')::boolean, FALSE) = FALSE
				ORDER BY created_at ASC, id ASC
				LIMIT $4
			`, room, anchorID, anchorID.String(), rewindMaxRetractMessages+1)
			if rerr != nil {
				return rerr
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var dID *uuid.UUID
				if rows.Scan(&id, &dID) == nil {
					retractIDs = append(retractIDs, id)
					if dID != nil && !docSeen[*dID] {
						docSeen[*dID] = true
						docIDs = append(docIDs, *dID)
					}
				}
			}
			rows.Close()
		}

		if len(retractIDs) > rewindMaxRetractMessages {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("too many messages to rewind (max %d); choose a later checkpoint or narrow the session", rewindMaxRetractMessages), nil)
		}
		if len(retractIDs) > 0 {
			if _, uerr := tx.Exec(ctx, rewindRetractUpdateSQL, retractIDs, batchID, mode, anchorID.String()); uerr != nil {
				return uerr
			}
		}

		// 若模式包含知识库文档回滚，顺带定位同房间一/二级空间下在截止时间之后新建或更新的文档
		if mode == "messages_and_docs" || mode == "full" {
			roomSlug := slugifyRoomSQL(room)
			drows, derr := tx.Query(ctx, `
				SELECT DISTINCT d.id
				FROM documents d
				JOIN spaces sp ON sp.id = d.space_id AND sp.deleted_at IS NULL
				WHERE d.deleted_at IS NULL
				  AND d.updated_at > $4
				  AND (
				      LOWER(sp.name) = LOWER($1)
				      OR LOWER(sp.slug) = $2
				      OR LOWER(sp.slug) = $3
				      OR sp.parent_space_id IN (
				          SELECT id FROM spaces WHERE deleted_at IS NULL AND (LOWER(name) = LOWER($1) OR LOWER(slug) = $2)
				      )
				  )
				LIMIT 40
			`, room, roomSlug, roomSlug+"-war-room-log", cutoffTime)
			if derr == nil {
				defer drows.Close()
				for drows.Next() {
					var did uuid.UUID
					if drows.Scan(&did) == nil && !docSeen[did] {
						docSeen[did] = true
						docIDs = append(docIDs, did)
					}
				}
				drows.Close()
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 第 4 层：回滚知识库文档版本（或将回退点后新建草稿归档）
	docRollbacks := make([]map[string]any, 0)
	if (mode == "messages_and_docs" || mode == "full") && s.docSvc != nil && len(docIDs) > 0 {
		for _, did := range docIDs {
			curDoc, gerr := s.docSvc.Get(ctx, pc, did)
			if gerr != nil || curDoc == nil {
				continue
			}
			var targetVer int
			_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, `
					SELECT COALESCE(MAX(version), 0)
					FROM document_versions
					WHERE document_id = $1 AND created_at <= $2
				`, did, cutoffTime).Scan(&targetVer)
			})
			if targetVer >= 1 && targetVer < curDoc.HeadVersion {
				if _, rerr := s.docSvc.RollbackVersion(ctx, pc, did, targetVer); rerr == nil {
					docRollbacks = append(docRollbacks, map[string]any{
						"document_id":        did.String(),
						"title":              curDoc.Title,
						"pre_rewind_version": curDoc.HeadVersion,
						"restored_version":   targetVer,
						"action":             "rollback",
					})
				}
			} else if targetVer == 0 && curDoc.CreatedAt.After(cutoffTime) && curDoc.LifecycleStatus == "active" {
				if _, aerr := s.docSvc.TransitionLifecycle(ctx, pc, did, "archive"); aerr == nil {
					docRollbacks = append(docRollbacks, map[string]any{
						"document_id": did.String(),
						"title":       curDoc.Title,
						"action":      "archived_new",
					})
				}
			}
		}
	}

	// 写入 checkpoint 控制/审计事件（full 模式设为 open 等待本地 Relay 执行代码与 CLI 会话回退）
	cpStatus := "done"
	if mode == "full" {
		cpStatus = "open"
	}
	abortedStrs := make([]string, len(retractIDs))
	for i, id := range retractIDs {
		abortedStrs[i] = id.String()
	}
	cpMeta := map[string]any{
		"rewind_event":      true,
		"batch_id":          batchID,
		"action":            action,
		"mode":              mode,
		"room":              room,
		"session":           sess,
		"target_message_id": anchorID.String(),
		"retracted_count":   len(retractIDs),
		"aborted_ids":       abortedStrs,
		"doc_rollbacks":     docRollbacks,
	}
	if snapshotSHA != "" {
		cpMeta["snapshot_sha"] = snapshotSHA
	}
	if turnWatermark > 0 {
		cpMeta["turn_watermark"] = turnWatermark
	}
	if nativeSID != "" {
		cpMeta["native_session_id"] = nativeSID
	}
	if targetAgent != "" {
		cpMeta["target_agent"] = targetAgent
	}
	if reason := strings.TrimSpace(in.Reason); reason != "" {
		cpMeta["reason"] = reason
	}
	cpBody := fmt.Sprintf(
		"[Checkpoint Rewind | batch=%s | mode=%s | retracted=%d | docs=%d]",
		batchID, mode, len(retractIDs), len(docRollbacks),
	)
	cpMetaBytes, _ := json.Marshal(cpMeta)

	var cpID uuid.UUID
	var cpCreated time.Time
	_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO agent_room_messages (tenant_id, room, from_agent, to_agent, kind, status, body, metadata, actor_id)
			VALUES ($1, $2, 'human', $3, 'checkpoint', $4, $5, $6::jsonb, $7)
			RETURNING id, created_at
		`, pc.TenantID, room, targetAgent, cpStatus, cpBody, string(cpMetaBytes), pc.ActorID).Scan(&cpID, &cpCreated)
	})

	if s.sse != nil {
		s.broadcastRoomEvent(ctx, pc, room, "war_room.rewind", map[string]any{
			"room":            room,
			"session":         sess,
			"batch_id":        batchID,
			"checkpoint_id":   cpID,
			"mode":            mode,
			"retracted_count": len(retractIDs),
			"snapshot_sha":    snapshotSHA,
		})
	}

	return map[string]any{
		"ok":                true,
		"batch_id":          batchID,
		"checkpoint_id":     cpID,
		"room":              room,
		"session":           sess,
		"action":            action,
		"mode":              mode,
		"target_message_id": anchorID.String(),
		"retracted_count":   len(retractIDs),
		"retracted_ids":     abortedStrs,
		"doc_rollbacks":     docRollbacks,
		"snapshot_sha":      snapshotSHA,
		"turn_watermark":    turnWatermark,
		"target_agent":      targetAgent,
		"native_session_id": nativeSID,
		"local_pending":     mode == "full",
	}, nil
}

func (s *Server) handleRoomRewindRestore(ctx context.Context, pc *domain.PrincipalContext, batchID, roomHint string) (any, error) {
	if batchID == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "batch_id is required for action=restore", nil)
	}
	var room string
	var restoredMsgs int
	var cpID uuid.UUID
	var docRollbacks []map[string]any

	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Collect every room touched by this batch (retracted messages plus the checkpoint card)
		// and authorize them before the first UPDATE so non-members cannot restore foreign rooms.
		authRooms := map[string]bool{}
		roomRows, rerr := tx.Query(ctx, `
			SELECT DISTINCT room FROM agent_room_messages
			WHERE metadata->>'retract_batch_id' = $1
			  AND ($2 = '' OR room = $2)
		`, batchID, roomHint)
		if rerr != nil {
			return rerr
		}
		for roomRows.Next() {
			var r string
			if serr := roomRows.Scan(&r); serr != nil {
				roomRows.Close()
				return serr
			}
			authRooms[r] = true
		}
		if rerr := roomRows.Err(); rerr != nil {
			roomRows.Close()
			return rerr
		}
		roomRows.Close()

		var cpFound bool
		var cpMeta []byte
		var cpRoom string
		qerr := tx.QueryRow(ctx, `
			SELECT id, room, metadata
			FROM agent_room_messages
			WHERE kind = 'checkpoint'
			  AND COALESCE((metadata->>'rewind_event')::boolean, FALSE) = TRUE
			  AND metadata->>'batch_id' = $1
			  AND ($2 = '' OR room = $2)
			LIMIT 1
		`, batchID, roomHint).Scan(&cpID, &cpRoom, &cpMeta)
		if qerr == nil {
			cpFound = true
			authRooms[cpRoom] = true
		} else if !errors.Is(qerr, pgx.ErrNoRows) {
			return qerr
		}
		for r := range authRooms {
			if aerr := s.authorizeRoomTx(ctx, tx, pc, r); aerr != nil {
				return aerr
			}
		}

		tag, uerr := tx.Exec(ctx, `
			UPDATE agent_room_messages
			SET status = CASE
			        WHEN kind = 'dispatch' THEN 'done'
			        WHEN metadata->>'prev_status' IN ('open', 'claimed', 'done') THEN metadata->>'prev_status'
			        ELSE 'done'
			    END,
			    metadata = metadata - 'retracted' - 'retract_batch_id' - 'retract_mode' - 'retracted_to_id' - 'retracted_at' - 'prev_status',
			    updated_at = NOW()
			WHERE metadata->>'retract_batch_id' = $1
			  AND ($2 = '' OR room = $2)
		`, batchID, roomHint)
		if uerr != nil {
			return uerr
		}
		restoredMsgs = int(tag.RowsAffected())

		if cpFound {
			room = cpRoom
			var cm map[string]any
			_ = json.Unmarshal(cpMeta, &cm)
			if rawDocs, ok := cm["doc_rollbacks"].([]any); ok {
				for _, item := range rawDocs {
					if m, ok2 := item.(map[string]any); ok2 {
						docRollbacks = append(docRollbacks, m)
					}
				}
			}
			_, _ = tx.Exec(ctx, `
				UPDATE agent_room_messages
				SET status = 'done',
				    metadata = metadata || '{"restored": true}'::jsonb,
				    updated_at = NOW()
				WHERE id = $1
			`, cpID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var restoredDocs int
	if s.docSvc != nil {
		for _, item := range docRollbacks {
			didStr, _ := item["document_id"].(string)
			did, perr := uuid.Parse(didStr)
			if perr != nil {
				continue
			}
			act, _ := item["action"].(string)
			if act == "rollback" {
				if preVerF, ok := item["pre_rewind_version"].(float64); ok && int(preVerF) >= 1 {
					if _, rerr := s.docSvc.RollbackVersion(ctx, pc, did, int(preVerF)); rerr == nil {
						restoredDocs++
					}
				}
			} else if act == "archived_new" {
				if _, rerr := s.docSvc.TransitionLifecycle(ctx, pc, did, "restore"); rerr == nil {
					restoredDocs++
				}
			}
		}
	}

	if s.sse != nil {
		s.broadcastRoomEvent(ctx, pc, room, "war_room.rewind_restored", map[string]any{
			"room":          room,
			"batch_id":      batchID,
			"restored_msgs": restoredMsgs,
			"restored_docs": restoredDocs,
		})
	}

	return map[string]any{
		"ok":                true,
		"batch_id":          batchID,
		"room":              room,
		"restored_messages": restoredMsgs,
		"restored_docs":     restoredDocs,
	}, nil
}
