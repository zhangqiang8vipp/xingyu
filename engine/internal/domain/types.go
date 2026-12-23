package domain

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// NewID generates a time-ordered UUIDv7.
func NewID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.New()
	}
	return id
}

// RandomHex returns n random bytes encoded as lowercase hex.
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Errorf("crypto/rand failed: %w", err))
	}
	return hex.EncodeToString(b)
}

// Standard business error codes (aligned with mcp_api_contract.md).
const (
	ErrUnauthorized          = "UNAUTHORIZED"
	ErrForbiddenACL          = "FORBIDDEN_ACL"
	ErrScopeInsufficient     = "SCOPE_INSUFFICIENT"
	ErrDelegationRevoked     = "DELEGATION_REVOKED"
	ErrNotFound              = "NOT_FOUND"
	ErrBadRequest            = "BAD_REQUEST"
	ErrConflict              = "CONFLICT"
	ErrVersionMismatch       = "VERSION_MISMATCH"
	ErrMergeConflict         = "MERGE_CONFLICT"
	ErrProposalRequired      = "PROPOSAL_REQUIRED"
	ErrApprovalRequired      = "APPROVAL_REQUIRED"
	ErrApprovalDigestInvalid = "APPROVAL_DIGEST_MISMATCH"
	ErrQuotaExceeded         = "QUOTA_EXCEEDED"
	ErrRateLimited           = "RATE_LIMITED"
	ErrSSRFBlocked           = "SSRF_BLOCKED"
	ErrInvalidBlobMIME       = "INVALID_BLOB_MIME"
	ErrInternal              = "INTERNAL_ERROR"
)

// AppError is a structured domain/API error with HTTP status and machine code.
type AppError struct {
	HTTPStatus int            `json:"-"`
	Code       string         `json:"code"`
	Message    string         `json:"message"`
	RequestID  string         `json:"request_id,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	Cause      error          `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s (%v)", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error { return e.Cause }

func NewError(status int, code, msg string, details map[string]any) *AppError {
	return &AppError{HTTPStatus: status, Code: code, Message: msg, Details: details}
}

func WrapError(status int, code, msg string, cause error) *AppError {
	return &AppError{HTTPStatus: status, Code: code, Message: msg, Cause: cause}
}

// WriteError writes the standard JSON error envelope.
func WriteError(w http.ResponseWriter, reqID string, err error) {
	var ae *AppError
	if !errors.As(err, &ae) {
		ae = &AppError{
			HTTPStatus: http.StatusInternalServerError,
			Code:       ErrInternal,
			Message:    "internal server error",
		}
	}
	ae.RequestID = reqID
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(ae.HTTPStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": ae})
}

// WriteJSON writes a JSON response with status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// PrincipalContext holds the authenticated actor, optional delegator, tenant and effective bounds.
type PrincipalContext struct {
	TenantID        uuid.UUID
	ActorID         uuid.UUID
	ActorType       string // user | agent | service
	OnBehalfOfID    *uuid.UUID
	DelegationID    *uuid.UUID
	DelegationEpoch int64
	PrincipalEpoch  int64
	Scopes          map[string]bool
	ToolProfiles    []string
	AllowedSpaceIDs []uuid.UUID // nil = unrestricted within ACL
	RequireApproval map[string]bool
	AuthMethod      string // session | pat | oauth | bootstrap
	TenantRole      string // effective tenant role for human sessions: owner | admin | member | readonly
	Audience        string // OAuth access token audience (protected resource URL)
	RequestID       string
	TraceID         string
	IPAddress       string
}

func (p *PrincipalContext) EffectiveUserID() uuid.UUID {
	if p.OnBehalfOfID != nil {
		return *p.OnBehalfOfID
	}
	return p.ActorID
}

func (p *PrincipalContext) HasScope(scope string) bool {
	if p.Scopes == nil {
		return false
	}
	if p.Scopes["*"] || p.Scopes["admin"] {
		return true
	}
	return p.Scopes[scope]
}

func (p *PrincipalContext) HasProfile(profile string) bool {
	for _, pr := range p.ToolProfiles {
		if pr == profile {
			return true
		}
	}
	return false
}

// EventEnvelope is the canonical Outbox domain event structure.
type EventEnvelope struct {
	EventID          uuid.UUID      `json:"event_id"`
	TenantID         uuid.UUID      `json:"tenant_id"`
	AggregateType    string         `json:"aggregate_type"`
	AggregateID      uuid.UUID      `json:"aggregate_id"`
	AggregateVersion int64          `json:"aggregate_version"`
	EventType        string         `json:"event_type"`
	SchemaVersion    int            `json:"schema_version"`
	Payload          map[string]any `json:"payload"`
	TraceID          string         `json:"trace_id"`
	OccurredAt       time.Time      `json:"occurred_at"`
}
