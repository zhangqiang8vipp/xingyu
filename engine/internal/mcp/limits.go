package mcp

import (
	"fmt"
	"net/http"

	"github.com/xingyu/engine/internal/domain"
)

// parseMCPLimit validates an optional limit argument strictly: omitted (nil) falls back to def;
// an explicit value must be between 1 and max, otherwise 400
// limit must be between 1 and <max> before any DB access.
// parseMCPBound validates an optional bounded integer argument strictly: omitted (nil) falls
// back to def; an explicit value must be between 1 and max, otherwise 400
// <name> must be between 1 and <max> before any DB access.
func parseMCPBound(name string, v *int, def, max int) (int, error) {
	if v == nil {
		return def, nil
	}
	if *v < 1 || *v > max {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("%s must be between 1 and %d", name, max), nil)
	}
	return *v, nil
}

func parseMCPLimit(limit *int, def, max int) (int, error) {
	return parseMCPBound("limit", limit, def, max)
}
