package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xingyu/engine/internal/domain"
)

// queryTextMaxRunes bounds optional free-text q filters on list endpoints (conversations,
// templates, memories, human directory, tenant members) after trimming, multibyte-safe.
const queryTextMaxRunes = 200

// trimBoundedQuery trims an optional free-text q filter and rejects values longer than
// queryTextMaxRunes runes with 400 "q must be at most 200 characters", so an overlong
// pattern never reaches the database or the in-memory matcher.
func trimBoundedQuery(raw string) (string, error) {
	q := strings.TrimSpace(raw)
	if utf8.RuneCountInString(q) > queryTextMaxRunes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "q must be at most 200 characters", nil)
	}
	return q, nil
}

// parseBoundedLimit parses an optional limit query value strictly: empty falls back to def;
// any explicit value must be a base-10 integer between 1 and max, otherwise 400
// limit must be between 1 and <max>.
func parseBoundedLimit(raw string, def, max int) (int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > max {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("limit must be between 1 and %d", max), nil)
	}
	return n, nil
}
