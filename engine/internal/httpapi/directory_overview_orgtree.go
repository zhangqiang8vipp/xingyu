package httpapi

// directoryOverviewOrgTreeMax caps how many rows of each organization tree
// table (organizations, organization_units, organization_teams,
// organization_members) GET /api/v1/directory/overview embeds in one response.
// The overview nests the whole tree under each organization, so the loader
// requests one probe row beyond the cap (LIMIT max+1) and flips the
// organizations_truncated flag when any table overflows instead of reading
// without bound.
const directoryOverviewOrgTreeMax = 200

// orgTreeRowBudget tracks how many rows one organization tree table has
// contributed to the directory overview. accept reports false once max rows
// have been accepted, which marks the table truncated; the caller breaks on
// that probe row so it is never appended.
type orgTreeRowBudget struct {
	max       int
	accepted  int
	truncated bool
}

func newOrgTreeRowBudget(max int) *orgTreeRowBudget {
	return &orgTreeRowBudget{max: max}
}

func (b *orgTreeRowBudget) accept() bool {
	if b.accepted >= b.max {
		b.truncated = true
		return false
	}
	b.accepted++
	return true
}
