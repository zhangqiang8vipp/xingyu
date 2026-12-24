package httpapi

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
)

const (
	digestBodyMaxBytes  = 16 << 10
	digestTitleMaxRunes = 200
)

// digestConversation turns a DM/group/room conversation into a traceable knowledge document.
// This is the V4 "battle -> knowledge" flywheel entry: one call produces a readable markdown
// record (decisions/results highlighted, full transcript linked to message ids) that is
// immediately searchable, shareable across AIs through MCP, and publishable via publications.
func (r *Router) digestConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in struct {
		SpaceID string `json:"space_id"`
		Title   string `json:"title"`
	}
	if err := decodeOptionalJSONBody(req.Body, digestBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	title := strings.TrimSpace(in.Title)
	if utf8.RuneCountInString(title) > digestTitleMaxRunes {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "title must be at most 200 characters", nil))
		return
	}

	var spaceID uuid.UUID
	if s := strings.TrimSpace(in.SpaceID); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space_id", nil))
			return
		}
		spaceID = id
	}
	convID, err := uuid.Parse(strings.TrimSpace(req.PathValue("id")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid conversation id", nil))
		return
	}
	res, err := r.createConversationDigest(req.Context(), pc, convID, spaceID, title)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, res)
}

// createConversationDigest builds (or re-builds) the knowledge document for a conversation.
// When spaceID is uuid.Nil the first readable space is used; when title is empty the
// conversation title + "会话沉淀" is used. It is shared by the manual digest endpoint, the
// per-conversation auto_digest switch, and MCP conversation_manage action=digest through
// mcp.BuildConversationDigest (single renderer so both surfaces stay in lockstep).
func (r *Router) createConversationDigest(ctx context.Context, pc *domain.PrincipalContext, convID, spaceID uuid.UUID, title string) (map[string]any, error) {
	var target mcp.ConversationDigestTarget
	err := r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		scope, err := r.requireConversationMemberByID(ctx, tx, pc, convID)
		if err != nil {
			return err
		}
		target = mcp.ConversationDigestTarget{ID: scope.ID, Kind: scope.Kind, Room: scope.Room, Title: scope.Title}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return mcp.BuildConversationDigest(ctx, r.svc.AppPool, r.svc.Doc, r.svc.Space, pc, target, spaceID, title)
}
