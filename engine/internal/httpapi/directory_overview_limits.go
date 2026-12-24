package httpapi

// Caps for the tenant-wide side panels embedded in GET /api/v1/directory/overview.
// Humans are already paginated (queryHumanDirectory) and the organization tree
// is bounded by directoryOverviewOrgTreeMax; these limits bound the merged agent
// list and relay node list that the same response used to load in full.
const (
	directoryOverviewAgentsMax = 200
	directoryOverviewRelaysMax = 200
)

// agentLoadBudget bounds a row stream fetched with LIMIT max+1. A max <= 0
// keeps the stream unbounded (callers such as listContacts that still rely on
// full tenant reads) and never marks it truncated.
type agentLoadBudget struct {
	max       int
	accepted  int
	truncated bool
}

func (b *agentLoadBudget) accept() bool {
	if b.max > 0 && b.accepted >= b.max {
		b.truncated = true
		return false
	}
	b.accepted++
	return true
}

// agentLoadLimits carries the per-stream caps passed to
// loadMergedAgentsAndRelays. A zero field means unbounded.
type agentLoadLimits struct {
	profiles int
	relays   int
}

// directoryOverviewAgentLoadLimits is the cap set used by directoryOverview.
var directoryOverviewAgentLoadLimits = agentLoadLimits{
	profiles: directoryOverviewAgentsMax,
	relays:   directoryOverviewRelaysMax,
}
