package httpapi

import (
	"context"
	"errors"
	"net/http"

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

// 已复核的文档不再出现在逾期清单，读取单篇文档的当前记录和全部批注。
func (r *Router) reviewDetails(req *http.Request, pc *domain.PrincipalContext, id uuid.UUID) (any,error) {
	ctx := req.Context()
	if _,err := r.svc.Doc.Get(ctx,pc,id); err != nil { return nil,err }
	var verification *collab.VerificationRecord
	var annotations []collab.Annotation
	err := r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var record collab.VerificationRecord
		err := tx.QueryRow(ctx, `SELECT document_id, verify_interval_days, verified_by, verified_at, verified_until, notes
			FROM verification_records WHERE document_id=$1`, id).Scan(&record.DocumentID,&record.VerifyIntervalDays,&record.VerifiedBy,&record.VerifiedAt,&record.VerifiedUntil,&record.Notes)
		if err == nil { verification=&record } else if !errors.Is(err,pgx.ErrNoRows) { return err }
		rows, err := tx.Query(ctx, `SELECT id,document_id,quote_exact,body_markdown,status,created_at,author_principal_id,line_hint
			FROM document_annotations WHERE document_id=$1 ORDER BY created_at DESC`,id)
		if err != nil { return err }
		defer rows.Close()
		for rows.Next(){
			var annotation collab.Annotation
			if err := rows.Scan(&annotation.ID,&annotation.DocumentID,&annotation.QuoteExact,&annotation.BodyMarkdown,&annotation.Status,&annotation.CreatedAt,&annotation.AuthorPrincipalID,&annotation.LineHint);err != nil{return err}
			annotations=append(annotations,annotation)
		}
		return rows.Err()
	})
	return map[string]any{"annotations":annotations,"verification":verification},err
}
