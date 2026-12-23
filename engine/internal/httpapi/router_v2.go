package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/artifacts"
	"github.com/xingyu/engine/internal/collab"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/rag"
	"github.com/xingyu/engine/internal/registry"
)

func (r *Router) registerExtendedRoutes() {
	// ============================================================
	// Human Auth (Login/Logout Cookie+Token, PATs, Space ACL)
	// ============================================================
	r.mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		loginKey := "login:" + strings.ToLower(strings.TrimSpace(in.Email))
		if !r.authLimiter.Allow(loginKey) {
			w.Header().Set("Retry-After", "60")
			domain.WriteError(w, "", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "登录尝试过于频繁，请稍后再试", nil))
			return
		}
		res, err := r.svc.Auth.LoginPassword(req.Context(), in.Email, in.Password, req.UserAgent(), req.RemoteAddr)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "xingyu_session",
			Value:    res.SessionToken,
			Path:     "/",
			Expires:  res.ExpiresAt,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   strings.HasPrefix(r.svc.PublicBaseURL, "https://"),
		})
		domain.WriteJSON(w, http.StatusOK, res)
	})
	r.mux.HandleFunc("POST /api/v1/auth/logout", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		if c, err := req.Cookie("xingyu_session"); err == nil && c.Value != "" {
			_ = r.svc.Auth.LogoutSession(req.Context(), c.Value)
		}
		if hdr := strings.TrimSpace(req.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(hdr), "bearer xy_sess_") {
			_ = r.svc.Auth.LogoutSession(req.Context(), strings.TrimSpace(hdr[7:]))
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "xingyu_session",
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   strings.HasPrefix(r.svc.PublicBaseURL, "https://"),
			SameSite: http.SameSiteLaxMode,
		})
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "logged_out"})
	}))
	r.mux.HandleFunc("GET /api/v1/auth/tenants", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		list, err := r.svc.Auth.ListMyTenants(req.Context(), pc)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"tenants": list})
	}))
	r.mux.HandleFunc("POST /api/v1/auth/switch-tenant", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			TenantID string `json:"tenant_id"`
			Slug     string `json:"slug"`
		}
		if err := json.NewDecoder(io.LimitReader(req.Body, 16*1024)).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		var token string
		if c, cerr := req.Cookie("xingyu_session"); cerr == nil && c.Value != "" {
			token = c.Value
		}
		if hdr := strings.TrimSpace(req.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(hdr), "bearer xy_sess_") {
			token = strings.TrimSpace(hdr[7:])
		}
		tenant, err := r.svc.Auth.SwitchTenant(req.Context(), pc, token, in.TenantID, in.Slug)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "tenant": tenant})
	}))
	// V5 fine-grained tenant membership & permissions.
	r.mux.HandleFunc("GET /api/v1/tenant/roles", r.withAuth(r.getTenantRoles))
	r.mux.HandleFunc("GET /api/v1/tenant/members", r.withAuth(r.listTenantMembers))
	r.mux.HandleFunc("PUT /api/v1/tenant/members/{principalID}", r.withAuth(r.upsertTenantMember))
	r.mux.HandleFunc("DELETE /api/v1/tenant/members/{principalID}", r.withAuth(r.deleteTenantMemberOverride))
	r.mux.HandleFunc("GET /api/v1/pats", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		pats, err := r.svc.Auth.ListPATs(req.Context(), pc)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"pats": pats})
	}))
	r.mux.HandleFunc("POST /api/v1/pats", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			Label    string   `json:"label"`
			Scopes   []string `json:"scopes"`
			Profiles []string `json:"tool_profiles"`
			TTLDays  int      `json:"ttl_days"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		id, plain, err := r.svc.Auth.CreatePAT(req.Context(), pc, in.Label, in.Scopes, in.Profiles, nil, in.TTLDays)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "token": plain})
	}))
	r.mux.HandleFunc("DELETE /api/v1/pats/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid pat id", nil))
			return
		}
		if err := r.svc.Auth.RevokePAT(req.Context(), pc, id); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
	}))

	// ============================================================
	// Live SSE Event Stream (/api/v1/events/stream)
	// ============================================================
	if r.svc.SSE != nil {
		r.mux.HandleFunc("GET /api/v1/events/stream", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			if !r.requireFeature(w, req, pc, FeatureConvSSE) {
				return
			}
			flusher, ok := w.(http.Flusher)
			if !ok {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusInternalServerError, domain.ErrInternal, "SSE unsupported", nil))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")

			ch, unsub := r.svc.SSE.SubscribeScoped(pc.TenantID, pc.EffectiveUserID())
			defer unsub()
			r.metrics.ActiveSSEStreams.Add(1)
			defer r.metrics.ActiveSSEStreams.Add(-1)

			fmt.Fprintf(w, "event: connected\ndata: {\"tenant_id\":\"%s\",\"actor_id\":\"%s\"}\n\n", pc.TenantID, pc.ActorID)
			flusher.Flush()

			ticker := time.NewTicker(25 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-req.Context().Done():
					return
				case <-ticker.C:
					fmt.Fprintf(w, ": ping\n\n")
					flusher.Flush()
				case msg, open := <-ch:
					if !open {
						return
					}
					fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(msg))
					flusher.Flush()
				}
			}
		}))
	}

	// ============================================================
	// Full Space, ACL, Document Versions, Proposals, Conflicts & Relations REST
	// ============================================================
	r.mux.HandleFunc("GET /api/v1/spaces/{id}/documents", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
			return
		}
		docs, err := r.svc.Doc.ListBySpace(req.Context(), pc, id, 50)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"documents": docs})
	}))
	r.mux.HandleFunc("GET /api/v1/spaces/{id}/acl", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
			return
		}
		grants, err := r.svc.Auth.ListResourceACL(req.Context(), pc, "space", id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"grants": grants})
	}))
	r.mux.HandleFunc("POST /api/v1/spaces/{id}/acl", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
			return
		}
		var in struct {
			SubjectType string     `json:"subject_type"`
			SubjectID   *uuid.UUID `json:"subject_id"`
			Role        string     `json:"role"`
			Effect      string     `json:"effect"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		if in.Effect == "" {
			in.Effect = "allow"
		}
		gid, epoch, err := r.svc.Auth.GrantACL(req.Context(), pc, in.SubjectType, in.SubjectID, "space", id, in.Role, in.Effect)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"grant_id": gid, "authorization_epoch": epoch})
	}))
	r.mux.HandleFunc("DELETE /api/v1/documents/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		st, err := r.svc.Doc.TransitionLifecycle(req.Context(), pc, id, "trash")
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"document_id": id, "lifecycle_status": st})
	}))
	r.mux.HandleFunc("GET /api/v1/documents/{id}/versions", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		hist, err := r.svc.Doc.ListHistory(req.Context(), pc, id, 50)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"versions": hist})
	}))
	r.mux.HandleFunc("POST /api/v1/documents/{id}/rollback", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		var in struct {
			TargetVersion int `json:"target_version"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil || in.TargetVersion <= 0 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "positive target_version required", nil))
			return
		}
		res, err := r.svc.Doc.RollbackVersion(req.Context(), pc, id, in.TargetVersion)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("GET /api/v1/documents/{id}/proposals", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		props, err := r.svc.Doc.ListProposals(req.Context(), pc, id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"proposals": props})
	}))
	r.mux.HandleFunc("POST /api/v1/documents/{id}/proposals", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		var in struct {
			BaseVersion     int    `json:"base_version"`
			ProposedTitle   string `json:"proposed_title"`
			ContentMarkdown string `json:"content_markdown"`
			Rationale       string `json:"rationale"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		pid, warnings, err := r.svc.Doc.CreateProposal(req.Context(), pc, id, in.BaseVersion, in.ProposedTitle, in.ContentMarkdown, in.Rationale)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"proposal_id": pid, "warnings": warnings})
	}))
	r.mux.HandleFunc("GET /api/v1/documents/{id}/conflicts", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		list, err := r.svc.Doc.ListConflicts(req.Context(), pc, id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"conflicts": list})
	}))
	r.mux.HandleFunc("POST /api/v1/conflicts/{id}/resolve", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid conflict id", nil))
			return
		}
		var in struct {
			ContentMarkdown string `json:"content_markdown"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		res, err := r.svc.Doc.ResolveConflict(req.Context(), pc, id, in.ContentMarkdown)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("GET /api/v1/documents/{id}/relations", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		rels, err := r.svc.Doc.ListRelations(req.Context(), pc, id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"relations": rels})
	}))
	r.mux.HandleFunc("POST /api/v1/documents/{id}/relations", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		var in doc.CreateRelationInput
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		in.SourceDocumentID = id
		rid, st, err := r.svc.Doc.CreateRelation(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"relation_id": rid, "status": st})
	}))

	// ============================================================
	// Catalog, Memories, Sites, Publications Retract, Comments Moderation
	// ============================================================
	r.mux.HandleFunc("GET /api/v1/catalog/components", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		domain.WriteJSON(w, http.StatusOK, map[string]any{"count": r.svc.Catalog.Count(), "components": r.svc.Catalog.List()})
	}))
	r.mux.HandleFunc("GET /api/v1/memories", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		mems, err := r.svc.Memory.Recall(req.Context(), pc, memory.RecallInput{Query: req.URL.Query().Get("q"), Limit: 50})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"memories": mems})
	}))
	r.mux.HandleFunc("POST /api/v1/memories", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in memory.RememberInput
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		res, err := r.svc.Memory.Remember(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, res)
	}))
	r.mux.HandleFunc("POST /api/v1/memories/{id}/confirm", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid memory id", nil))
			return
		}
		if err := r.svc.Memory.Confirm(req.Context(), pc, id); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "confirmed"})
	}))
	r.mux.HandleFunc("GET /api/v1/sites", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		sites, err := r.svc.Pub.ListSites(req.Context(), pc)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"sites": sites})
	}))
	r.mux.HandleFunc("POST /api/v1/publications/{logical_id}/retract", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("logical_id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid logical_publication_id", nil))
			return
		}
		if err := r.svc.Pub.Retract(req.Context(), pc, id); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "retracted"})
	}))
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/posts/{slug}/comments", func(w http.ResponseWriter, req *http.Request) {
		comments, err := r.svc.Pub.ListPublicComments(req.Context(), req.PathValue("handle"), req.PathValue("slug"))
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"comments": comments})
	})
	r.mux.HandleFunc("POST /public/v1/sites/{handle}/posts/{slug}/comments", func(w http.ResponseWriter, req *http.Request) {
		if !r.pubLimiter.Allow(req.RemoteAddr) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		site, post, err := r.svc.Pub.GetPublicPost(req.Context(), req.PathValue("handle"), req.PathValue("slug"))
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		var in struct {
			GuestName string `json:"guest_name"`
			BodyText  string `json:"body_text"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		c, err := r.svc.Pub.SubmitComment(req.Context(), r.svc.AdminPool, site.ID, site.TenantID, post.LogicalPublicationID, in.GuestName, in.BodyText)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, c)
	})
	r.mux.HandleFunc("PATCH /api/v1/comments/{id}/moderate", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid comment id", nil))
			return
		}
		var in struct {
			Decision string `json:"decision"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		if err := r.svc.Pub.ModerateComment(req.Context(), pc, id, in.Decision); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": in.Decision})
	}))

	// ============================================================
	// M2 Collaboration, WebSocket CRDT Relay, Webhooks, Ingestion, L3 Artifacts, Streaming Chat
	// ============================================================
	if r.svc.Collab != nil {
		r.mux.HandleFunc("POST /api/v1/annotations", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in collab.Annotation
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			ann, err := r.svc.Collab.AddAnnotation(req.Context(), pc, in)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, ann)
		}))
		r.mux.HandleFunc("POST /api/v1/documents/{id}/reanchor", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
				return
			}
			anchored, orphaned, err := r.svc.Collab.ReanchorAnnotations(req.Context(), pc, id)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"anchored": anchored, "orphaned": orphaned})
		}))
		r.mux.HandleFunc("POST /api/v1/verifications", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				DocumentID   uuid.UUID `json:"document_id"`
				IntervalDays int       `json:"interval_days"`
				Notes        string    `json:"notes"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			rec, err := r.svc.Collab.VerifyDocument(req.Context(), pc, in.DocumentID, in.IntervalDays, in.Notes)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, rec)
		}))
		r.mux.HandleFunc("GET /api/v1/verifications/stale", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			list, err := r.svc.Collab.ListStaleDocuments(req.Context(), pc)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"stale_documents": list})
		}))
		r.mux.HandleFunc("POST /api/v1/invitations", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				ResourceType string    `json:"resource_type"`
				ResourceID   uuid.UUID `json:"resource_id"`
				Role         string    `json:"role"`
				MaxUses      int       `json:"max_uses"`
				TTLHours     int       `json:"ttl_hours"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			id, token, err := r.svc.Collab.CreateInvitation(req.Context(), pc, in.ResourceType, in.ResourceID, in.Role, in.MaxUses, in.TTLHours)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "token": token})
		}))
		r.mux.HandleFunc("POST /api/v1/invitations/accept", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				Token string `json:"token"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			resID, err := r.svc.Collab.AcceptInvitation(req.Context(), pc.EffectiveUserID(), in.Token)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"resource_id": resID})
		}))
		r.mux.HandleFunc("POST /api/v1/realtime/sessions", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				DocumentID uuid.UUID `json:"document_id"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			sess, err := r.svc.Collab.StartRealtimeSession(req.Context(), pc, in.DocumentID)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, sess)
		}))
		r.mux.HandleFunc("GET /api/v1/realtime/sessions/{id}/ws", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid session id", nil))
				return
			}
			_ = r.svc.WSHub.ServeWS(w, req, id, pc.ActorID,
				func() { r.metrics.ActiveWSSessions.Add(1) },
				func() { r.metrics.ActiveWSSessions.Add(-1) },
			)
		}))
		r.mux.HandleFunc("POST /api/v1/realtime/sessions/{id}/flush", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid session id", nil))
				return
			}
			var in struct {
				ContentMarkdown string `json:"content_markdown"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			res, err := r.svc.Collab.FlushRealtimeSession(req.Context(), pc, id, in.ContentMarkdown)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, res)
		}))
	}

	if r.svc.Webhooks != nil {
		r.mux.HandleFunc("POST /api/v1/webhooks", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				Name             string   `json:"name"`
				TargetURL        string   `json:"target_url"`
				SubscribedEvents []string `json:"subscribed_events"`
				ConversationIDs  []string `json:"conversation_ids"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			id, secret, err := r.svc.Webhooks.CreateWebhook(req.Context(), pc, in.Name, in.TargetURL, in.SubscribedEvents, in.ConversationIDs)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "signing_secret": secret})
		}))
		r.mux.HandleFunc("GET /api/v1/webhooks", r.withAuth(r.listWebhooks))
		r.mux.HandleFunc("GET /api/v1/webhooks/{id}", r.withAuth(r.getWebhook))
		r.mux.HandleFunc("GET /api/v1/webhooks/{id}/deliveries", r.withAuth(r.listWebhookDeliveries))
		r.mux.HandleFunc("POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry", r.withAuth(r.retryWebhookDelivery))
		r.mux.HandleFunc("PATCH /api/v1/webhooks/{id}", r.withAuth(r.updateWebhook))
		r.mux.HandleFunc("DELETE /api/v1/webhooks/{id}", r.withAuth(r.deleteWebhook))
		r.mux.HandleFunc("GET /api/v1/notifications", r.withAuth(r.listNotifications))
		r.mux.HandleFunc("GET /api/v1/notifications/unread-count", r.withAuth(r.unreadNotificationCount))
		r.mux.HandleFunc("POST /api/v1/notifications/read-all", r.withAuth(r.markAllNotificationsRead))
		r.mux.HandleFunc("POST /api/v1/notifications/{id}/read", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid notification id", nil))
				return
			}
			if unread, err := r.svc.Webhooks.MarkReadCounted(req.Context(), pc, id); err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			} else {
				domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "read", "unread_count": unread})
			}
		}))
	}

	if r.svc.Ingest != nil {
		r.mux.HandleFunc("POST /api/v1/ingest/url", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				SpaceID uuid.UUID `json:"space_id"`
				URL     string    `json:"url"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			job, created, err := r.svc.Ingest.IngestURL(req.Context(), pc, in.SpaceID, in.URL)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, map[string]any{"job": job, "document": created})
		}))
		r.mux.HandleFunc("POST /api/v1/ingest/obsidian", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			spaceID, err := uuid.Parse(req.URL.Query().Get("space_id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "space_id query param required", nil))
				return
			}
			data, err := io.ReadAll(io.LimitReader(req.Body, 50*1024*1024))
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			job, err := r.svc.Ingest.IngestObsidianZIP(req.Context(), pc, spaceID, data)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, job)
		}))
	}

	if r.svc.Artifacts != nil {
		r.mux.HandleFunc("POST /api/v1/artifacts", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in artifacts.RegisterVersionInput
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			res, err := r.svc.Artifacts.RegisterVersion(req.Context(), pc, in)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, res)
		}))
	}

	if r.svc.Chat != nil {
		r.mux.HandleFunc("GET /api/v1/chat/sessions", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			list, err := r.svc.Chat.ListSessions(req.Context(), pc)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"sessions": list})
		}))
		r.mux.HandleFunc("POST /api/v1/chat/sessions", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				ScopeMode string     `json:"scope_mode"`
				ScopeID   *uuid.UUID `json:"scope_id"`
				Title     string     `json:"title"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			sess, err := r.svc.Chat.CreateSession(req.Context(), pc, in.ScopeMode, in.ScopeID, in.Title)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, sess)
		}))
		r.mux.HandleFunc("GET /api/v1/chat/sessions/{id}/messages", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid session id", nil))
				return
			}
			msgs, err := r.svc.Chat.ListMessages(req.Context(), pc, id)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"messages": msgs})
		}))
		r.mux.HandleFunc("POST /api/v1/chat/sessions/{id}/messages", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid session id", nil))
				return
			}
			var in struct {
				Question string          `json:"question"`
				Context  *rag.AskContext `json:"context,omitempty"`
			}
			if err := json.NewDecoder(io.LimitReader(req.Body, 256<<10)).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			msg, err := r.svc.Chat.AskWithContext(req.Context(), pc, id, in.Question, in.Context)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, msg)
		}))
		r.mux.HandleFunc("POST /api/v1/chat/sessions/{id}/stream", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			id, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid session id", nil))
				return
			}
			var in struct {
				Question string          `json:"question"`
				Context  *rag.AskContext `json:"context,omitempty"`
			}
			if err := json.NewDecoder(io.LimitReader(req.Body, 256<<10)).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			flusher, ok := w.(http.Flusher)
			if !ok {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusInternalServerError, domain.ErrInternal, "SSE unsupported", nil))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Accel-Buffering", "no")

			msg, err := r.svc.Chat.AskStreamWithContext(req.Context(), pc, id, in.Question, in.Context,
				func(cits []rag.ChatCitation) {
					b, _ := json.Marshal(cits)
					fmt.Fprintf(w, "event: citations\ndata: %s\n\n", string(b))
					flusher.Flush()
				},
				func(delta string) {
					b, _ := json.Marshal(map[string]string{"delta": delta})
					fmt.Fprintf(w, "event: delta\ndata: %s\n\n", string(b))
					flusher.Flush()
				},
			)
			if err != nil {
				b, _ := json.Marshal(map[string]string{"error": err.Error()})
				fmt.Fprintf(w, "event: error\ndata: %s\n\n", string(b))
				flusher.Flush()
				return
			}
			b, _ := json.Marshal(map[string]any{"message_id": msg.ID})
			fmt.Fprintf(w, "event: done\ndata: %s\n\n", string(b))
			flusher.Flush()
		}))
		r.mux.HandleFunc("POST /public/v1/sites/{handle}/ask", func(w http.ResponseWriter, req *http.Request) {
			if !r.pubLimiter.Allow(req.RemoteAddr) || !r.askLimiter.Allow("ask:"+req.RemoteAddr) {
				w.Header().Set("Retry-After", "60")
				domain.WriteError(w, "", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "公共问答请求过于频繁，请稍后再试", nil))
				return
			}
			if r.svc.Pub == nil {
				domain.WriteError(w, "", domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "publication service unavailable", nil))
				return
			}
			handle := strings.TrimSpace(req.PathValue("handle"))
			var in struct {
				Question      string `json:"question"`
				FocusSlug     string `json:"focus_slug,omitempty"`
				FocusTitle    string `json:"focus_title,omitempty"`
				FocusContent  string `json:"focus_content,omitempty"`
				SelectionText string `json:"selection_text,omitempty"`
				FocusOnly     bool   `json:"focus_only,omitempty"`
			}
			if err := json.NewDecoder(io.LimitReader(req.Body, 128<<10)).Decode(&in); err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			if len([]rune(strings.TrimSpace(in.Question))) > 1000 {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "question too long (max 1000 chars)", nil))
				return
			}
			site, posts, err := r.svc.Pub.ListPublicPosts(req.Context(), handle, 50)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			docs := make([]rag.PublicAskDoc, 0, len(posts))
			for _, p := range posts {
				if p.Visibility != "public" || p.WithdrawnAt != nil {
					continue
				}
				md := p.SnapshotMarkdown
				if md == "" {
					md = p.FallbackMarkdown
				}
				docs = append(docs, rag.PublicAskDoc{
					DocumentID: p.SourceDocumentID,
					Slug:       p.Slug,
					Title:      p.Title,
					Summary:    p.Summary,
					Markdown:   md,
				})
			}
			res, err := r.svc.Chat.AnswerPublicSite(
				req.Context(),
				site.Handle,
				docs,
				in.Question,
				in.FocusSlug,
				"",
				"",
				in.SelectionText,
				in.FocusOnly,
			)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, res)
		})
		r.mux.HandleFunc("GET /api/v1/analytics/search-misses", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			misses, err := r.svc.RAG.ListSearchMisses(req.Context(), pc, 20)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"search_misses": misses})
		}))
	}

	// ============================================================
	// M3 Component Registry, Template Registry, Billing/Usage, OIDC SSO & Full SCIM 2.0 CRUD
	// ============================================================
	if r.svc.Registry != nil {
		r.mux.HandleFunc("GET /api/v1/registry/components", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			pkgs, err := r.svc.Registry.ListComponents(req.Context(), pc)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"components": pkgs})
		}))
		r.mux.HandleFunc("POST /api/v1/registry/components", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in registry.PublishComponentInput
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			pkg, err := r.svc.Registry.PublishComponent(req.Context(), pc, in)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, pkg)
		}))
		r.mux.HandleFunc("GET /api/v1/templates", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			list, err := r.svc.Registry.ListTemplates(req.Context(), pc)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"templates": list})
		}))
		r.mux.HandleFunc("POST /api/v1/templates", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				ScopeType       string     `json:"scope_type"`
				ScopeID         *uuid.UUID `json:"scope_id"`
				Slug            string     `json:"slug"`
				Title           string     `json:"title"`
				Description     string     `json:"description"`
				ContentMarkdown string     `json:"content_markdown"`
				Variables       []string   `json:"variables"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			tpl, err := r.svc.Registry.CreateTemplate(req.Context(), pc, in.ScopeType, in.ScopeID, in.Slug, in.Title, in.Description, in.ContentMarkdown, in.Variables)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, tpl)
		}))
		r.mux.HandleFunc("POST /api/v1/templates/{id}/instantiate", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			tplID, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid template id", nil))
				return
			}
			var in struct {
				SpaceID uuid.UUID         `json:"space_id"`
				Title   string            `json:"title"`
				Slug    string            `json:"slug"`
				Values  map[string]string `json:"values"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			d, err := r.svc.Registry.InstantiateTemplate(req.Context(), pc, tplID, in.SpaceID, in.Title, in.Slug, in.Values)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, d)
		}))
	}

	if r.svc.Commerce != nil {
		scimAuth := func(req *http.Request) (uuid.UUID, error) {
			hdr := strings.TrimSpace(req.Header.Get("Authorization"))
			if !strings.HasPrefix(strings.ToLower(hdr), "bearer ") {
				return uuid.Nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "missing SCIM bearer token", nil)
			}
			return r.svc.Commerce.AuthenticateSCIM(req.Context(), strings.TrimSpace(hdr[7:]))
		}
		r.mux.HandleFunc("GET /api/v1/usage", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			sum, err := r.svc.Commerce.GetUsageSummary(req.Context(), pc)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, sum)
		}))
		r.mux.HandleFunc("POST /api/v1/sso/providers", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			var in struct {
				Protocol       string   `json:"protocol"`
				Name           string   `json:"name"`
				IssuerURL      string   `json:"issuer_url"`
				ClientID       string   `json:"client_id"`
				ClientSecret   string   `json:"client_secret"`
				AllowedDomains []string `json:"allowed_domains"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
				return
			}
			p, err := r.svc.Commerce.RegisterSSOProvider(req.Context(), pc, in.Protocol, in.Name, in.IssuerURL, in.ClientID, in.ClientSecret, in.AllowedDomains)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusCreated, p)
		}))
		r.mux.HandleFunc("GET /api/v1/sso/login/{provider_id}", func(w http.ResponseWriter, req *http.Request) {
			pid, err := uuid.Parse(req.PathValue("provider_id"))
			if err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid provider_id", nil))
				return
			}
			redir := req.URL.Query().Get("redirect_uri")
			if redir == "" {
				redir = r.svc.PublicBaseURL + "/api/v1/sso/callback"
			}
			res, err := r.svc.Commerce.BuildOIDCAuthURL(req.Context(), pid, redir)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, res)
		})
		r.mux.HandleFunc("GET /scim/v2/Users", func(w http.ResponseWriter, req *http.Request) {
			tid, err := scimAuth(req)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			res, err := r.svc.Commerce.ListSCIMUsers(req.Context(), tid, 1, 50)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/scim+json")
			domain.WriteJSON(w, http.StatusOK, res)
		})
		r.mux.HandleFunc("POST /scim/v2/Users", func(w http.ResponseWriter, req *http.Request) {
			tid, err := scimAuth(req)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			var in struct {
				UserName    string `json:"userName"`
				DisplayName string `json:"displayName"`
				Active      *bool  `json:"active"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid SCIM JSON", nil))
				return
			}
			active := true
			if in.Active != nil {
				active = *in.Active
			}
			u, err := r.svc.Commerce.ProvisionSCIMUser(req.Context(), tid, in.UserName, in.DisplayName, active)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/scim+json")
			domain.WriteJSON(w, http.StatusCreated, u)
		})
		r.mux.HandleFunc("GET /scim/v2/Users/{id}", func(w http.ResponseWriter, req *http.Request) {
			tid, err := scimAuth(req)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			uid, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid user id", nil))
				return
			}
			u, err := r.svc.Commerce.GetSCIMUser(req.Context(), tid, uid)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/scim+json")
			domain.WriteJSON(w, http.StatusOK, u)
		})
		r.mux.HandleFunc("PATCH /scim/v2/Users/{id}", func(w http.ResponseWriter, req *http.Request) {
			tid, err := scimAuth(req)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			uid, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid user id", nil))
				return
			}
			var in struct {
				DisplayName *string `json:"displayName"`
				Active      *bool   `json:"active"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid SCIM JSON", nil))
				return
			}
			u, err := r.svc.Commerce.PatchSCIMUser(req.Context(), tid, uid, in.DisplayName, in.Active)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/scim+json")
			domain.WriteJSON(w, http.StatusOK, u)
		})
		r.mux.HandleFunc("DELETE /scim/v2/Users/{id}", func(w http.ResponseWriter, req *http.Request) {
			tid, err := scimAuth(req)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			uid, err := uuid.Parse(req.PathValue("id"))
			if err != nil {
				domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid user id", nil))
				return
			}
			if err := r.svc.Commerce.DeleteSCIMUser(req.Context(), tid, uid); err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}

	// ============================================================
	// M2/M3 Open Web Federation: WebFinger, ActivityPub Actor/Outbox/Inbox
	// ============================================================
	if r.svc.Network != nil {
		r.mux.HandleFunc("GET /.well-known/webfinger", func(w http.ResponseWriter, req *http.Request) {
			res, err := r.svc.Network.ResolveWebFinger(req.Context(), req.URL.Query().Get("resource"))
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/jrd+json")
			domain.WriteJSON(w, http.StatusOK, res)
		})
		r.mux.HandleFunc("GET /ap/actors/{handle}", func(w http.ResponseWriter, req *http.Request) {
			actor, err := r.svc.Network.GetPublicActor(req.Context(), req.PathValue("handle"))
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/activity+json")
			domain.WriteJSON(w, http.StatusOK, actor)
		})
		r.mux.HandleFunc("GET /ap/actors/{handle}/outbox", func(w http.ResponseWriter, req *http.Request) {
			box, err := r.svc.Network.GetPublicOutbox(req.Context(), req.PathValue("handle"))
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			w.Header().Set("Content-Type", "application/activity+json")
			domain.WriteJSON(w, http.StatusOK, box)
		})
		r.mux.HandleFunc("POST /ap/actors/{handle}/inbox", func(w http.ResponseWriter, req *http.Request) {
			body, err := io.ReadAll(io.LimitReader(req.Body, 256*1024))
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			res, err := r.svc.Network.ReceiveInboxActivity(req.Context(), req.PathValue("handle"), body)
			if err != nil {
				domain.WriteError(w, "", err)
				return
			}
			domain.WriteJSON(w, http.StatusAccepted, res)
		})
	}
}
