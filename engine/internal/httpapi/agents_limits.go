package httpapi

// Caps for the merged agent list returned by GET /api/v1/agents. The handler
// reuses loadMergedAgentsAndRelays, so each stream is fetched with a LIMIT max+1
// probe row and the dropped probe row flips the matching *_truncated flag in the
// response. Historical senders keep their own LIMIT 200 in the history query.
const (
	listAgentsProfilesMax = 200
	listAgentsRelaysMax   = 200
)

// listAgentsLoadLimits is the cap set used by listAgents.
var listAgentsLoadLimits = agentLoadLimits{
	profiles: listAgentsProfilesMax,
	relays:   listAgentsRelaysMax,
}
