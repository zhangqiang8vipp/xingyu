package httpapi

import "io"

// conversationTasksClaimBodyMaxBytes is the ceiling for the optional JSON body of
// POST /api/v1/conversations/{id}/tasks/claim. It matches the router-level
// compactMutationBodyBytes cap for metadata-only writes (50 uuids fit in ~2 KiB),
// replacing the ad-hoc 1 MiB http.MaxBytesReader + json.NewDecoder this handler used.
const conversationTasksClaimBodyMaxBytes = compactMutationBodyBytes

// conversationTasksClaimBody is the optional JSON body of
// POST /api/v1/conversations/{id}/tasks/claim (batch claim). Omitted fields keep the
// handler defaults: no explicit ids (auto-drain oldest open tasks), limit 1, lease 900s.
type conversationTasksClaimBody struct {
	MessageIDs   []string `json:"message_ids"`
	ForAgent     string   `json:"for_agent"`
	Limit        *int     `json:"limit"`
	LeaseSeconds *int     `json:"lease_seconds"`
	WaitSeconds  *int     `json:"wait_seconds"`
}

// decodeConversationTasksClaimBody reads the optional batch-claim body through the shared
// decodeOptionalJSONBody path so it reports the same errors as every other JSON endpoint:
// empty/whitespace body keeps defaults, malformed JSON or wrong field types return 400
// `invalid JSON`, and bodies over conversationTasksClaimBodyMaxBytes return 413
// `request body too large` (instead of the old 400 `invalid request body` and 1 MiB cap).
func decodeConversationTasksClaimBody(r io.Reader) (conversationTasksClaimBody, error) {
	var in conversationTasksClaimBody
	if err := decodeOptionalJSONBody(r, conversationTasksClaimBodyMaxBytes, &in); err != nil {
		return conversationTasksClaimBody{}, err
	}
	return in, nil
}
