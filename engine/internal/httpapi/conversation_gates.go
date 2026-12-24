package httpapi

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
)

// listConversationGates implements GET /api/v1/conversations/{id}/gates?status=open|resolved|all&limit=50.
// Used by Web and Desktop approval cards to show pending decision/tool-use gates without Feishu.
func (r *Router) listConversationGates(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("status")))
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "resolved" && status != "all" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be open, resolved, or all", nil))
		return
	}
	limit, limErr := parseConversationTaskLimit(req.URL.Query().Get("limit"))
	if limErr != nil {
		domain.WriteError(w, pc.RequestID, limErr)
		return
	}
	var items []map[string]any
	var room string
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		room = c.Room
		items, err = mcp.ListConversationGatesTx(req.Context(), tx, pc.TenantID, c.ID, status, limit)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"room":  room,
		"gates": items,
	})
}

// resolveConversationGate implements POST /api/v1/conversations/{id}/gates/{gateID}/resolve.
// Resolving a decision/tool-use gate unblocks task cards and emits conversation.task, so it is a
// writer mutation like every other conversation endpoint: reader-profile PATs are rejected
// before any path/body parsing or DB access (MCP conversation_task gate_resolve is likewise
// restricted to the writer profile).
func (r *Router) resolveConversationGate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	gateID, err := uuid.Parse(strings.TrimSpace(req.PathValue("gateID")))
	if err != nil || gateID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid gate id", nil))
		return
	}
	var in struct {
		Resolution string `json:"resolution"`
	}
	if err := decodeRequiredJSONBody(req.Body, compactMutationBodyBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	resolution := strings.TrimSpace(in.Resolution)
	if resolution == "" || utf8.RuneCountInString(resolution) > 120 {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resolution is required (<=120 chars)", nil))
		return
	}
	var convID uuid.UUID
	var room string
	var out map[string]any
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		convID = c.ID
		room = c.Room
		out, err = mcp.ResolveConversationGateTx(req.Context(), tx, pc, c.ID, gateID, resolution)
		if err != nil {
			return err
		}
		if idemp, _ := out["idempotent"].(bool); !idemp {
			detail := map[string]any{
				"resolution": out["resolution"],
				"task_id":    out["task_id"],
				"via":        "rest",
			}
			if ts, ok := out["task_status"]; ok {
				detail["task_status"] = ts
			}
			r.recordConversationEvent(req.Context(), tx, pc.TenantID, c.ID, pc, "task.gate_resolved", "task_gate", gateID.String(), detail)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	out["room"] = room
	if idemp, _ := out["idempotent"].(bool); !idemp {
		r.broadcastConversationEvent(req.Context(), pc.TenantID, convID, "conversation.task", map[string]any{
			"conversation_id": convID.String(),
			"room":            room,
			"action":          "gate_resolve",
			"gate_id":         gateID.String(),
			"task_id":         out["task_id"],
			"status":          "resolved",
			"resolution":      out["resolution"],
			"at":              time.Now().UTC(),
		})
	}
	domain.WriteJSON(w, http.StatusOK, out)
}
