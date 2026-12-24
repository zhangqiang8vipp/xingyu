package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
	"github.com/xingyu/engine/internal/workflowtpl"
)

const workflowRunStartBodyMaxBytes = 64 << 10

type workflowRunStartInput struct {
	ConversationID string            `json:"conversation_id"`
	Room           string            `json:"room"`
	Variables      map[string]string `json:"variables"`
	IdempotencyKey string            `json:"idempotency_key"`
}

// startWorkflowRunFromTemplate instantiates a template as task cards in a conversation.
func (r *Router) startWorkflowRunFromTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in workflowRunStartInput
	if err := decodeOptionalJSONBody(req.Body, workflowRunStartBodyMaxBytes, &in); err != nil {
		var appErr *domain.AppError
		if errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusRequestEntityTooLarge {
			domain.WriteError(w, pc.RequestID, err)
		} else {
			domain.WriteError(w, pc.RequestID, workflowtpl.ValidationErr("invalid JSON"))
		}
		return
	}
	payload, err := mcp.StartWorkflowRun(req.Context(), r.svc.AppPool, pc, mcp.WorkflowRunStartInput{
		TemplateID:     strings.TrimSpace(req.PathValue("id")),
		ConversationID: in.ConversationID,
		Room:           in.Room,
		Variables:      in.Variables,
		IdempotencyKey: in.IdempotencyKey,
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	status := http.StatusCreated
	if idem, _ := payload["idempotent"].(bool); idem {
		status = http.StatusOK
	}
	domain.WriteJSON(w, status, map[string]any{"data": payload})
}

// listConversationWorkflowRuns lists workflow runs bound to one conversation.
func (r *Router) listConversationWorkflowRuns(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	var limitPtr *int
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			domain.WriteError(w, pc.RequestID, workflowtpl.ValidationErr("limit must be an integer"))
			return
		}
		limitPtr = &n
	}
	payload, err := mcp.ListWorkflowRuns(req.Context(), r.svc.AppPool, pc, mcp.WorkflowRunListInput{
		ConversationID: strings.TrimSpace(req.PathValue("id")),
		Limit:          limitPtr,
		Before:         strings.TrimSpace(q.Get("before")),
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": payload})
}

// getWorkflowRun reads one workflow run with its step cards and derived progress.
func (r *Router) getWorkflowRun(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	payload, err := mcp.GetWorkflowRun(req.Context(), r.svc.AppPool, pc, strings.TrimSpace(req.PathValue("runID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": payload})
}

// cancelWorkflowRun cancels an unfinished workflow run.
func (r *Router) cancelWorkflowRun(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	payload, err := mcp.CancelWorkflowRun(req.Context(), r.svc.AppPool, pc, strings.TrimSpace(req.PathValue("runID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": payload})
}
