package httpapi

// Per-endpoint request body ceilings for the extended routes registered in
// router_v2.go, migrated from unbounded json.NewDecoder(req.Body).Decode and
// io.ReadAll(io.LimitReader(...)) calls to decodeRequiredJSONBody /
// readBoundedRawBody. Values mirror the router-level mutation limit middleware
// (compactMutationBodyBytes = 64 KiB for metadata-only writes, 1 MiB default
// for content-bearing writes), except where the route is exempt from that
// middleware (POST /artifacts, /registry/components, /templates,
// /ingest/obsidian) or already had its own raw ceiling.
const (
	patCreateBodyMaxBytes           = compactMutationBodyBytes // POST /pats
	spaceACLGrantBodyMaxBytes       = compactMutationBodyBytes // POST /spaces/{id}/acl
	documentProposalBodyMaxBytes    = 1 << 20                  // POST /documents/{id}/proposals
	conflictResolveBodyMaxBytes     = compactMutationBodyBytes // POST /conflicts/{id}/resolve
	documentRelationBodyMaxBytes    = compactMutationBodyBytes // POST /documents/{id}/relations
	memoryRememberBodyMaxBytes      = 1 << 20                  // POST /memories
	publicCommentBodyMaxBytes       = 1 << 20                  // POST /public/v1/sites/{handle}/posts/{slug}/comments
	commentModerateBodyMaxBytes     = compactMutationBodyBytes // PATCH /comments/{id}/moderate
	annotationCreateBodyMaxBytes    = 1 << 20                  // POST /annotations
	verificationCreateBodyMaxBytes  = 1 << 20                  // POST /verifications
	invitationCreateBodyMaxBytes    = compactMutationBodyBytes // POST /invitations
	invitationAcceptBodyMaxBytes    = compactMutationBodyBytes // POST /invitations/accept
	realtimeSessionBodyMaxBytes     = 1 << 20                  // POST /realtime/sessions
	realtimeFlushBodyMaxBytes       = 1 << 20                  // POST /realtime/sessions/{id}/flush
	ingestURLBodyMaxBytes           = 1 << 20                  // POST /ingest/url
	obsidianIngestMaxBytes          = 50 << 20                 // POST /ingest/obsidian (exempt, raw ZIP)
	artifactRegisterBodyMaxBytes    = 1 << 20                  // POST /artifacts (exempt)
	chatSessionCreateBodyMaxBytes   = 1 << 20                  // POST /chat/sessions
	registryComponentBodyMaxBytes   = 1 << 20                  // POST /registry/components (exempt)
	templateCreateBodyMaxBytes      = 1 << 20                  // POST /templates (exempt)
	templateInstantiateBodyMaxBytes = 1 << 20                  // POST /templates/{id}/instantiate
	activityPubInboxMaxBytes        = 256 << 10                // POST /ap/actors/{handle}/inbox (raw activity)
)
