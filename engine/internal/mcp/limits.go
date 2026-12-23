package mcp

import (
	"fmt"
	"net/http"

	"github.com/xingyu/engine/internal/domain"
)

// parseMCPLimit validates an optional limit argument strictly: omitted (nil) falls back to def;
// an explicit value must be between 1 and max, otherwise 400
// limit must be between 1 and <max> before any DB access.
func parseMCPLimit(limit *int, def, max int) (int, error) {
	if limit == nil {
		return def, nil
	}
	if *limit < 1 || *limit > max {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("limit must be between 1 and %d", max), nil)
	}
	return *limit, nil
}
