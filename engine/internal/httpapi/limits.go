package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/xingyu/engine/internal/domain"
)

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
