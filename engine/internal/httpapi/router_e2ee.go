package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/rag"
)

func (r *Router) registerE2EERoutes() {
	r.mux.HandleFunc("GET /api/v1/e2ee/keys", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		scope := req.URL.Query().Get("scope")
		keys, err := r.svc.Doc.ListE2EEKeys(req.Context(), pc, scope)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"keys": keys})
	}))

	r.mux.HandleFunc("POST /api/v1/e2ee/keys", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		var in doc.RegisterE2EEKeyInput
		if err := decodeRequiredJSONBody(req.Body, e2eeKeyBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		rec, err := r.svc.Doc.RegisterE2EEKey(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, map[string]any{"key": rec})
	}))

	r.mux.HandleFunc("POST /api/v1/e2ee/keys/{kid}/status", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		kid := req.PathValue("kid")
		var in struct {
			Status string `json:"status"`
		}
		if err := decodeRequiredJSONBody(req.Body, e2eeKeyStatusBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if err := r.svc.Doc.UpdateE2EEKeyStatus(req.Context(), pc, kid, in.Status); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "kid": kid, "status": in.Status})
	}))

	r.mux.HandleFunc("GET /api/v1/e2ee/documents", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		docs, err := r.svc.Doc.ListVaultDocuments(req.Context(), pc)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"documents": docs})
	}))

	r.mux.HandleFunc("POST /api/v1/documents/{id}/purge-plaintext", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		docID, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		purged, err := r.svc.Doc.PurgePlaintextHistory(req.Context(), pc, docID)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "purged_versions": purged})
	}))

	r.mux.HandleFunc("POST /api/v1/e2ee/rotate-batch", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		var in doc.RotateBatchInput
		if err := decodeRequiredJSONBody(req.Body, e2eeRotateBatchBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		updated, err := r.svc.Doc.RotateE2EEBatch(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "updated_documents": updated})
	}))

	// Stateless, no-log embedding proxy so client can compute orthogonal blinded vectors
	r.mux.HandleFunc("POST /api/v1/e2ee/embed", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		var in struct {
			Inputs []string `json:"inputs"`
		}
		if err := decodeRequiredJSONBody(req.Body, e2eeEmbedBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		enabled, model, space, dim, vecs, err := r.svc.RAG.EmbedStateless(req.Context(), in.Inputs)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"enabled":   enabled,
			"model":     model,
			"space":     space,
			"dimension": dim,
			"vectors":   vecs,
		})
	}))

	// Store client-encrypted chunks + HMAC-SM3 blind tokens + orthogonally blinded vectors
	r.mux.HandleFunc("POST /api/v1/e2ee/chunks", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		var in struct {
			DocumentID uuid.UUID               `json:"document_id"`
			KID        string                  `json:"kid"`
			Chunks     []rag.BlindedChunkInput `json:"chunks"`
		}
		if err := decodeRequiredJSONBody(req.Body, e2eeChunksBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		stored, err := r.svc.RAG.UpsertBlindedChunks(req.Context(), pc, in.DocumentID, in.KID, in.Chunks)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "stored": stored})
	}))

	// Search E2EE blinded index & vectors without exposing plaintext/keys to the server
	r.mux.HandleFunc("POST /api/v1/e2ee/search", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		var in rag.BlindSearchRequest
		if err := decodeRequiredJSONBody(req.Body, e2eeSearchBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		hits, err := r.svc.RAG.SearchE2EEEncrypted(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"hits": hits})
	}))

	// Ephemeral RAM-only Cloud MCP Unlock (allows ChatGPT/remote MCP to search & read E2EE docs for N minutes)
	r.mux.HandleFunc("GET /api/v1/e2ee/mcp-unlock", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		domain.WriteJSON(w, http.StatusOK, r.svc.RAG.StatusMCP(pc.TenantID, pc.EffectiveUserID()))
	}))

	r.mux.HandleFunc("POST /api/v1/e2ee/mcp-unlock", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		var in struct {
			PrivateKey string `json:"private_key"`
			KID        string `json:"kid"`
			TTLMinutes int    `json:"ttl_minutes"`
		}
		if err := decodeRequiredJSONBody(req.Body, e2eeMCPUnlockBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if strings.TrimSpace(in.PrivateKey) == "" {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "private_key is required", nil))
			return
		}
		ttl := time.Duration(in.TTLMinutes) * time.Minute
		status, err := r.svc.RAG.UnlockMCP(pc.TenantID, pc.EffectiveUserID(), in.PrivateKey, in.KID, ttl)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, status)
	}))

	r.mux.HandleFunc("DELETE /api/v1/e2ee/mcp-unlock", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		r.svc.RAG.LockMCP(pc.TenantID, pc.EffectiveUserID())
		domain.WriteJSON(w, http.StatusOK, map[string]any{"unlocked": false})
	}))
}
