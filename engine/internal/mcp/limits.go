package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/xingyu/engine/internal/domain"
)

// memoryRecallQueryMaxRunes bounds the free-text memory_recall keyword filter (matches REST ?q=).
const memoryRecallQueryMaxRunes = 200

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

// parseMCPStringArg strictly decodes an optional free-text string argument from its raw JSON:
// omitted, null, or blank means "not provided"; a non-string value is rejected with 400
// <name> must be a string instead of being silently dropped by a lenient struct unmarshal.
func parseMCPStringArg(name string, raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, name+" must be a string", nil)
	}
	return v, nil
}

// parseMCPBoundedText trims an optional free-text string argument and rejects values longer than
// maxRunes (counted after trimming, multibyte-safe) with 400
// <name> must be at most <maxRunes> characters before any DB access.
func parseMCPBoundedText(name, rawValue string, maxRunes int) (string, error) {
	v := strings.TrimSpace(rawValue)
	if utf8.RuneCountInString(v) > maxRunes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("%s must be at most %d characters", name, maxRunes), nil)
	}
	return v, nil
}

// mcpAgentHandleMaxBytes bounds agent handles accepted by MCP conversation tools: 64 bytes after
// trimming and stripping one leading '@' (same rule as REST for_agent/from_agent).
const mcpAgentHandleMaxBytes = 64

// parseMCPAgentHandle normalizes an optional agent handle argument (for_agent membership scope
// or from_agent sender filter): trimmed, lowercase, one leading '@' stripped. Empty means "not
// provided". Non-empty values longer than 64 bytes or containing whitespace are rejected with
// 400 "<param> must be an agent handle" before any DB access.
func parseMCPAgentHandle(param, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	h := strings.ToLower(strings.TrimPrefix(raw, "@"))
	if h == "" || len(h) > mcpAgentHandleMaxBytes || strings.ContainsAny(h, " \t\r\n") {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, param+" must be an agent handle", nil)
	}
	return h, nil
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
