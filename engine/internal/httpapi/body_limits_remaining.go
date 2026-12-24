package httpapi

// Per-endpoint request body ceilings for the remaining handlers migrated from
// unbounded json.NewDecoder(req.Body).Decode to decodeRequiredJSONBody /
// decodeOptionalJSONBody. Values mirror what the router-level mutation limit
// middleware already enforced for each route (compactMutationBodyBytes = 64 KiB
// or the 1 MiB default), except where the route is exempt from that middleware
// (PUT /pages/{slug}, POST /documents, PATCH /documents/{id},
// POST /documents/{id}/patch and the e2ee chunks/embed/rotate-batch routes),
// in which case the handler itself is now the only ceiling.
const (
	spacePatchBodyMaxBytes         = compactMutationBodyBytes // PATCH /spaces/{id}
	pagePutBodyMaxBytes            = 1 << 20                  // PUT /pages/{slug} (exempt)
	askConfigBodyMaxBytes          = compactMutationBodyBytes // PUT /admin/ask-config
	roomHeartbeatBodyMaxBytes      = compactMutationBodyBytes // POST /rooms/heartbeat
	warRoomRewindBodyMaxBytes      = 256 << 10                // POST /war-room/rewind
	roomPresenceBodyMaxBytes       = compactMutationBodyBytes // POST /war-room/presence
	spaceCreateBodyMaxBytes        = compactMutationBodyBytes // POST /spaces
	documentCreateBodyMaxBytes     = 1 << 20                  // POST /documents (exempt)
	documentUpdateBodyMaxBytes     = 1 << 20                  // PATCH /documents/{id} (exempt)
	documentPatchBodyMaxBytes      = 1 << 20                  // POST /documents/{id}/patch (exempt)
	searchBodyMaxBytes             = compactMutationBodyBytes // POST /search
	publicationPublishBodyMaxBytes = 1 << 20                  // POST /publications/publish
	e2eeKeyBodyMaxBytes            = compactMutationBodyBytes // POST /e2ee/keys
	e2eeKeyStatusBodyMaxBytes      = compactMutationBodyBytes // POST /e2ee/keys/{kid}/status
	e2eeRotateBatchBodyMaxBytes    = 1 << 20                  // POST /e2ee/rotate-batch (exempt)
	e2eeEmbedBodyMaxBytes          = 1 << 20                  // POST /e2ee/embed (exempt)
	e2eeChunksBodyMaxBytes         = 8 << 20                  // POST /e2ee/chunks (exempt, ciphertext chunks + vectors)
	e2eeSearchBodyMaxBytes         = 1 << 20                  // POST /e2ee/search
	e2eeMCPUnlockBodyMaxBytes      = compactMutationBodyBytes // POST /e2ee/mcp-unlock
	webhookCreateBodyMaxBytes      = compactMutationBodyBytes // POST /webhooks
	webhookUpdateBodyMaxBytes      = compactMutationBodyBytes // PATCH /webhooks/{id}
	proposalReviewBodyMaxBytes     = compactMutationBodyBytes // POST /proposals/{id}/review
	conversationInviteBodyMaxBytes = 8 << 10                  // POST /conversations/{id}/invites
)
