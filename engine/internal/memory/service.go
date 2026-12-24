package memory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

type Memory struct {
	ID                     uuid.UUID      `json:"id"`
	TenantID               uuid.UUID      `json:"tenant_id"`
	OwnerPrincipalID       uuid.UUID      `json:"owner_principal_id"`
	AgentPrincipalID       uuid.UUID      `json:"agent_principal_id"`
	MemoryType             string         `json:"memory_type"`      // episodic | semantic | procedural | contextual
	EpistemicStatus        string         `json:"epistemic_status"` // inferred | confirmed
	LifecycleStatus        string         `json:"lifecycle_status"` // active | contested | superseded | expired | retracted
	ScopeType              string         `json:"scope_type"`       // user | workspace | space | task
	ScopeID                *uuid.UUID     `json:"scope_id,omitempty"`
	CanonicalKey           string         `json:"canonical_key"`
	Content                map[string]any `json:"content"`
	ContentHash            string         `json:"content_hash"`
	Confidence             float32        `json:"confidence"`
	SourceType             string         `json:"source_type"`
	SourceRef              string         `json:"source_ref,omitempty"`
	SupersedesMemoryID     *uuid.UUID     `json:"supersedes_memory_id,omitempty"`
	ConfirmedByPrincipalID *uuid.UUID     `json:"confirmed_by_principal_id,omitempty"`
	ConfirmedAt            *time.Time     `json:"confirmed_at,omitempty"`
	CreatedAt              time.Time      `json:"created_at"`
	UpdatedAt              time.Time      `json:"updated_at"`
}

type Service struct {
	pool    *db.Pool
	authSvc *auth.Service
}

func NewService(pool *db.Pool, authSvc *auth.Service) *Service {
	return &Service{pool: pool, authSvc: authSvc}
}

type RememberInput struct {
	MemoryType   string         `json:"memory_type"`
	ScopeType    string         `json:"scope_type"`
	ScopeID      *uuid.UUID     `json:"scope_id,omitempty"`
	CanonicalKey string         `json:"canonical_key"`
	Content      map[string]any `json:"content"`
	Confidence   float32        `json:"confidence"`
	SourceType   string         `json:"source_type"`
	SourceRef      string         `json:"source_ref"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	ValidUntil     *time.Time     `json:"valid_until,omitempty"`
}

type RememberResult struct {
	MemoryID             uuid.UUID  `json:"memory_id"`
	EpistemicStatus      string     `json:"epistemic_status"`
	LifecycleStatus      string     `json:"lifecycle_status"`
	Deduplicated         bool       `json:"deduplicated"`
	ConflictWithMemoryID *uuid.UUID `json:"conflict_with_memory_id,omitempty"`
}

// ValidateRememberInput fills defaults and validates the closed-enum fields of RememberInput
// (memory_type, scope_type, source_type) against the agent_memories CHECK constraints, so a bad
// value fails with a clear 400 instead of surfacing as a database constraint error. It is
// exported so the MCP handler can reject bad input before touching the service.
func ValidateRememberInput(in *RememberInput) error {
	if in.MemoryType == "" {
		in.MemoryType = "semantic"
	}
	if in.ScopeType == "" {
		in.ScopeType = "user"
	}
	if in.SourceType == "" {
		in.SourceType = "agent_inferred"
	}
	in.MemoryType = strings.TrimSpace(in.MemoryType)
	in.ScopeType = strings.TrimSpace(in.ScopeType)
	in.SourceType = strings.TrimSpace(in.SourceType)
	switch in.MemoryType {
	case "episodic", "semantic", "procedural", "contextual":
	default:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "memory_type must be one of episodic, semantic, procedural, contextual", nil)
	}
	switch in.ScopeType {
	case "user", "workspace", "space", "task":
	default:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "scope_type must be one of user, workspace, space, task", nil)
	}
	switch in.SourceType {
	case "user_explicit", "agent_inferred", "document_extract", "task_event":
	default:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "source_type must be one of user_explicit, agent_inferred, document_extract, task_event", nil)
	}
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	if len(in.IdempotencyKey) > maxIdempotencyKeyBytes {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "idempotency_key must be at most 128 bytes without whitespace or control characters", nil)
	}
	for _, r := range in.IdempotencyKey {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "idempotency_key must be at most 128 bytes without whitespace or control characters", nil)
		}
	}
	return nil
}

const maxIdempotencyKeyBytes = 128

// idempotencySourceHash derives a stable, non-reversible tag stored in
// agent_memories.source_hash so a retried remember with the same idempotency_key
// replays the original memory instead of inserting another row. The raw key is
// never persisted.
func idempotencySourceHash(key string) string {
	return "idem:" + security.SHA256Bytes([]byte(key))
}

// idempotencyUniqueIndex is the partial unique index from migration 0035 enforcing one memory
// per (tenant, owner, idempotency hash) for rows tagged with an "idem:" source_hash.
const idempotencyUniqueIndex = "uq_agent_memories_owner_idem_hash"

// errIdempotencyUniqueViolation signals that a concurrent remember with the same owner and
// idempotency_key committed first; Remember rolls back and replays the winner's row.
var errIdempotencyUniqueViolation = errors.New("memory idempotency key conflict")

// isIdempotencyUniqueViolation reports whether err is the PostgreSQL unique violation raised by
// idempotencyUniqueIndex (the concurrent retry race that slips past the pre-insert replay query).
func isIdempotencyUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == idempotencyUniqueIndex
}

// lookupRememberByIdempotency returns the memory already stored for this owner and idempotency
// hash, or pgx.ErrNoRows when the key has not been used yet.
func lookupRememberByIdempotency(ctx context.Context, tx pgx.Tx, ownerID uuid.UUID, idemHash string) (*RememberResult, error) {
	var existingID uuid.UUID
	var existingEpistemic, existingLifecycle string
	err := tx.QueryRow(ctx, `
		SELECT id, epistemic_status, lifecycle_status
		FROM agent_memories
		WHERE owner_principal_id = $1 AND source_hash = $2
		ORDER BY created_at ASC
		LIMIT 1
	`, ownerID, idemHash).Scan(&existingID, &existingEpistemic, &existingLifecycle)
	if err != nil {
		return nil, err
	}
	return &RememberResult{
		MemoryID:        existingID,
		EpistemicStatus: existingEpistemic,
		LifecycleStatus: existingLifecycle,
		Deduplicated:    true,
	}, nil
}

// Remember writes a structured memory candidate (ALWAYS 'inferred' by default; NEVER auto-overwrites 'confirmed' facts).
func (s *Service) Remember(ctx context.Context, pc *domain.PrincipalContext, in RememberInput) (*RememberResult, error) {
	if err := ValidateRememberInput(&in); err != nil {
		return nil, err
	}
	in.CanonicalKey = strings.TrimSpace(in.CanonicalKey)
	if in.CanonicalKey == "" || len(in.Content) == 0 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "canonical_key and content are required", nil)
	}
	if in.Confidence <= 0 || in.Confidence > 1 {
		in.Confidence = 0.7
	}
	contentBytes, err := json.Marshal(in.Content)
	if err != nil {
		return nil, err
	}
	contentHash := security.SHA256Bytes(contentBytes)
	ownerID := pc.EffectiveUserID()
	idemHash := ""
	if in.IdempotencyKey != "" {
		idemHash = idempotencySourceHash(in.IdempotencyKey)
	}

	var res RememberResult
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// 0. Idempotency replay: same owner + idempotency_key (stored hashed in
		// source_hash) returns the original memory even if the payload differs.
		if idemHash != "" {
			replay, err := lookupRememberByIdempotency(ctx, tx, ownerID, idemHash)
			if err == nil {
				res = *replay
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}

		// 1. Exact dedup on (canonical_key, content_hash)
		var existingID uuid.UUID
		var existingEpistemic, existingLifecycle string
		err := tx.QueryRow(ctx, `
			SELECT id, epistemic_status, lifecycle_status
			FROM agent_memories
			WHERE owner_principal_id = $1 AND scope_type = $2
			  AND COALESCE(scope_id, '00000000-0000-0000-0000-000000000000'::uuid) = COALESCE($3::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
			  AND canonical_key = $4 AND content_hash = $5 AND lifecycle_status = 'active'
		`, ownerID, in.ScopeType, in.ScopeID, in.CanonicalKey, contentHash).Scan(&existingID, &existingEpistemic, &existingLifecycle)
		if err == nil {
			res = RememberResult{
				MemoryID:        existingID,
				EpistemicStatus: existingEpistemic,
				LifecycleStatus: existingLifecycle,
				Deduplicated:    true,
			}
			return nil
		}

		// 2. Check if there is an active CONFIRMED memory with the same canonical_key but DIFFERENT content_hash
		var confirmedID uuid.UUID
		lifecycle := "active"
		var conflictID *uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT id FROM agent_memories
			WHERE owner_principal_id = $1 AND scope_type = $2
			  AND COALESCE(scope_id, '00000000-0000-0000-0000-000000000000'::uuid) = COALESCE($3::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
			  AND canonical_key = $4 AND epistemic_status = 'confirmed' AND lifecycle_status = 'active'
			LIMIT 1
		`, ownerID, in.ScopeType, in.ScopeID, in.CanonicalKey).Scan(&confirmedID)
		if err == nil {
			// ADR-03 Invariant: AI inferred memory NEVER overwrites confirmed fact -> mark contested!
			lifecycle = "contested"
			conflictID = &confirmedID
		}

		memID := domain.NewID()
		_, err = tx.Exec(ctx, `
			INSERT INTO agent_memories (
				id, tenant_id, owner_principal_id, agent_principal_id, memory_type,
				epistemic_status, lifecycle_status, scope_type, scope_id, canonical_key,
				content, content_hash, confidence, source_type, source_ref, source_hash, valid_until
			) VALUES (
				$1, $2, $3, $4, $5,
				'inferred', $6, $7, $8, $9,
				$10, $11, $12, $13, NULLIF($14, ''), NULLIF($16, ''), $15
			)
		`, memID, pc.TenantID, ownerID, pc.ActorID, in.MemoryType,
			lifecycle, in.ScopeType, in.ScopeID, in.CanonicalKey,
			contentBytes, contentHash, in.Confidence, in.SourceType, in.SourceRef, in.ValidUntil, idemHash)
		if err != nil {
			if idemHash != "" && isIdempotencyUniqueViolation(err) {
				return errIdempotencyUniqueViolation
			}
			return err
		}
		res = RememberResult{
			MemoryID:             memID,
			EpistemicStatus:      "inferred",
			LifecycleStatus:      lifecycle,
			ConflictWithMemoryID: conflictID,
		}
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "memory.remember", "agent_memory", &memID, "allow", "", map[string]any{"canonical_key": in.CanonicalKey, "lifecycle": lifecycle})
	})
	if errors.Is(err, errIdempotencyUniqueViolation) {
		// A concurrent retry with the same owner and idempotency_key won the unique index race;
		// the failed transaction is rolled back, so replay the committed winner in a fresh tx.
		var replayed *RememberResult
		err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			r, qerr := lookupRememberByIdempotency(ctx, tx, ownerID, idemHash)
			if qerr != nil {
				return qerr
			}
			replayed = r
			return nil
		})
		if err != nil {
			return nil, err
		}
		return replayed, nil
	}
	return &res, err
}

// Confirm promotes an inferred/contested memory to 'confirmed' by a human principal and supersedes the prior confirmed version.
func (s *Service) Confirm(ctx context.Context, pc *domain.PrincipalContext, memoryID uuid.UUID) error {
	if pc.ActorType == "agent" {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "agents cannot self-confirm memories; human confirmation required", nil)
	}
	return s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var ownerID uuid.UUID
		var scopeType, canonicalKey string
		var scopeID *uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT owner_principal_id, scope_type, scope_id, canonical_key
			FROM agent_memories WHERE id = $1
		`, memoryID).Scan(&ownerID, &scopeType, &scopeID, &canonicalKey)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "memory not found", nil)
		}
		if err != nil {
			return err
		}
		if ownerID != pc.EffectiveUserID() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "cannot confirm another user's memory", nil)
		}

		// Find any previous active confirmed memory on the same key and mark it superseded
		var prevID *uuid.UUID
		var tmp uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT id FROM agent_memories
			WHERE owner_principal_id = $1 AND scope_type = $2
			  AND COALESCE(scope_id, '00000000-0000-0000-0000-000000000000'::uuid) = COALESCE($3::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
			  AND canonical_key = $4 AND epistemic_status = 'confirmed' AND lifecycle_status = 'active' AND id != $5
			LIMIT 1
		`, ownerID, scopeType, scopeID, canonicalKey, memoryID).Scan(&tmp); err == nil {
			prevID = &tmp
			_, _ = tx.Exec(ctx, `UPDATE agent_memories SET lifecycle_status = 'superseded', updated_at = NOW() WHERE id = $1`, tmp)
		}

		_, err = tx.Exec(ctx, `
			UPDATE agent_memories
			SET epistemic_status = 'confirmed', lifecycle_status = 'active',
			    supersedes_memory_id = COALESCE($2, supersedes_memory_id),
			    confirmed_by_principal_id = $3, confirmed_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, memoryID, prevID, pc.EffectiveUserID())
		if err != nil {
			return err
		}
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "memory.confirm", "agent_memory", &memoryID, "allow", "", nil)
	})
}

type RecallInput struct {
	Query           string     `json:"query,omitempty"`
	ScopeType       string     `json:"scope_type,omitempty"`
	ScopeID         *uuid.UUID `json:"scope_id,omitempty"`
	EpistemicFilter string     `json:"epistemic_filter,omitempty"` // confirmed_only | all
	Limit           int        `json:"limit,omitempty"`
}

func recallPatterns(query string) []string {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return nil
	}
	escape := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `%`, `\%`)
		s = strings.ReplaceAll(s, `_`, `\_`)
		return "%" + s + "%"
	}
	seen := make(map[string]bool)
	var out []string
	add := func(term string) {
		if term == "" || len(out) >= 12 || seen[term] {
			return
		}
		seen[term] = true
		out = append(out, escape(term))
	}
	fields := strings.FieldsFunc(q, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, tok := range fields {
		runes := []rune(tok)
		if len(runes) < 2 {
			continue
		}
		add(tok)
		// Long CJK runs (no spaces) are split into overlapping bigrams so a sentence like
		// "部署端口配置" still matches memories that only contain 部署/端口.
		if len(runes) >= 3 && isCJKString(tok) {
			for i := 0; i+1 < len(runes); i++ {
				add(string(runes[i : i+2]))
			}
		}
	}
	return out
}

func isCJKString(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func (s *Service) Recall(ctx context.Context, pc *domain.PrincipalContext, in RecallInput) ([]Memory, error) {
	// scope_type and epistemic_filter are closed enums; reject unknown values instead of letting
	// them silently match no rows or fall back to "all".
	switch in.ScopeType {
	case "", "user", "workspace", "space", "task":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "scope_type must be one of user, workspace, space, task", nil)
	}
	switch in.EpistemicFilter {
	case "", "confirmed_only", "all":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "epistemic_filter must be one of confirmed_only, all", nil)
	}
	if in.Limit < 1 || in.Limit > 30 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 30", nil)
	}
	ownerID := pc.EffectiveUserID()
	patterns := recallPatterns(in.Query)
	if patterns == nil {
		patterns = []string{}
	}
	var out []Memory
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, owner_principal_id, agent_principal_id, memory_type,
			       epistemic_status, lifecycle_status, scope_type, scope_id, canonical_key,
			       content, content_hash, confidence, source_type, COALESCE(source_ref, ''),
			       supersedes_memory_id, confirmed_by_principal_id, confirmed_at, created_at, updated_at,
			       (SELECT count(*) FROM unnest($6::text[]) p
			        WHERE canonical_key ILIKE p ESCAPE '\' OR content::text ILIKE p ESCAPE '\') AS match_count
			FROM agent_memories
			WHERE owner_principal_id = $1
			  AND lifecycle_status IN ('active', 'contested')
			  AND (valid_until IS NULL OR valid_until > NOW())
			  AND ($2 = '' OR scope_type = $2)
			  AND ($3::uuid IS NULL OR scope_id = $3)
			  AND ($4 != 'confirmed_only' OR epistemic_status = 'confirmed')
			  AND ($5 = '' OR EXISTS (
			      SELECT 1 FROM unnest($6::text[]) p
			      WHERE canonical_key ILIKE p ESCAPE '\' OR content::text ILIKE p ESCAPE '\'
			  ))
			ORDER BY match_count DESC, (epistemic_status = 'confirmed') DESC, updated_at DESC
			LIMIT $7
		`, ownerID, in.ScopeType, in.ScopeID, in.EpistemicFilter, strings.TrimSpace(in.Query), patterns, in.Limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m Memory
			var rawContent []byte
			var matchCount int
			if err := rows.Scan(&m.ID, &m.TenantID, &m.OwnerPrincipalID, &m.AgentPrincipalID, &m.MemoryType,
				&m.EpistemicStatus, &m.LifecycleStatus, &m.ScopeType, &m.ScopeID, &m.CanonicalKey,
				&rawContent, &m.ContentHash, &m.Confidence, &m.SourceType, &m.SourceRef,
				&m.SupersedesMemoryID, &m.ConfirmedByPrincipalID, &m.ConfirmedAt, &m.CreatedAt, &m.UpdatedAt, &matchCount); err != nil {
				return err
			}
			_ = json.Unmarshal(rawContent, &m.Content)
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}
