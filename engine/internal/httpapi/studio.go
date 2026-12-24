package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/collab"
	"github.com/xingyu/engine/internal/domain"
)

// 公开博客只能读取已审核的留言。管理入口另外验证会话、站点和文档权限。
func (r *Router) registerStudioDocuments() {
	register := func(pattern, scope string, handler func(*http.Request, *domain.PrincipalContext, uuid.UUID) (any, error)) {
		r.mux.HandleFunc(pattern, r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			w.Header().Set("Cache-Control", "no-store")
			if !pc.HasScope(scope) {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "insufficient scope", nil))
				return
			}
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid id", nil))
				return
			}
			result, err := handler(req, pc, id)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, result)
		}))
	}
	register("GET /api/v1/sites/{id}/publications", "knowledge:read", func(req *http.Request, pc *domain.PrincipalContext, id uuid.UUID) (any, error) {
		rows, err := r.svc.Pub.PublishedPosts(req.Context(), pc, id)
		return map[string]any{"posts": rows}, err
	})
	register("GET /api/v1/publications/{id}/comments", "publication:publish", func(req *http.Request, pc *domain.PrincipalContext, id uuid.UUID) (any, error) {
		rows, err := r.svc.Pub.ModerationQueue(req.Context(), pc, id)
		return map[string]any{"comments": rows}, err
	})
	register("POST /api/v1/proposals/{id}/review", "knowledge:write", func(req *http.Request, pc *domain.PrincipalContext, id uuid.UUID) (any, error) {
		var input struct {
			Decision string `json:"decision"`
			Note string `json:"note"`
		}
		if err := decodeRequiredJSONBody(req.Body, proposalReviewBodyMaxBytes, &input); err != nil {
			if jsonBodyTooLarge(err) {
				return nil, err
			}
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid review", nil)
		}
		return r.svc.Doc.ReviewProposal(req.Context(), pc, id, input.Decision, input.Note)
	})
	register("DELETE /api/v1/documents/{id}/preview-links/{link}", "knowledge:write", r.revokePreview)
	register("GET /api/v1/documents/{id}/review", "knowledge:read", r.reviewDetails)
}

func (r *Router) authorizePreview(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) error {
	if !pc.HasScope("knowledge:write") {
		return domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "preview sharing requires write access", nil)
	}
	item, err := r.svc.Doc.Get(ctx, pc, id)
	if err != nil { return err }
	if item.LifecycleStatus != "active" {
		return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document is inactive", nil)
	}
	_, err = r.svc.Auth.AuthorizeSpace(ctx, pc, item.SpaceID, "editor")
	return err
}

func (r *Router) revokePreview(req *http.Request, pc *domain.PrincipalContext, id uuid.UUID) (any, error) {
	link, err := uuid.Parse(req.PathValue("link"))
	if err != nil { return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid link", nil) }
	ctx := req.Context()
	if err := r.authorizePreview(ctx, pc, id); err != nil { return nil, err }
	err = r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, "UPDATE preview_links SET revoked_at = NOW() WHERE id=$1 AND document_id=$2 AND revoked_at IS NULL", link, id)
		if err != nil { return err }
		if result.RowsAffected() != 1 { return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "preview link not found", nil) }
		return nil
	})
	return map[string]any{"status":"revoked"},err
}

// 已复核的文档不再出现在逾期清单，读取单篇文档的当前记录和批注（按 created_at DESC, id DESC keyset 分页）。
func (r *Router) reviewDetails(req *http.Request, pc *domain.PrincipalContext, id uuid.UUID) (any,error) {
	limit, cursor, qErr := parseTimeIDListQuery(req.URL.Query(), reviewAnnotationListDefaultLimit, reviewAnnotationListMaxLimit)
	if qErr != nil { return nil, qErr }
	if r.svc.Doc == nil || r.svc.AppPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	ctx := req.Context()
	if _,err := r.svc.Doc.Get(ctx,pc,id); err != nil { return nil,err }
	var verification *collab.VerificationRecord
	annotations := make([]collab.Annotation, 0)
	var total int64
	hasMore := false
	err := r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var record collab.VerificationRecord
		err := tx.QueryRow(ctx, `SELECT document_id, verify_interval_days, verified_by, verified_at, verified_until, notes
			FROM verification_records WHERE document_id=$1`, id).Scan(&record.DocumentID,&record.VerifyIntervalDays,&record.VerifiedBy,&record.VerifiedAt,&record.VerifiedUntil,&record.Notes)
		if err == nil { verification=&record } else if !errors.Is(err,pgx.ErrNoRows) { return err }
		hasBefore := cursor != nil
		var beforeAt time.Time
		var beforeID uuid.UUID
		if cursor != nil { beforeAt = cursor.at; beforeID = cursor.id }
		rows, err := tx.Query(ctx, `SELECT id,document_id,quote_exact,body_markdown,status,created_at,author_principal_id,line_hint
			FROM document_annotations WHERE document_id=$1
			  AND (NOT $2::boolean OR created_at < $3 OR (created_at = $3 AND id < $4))
			ORDER BY created_at DESC, id DESC LIMIT $5`, id, hasBefore, beforeAt, beforeID, limit+1)
		if err != nil { return err }
		for rows.Next(){
			var annotation collab.Annotation
			if err := rows.Scan(&annotation.ID,&annotation.DocumentID,&annotation.QuoteExact,&annotation.BodyMarkdown,&annotation.Status,&annotation.CreatedAt,&annotation.AuthorPrincipalID,&annotation.LineHint);err != nil{rows.Close();return err}
			if len(annotations) == limit { hasMore = true; break }
			annotations = append(annotations, annotation)
		}
		rows.Close()
		if err := rows.Err(); err != nil { return err }
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM document_annotations WHERE document_id=$1`, id).Scan(&total)
	})
	if err != nil { return nil, err }
	nextCursor := ""
	if hasMore && len(annotations) > 0 {
		last := annotations[len(annotations)-1]
		nextCursor = encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})
	}
	return map[string]any{"annotations": annotations, "verification": verification, "total": total, "has_more": hasMore, "next_cursor": nextCursor}, nil
}
