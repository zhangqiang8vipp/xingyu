package mcp

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// 星屿的项目知识空间不是「一个房间一个 workspace」，而是统一放在工作区的
// 项目空间树里（兼容历史「作战实验室 (war-room-projects)」与新名「工作室 (studio-projects)」）：
//   - Tier 1 项目空间：工作室 / <room>
//   - Tier 2 自动记录：项目空间 / 工作室 · 自动记录（兼容历史 slug = <room>-war-room-log / <room>-studio-log）
// 另外兼容早期放在实验室外、但带配套自动记录子空间的历史项目空间。
const (
	projectLabSlug          = "war-room-projects"
	projectLabSlugStudio    = "studio-projects"
	projectLogName          = "作战实验室 · 自动记录"
	projectLogNameStudio    = "工作室 · 自动记录"
	projectLogSuffix        = "-war-room-log"
	projectLogSuffixStudio  = "-studio-log"
)

func isProjectLabSlug(slug string) bool {
	s := strings.ToLower(strings.TrimSpace(slug))
	return s == projectLabSlug || s == projectLabSlugStudio
}

func isProjectLogSpace(name, slug string) bool {
	ls := strings.ToLower(strings.TrimSpace(slug))
	return name == projectLogName || name == projectLogNameStudio ||
		strings.HasSuffix(ls, projectLogSuffix) || strings.HasSuffix(ls, projectLogSuffixStudio)
}

func isProjectLogChildOf(parentSlug, childName, childSlug string) bool {
	return strings.EqualFold(childSlug, parentSlug+projectLogSuffix) ||
		strings.EqualFold(childSlug, parentSlug+projectLogSuffixStudio) ||
		childName == projectLogName ||
		childName == projectLogNameStudio
}

type projectSpaceNode struct {
	ID            uuid.UUID
	WorkspaceID   uuid.UUID
	WorkspaceName string
	Name          string
	Slug          string
	ParentID      uuid.UUID
}

// projectKnowledge 描述一个项目房间对应的整棵知识空间子树（项目空间 + 自动记录 + 嵌套子空间）。
type projectKnowledge struct {
	RoomKeys      []string // 可用于匹配 room 的别名（小写 name 与 slug）
	RootIDs       []uuid.UUID
	AllIDs        []uuid.UUID
	SpaceCount    int
	DocumentCount int
	WorkspaceID   uuid.UUID
	WorkspaceName string
	Spaces        []map[string]any
}

func (p *projectKnowledge) hasKey(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	for _, k := range p.RoomKeys {
		if k == key {
			return true
		}
	}
	return false
}

// projectSpaceIDs flattens the loaded space nodes into the id list used to scope
// the document-count query to the tenant's spaces instead of scanning every
// document row in the tenant.
func projectSpaceIDs(nodes []projectSpaceNode) []uuid.UUID {
	if len(nodes) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(nodes))
	for _, n := range nodes {
		ids = append(ids, n.ID)
	}
	return ids
}

// projectSpaceScanLimit bounds how many tenant spaces a room overview or
// project-knowledge delete lookup loads into memory in a single snapshot.
const projectSpaceScanLimit = 5000

// loadProjectSpacesTx 读取租户下未删除的知识空间（按创建顺序最多 projectSpaceScanLimit 个）及其未删除文档数。
func (s *Server) loadProjectSpacesTx(ctx context.Context, tx pgx.Tx) ([]projectSpaceNode, map[uuid.UUID]int, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.id, s.workspace_id, w.name, s.name, s.slug,
		       COALESCE(s.parent_space_id, '00000000-0000-0000-0000-000000000000'::uuid)
		FROM spaces s
		JOIN workspaces w ON w.id = s.workspace_id
		WHERE s.deleted_at IS NULL
		ORDER BY s.created_at, s.id
		LIMIT $1
	`, projectSpaceScanLimit)
	if err != nil {
		return nil, nil, err
	}
	nodes := make([]projectSpaceNode, 0, 64)
	for rows.Next() {
		var n projectSpaceNode
		if err := rows.Scan(&n.ID, &n.WorkspaceID, &n.WorkspaceName, &n.Name, &n.Slug, &n.ParentID); err != nil {
			rows.Close()
			return nil, nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	docs := map[uuid.UUID]int{}
	if len(nodes) == 0 {
		return nodes, docs, nil
	}
	drows, err := tx.Query(ctx, `
		SELECT space_id, COUNT(*) FROM documents
		WHERE deleted_at IS NULL AND space_id = ANY($1::uuid[])
		GROUP BY space_id
	`, projectSpaceIDs(nodes))
	if err == nil {
		for drows.Next() {
			var sid uuid.UUID
			var cnt int
			if drows.Scan(&sid, &cnt) == nil {
				docs[sid] = cnt
			}
		}
		drows.Close()
	}
	return nodes, docs, nil
}

// collectProjectKnowledge 从空间快照中识别出每个项目项目的知识空间子树。
func collectProjectKnowledge(nodes []projectSpaceNode, docs map[uuid.UUID]int) []*projectKnowledge {
	byID := make(map[uuid.UUID]projectSpaceNode, len(nodes))
	children := make(map[uuid.UUID][]projectSpaceNode)
	labs := make(map[uuid.UUID]bool)
	for _, n := range nodes {
		byID[n.ID] = n
		if n.ParentID == uuid.Nil {
			if isProjectLabSlug(n.Slug) {
				labs[n.ID] = true
			}
		} else {
			children[n.ParentID] = append(children[n.ParentID], n)
		}
	}

	out := make([]*projectKnowledge, 0, 8)
	for _, n := range nodes {
		if labs[n.ID] {
			continue
		}
		underLab := n.ParentID != uuid.Nil && labs[n.ParentID]
		hasLogChild := false
		for _, c := range children[n.ID] {
			if isProjectLogChildOf(n.Slug, c.Name, c.Slug) {
				hasLogChild = true
				break
			}
		}
		if !underLab && !hasLogChild {
			continue
		}
		// 自动记录子空间本身不是项目根
		if isProjectLogSpace(n.Name, n.Slug) {
			continue
		}

		pk := &projectKnowledge{
			RoomKeys:      []string{strings.ToLower(n.Name), strings.ToLower(n.Slug)},
			RootIDs:       []uuid.UUID{n.ID},
			WorkspaceID:   n.WorkspaceID,
			WorkspaceName: n.WorkspaceName,
		}
		seen := map[uuid.UUID]bool{}
		queue := []projectSpaceNode{n}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if seen[cur.ID] {
				continue
			}
			seen[cur.ID] = true
			docCount := docs[cur.ID]
			pk.AllIDs = append(pk.AllIDs, cur.ID)
			pk.SpaceCount++
			pk.DocumentCount += docCount
			pk.Spaces = append(pk.Spaces, map[string]any{
				"id":             cur.ID.String(),
				"name":           cur.Name,
				"slug":           cur.Slug,
				"document_count": docCount,
				"is_log":         cur.ID != n.ID && isProjectLogSpace(cur.Name, cur.Slug),
			})
			queue = append(queue, children[cur.ID]...)
		}
		out = append(out, pk)
	}
	return out
}

// projectKnowledgeMapTx 返回按房间别名索引的项目知识空间信息，供 overview 前端判断可删除的知识空间。
func (s *Server) projectKnowledgeMapTx(ctx context.Context, tx pgx.Tx) (map[string]*projectKnowledge, error) {
	nodes, docs, err := s.loadProjectSpacesTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	list := collectProjectKnowledge(nodes, docs)
	res := make(map[string]*projectKnowledge, len(list))
	for _, pk := range list {
		for _, k := range pk.RoomKeys {
			if k == "" {
				continue
			}
			if _, exists := res[k]; !exists {
				res[k] = pk
			}
		}
	}
	return res, nil
}

// findProjectKnowledgeTx 查找指定 room 对应的知识空间子树；找不到返回 nil。
func (s *Server) findProjectKnowledgeTx(ctx context.Context, tx pgx.Tx, room string) (*projectKnowledge, error) {
	nodes, docs, err := s.loadProjectSpacesTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	list := collectProjectKnowledge(nodes, docs)
	key := strings.ToLower(strings.TrimSpace(room))
	slug := slugifyRoomSQL(room)
	for _, pk := range list {
		if pk.hasKey(key) || pk.hasKey(slug) {
			return pk, nil
		}
	}
	return nil, nil
}