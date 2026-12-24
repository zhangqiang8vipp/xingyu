package mcp

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// DeleteRoom 删除工作室项目（房间）：清空消息、文件锁、成员绑定与在线状态。
// 当 deleteKnowledge 为 true 时，同时删除该项目在「工作室」空间树（兼容历史「作战实验室」）下的知识空间子树
// （Tier 1 项目空间 + Tier 2 自动记录子空间及其嵌套空间、全部文档与检索分块）。
// 注意：知识空间按项目空间树归属，不会删除或归档整个工作区（一个工作区承载多个项目）。
// 该破坏性分支需要调用者输入完整房间名作为 confirmName，并对目标工作区具备管理员权限。
// 入参（房间键、调用者、房间名）校验先于连接池判空，nil 调用者返回 401 (§151)。
func (s *Server) DeleteRoom(ctx context.Context, pc *domain.PrincipalContext, room string, deleteKnowledge bool, confirmName string) (map[string]any, error) {
	if err := validateRoomKeyLength(room); err != nil {
		return nil, err
	}
	if pc == nil {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	if pc.ActorType != "user" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "human account required", nil)
	}
	raw := strings.TrimSpace(room)
	if raw == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room is required", nil)
	}
	room = normalizeRoom(raw)
	if s == nil || s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}

	out := map[string]any{
		"ok":                 true,
		"room":               room,
		"delete_knowledge":   deleteKnowledge,
		"deleted_messages":   0,
		"deleted_spaces":     0,
		"deleted_documents":  0,
		"deleted_bindings":   0,
		"workspace_id":       "",
		"workspace_name":     "",
		"workspace_archived": false,
	}
	aud := roomAudience{}

	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		wsID, err := s.roomWorkspaceTx(ctx, tx, room)
		if err != nil {
			return err
		}
		if wsID != uuid.Nil {
			role, err := workspaceRoleTx(ctx, tx, pc, wsID)
			if err != nil {
				return err
			}
			if !roleAllowsAdmin(role) {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "只有项目负责人或管理员可以删除项目", nil)
			}
			recipients, rerr := roomWorkspaceRecipientsTx(ctx, tx, wsID)
			if rerr != nil {
				return rerr
			}
			aud = roomAudience{bound: true, recipients: recipients}
		} else if !pc.HasScope("admin:manage") {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "没有删除项目的权限", nil)
		}

		if deleteKnowledge {
			if strings.TrimSpace(confirmName) != room {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "确认名称不匹配，请输入完整项目名后再删除", nil)
			}
			pk, err := s.findProjectKnowledgeTx(ctx, tx, room)
			if err != nil {
				return err
			}
			if pk == nil || len(pk.AllIDs) == 0 {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "未找到该项目对应的知识空间（工作室项目空间），请确认项目名后再试", nil)
			}
			// 逐个工作区校验管理员权限，避免跨工作区误删
			checked := map[uuid.UUID]bool{}
			for _, nid := range pk.AllIDs {
				var targetWS uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT workspace_id FROM spaces WHERE id = $1`, nid).Scan(&targetWS); err != nil {
					return err
				}
				if checked[targetWS] {
					continue
				}
				checked[targetWS] = true
				role, err := workspaceRoleTx(ctx, tx, pc, targetWS)
				if err != nil {
					return err
				}
				if !roleAllowsAdmin(role) {
					return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "只有项目负责人或管理员可以删除知识空间", nil)
				}
			}
			out["workspace_id"] = pk.WorkspaceID.String()
			out["workspace_name"] = pk.WorkspaceName

			// 清理检索分块（chunk_embeddings 级联删除），使 MCP 检索立即看不到这些知识。
			if _, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE space_id = ANY($1::uuid[])`, pk.AllIDs); err != nil {
				return err
			}
			docTag, err := tx.Exec(ctx, `
				UPDATE documents
				SET lifecycle_status = 'trashed', deleted_at = NOW(), deleted_by = $2, updated_at = NOW()
				WHERE space_id = ANY($1::uuid[]) AND deleted_at IS NULL
			`, pk.AllIDs, pc.ActorID)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				DELETE FROM space_closure
				WHERE ancestor_id = ANY($1::uuid[]) OR descendant_id = ANY($1::uuid[])
			`, pk.AllIDs); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				DELETE FROM acl_grants
				WHERE resource_type = 'space' AND resource_id = ANY($1::uuid[])
			`, pk.AllIDs); err != nil {
				return err
			}
			spaceTag, err := tx.Exec(ctx, `
				UPDATE spaces SET deleted_at = NOW(), updated_at = NOW()
				WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL
			`, pk.AllIDs)
			if err != nil {
				return err
			}
			out["deleted_spaces"] = spaceTag.RowsAffected()
			out["deleted_documents"] = docTag.RowsAffected()
		}

		msgTag, err := tx.Exec(ctx, `DELETE FROM agent_room_messages WHERE room = $1`, room)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_resource_leases WHERE room = $1`, room); err != nil {
			return err
		}
		bindTag, err := tx.Exec(ctx, `DELETE FROM agent_room_projects WHERE room = $1`, room)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_room_presence WHERE room = $1`, room); err != nil {
			return err
		}
		out["deleted_messages"] = msgTag.RowsAffected()
		out["deleted_bindings"] = bindTag.RowsAffected()
		return nil
	})
	if err != nil {
		return nil, err
	}

	// 清掉该房间的实时执行流缓存，避免删除后还显示在指挥台。
	s.streamMu.Lock()
	if bucket := s.liveStreams[pc.TenantID]; bucket != nil {
		for k, v := range bucket {
			if strings.EqualFold(v.Room, room) {
				delete(bucket, k)
			}
		}
	}
	s.streamMu.Unlock()

	if s.sse != nil {
		s.broadcastRoomEventTo(pc.TenantID, "war_room.room_deleted", map[string]any{
			"room":             room,
			"delete_knowledge": deleteKnowledge,
		}, aud)
	}
	return out, nil
}
