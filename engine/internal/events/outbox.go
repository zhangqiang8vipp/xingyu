package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

const (
	ConsumerSearchIndexer     = "search_indexer"
	ConsumerSSEHub            = "sse_hub"
	ConsumerPubRefresh        = "pub_refresh"
	ConsumerWebhookDispatcher = "webhook_dispatcher"
)

// EmitTx writes a domain event into outbox_events and schedules deliveries inside the caller's transaction.
func EmitTx(ctx context.Context, tx pgx.Tx, env domain.EventEnvelope, consumers []string, dedupKey string, debounce time.Duration) error {
	if env.EventID == uuid.Nil {
		env.EventID = domain.NewID()
	}
	if env.SchemaVersion <= 0 {
		env.SchemaVersion = 1
	}
	if env.OccurredAt.IsZero() {
		env.OccurredAt = time.Now().UTC()
	}
	payloadBytes, err := json.Marshal(env.Payload)
	if err != nil {
		return fmt.Errorf("marshal event payload: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO outbox_events (id, tenant_id, aggregate_type, aggregate_id, aggregate_version, event_type, schema_version, payload, trace_id, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, env.EventID, env.TenantID, env.AggregateType, env.AggregateID, env.AggregateVersion, env.EventType, env.SchemaVersion, payloadBytes, env.TraceID, env.OccurredAt)
	if err != nil {
		return fmt.Errorf("insert outbox_events: %w", err)
	}

	runAfter := time.Now().UTC().Add(debounce)
	for _, consumer := range consumers {
		// Debounce: if there's already a pending delivery with the same dedup_key for this consumer,
		// mark older pending deliveries superseded so only the latest version runs after the debounce window.
		if dedupKey != "" && debounce > 0 {
			_, _ = tx.Exec(ctx, `
				UPDATE outbox_deliveries
				SET delivery_status = 'succeeded', last_error = 'debounced_by_newer_event', updated_at = NOW()
				WHERE tenant_id = $1 AND consumer_name = $2 AND dedup_key = $3 AND delivery_status = 'pending'
			`, env.TenantID, consumer, dedupKey)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO outbox_deliveries (id, event_id, tenant_id, consumer_name, dedup_key, delivery_status, run_after)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), 'pending', $6)
		`, domain.NewID(), env.EventID, env.TenantID, consumer, dedupKey, runAfter)
		if err != nil {
			return fmt.Errorf("insert outbox_deliveries(%s): %w", consumer, err)
		}
	}
	return nil
}

// EmitWebhookOnlyTx emits an outbox event consumed solely by the webhook dispatcher. Unlike
// EmitTx it never schedules SSE/consumer deliveries, and it skips the insert entirely when the
// current tenant has no enabled webhook subscribed to env.EventType (or "*"), so high-volume
// event streams (e.g. conversation messages) add no outbox churn for tenants without webhooks.
// Must be called inside a tenant transaction (app.current_tenant_id set) so the webhooks RLS
// policy scopes the subscription check to the right tenant.
func EmitWebhookOnlyTx(ctx context.Context, tx pgx.Tx, env domain.EventEnvelope) error {
	var interested bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM webhooks
			WHERE enabled = TRUE
			  AND ($1 = ANY(subscribed_events) OR '*' = ANY(subscribed_events))
			  AND (cardinality(conversation_ids) = 0 OR $2 = ANY(conversation_ids))
		)
	`, env.EventType, env.AggregateID).Scan(&interested); err != nil {
		return fmt.Errorf("check webhook subscriptions: %w", err)
	}
	if !interested {
		return nil
	}
	return EmitTx(ctx, tx, env, []string{ConsumerWebhookDispatcher}, "", 0)
}

// Handler processes a single outbox event for a consumer.
type Handler func(ctx context.Context, env domain.EventEnvelope) error

// Worker polls outbox_deliveries with SKIP LOCKED using the migrator/worker pool.
// Each event is executed with tenant context isolated via SET LOCAL.
type Worker struct {
	pool         *db.Pool
	consumerName string
	handler      Handler
	batchSize    int
	pollInterval time.Duration
}

func NewWorker(pool *db.Pool, consumerName string, handler Handler) *Worker {
	return &Worker{
		pool:         pool,
		consumerName: consumerName,
		handler:      handler,
		batchSize:    16,
		pollInterval: 1 * time.Second,
	}
}

func (w *Worker) Run(ctx context.Context) {
	baseInterval := w.pollInterval
	if baseInterval <= 0 {
		baseInterval = 1 * time.Second
	}
	maxIdleInterval := 10 * time.Second
	if baseInterval > maxIdleInterval {
		maxIdleInterval = baseInterval
	}
	delay := baseInterval
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			count, err := w.processBatchCount(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Error("outbox worker batch error", "consumer", w.consumerName, "err", err)
			}
			if count > 0 {
				// Active burst: drain quickly instead of waiting full idle interval.
				delay = 200 * time.Millisecond
			} else if delay < maxIdleInterval {
				delay *= 2
				if delay > maxIdleInterval {
					delay = maxIdleInterval
				}
			}
			timer.Reset(delay)
		}
	}
}

// ProcessOnce runs a single poll cycle (useful for deterministic tests).
func (w *Worker) ProcessOnce(ctx context.Context) (int, error) {
	return w.processBatchCount(ctx)
}

func (w *Worker) processBatch(ctx context.Context) error {
	_, err := w.processBatchCount(ctx)
	return err
}

type claimedDelivery struct {
	DeliveryID   uuid.UUID
	EventID      uuid.UUID
	TenantID     uuid.UUID
	AttemptCount int
}

func (w *Worker) processBatchCount(ctx context.Context) (int, error) {
	rows, err := w.pool.Query(ctx, `
		UPDATE outbox_deliveries
		SET delivery_status = 'processing',
		    lease_until = NOW() + INTERVAL '60 seconds',
		    attempt_count = attempt_count + 1,
		    updated_at = NOW()
		WHERE id IN (
			SELECT id
			FROM outbox_deliveries
			WHERE consumer_name = $1
			  AND delivery_status IN ('pending', 'failed')
			  AND run_after <= NOW()
			  AND (lease_until IS NULL OR lease_until < NOW())
			ORDER BY run_after ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, event_id, tenant_id, attempt_count
	`, w.consumerName, w.batchSize)
	if err != nil {
		return 0, err
	}
	var claimed []claimedDelivery
	for rows.Next() {
		var c claimedDelivery
		if err := rows.Scan(&c.DeliveryID, &c.EventID, &c.TenantID, &c.AttemptCount); err != nil {
			rows.Close()
			return 0, err
		}
		claimed = append(claimed, c)
	}
	rows.Close()

	for _, c := range claimed {
		w.handleOne(ctx, c)
	}
	return len(claimed), nil
}

func (w *Worker) handleOne(ctx context.Context, c claimedDelivery) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("outbox handler panic recovered", "consumer", w.consumerName, "event_id", c.EventID, "panic", r)
			w.markFailed(ctx, c, fmt.Sprintf("panic: %v", r))
		}
	}()

	var env domain.EventEnvelope
	var rawPayload []byte
	err := w.pool.QueryRow(ctx, `
		SELECT id, tenant_id, aggregate_type, aggregate_id, aggregate_version, event_type, schema_version, payload, trace_id, occurred_at
		FROM outbox_events
		WHERE id = $1
	`, c.EventID).Scan(&env.EventID, &env.TenantID, &env.AggregateType, &env.AggregateID, &env.AggregateVersion, &env.EventType, &env.SchemaVersion, &rawPayload, &env.TraceID, &env.OccurredAt)
	if err != nil {
		w.markFailed(ctx, c, err.Error())
		return
	}
	_ = json.Unmarshal(rawPayload, &env.Payload)

	if err := w.handler(ctx, env); err != nil {
		w.markFailed(ctx, c, err.Error())
		return
	}
	_, _ = w.pool.Exec(ctx, `
		UPDATE outbox_deliveries
		SET delivery_status = 'succeeded', lease_until = NULL, last_error = NULL, updated_at = NOW()
		WHERE id = $1
	`, c.DeliveryID)
}

func (w *Worker) markFailed(ctx context.Context, c claimedDelivery, errMsg string) {
	status := "failed"
	backoffSec := 5 * (1 << min(c.AttemptCount, 6))
	if c.AttemptCount >= 5 {
		status = "dead_letter"
	}
	_, _ = w.pool.Exec(ctx, `
		UPDATE outbox_deliveries
		SET delivery_status = $2,
		    lease_until = NULL,
		    last_error = $3,
		    run_after = NOW() + make_interval(secs => $4),
		    updated_at = NOW()
		WHERE id = $1
	`, c.DeliveryID, status, errMsg, backoffSec)
}

// PresenceEntry tracks who is currently viewing/editing a document (M1 lightweight presence).
type PresenceEntry struct {
	PrincipalID uuid.UUID `json:"principal_id"`
	DisplayName string    `json:"display_name"`
	Mode        string    `json:"mode"` // viewing | editing | agent_writing
	ExpiresAt   time.Time `json:"expires_at"`
}

// sseSubscriber is one live SSE listener. principalID is the effective principal behind the
// stream (zero for unscoped internal/test subscribers, which receive every tenant event).
type sseSubscriber struct {
	ch        chan []byte
	principal uuid.UUID
}

const sseHistoryLimit = 256

type sseHistoryEntry struct {
	id         uint64
	recipients map[uuid.UUID]struct{}
	msg        []byte
}

// BroadcastHook is invoked asynchronously-safe outside the SSE hub mutex on every BroadcastScoped call.
type BroadcastHook func(tenantID uuid.UUID, eventType string, payload any, recipients map[uuid.UUID]struct{})

// SSEHub fans out lightweight real-time notifications and presence updates per tenant.
type SSEHub struct {
	mu       sync.RWMutex
	subs     map[uuid.UUID]map[*sseSubscriber]struct{}
	presence map[uuid.UUID]map[uuid.UUID]PresenceEntry // doc_id -> principal_id -> entry
	seq      map[uuid.UUID]uint64
	history  map[uuid.UUID][]sseHistoryEntry
	hook     BroadcastHook
}

// SetBroadcastHook registers an optional side-effect hook (e.g. Web Push on approval gates).
func (h *SSEHub) SetBroadcastHook(fn BroadcastHook) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.hook = fn
	h.mu.Unlock()
}

func NewSSEHub() *SSEHub {
	return &SSEHub{
		subs:     make(map[uuid.UUID]map[*sseSubscriber]struct{}),
		presence: make(map[uuid.UUID]map[uuid.UUID]PresenceEntry),
		seq:      make(map[uuid.UUID]uint64),
		history:  make(map[uuid.UUID][]sseHistoryEntry),
	}
}

// Subscribe registers an unscoped listener that receives every tenant event. It is intended
// for internal consumers and tests; authenticated streams should use SubscribeScoped.
func (h *SSEHub) Subscribe(tenantID uuid.UUID) (chan []byte, func()) {
	return h.subscribe(tenantID, uuid.Nil)
}

// SubscribeScoped registers a listener that only receives tenant-wide events and scoped events
// addressed to principalID. conversation-scoped events never reach non-members.
func (h *SSEHub) SubscribeScoped(tenantID, principalID uuid.UUID) (chan []byte, func()) {
	return h.subscribe(tenantID, principalID)
}

func (h *SSEHub) subscribe(tenantID, principalID uuid.UUID) (chan []byte, func()) {
	ch := make(chan []byte, 128)
	sub := &sseSubscriber{ch: ch, principal: principalID}
	h.mu.Lock()
	if h.subs[tenantID] == nil {
		h.subs[tenantID] = make(map[*sseSubscriber]struct{})
	}
	h.subs[tenantID][sub] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[tenantID], sub)
		close(ch)
		h.mu.Unlock()
	}
}

// Broadcast fans an event out to every subscriber of the tenant.
func (h *SSEHub) Broadcast(tenantID uuid.UUID, eventType string, payload any) {
	h.BroadcastScoped(tenantID, eventType, payload, nil)
}

// BroadcastScoped fans an event out to the given principal IDs (plus unscoped subscribers).
// A nil recipients map means tenant-wide delivery. Scoped subscribers whose principal is not
// listed are skipped, so member-only events (DMs, groups) stay private to their members.
// Each event carries a monotonic per-tenant id so reconnecting clients can resume via Last-Event-ID.
func (h *SSEHub) BroadcastScoped(tenantID uuid.UUID, eventType string, payload any, recipients map[uuid.UUID]struct{}) {
	h.mu.Lock()
	h.seq[tenantID]++
	eventID := h.seq[tenantID]
	msg, err := json.Marshal(map[string]any{"id": eventID, "event": eventType, "data": payload, "ts": time.Now().UTC()})
	if err != nil {
		h.seq[tenantID]--
		h.mu.Unlock()
		return
	}
	var recCopy map[uuid.UUID]struct{}
	if recipients != nil {
		recCopy = make(map[uuid.UUID]struct{}, len(recipients))
		for k := range recipients {
			recCopy[k] = struct{}{}
		}
	}
	hist := append(h.history[tenantID], sseHistoryEntry{id: eventID, recipients: recCopy, msg: msg})
	if len(hist) > sseHistoryLimit {
		hist = append([]sseHistoryEntry(nil), hist[len(hist)-sseHistoryLimit:]...)
	}
	h.history[tenantID] = hist
	for sub := range h.subs[tenantID] {
		if recipients != nil && sub.principal != uuid.Nil {
			if _, ok := recipients[sub.principal]; !ok {
				continue
			}
		}
		select {
		case sub.ch <- msg:
		default:
		}
	}
	hook := h.hook
	h.mu.Unlock()
	if hook != nil {
		hook(tenantID, eventType, payload, recCopy)
	}
}

// ReplayScoped returns buffered events strictly newer than afterID visible to principalID.
// Scoped private events are filtered by the exact same recipient rule as live BroadcastScoped.
func (h *SSEHub) ReplayScoped(tenantID, principalID uuid.UUID, afterID uint64) [][]byte {
	if h == nil || afterID == 0 {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	hist := h.history[tenantID]
	if len(hist) == 0 {
		return nil
	}
	out := make([][]byte, 0)
	for _, entry := range hist {
		if entry.id <= afterID {
			continue
		}
		if entry.recipients != nil && principalID != uuid.Nil {
			if _, ok := entry.recipients[principalID]; !ok {
				continue
			}
		}
		out = append(out, entry.msg)
	}
	return out
}

func (h *SSEHub) Heartbeat(tenantID, docID, principalID uuid.UUID, displayName, mode string) []PresenceEntry {
	now := time.Now().UTC()
	h.mu.Lock()
	if h.presence[docID] == nil {
		h.presence[docID] = make(map[uuid.UUID]PresenceEntry)
	}
	h.presence[docID][principalID] = PresenceEntry{
		PrincipalID: principalID,
		DisplayName: displayName,
		Mode:        mode,
		ExpiresAt:   now.Add(45 * time.Second),
	}
	var active []PresenceEntry
	for pid, entry := range h.presence[docID] {
		if entry.ExpiresAt.Before(now) {
			delete(h.presence[docID], pid)
		} else {
			active = append(active, entry)
		}
	}
	h.mu.Unlock()
	h.Broadcast(tenantID, "presence.updated", map[string]any{"document_id": docID, "active": active})
	return active
}
