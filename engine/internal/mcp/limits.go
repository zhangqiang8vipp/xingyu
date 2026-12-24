package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"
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
	if !validMCPAgentHandle(h) {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, param+" must be an agent handle", nil)
	}
	return h, nil
}

// validMCPAgentHandle reports whether h (already trimmed, '@'-stripped and lower-cased) is a
// well-formed agent handle: non-empty, at most 64 bytes and free of whitespace and control
// characters. Shared by the caller/recipient handle parsers and conversation member entries.
func validMCPAgentHandle(h string) bool {
	if h == "" || len(h) > mcpAgentHandleMaxBytes {
		return false
	}
	return strings.IndexFunc(h, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// mcpMaxRecipients bounds the deduplicated recipient list accepted by room_post / conversation_send.
const mcpMaxRecipients = 50

// splitMCPRecipientTokens splits a single or comma/whitespace-separated recipient string into
// normalized lowercase agent handles (one leading '@' stripped). Blank input returns nil.
// Control characters (other than whitespace separators \t/\r/\n), bare '@', handles > 64 bytes,
// or non-blank strings that yield zero handles (e.g. ",") fail with 400 "<param> must be an agent handle".
func splitMCPRecipientTokens(param, raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, param+" must be an agent handle", nil)
		}
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == '，' || unicode.IsSpace(r)
	})
	if len(parts) == 0 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, param+" must be an agent handle", nil)
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p), "@"))
		if !validMCPAgentHandle(h) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, param+" must be an agent handle", nil)
		}
		out = append(out, h)
	}
	return out, nil
}

// parseMCPRecipientHandles validates and normalizes room_post / conversation_send explicit
// recipients (to_agent string, to_agents array): comma/whitespace-separated values are split,
// trimmed, stripped of one leading '@', lowercased and deduplicated into a canonical slice.
// Malformed tokens, bare '@', non-whitespace control characters, handles > 64 bytes, or > 50
// unique recipients are rejected with 400 before any DB access.
func parseMCPRecipientHandles(toAgent string, toAgents []string) (string, []string, error) {
	merged := make([]string, 0, len(toAgents)+1)
	seen := make(map[string]bool, len(toAgents)+1)
	appendUnique := func(tokens []string) {
		for _, tok := range tokens {
			if !seen[tok] {
				seen[tok] = true
				merged = append(merged, tok)
			}
		}
	}
	oneTokens, err := splitMCPRecipientTokens("to_agent", toAgent)
	if err != nil {
		return "", nil, err
	}
	appendUnique(oneTokens)
	for _, raw := range toAgents {
		tokens, terr := splitMCPRecipientTokens("to_agents", raw)
		if terr != nil {
			return "", nil, terr
		}
		appendUnique(tokens)
	}
	if len(merged) > mcpMaxRecipients {
		return "", nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("to_agents must contain at most %d unique recipients", mcpMaxRecipients), nil)
	}
	if len(merged) == 0 {
		return "", []string{}, nil
	}
	return strings.Join(merged, ","), merged, nil
}

// mcpToHumanMaxBytes bounds room_post's optional to_human human assignee (email or handle).
const mcpToHumanMaxBytes = 254

// mcpTargetNodeMaxBytes bounds room_post's optional target_node relay node id.
const mcpTargetNodeMaxBytes = 128

// badBoundToken reports whether v exceeds maxBytes or contains whitespace or control characters.
func badBoundToken(v string, maxBytes int) bool {
	if len(v) == 0 || len(v) > maxBytes {
		return true
	}
	return strings.IndexFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0
}

// parseMCPToHuman normalizes room_post's optional to_human human assignee (email or handle):
// trimmed, one leading '@' stripped. Blank means "no human assignee". A bare "@", anything
// longer than 254 bytes, or a value containing whitespace or control characters is rejected
// with 400 "to_human must be a human handle or email of at most 254 bytes without whitespace
// or control characters" before any DB access (previously such values fell through to a 404
// account lookup).
func parseMCPToHuman(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	v = strings.TrimPrefix(v, "@")
	if badBoundToken(v, mcpToHumanMaxBytes) {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "to_human must be a human handle or email of at most 254 bytes without whitespace or control characters", nil)
	}
	return v, nil
}

// parseMCPTargetNode validates room_post's optional target_node relay node id: trimmed, blank
// means "not provided". Anything longer than 128 bytes or containing whitespace or control
// characters is rejected with 400 "target_node must be a node id of at most 128 bytes without
// whitespace or control characters" before any DB access (previously an unknown or malformed
// target_node silently failed to match any online relay and slipped past the stale-node guard).
func parseMCPTargetNode(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if badBoundToken(v, mcpTargetNodeMaxBytes) {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "target_node must be a node id of at most 128 bytes without whitespace or control characters", nil)
	}
	return v, nil
}

// parseMCPBoundedToken validates an optional room_post metadata token (session, effort,
// native_session_id, snapshot_sha, git_commit): trimmed, blank means "not provided". A
// non-blank value must be at most maxBytes bytes and free of whitespace and control characters,
// otherwise 400 "<name> must be at most <maxBytes> bytes without whitespace or control
// characters" before any DB access.
func parseMCPBoundedToken(name, raw string, maxBytes int) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if badBoundToken(v, maxBytes) {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("%s must be at most %d bytes without whitespace or control characters", name, maxBytes), nil)
	}
	return v, nil
}

// parseMCPTextNoControl validates an optional free-text room_post metadata value (session_title):
// trimmed, blank means "not provided"; non-blank must be at most maxRunes runes with no control
// characters (other than nothing — tabs/newlines are rejected), otherwise 400
// "<name> must be at most <maxRunes> characters without control characters".
func parseMCPTextNoControl(name, raw string, maxRunes int) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > maxRunes || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("%s must be at most %d characters without control characters", name, maxRunes), nil)
	}
	return v, nil
}

// parseMCPModel validates room_post's optional model tag with the same rule as the conversation
// model setting: trimmed, blank means "not provided"; non-blank must be at most 64 bytes of
// printable ASCII without spaces, otherwise 400 "model must be at most 64 characters" /
// "model must be printable ASCII without spaces".
func parseMCPModel(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if len(v) > 64 {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "model must be at most 64 characters", nil)
	}
	for i := 0; i < len(v); i++ {
		if v[i] <= 0x20 || v[i] >= 0x7f {
			return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "model must be printable ASCII without spaces", nil)
		}
	}
	return v, nil
}

// mcpReaderCursorMaxBytes bounds the resolved read-cursor key accepted by room_read's explicit
// reader argument: "reader:"+name when unprefixed, otherwise the value verbatim (e.g.
// "agent:claude", "user:<uuid>"). Longer values used to be silently byte-truncated.
const mcpReaderCursorMaxBytes = 160

// parseMCPReaderCursor validates room_read's optional explicit reader cursor name: trimmed;
// blank means "use the default cursor". The resolved key (prefixed with "reader:" when it has no
// ":") must be at most 160 bytes and must not contain whitespace or control characters;
// anything else is 400 "reader must be a cursor name of at most 160 bytes without whitespace or
// control characters" before any DB access.
func parseMCPReaderCursor(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	key := raw
	if !strings.Contains(key, ":") {
		key = "reader:" + key
	}
	bad := len(key) > mcpReaderCursorMaxBytes
	if !bad {
		for _, r := range key {
			if unicode.IsSpace(r) || unicode.IsControl(r) {
				bad = true
				break
			}
		}
	}
	if bad {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "reader must be a cursor name of at most 160 bytes without whitespace or control characters", nil)
	}
	return raw, nil
}

// mcpRoomArgMaxBytes bounds room keys accepted by MCP room / conversation tool arguments, the
// bootstrap resources and the MCP methods shared with the REST room write endpoints. It matches
// the 128-byte cap on REST room query params (§99/§100), so no room key entry point can exceed
// the keys stored in agent_room_messages.room.
const mcpRoomArgMaxBytes = 128

// validateRoomKeyLength rejects a trimmed room key longer than mcpRoomArgMaxBytes with 400
// "room must be at most 128 bytes" before any DB access.
func validateRoomKeyLength(room string) error {
	if len(strings.TrimSpace(room)) > mcpRoomArgMaxBytes {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room must be at most 128 bytes", nil)
	}
	return nil
}

// validateMCPRoomArg applies validateRoomKeyLength to the top-level string "room" argument of a
// tools/call arguments object, so every room-taking tool (room_post, room_read, room_lease,
// room_rewind, conversation_*, agent_bootstrap_get, ...) shares one bound before the dispatch
// switch. Missing/null/blank rooms pass; malformed arguments or a non-string room are left for
// each tool's own argument decoding to reject.
func validateMCPRoomArg(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil
	}
	roomRaw, ok := args["room"]
	if !ok {
		return nil
	}
	var room string
	if err := json.Unmarshal(roomRaw, &room); err != nil {
		return nil
	}
	return validateRoomKeyLength(room)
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
