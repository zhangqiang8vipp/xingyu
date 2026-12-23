package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationSearchFilter(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()

	got, err := parseConversationSearchFilter(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("nil filter = %v err=%v, want empty", got, err)
	}
	got, err = parseConversationSearchFilter([]string{"", "  ", ",, "})
	if err != nil || len(got) != 0 {
		t.Fatalf("blank filter = %v err=%v, want empty", got, err)
	}
	// Comma-separated, repeated values, surrounding whitespace, duplicates and blanks collapse in first-seen order.
	got, err = parseConversationSearchFilter([]string{" " + a.String() + " , " + b.String(), a.String() + ",", "", c.String()})
	if err != nil {
		t.Fatalf("valid filter: %v", err)
	}
	if len(got) != 3 || got[0] != a || got[1] != b || got[2] != c {
		t.Fatalf("normalized = %v, want [%s %s %s]", got, a, b, c)
	}
	// Invalid entries and the nil UUID are rejected with 400.
	for _, bad := range []string{"not-a-uuid", uuid.Nil.String()} {
		if _, err := parseConversationSearchFilter([]string{a.String(), bad}); err == nil {
			t.Fatalf("bad entry %q must be rejected", bad)
		} else if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusBadRequest || !strings.Contains(appErr.Message, "conversation_ids entries must be uuids") {
			t.Fatalf("bad entry %q err = %v, want 400 conversation_ids entries must be uuids", bad, err)
		}
	}
	// More than 50 distinct ids (counting across comma lists) is rejected.
	parts := make([]string, 0, conversationSearchFilterMax+1)
	for i := 0; i < conversationSearchFilterMax+1; i++ {
		parts = append(parts, uuid.NewString())
	}
	if _, err := parseConversationSearchFilter([]string{strings.Join(parts[:25], ","), strings.Join(parts[25:], ",")}); err == nil {
		t.Fatal("51 ids must be rejected")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusBadRequest || !strings.Contains(appErr.Message, "conversation_ids supports at most 50 ids") {
		t.Fatalf("51 ids err = %v, want 400 conversation_ids supports at most 50 ids", err)
	}
	// Exactly 50 distinct ids (with duplicates repeated) is accepted.
	dup := append(append([]string{}, parts[:conversationSearchFilterMax]...), parts[0], parts[1])
	got, err = parseConversationSearchFilter([]string{strings.Join(dup, ",")})
	if err != nil || len(got) != conversationSearchFilterMax {
		t.Fatalf("50 unique ids = %d err=%v, want 50 accepted", len(got), err)
	}
}

func TestUUIDStrings(t *testing.T) {
	if got := uuidStrings(nil); len(got) != 0 {
		t.Fatalf("nil = %v, want empty non-nil slice", got)
	}
	a := uuid.New()
	if got := uuidStrings([]uuid.UUID{a}); len(got) != 1 || got[0] != a.String() {
		t.Fatalf("uuidStrings = %v, want [%s]", got, a)
	}
}
