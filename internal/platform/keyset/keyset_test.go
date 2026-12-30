package keyset

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/platform/refusal"
)

func TestCursorRoundTrip(t *testing.T) {
	at, id := time.Date(2026, 12, 30, 1, 2, 3, 456000, time.UTC), uuid.NewString()
	gotAt, gotID, err := Parse(Cursor(at, id))
	if err != nil || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("%s %s %v", gotAt, gotID, err)
	}
	for _, bad := range []string{"", "%", "bm9uc2Vuc2U", Cursor(at, "not-an-id"), Cursor(at, "' OR 1=1 --")} {
		if _, _, err := Parse(bad); refusal.ReasonOf(err) != "invalid_page_token" {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestSize(t *testing.T) {
	for in, want := range map[int32]int{-1: 50, 0: 50, 1: 1, 100: 100, 101: 100} {
		if got := Size(in); got != want {
			t.Errorf("%d: %d, want %d", in, got, want)
		}
	}
}
