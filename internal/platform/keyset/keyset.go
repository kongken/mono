// Package keyset pages through lists that are ordered newest first by (created_at, id).
package keyset

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/platform/refusal"
)

const (
	defaultSize = 50
	maxSize     = 100
)

// Size is the page size for a requested one: 50 when nothing is asked for, 100 at most.
func Size(n int32) int {
	if n <= 0 {
		return defaultSize
	}
	return min(int(n), maxSize)
}

// Cursor is the token of the page after the row (at, id).
func Cursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%d|%s", at.UnixMicro(), id))
}

// Parse reads a token made by Cursor; anything else is refused as "invalid_page_token".
func Parse(token string) (time.Time, string, error) {
	bad := refusal.Invalid("invalid_page_token", "page_token is not valid")
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return time.Time{}, "", bad
	}
	at, id, ok := strings.Cut(string(raw), "|")
	micros, err := strconv.ParseInt(at, 10, 64)
	if u, uerr := uuid.Parse(id); !ok || err != nil || uerr != nil || u.String() != id {
		return time.Time{}, "", bad
	}
	return time.UnixMicro(micros).UTC(), id, nil
}

// Older selects what comes after the row (at, id).
func Older(at time.Time, id string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sql.CompositeLT([]string{s.C("created_at"), s.C("id")}, at, id))
	}
}
