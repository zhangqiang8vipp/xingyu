package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xingyu/engine/internal/domain"
)

const (
	previewLinkLabelDefault  = "限时审阅链接"
	previewLinkLabelMaxRunes = 120
	previewLinkTTLHoursDef   = 72
	previewLinkTTLHoursMax   = 720
	previewLinkTokenMaxBytes = 128
	previewLinkBodyMaxBytes  = 64 << 10
)

// parsePreviewLinkInput decodes and validates the optional JSON body of
// POST /documents/{id}/preview-links. An empty body keeps the historical
// defaults (default label, 72h TTL). Malformed JSON, oversized labels or
// out-of-range TTL values are rejected with 400 instead of being silently
// coerced.
func parsePreviewLinkInput(body io.Reader) (string, int, error) {
	label := previewLinkLabelDefault
	ttl := previewLinkTTLHoursDef
	if body == nil {
		return label, ttl, nil
	}
	raw, err := io.ReadAll(io.LimitReader(body, previewLinkBodyMaxBytes+1))
	if err != nil {
		return "", 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	if len(raw) > previewLinkBodyMaxBytes {
		return "", 0, domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return label, ttl, nil
	}
	var in struct {
		Label    string `json:"label"`
		TTLHours *int   `json:"ttl_hours"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	if l := strings.TrimSpace(in.Label); l != "" {
		if utf8.RuneCountInString(l) > previewLinkLabelMaxRunes {
			return "", 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "label must be at most 120 characters", nil)
		}
		for _, r := range l {
			if r == unicode.ReplacementChar || unicode.IsControl(r) {
				return "", 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "label must not contain control characters", nil)
			}
		}
		label = l
	}
	if in.TTLHours != nil {
		if *in.TTLHours < 1 || *in.TTLHours > previewLinkTTLHoursMax {
			return "", 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "ttl_hours must be between 1 and 720", nil)
		}
		ttl = *in.TTLHours
	}
	return label, ttl, nil
}

// previewTokenAcceptable bounds and shape-checks a public preview token before
// hitting the database; malformed tokens are treated as not found.
func previewTokenAcceptable(token string) bool {
	if token == "" || len(token) > previewLinkTokenMaxBytes {
		return false
	}
	for _, r := range token {
		if r == unicode.ReplacementChar || unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
