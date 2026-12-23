package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/xingyu/engine/internal/domain"
)

func enumArgError(name string, allowed []string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("%s must be one of %s", name, strings.Join(allowed, ", ")), nil)
}

// parseMCPEnumArg validates an optional closed-enum string argument strictly from its raw JSON:
// omitted, null, or blank means "no filter"; a non-string or any value outside allowed is
// rejected with 400 <name> must be one of <v1>, <v2>, ... before any DB access.
func parseMCPEnumArg(name string, raw json.RawMessage, allowed ...string) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", enumArgError(name, allowed)
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	for _, a := range allowed {
		if v == a {
			return v, nil
		}
	}
	return "", enumArgError(name, allowed)
}

// parseMCPLimit validates an optional limit argument strictly: omitted (nil) falls back to def;
// an explicit value must be between 1 and max, otherwise 400
// limit must be between 1 and <max> before any DB access.
// parseMCPRange validates an optional bounded integer argument strictly: omitted (nil) falls
// back to def; an explicit value must be between min and max, otherwise 400
// <name> must be between <min> and <max> before any DB access.
func parseMCPRange(name string, v *int, def, min, max int) (int, error) {
	if v == nil {
		return def, nil
	}
	if *v < min || *v > max {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("%s must be between %d and %d", name, min, max), nil)
	}
	return *v, nil
}

func parseMCPBound(name string, v *int, def, max int) (int, error) {
	return parseMCPRange(name, v, def, 1, max)
}

func parseMCPLimit(limit *int, def, max int) (int, error) {
	return parseMCPBound("limit", limit, def, max)
}
