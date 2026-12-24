package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
	"github.com/xingyu/engine/internal/security"
)

func randomHexToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func oauthToAppError(err error) *domain.AppError {
	var oe *auth.OAuthError
	if errors.As(err, &oe) {
		return domain.NewError(oe.Status, domain.ErrBadRequest, oe.Description, nil)
	}
	var ae *domain.AppError
	if errors.As(err, &ae) {
		return ae
	}
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, err.Error(), nil)
}

func (r *Router) recordMCPActivity(ctx context.Context, pc *domain.PrincipalContext, method, toolName string, statusCode, durationMs int) {
	if r.svc.AdminPool == nil || pc == nil {
		return
	}
	_, _ = r.svc.AdminPool.Exec(ctx, `
		INSERT INTO mcp_activity_logs (id, tenant_id, actor_id, client_label, method, tool_name, status_code, duration_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, domain.NewID(), pc.TenantID, pc.ActorID, pc.ActorType, method, toolName, statusCode, durationMs)
}

func (r *Router) registerParityRoutes() {
	// ============================================================
	// 1. OAuth 2.1 DCR + Authorize Consent + Revoke + Clients + MCP Activity
	// ============================================================
	r.mux.HandleFunc("POST /oauth/register", func(w http.ResponseWriter, req *http.Request) {
		if !r.oauthLimiter.Allow("register:" + req.RemoteAddr) {
			w.Header().Set("Retry-After", "60")
			writeOAuthError(w, &auth.OAuthError{Status: http.StatusTooManyRequests, Code: "slow_down", Description: "rate limit exceeded"})
			return
		}
		var in struct {
			ClientName              string   `json:"client_name"`
			RedirectURIs            []string `json:"redirect_uris"`
			Scope                   string   `json:"scope"`
			TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64*1024)).Decode(&in); err != nil {
			writeOAuthError(w, &auth.OAuthError{Status: http.StatusBadRequest, Code: "invalid_client_metadata", Description: "invalid JSON"})
			return
		}
		if in.TokenEndpointAuthMethod != "" && in.TokenEndpointAuthMethod != "none" {
			writeOAuthError(w, &auth.OAuthError{Status: http.StatusBadRequest, Code: "invalid_client_metadata", Description: "only public clients (token_endpoint_auth_method=none) are supported"})
			return
		}
		var tenantID uuid.UUID
		if err := r.svc.AdminPool.QueryRow(req.Context(), `SELECT id FROM tenants ORDER BY created_at ASC LIMIT 1`).Scan(&tenantID); err != nil {
			writeOAuthError(w, err)
			return
		}
		clientName := strings.TrimSpace(in.ClientName)
		if clientName == "" {
			clientName = "MCP Client"
		}
		clientID, scopes, err := r.svc.OAuth.RegisterClient(req.Context(), tenantID, clientName, in.RedirectURIs, strings.Fields(in.Scope))
		if err != nil {
			writeOAuthError(w, err)
			return
		}
		writeOAuthJSON(w, http.StatusCreated, map[string]any{
			"client_id":                  clientID,
			"client_id_issued_at":        time.Now().Unix(),
			"client_name":                clientName,
			"redirect_uris":              in.RedirectURIs,
			"grant_types":                []string{"authorization_code", "refresh_token"},
			"response_types":             []string{"code"},
			"token_endpoint_auth_method": "none",
			"scope":                      strings.Join(scopes, " "),
		})
	})

	r.mux.HandleFunc("POST /oauth/authorize/decision", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		if pc.AuthMethod != "session" && pc.AuthMethod != "pat" {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, "FORBIDDEN", "OAuth authorization decisions require an interactive session or user PAT", nil))
			return
		}
		var in struct {
			ClientID            string   `json:"client_id"`
			RedirectURI         string   `json:"redirect_uri"`
			CodeChallenge       string   `json:"code_challenge"`
			CodeChallengeMethod string   `json:"code_challenge_method"`
			State               string   `json:"state"`
			Scopes              []string `json:"scopes"`
			Resource            string   `json:"resource"`
			Decision            string   `json:"decision"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64*1024)).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		client, err := r.svc.OAuth.ResolveClient(req.Context(), in.ClientID, in.RedirectURI)
		if err != nil {
			domain.WriteError(w, pc.RequestID, oauthToAppError(err))
			return
		}
		if in.Decision != "approve" {
			u, _ := url.Parse(in.RedirectURI)
			if u != nil && in.RedirectURI != "" {
				q := u.Query()
				q.Set("error", "access_denied")
				if in.State != "" {
					q.Set("state", in.State)
				}
				u.RawQuery = q.Encode()
				domain.WriteJSON(w, http.StatusOK, map[string]any{"redirect_to": u.String(), "status": "denied"})
				return
			}
			domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "denied"})
			return
		}
		if in.CodeChallengeMethod != "" && !strings.EqualFold(in.CodeChallengeMethod, "S256") {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "code_challenge_method must be S256", nil))
			return
		}
		resource, ok := r.svc.OAuth.CanonicalizeResource(in.Resource)
		if !ok {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resource does not match this MCP server", nil))
			return
		}
		if len(in.Scopes) == 2 && ((in.Scopes[0] == "mcp:read" && in.Scopes[1] == "mcp:write") || (in.Scopes[0] == "mcp:write" && in.Scopes[1] == "mcp:read")) {
			// Older consent page sent mcp:read mcp:write as a synthetic default; let the server pick defaults allowed by the client.
			in.Scopes = nil
		}
		scopes, err := auth.NormalizeOAuthScopes(in.Scopes, client.AllowedScopes)
		if err != nil {
			domain.WriteError(w, pc.RequestID, oauthToAppError(err))
			return
		}
		profiles := auth.OAuthProfilesForScopes(scopes)
		if len(profiles) == 0 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "at least one readable scope is required", nil))
			return
		}
		code, err := r.svc.OAuth.IssueAuthCode(req.Context(), pc, client.ClientID, client.RegMode, in.RedirectURI, in.CodeChallenge, resource, scopes, profiles, nil)
		if err != nil {
			domain.WriteError(w, pc.RequestID, oauthToAppError(err))
			return
		}
		// Record CIMD clients in oauth_clients for visibility in the owner's client list.
		_, _ = r.svc.AdminPool.Exec(req.Context(), `
			INSERT INTO oauth_clients (id, tenant_id, client_id, client_name, redirect_uris, scopes, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (client_id) DO NOTHING
		`, domain.NewID(), pc.TenantID, client.ClientID, client.ClientName, client.RedirectURIs, scopes, pc.ActorID)

		redirectTo := ""
		if u, err := url.Parse(in.RedirectURI); err == nil && in.RedirectURI != "" {
			q := u.Query()
			q.Set("code", code)
			if in.State != "" {
				q.Set("state", in.State)
			}
			u.RawQuery = q.Encode()
			redirectTo = u.String()
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"status":      "approved",
			"code":        code,
			"redirect_to": redirectTo,
		})
	}))

	r.mux.HandleFunc("POST /oauth/revoke", func(w http.ResponseWriter, req *http.Request) {
		if !r.oauthLimiter.Allow("revoke:" + req.RemoteAddr) {
			w.Header().Set("Retry-After", "60")
			writeOAuthError(w, &auth.OAuthError{Status: http.StatusTooManyRequests, Code: "slow_down", Description: "rate limit exceeded"})
			return
		}
		var in struct {
			ClientID string `json:"client_id"`
			Token    string `json:"token"`
		}
		req.Body = http.MaxBytesReader(w, req.Body, 64*1024)
		ct := strings.ToLower(strings.TrimSpace(req.Header.Get("Content-Type")))
		if strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
			if err := req.ParseForm(); err != nil {
				writeOAuthError(w, &auth.OAuthError{Status: http.StatusBadRequest, Code: "invalid_request", Description: "malformed form body"})
				return
			}
			in.ClientID = req.FormValue("client_id")
			in.Token = req.FormValue("token")
		} else {
			if err := decodeOptionalJSONBody(req.Body, 64<<10, &in); err != nil {
				writeOAuthError(w, err)
				return
			}
		}
		if in.ClientID == "" {
			if u, _, ok := req.BasicAuth(); ok && u != "" {
				in.ClientID = u
			}
		}
		if in.Token != "" {
			hash := security.SHA256Hex(in.Token)
			_, _ = r.svc.AdminPool.Exec(req.Context(), `UPDATE oauth_grants SET revoked_at = NOW() WHERE token_hash = $1 AND ($2 = '' OR client_id = $2)`, hash, in.ClientID)
		} else if pc, err := r.authenticate(req); err == nil && in.ClientID != "" && (pc.AuthMethod == "session" || pc.AuthMethod == "pat") {
			_, _ = r.svc.AdminPool.Exec(req.Context(), `UPDATE oauth_clients SET revoked_at = NOW() WHERE tenant_id = $1 AND client_id = $2`, pc.TenantID, in.ClientID)
			_, _ = r.svc.AdminPool.Exec(req.Context(), `UPDATE oauth_grants SET revoked_at = NOW() WHERE tenant_id = $1 AND client_id = $2`, pc.TenantID, in.ClientID)
		}
		writeOAuthJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
	})

	r.mux.HandleFunc("GET /api/v1/oauth/clients", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		type clientRow struct {
			ID           uuid.UUID  `json:"id"`
			ClientID     string     `json:"client_id"`
			ClientName   string     `json:"client_name"`
			RedirectURIs []string   `json:"redirect_uris"`
			Scopes       []string   `json:"scopes"`
			RevokedAt    *time.Time `json:"revoked_at,omitempty"`
			CreatedAt    time.Time  `json:"created_at"`
		}
		out := []clientRow{}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `
				SELECT id, client_id, client_name, redirect_uris, scopes, revoked_at, created_at
				FROM oauth_clients ORDER BY created_at DESC LIMIT 50
			`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var c clientRow
				if rows.Scan(&c.ID, &c.ClientID, &c.ClientName, &c.RedirectURIs, &c.Scopes, &c.RevokedAt, &c.CreatedAt) == nil {
					out = append(out, c)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"clients": out})
	}))

	r.mux.HandleFunc("DELETE /api/v1/oauth/clients/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid id", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `UPDATE oauth_clients SET revoked_at = NOW() WHERE id = $1`, id)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
	}))

	r.mux.HandleFunc("GET /api/v1/mcp/activity", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		type actRow struct {
			ID          uuid.UUID `json:"id"`
			ClientLabel string    `json:"client_label"`
			Method      string    `json:"method"`
			ToolName    string    `json:"tool_name"`
			StatusCode  int       `json:"status_code"`
			DurationMs  int       `json:"duration_ms"`
			CreatedAt   time.Time `json:"created_at"`
		}
		out := []actRow{}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `
				SELECT id, client_label, method, tool_name, status_code, duration_ms, created_at
				FROM mcp_activity_logs ORDER BY created_at DESC LIMIT 50
			`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var a actRow
				if rows.Scan(&a.ID, &a.ClientLabel, &a.Method, &a.ToolName, &a.StatusCode, &a.DurationMs, &a.CreatedAt) == nil {
					out = append(out, a)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"activities": out})
	}))

	// ============================================================
	// 2. Spaces Rename / Move / Inherit ACL / Delete Empty Space
	// ============================================================
	r.mux.HandleFunc("PATCH /api/v1/spaces/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
			return
		}
		if _, err := r.svc.Auth.AuthorizeSpace(req.Context(), pc, id, "admin"); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		var in struct {
			Name          *string    `json:"name"`
			Description   *string    `json:"description"`
			ParentSpaceID *uuid.UUID `json:"parent_space_id"`
			InheritACL    *bool      `json:"inherit_acl"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
				if _, err := tx.Exec(req.Context(), `UPDATE spaces SET name = $2, updated_at = NOW() WHERE id = $1`, id, strings.TrimSpace(*in.Name)); err != nil {
					return err
				}
			}
			if in.Description != nil {
				if _, err := tx.Exec(req.Context(), `UPDATE spaces SET description = $2, updated_at = NOW() WHERE id = $1`, id, *in.Description); err != nil {
					return err
				}
			}
			if in.InheritACL != nil {
				if _, err := tx.Exec(req.Context(), `UPDATE spaces SET inherit_acl = $2, updated_at = NOW() WHERE id = $1`, id, *in.InheritACL); err != nil {
					return err
				}
			}
			if in.ParentSpaceID != nil && *in.ParentSpaceID != id {
				if _, err := tx.Exec(req.Context(), `UPDATE spaces SET parent_space_id = $2, updated_at = NOW() WHERE id = $1`, id, *in.ParentSpaceID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "status": "updated"})
	}))

	r.mux.HandleFunc("DELETE /api/v1/spaces/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
			return
		}
		if _, err := r.svc.Auth.AuthorizeSpace(req.Context(), pc, id, "admin"); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			var docCnt, childCnt int
			_ = tx.QueryRow(req.Context(), `SELECT COUNT(*) FROM documents WHERE space_id = $1 AND deleted_at IS NULL`, id).Scan(&docCnt)
			_ = tx.QueryRow(req.Context(), `SELECT COUNT(*) FROM spaces WHERE parent_space_id = $1`, id).Scan(&childCnt)
			if docCnt > 0 || childCnt > 0 {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, fmt.Sprintf("空间非空（含 %d 篇文档、%d 个子空间），请先移空后再删除", docCnt, childCnt), nil)
			}
			_, err := tx.Exec(req.Context(), `DELETE FROM spaces WHERE id = $1`, id)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
	}))

	// ============================================================
	// 3. Blobs / Files Library
	// ============================================================
	r.mux.HandleFunc("GET /api/v1/blobs", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		type blobRow struct {
			ID        uuid.UUID `json:"id"`
			Filename  string    `json:"filename"`
			MimeType  string    `json:"mime_type"`
			SizeBytes int64     `json:"size_bytes"`
			CreatedAt time.Time `json:"created_at"`
		}
		out := []blobRow{}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `
				SELECT id, COALESCE(original_filename, 'unnamed'), COALESCE(mime_type, 'application/octet-stream'), COALESCE(size_bytes, 0), created_at
				FROM blobs WHERE lifecycle_state = 'finalized' AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 100
			`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var b blobRow
				if rows.Scan(&b.ID, &b.Filename, &b.MimeType, &b.SizeBytes, &b.CreatedAt) == nil {
					out = append(out, b)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"blobs": out})
	}))

	r.mux.HandleFunc("DELETE /api/v1/blobs/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid blob id", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			// 只标记无引用的文件，保留对象键供现有孤儿清理流程回收。
			tag, err := tx.Exec(req.Context(), `
				UPDATE blobs SET lifecycle_state = 'orphan_marked'
				WHERE id = $1 AND lifecycle_state = 'finalized' AND deleted_at IS NULL
				  AND NOT EXISTS (SELECT 1 FROM blob_refs WHERE blob_id = $1)
				  AND NOT EXISTS (SELECT 1 FROM widget_artifact_versions WHERE source_blob_id = $1 OR bundle_blob_id = $1)
			`, id)
			if err == nil && tag.RowsAffected() == 0 {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "asset is in use or no longer available", nil)
			}
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
	}))

	// ============================================================
	// 4. Private Preview Links (/preview/[token])
	// ============================================================
	r.registerStudioDocuments()
	r.mux.HandleFunc("GET /api/v1/documents/{id}/preview-links", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		docID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		if err := r.authorizePreview(req.Context(), pc, docID); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		type linkRow struct {
			ID        uuid.UUID `json:"id"`
			Token     string    `json:"token"`
			Label     string    `json:"label"`
			ExpiresAt time.Time `json:"expires_at"`
			CreatedAt time.Time `json:"created_at"`
		}
		out := []linkRow{}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `
				SELECT id, token, label, expires_at, created_at
				FROM preview_links
				WHERE document_id = $1 AND revoked_at IS NULL AND expires_at > NOW()
				ORDER BY created_at DESC LIMIT 20
			`, docID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var l linkRow
				if rows.Scan(&l.ID, &l.Token, &l.Label, &l.ExpiresAt, &l.CreatedAt) == nil {
					out = append(out, l)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"links": out})
	}))

	r.mux.HandleFunc("POST /api/v1/documents/{id}/preview-links", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		docID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		if err := r.authorizePreview(req.Context(), pc, docID); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		label, ttlHours, err := parsePreviewLinkInput(req.Body)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		token := "prv_" + randomHexToken(20)
		exp := time.Now().Add(time.Duration(ttlHours) * time.Hour)
		id := domain.NewID()
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `
				INSERT INTO preview_links (id, tenant_id, document_id, token, label, created_by, expires_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
			`, id, pc.TenantID, docID, token, label, pc.ActorID, exp)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{
			"id":         id,
			"token":      token,
			"label":      label,
			"expires_at": exp,
		})
	}))

	r.mux.HandleFunc("GET /public/v1/preview/{token}", func(w http.ResponseWriter, req *http.Request) {
		token := strings.TrimSpace(req.PathValue("token"))
		if !previewTokenAcceptable(token) {
			domain.WriteError(w, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "预览链接无效或已过期", nil))
			return
		}
		var docID uuid.UUID
		var label, title, summary, content string
		var headVersion int
		var expiresAt time.Time
		err := r.svc.AdminPool.QueryRow(req.Context(), `
			SELECT p.document_id, p.label, p.expires_at, d.title, d.summary, d.content_markdown, d.head_version
			FROM preview_links p
			JOIN documents d ON d.id = p.document_id AND d.tenant_id = p.tenant_id
			WHERE p.token = $1 AND p.revoked_at IS NULL AND p.expires_at > NOW()
			    AND d.deleted_at IS NULL AND d.lifecycle_status = 'active'
		`, token).Scan(&docID, &label, &expiresAt, &title, &summary, &content, &headVersion)
		if err != nil {
			domain.WriteError(w, "", domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "预览链接无效或已过期", err))
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"document_id":      docID,
			"label":            label,
			"expires_at":       expiresAt,
			"title":            title,
			"summary":          summary,
			"content_markdown": content,
			"head_version":     headVersion,
		})
	})

	// ============================================================
	// 5. Categories CRUD
	// ============================================================
	r.mux.HandleFunc("GET /api/v1/categories", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		type catRow struct {
			ID          uuid.UUID `json:"id"`
			Slug        string    `json:"slug"`
			Name        string    `json:"name"`
			Description string    `json:"description"`
			SortOrder   int       `json:"sort_order"`
		}
		out := []catRow{}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `SELECT id, slug, name, description, sort_order FROM categories ORDER BY sort_order ASC, created_at ASC`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var c catRow
				if rows.Scan(&c.ID, &c.Slug, &c.Name, &c.Description, &c.SortOrder) == nil {
					out = append(out, c)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"categories": out})
	}))

	r.mux.HandleFunc("POST /api/v1/categories", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		name, slug, description, perr := parseCategoryCreate(req.Body)
		if perr != nil {
			domain.WriteError(w, pc.RequestID, perr)
			return
		}
		if slug == "" {
			slug = fmt.Sprintf("cat-%d", time.Now().Unix())
		}
		id := domain.NewID()
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `INSERT INTO categories (id, tenant_id, slug, name, description) VALUES ($1, $2, $3, $4, $5)`,
				id, pc.TenantID, slug, name, description)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, mapCategoryCreateError(err))
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "slug": slug, "name": name})
	}))

	r.mux.HandleFunc("DELETE /api/v1/categories/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid id", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `DELETE FROM categories WHERE id = $1`, id)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
	}))

	// ============================================================
	// 6. Organizations / Units / Teams / Members
	// ============================================================
	r.mux.HandleFunc("GET /api/v1/organizations", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		type orgRow struct {
			ID          uuid.UUID `json:"id"`
			Name        string    `json:"name"`
			Slug        string    `json:"slug"`
			Description string    `json:"description"`
			CreatedAt   time.Time `json:"created_at"`
		}
		out := []orgRow{}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `SELECT id, name, slug, description, created_at FROM organizations ORDER BY created_at ASC`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var o orgRow
				if rows.Scan(&o.ID, &o.Name, &o.Slug, &o.Description, &o.CreatedAt) == nil {
					out = append(out, o)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"organizations": out})
	}))

	r.mux.HandleFunc("POST /api/v1/organizations", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			Name        string `json:"name"`
			Slug        string `json:"slug"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		name, slug, description, verr := validateOrgCreate(in.Name, in.Slug, in.Description)
		if verr != nil {
			domain.WriteError(w, pc.RequestID, verr)
			return
		}
		if slug == "" {
			slug = fmt.Sprintf("org-%d", time.Now().Unix())
		}
		in.Name, in.Slug, in.Description = name, slug, description
		id := domain.NewID()
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `INSERT INTO organizations (id, tenant_id, name, slug, description, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
				id, pc.TenantID, name, slug, description, pc.ActorID)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name, "slug": in.Slug})
	}))

	r.mux.HandleFunc("GET /api/v1/organizations/{id}/units", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		type unitRow struct {
			ID           uuid.UUID  `json:"id"`
			ParentUnitID *uuid.UUID `json:"parent_unit_id,omitempty"`
			Name         string     `json:"name"`
			Description  string     `json:"description"`
		}
		out := []unitRow{}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `SELECT id, parent_unit_id, name, description FROM organization_units WHERE organization_id = $1 ORDER BY created_at ASC`, orgID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var u unitRow
				if rows.Scan(&u.ID, &u.ParentUnitID, &u.Name, &u.Description) == nil {
					out = append(out, u)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"units": out})
	}))

	r.mux.HandleFunc("POST /api/v1/organizations/{id}/units", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		var in struct {
			Name         string     `json:"name"`
			ParentUnitID *uuid.UUID `json:"parent_unit_id"`
			Description  string     `json:"description"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		name, description, verr := validateOrgTreeText(in.Name, in.Description)
		if verr != nil {
			domain.WriteError(w, pc.RequestID, verr)
			return
		}
		in.Name = name
		id := domain.NewID()
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `INSERT INTO organization_units (id, tenant_id, organization_id, parent_unit_id, name, description) VALUES ($1, $2, $3, $4, $5, $6)`,
				id, pc.TenantID, orgID, in.ParentUnitID, name, description)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name})
	}))

	r.mux.HandleFunc("DELETE /api/v1/organizations/{id}/units/{unitId}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		unitID, err := uuid.Parse(req.PathValue("unitId"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid unit id", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `DELETE FROM organization_units WHERE id = $1 AND organization_id = $2 AND tenant_id = $3`, unitID, orgID, pc.TenantID)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
	}))

	r.mux.HandleFunc("GET /api/v1/organizations/{id}/teams", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		type teamRow struct {
			ID          uuid.UUID  `json:"id"`
			UnitID      *uuid.UUID `json:"unit_id,omitempty"`
			Name        string     `json:"name"`
			Description string     `json:"description"`
		}
		out := []teamRow{}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `SELECT id, unit_id, name, description FROM organization_teams WHERE organization_id = $1 ORDER BY created_at ASC`, orgID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var t teamRow
				if rows.Scan(&t.ID, &t.UnitID, &t.Name, &t.Description) == nil {
					out = append(out, t)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"teams": out})
	}))

	r.mux.HandleFunc("POST /api/v1/organizations/{id}/teams", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		var in struct {
			Name        string     `json:"name"`
			UnitID      *uuid.UUID `json:"unit_id"`
			Description string     `json:"description"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		name, description, verr := validateOrgTreeText(in.Name, in.Description)
		if verr != nil {
			domain.WriteError(w, pc.RequestID, verr)
			return
		}
		in.Name = name
		id := domain.NewID()
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `INSERT INTO organization_teams (id, tenant_id, organization_id, unit_id, name, description) VALUES ($1, $2, $3, $4, $5, $6)`,
				id, pc.TenantID, orgID, in.UnitID, name, description)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name})
	}))

	r.mux.HandleFunc("DELETE /api/v1/organizations/{id}/teams/{teamId}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		teamID, err := uuid.Parse(req.PathValue("teamId"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid team id", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `DELETE FROM organization_teams WHERE id = $1 AND organization_id = $2 AND tenant_id = $3`, teamID, orgID, pc.TenantID)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
	}))

	r.mux.HandleFunc("GET /api/v1/organizations/{id}/members", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		type memberRow struct {
			ID          uuid.UUID  `json:"id"`
			UnitID      *uuid.UUID `json:"unit_id,omitempty"`
			TeamID      *uuid.UUID `json:"team_id,omitempty"`
			Email       string     `json:"email"`
			DisplayName string     `json:"display_name"`
			Role        string     `json:"role"`
			Status      string     `json:"status"`
		}
		out := []memberRow{}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `SELECT id, unit_id, team_id, email, display_name, role, status FROM organization_members WHERE organization_id = $1 ORDER BY created_at ASC`, orgID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var m memberRow
				if rows.Scan(&m.ID, &m.UnitID, &m.TeamID, &m.Email, &m.DisplayName, &m.Role, &m.Status) == nil {
					out = append(out, m)
				}
			}
			return rows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"members": out})
	}))

	r.mux.HandleFunc("POST /api/v1/organizations/{id}/members", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		var in struct {
			Email       string     `json:"email"`
			DisplayName string     `json:"display_name"`
			Role        string     `json:"role"`
			UnitID      *uuid.UUID `json:"unit_id"`
			TeamID      *uuid.UUID `json:"team_id"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		email, displayName, role, verr := validateOrgMemberInput(in.Email, in.DisplayName, in.Role)
		if verr != nil {
			domain.WriteError(w, pc.RequestID, verr)
			return
		}
		in.Email, in.DisplayName, in.Role = email, displayName, role
		id := domain.NewID()
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `INSERT INTO organization_members (id, tenant_id, organization_id, unit_id, team_id, email, display_name, role) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				id, pc.TenantID, orgID, in.UnitID, in.TeamID, email, displayName, role)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "email": in.Email, "role": in.Role})
	}))

	r.mux.HandleFunc("PATCH /api/v1/organizations/{id}/members/{memberId}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		memberID, err := uuid.Parse(req.PathValue("memberId"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
			return
		}
		var in struct {
			Role string `json:"role"`
		}
		if derr := json.NewDecoder(req.Body).Decode(&in); derr != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		role, verr := normalizeOrgRole(in.Role, false)
		if verr != nil {
			domain.WriteError(w, pc.RequestID, verr)
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			tag, uerr := tx.Exec(req.Context(), `UPDATE organization_members SET role = $2 WHERE id = $1 AND organization_id = $3 AND tenant_id = $4`, memberID, role, orgID, pc.TenantID)
			if uerr != nil {
				return uerr
			}
			if tag.RowsAffected() == 0 {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
			}
			return nil
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "updated", "role": role})
	}))

	r.mux.HandleFunc("DELETE /api/v1/organizations/{id}/members/{memberId}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		orgID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
			return
		}
		memberID, err := uuid.Parse(req.PathValue("memberId"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
			return
		}
		err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `DELETE FROM organization_members WHERE id = $1 AND organization_id = $2 AND tenant_id = $3`, memberID, orgID, pc.TenantID)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
	}))

	// ============================================================
	// 7. Account Self-Service (Register, Forgot/Reset Password)
	// ============================================================
	r.mux.HandleFunc("POST /api/v1/auth/register", func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Email       string `json:"email"`
			Password    string `json:"password"`
			DisplayName string `json:"display_name"`
		}
		req.Body = http.MaxBytesReader(w, req.Body, 64*1024)
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		if !r.authLimiter.Allow("register:" + email) {
			w.Header().Set("Retry-After", "60")
			domain.WriteError(w, "", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "注册请求过于频繁，请稍后再试", nil))
			return
		}
		if email == "" || len(in.Password) < 8 {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "请输入有效邮箱且密码不少于 8 位", nil))
			return
		}
		if strings.TrimSpace(in.DisplayName) == "" {
			in.DisplayName = strings.Split(email, "@")[0]
		}
		if err := r.svc.Auth.RegisterPersonal(req.Context(), email, strings.TrimSpace(in.DisplayName), in.Password); err != nil {
			domain.WriteError(w, "", err)
			return
		}
		loginRes, err := r.svc.Auth.LoginPassword(req.Context(), email, in.Password, req.UserAgent(), req.RemoteAddr)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "xingyu_session",
			Value:    loginRes.SessionToken,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   strings.HasPrefix(r.svc.PublicBaseURL, "https://"),
			MaxAge:   86400 * 7,
		})
		domain.WriteJSON(w, http.StatusCreated, loginRes)
	})

	r.mux.HandleFunc("POST /api/v1/auth/forgot-password", func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Email string `json:"email"`
		}
		if err := decodeOptionalJSONBody(req.Body, 64<<10, &in); err != nil {
			domain.WriteError(w, "", err)
			return
		}
		email := strings.ToLower(strings.TrimSpace(in.Email))
		// 未配置邮件投递时不向匿名调用方泄露重置凭证。
		if email == "" {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email required", nil))
			return
		}
		if !r.resetLimiter.Allow("forgot:" + email) {
			w.Header().Set("Retry-After", "60")
			domain.WriteError(w, "", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "请求过于频繁，请稍后再试", nil))
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "manual_recovery"})
	})

	r.mux.HandleFunc("POST /api/v1/auth/reset-password", r.authResetPassword)

	// ============================================================
	// 8. Site Pages (/about etc.), Views, Stats, AI Config, Diagnostics
	// ============================================================
	r.mux.HandleFunc("GET /public/v1/pages/{slug}", func(w http.ResponseWriter, req *http.Request) {
		slug := strings.TrimSpace(req.PathValue("slug"))
		var title, subtitle, content string
		var updatedAt time.Time
		err := r.svc.AdminPool.QueryRow(req.Context(), `
			SELECT title, subtitle, content_markdown, updated_at FROM site_pages WHERE slug = $1 AND tenant_id=(SELECT id FROM tenants ORDER BY created_at ASC LIMIT 1)
		`, slug).Scan(&title, &subtitle, &content, &updatedAt)
		if err != nil {
			if slug == "about" {
				domain.WriteJSON(w, http.StatusOK, map[string]any{
					"slug":             "about",
					"title":            "关于星屿",
					"subtitle":         "在喧嚣之外，留一座思考的岛。",
					"content_markdown": "星屿是一座面向个人创作者与团队的知识出版与协作空间。你可以自由地沉淀私有研究、组织多层知识空间、与团队共创，并通过 MCP 与 OAuth 2.1 将知识安全地连接到你信赖的 AI 工具。",
				})
				return
			}
			domain.WriteError(w, "", domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "page not found", err))
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"slug":             slug,
			"title":            title,
			"subtitle":         subtitle,
			"content_markdown": content,
			"updated_at":       updatedAt,
		})
	})

	r.mux.HandleFunc("GET /api/v1/pages/{slug}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var title, subtitle, content string
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(req.Context(), "SELECT title,subtitle,content_markdown FROM site_pages WHERE tenant_id=$1 AND slug=$2", pc.TenantID, req.PathValue("slug")).Scan(&title, &subtitle, &content)
		})
		if err == pgx.ErrNoRows {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "page not found", nil))
			return
		}
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"title": title, "subtitle": subtitle, "content_markdown": content})
	}))
	r.mux.HandleFunc("PUT /api/v1/pages/{slug}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		slug := strings.TrimSpace(req.PathValue("slug"))
		var in struct {
			Title           string `json:"title"`
			Subtitle        string `json:"subtitle"`
			ContentMarkdown string `json:"content_markdown"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `
				INSERT INTO site_pages (id, tenant_id, slug, title, subtitle, content_markdown, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, NOW())
				ON CONFLICT (tenant_id, slug) DO UPDATE SET title = EXCLUDED.title, subtitle = EXCLUDED.subtitle, content_markdown = EXCLUDED.content_markdown, updated_at = NOW()
			`, domain.NewID(), pc.TenantID, slug, in.Title, in.Subtitle, in.ContentMarkdown)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "saved", "slug": slug})
	}))

	r.mux.HandleFunc("POST /public/v1/views/{slug}", func(w http.ResponseWriter, req *http.Request) {
		slug := strings.TrimSpace(req.PathValue("slug"))
		var tenantID uuid.UUID
		if err := r.svc.AdminPool.QueryRow(req.Context(), `SELECT id FROM tenants ORDER BY created_at ASC LIMIT 1`).Scan(&tenantID); err != nil {
			domain.WriteJSON(w, http.StatusOK, map[string]any{"view_count": 0})
			return
		}
		var count int64
		_ = r.svc.AdminPool.QueryRow(req.Context(), `
			INSERT INTO post_views (id, tenant_id, slug, view_count, updated_at)
			VALUES ($1, $2, $3, 1, NOW())
			ON CONFLICT (tenant_id, slug) DO UPDATE SET view_count = post_views.view_count + 1, updated_at = NOW()
			RETURNING view_count
		`, domain.NewID(), tenantID, slug).Scan(&count)
		domain.WriteJSON(w, http.StatusOK, map[string]any{"slug": slug, "view_count": count})
	})

	r.mux.HandleFunc("GET /api/v1/stats", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var spaceCnt, docCnt, pubCnt, blobCnt, orgCnt int
		var totalViews int64
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			// 与工作台列表保持一致，排除旧版本、已撤回的发布快照及未完成的上传。
			return tx.QueryRow(req.Context(), `
				SELECT (SELECT COUNT(*) FROM spaces WHERE deleted_at IS NULL),
				       (SELECT COUNT(*) FROM documents WHERE deleted_at IS NULL),
				       (SELECT COUNT(*) FROM publications WHERE is_current AND visibility = 'public' AND withdrawn_at IS NULL),
				       (SELECT COUNT(*) FROM blobs WHERE lifecycle_state = 'finalized' AND deleted_at IS NULL),
				       (SELECT COUNT(*) FROM organizations),
				       (SELECT COALESCE(SUM(view_count), 0) FROM post_views)
			`).Scan(&spaceCnt, &docCnt, &pubCnt, &blobCnt, &orgCnt, &totalViews)
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"spaces":        spaceCnt,
			"documents":     docCnt,
			"publications":  pubCnt,
			"blobs":         blobCnt,
			"organizations": orgCnt,
			"total_views":   totalViews,
		})
	}))

	r.mux.HandleFunc("GET /api/v1/admin/ask-config", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var provider, baseURL, model, masked string
		var quota int
		var enabled bool
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(req.Context(), `
				SELECT provider, base_url, model, api_key_masked, daily_quota, enabled
				FROM ai_runtime_configs LIMIT 1
			`).Scan(&provider, &baseURL, &model, &masked, &quota, &enabled)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			domain.WriteJSON(w, http.StatusOK, map[string]any{
				"provider":       "openrouter",
				"base_url":       "https://openrouter.ai/api/v1",
				"model":          "google/gemini-2.5-flash",
				"api_key_masked": "",
				"daily_quota":    200,
				"enabled":        true,
			})
			return
		}
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"provider":       provider,
			"base_url":       baseURL,
			"model":          model,
			"api_key_masked": masked,
			"daily_quota":    quota,
			"enabled":        enabled,
		})
	}))

	r.mux.HandleFunc("PUT /api/v1/admin/ask-config", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			Provider   string `json:"provider"`
			BaseURL    string `json:"base_url"`
			Model      string `json:"model"`
			APIKey     string `json:"api_key"`
			DailyQuota int    `json:"daily_quota"`
			Enabled    bool   `json:"enabled"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
			return
		}
		masked := ""
		if len(in.APIKey) > 8 {
			masked = "••••" + in.APIKey[len(in.APIKey)-4:]
		} else if in.APIKey != "" {
			masked = "••••••"
		}
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(req.Context(), `
				INSERT INTO ai_runtime_configs (id, tenant_id, provider, base_url, model, api_key_masked, api_key_raw, daily_quota, enabled, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
				ON CONFLICT (tenant_id) DO UPDATE SET
					provider = EXCLUDED.provider,
					base_url = EXCLUDED.base_url,
					model = EXCLUDED.model,
					api_key_masked = CASE WHEN EXCLUDED.api_key_masked <> '' THEN EXCLUDED.api_key_masked ELSE ai_runtime_configs.api_key_masked END,
					api_key_raw = CASE WHEN EXCLUDED.api_key_raw <> '' THEN EXCLUDED.api_key_raw ELSE ai_runtime_configs.api_key_raw END,
					daily_quota = EXCLUDED.daily_quota,
					enabled = EXCLUDED.enabled,
					updated_at = NOW()
			`, domain.NewID(), pc.TenantID, in.Provider, in.BaseURL, in.Model, masked, in.APIKey, in.DailyQuota, in.Enabled)
			return err
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "saved", "api_key_masked": masked})
	}))

	r.mux.HandleFunc("GET /api/v1/admin/diagnostics", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		report, err := r.svc.AppPool.Doctor(req.Context())
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"healthy":           report.Healthy,
			"postgres_version":  strings.Fields(report.PGVersion)[1],
			"rls_forced_tables": report.RLSForcedTables,
			"xcdp_components":   r.svc.Catalog.Count(),
			"mcp_protocol":      mcp.ProtocolVersion,
			"checked_at":        time.Now().UTC(),
		})
	}))
}

// authResetPassword consumes a reset token and sets a new password. A malformed
// or oversized JSON body is reported as such instead of being folded into the
// "new password too short" validation message.
func (r *Router) authResetPassword(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeOptionalJSONBody(req.Body, resetPasswordBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, "", err)
		return
	}
	if len(in.NewPassword) < 8 {
		domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "新密码不少于 8 位", nil))
		return
	}
	if !r.resetLimiter.Allow("reset:" + req.RemoteAddr) {
		w.Header().Set("Retry-After", "60")
		domain.WriteError(w, "", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "重置码校验过于频繁，请稍后再试", nil))
		return
	}
	if err := r.svc.Auth.ResetPassword(req.Context(), strings.TrimSpace(in.Token), in.NewPassword); err != nil {
		domain.WriteError(w, "", err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "reset_ok"})
}
