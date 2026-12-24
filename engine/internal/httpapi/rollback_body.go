package httpapi

import (
	"io"
	"net/http"

	"github.com/xingyu/engine/internal/domain"
)

// parseDocumentRollbackBody decodes the optional JSON body of
// POST /api/v1/documents/{id}/rollback. An omitted body keeps the historical
// "positive target_version required" validation message, while malformed JSON
// and oversized bodies are reported as 400 invalid JSON / 413 instead of being
// folded into the same message.
func parseDocumentRollbackBody(body io.Reader) (int, error) {
	var in struct {
		TargetVersion int `json:"target_version"`
	}
	if err := decodeOptionalJSONBody(body, documentRollbackBodyMaxBytes, &in); err != nil {
		return 0, err
	}
	if in.TargetVersion <= 0 {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "positive target_version required", nil)
	}
	return in.TargetVersion, nil
}
