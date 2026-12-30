// Package limits is everything the mail service uses Redis for: request budgets and short locks.
// Nothing in it is a record; losing it all only forgets the current windows.
package limits

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/redis/go-redis/v9"
)

// Budget is how many calls a user may make in a window.
type Budget struct {
	Name   string
	Limit  int64
	Window time.Duration
}

// The budgets per user.
var (
	// Password bounds SetPassword: each call reaches the Workspace account.
	Password = Budget{"password", 10, time.Hour}
	// Settings bounds looking at and changing the settings of mailboxes and domains.
	Settings = Budget{"settings", 120, time.Minute}
	// Verify bounds asking Google to look for a DNS record.
	Verify = Budget{"verify", 20, 10 * time.Minute}
	// Purchase bounds creating purchases: each looks the address up in Workspace and opens a checkout page.
	Purchase = Budget{"purchase", 10, time.Hour}
	// Read bounds reading mail: labels, conversation lists, searches and conversations.
	Read = Budget{"read", 120, time.Minute}
	// Download bounds attachments and .eml files.
	Download = Budget{"download", 30, time.Minute}
)

type Limiter struct {
	rdb    redis.Cmdable
	prefix string
}

func New(rdb redis.Cmdable, prefix string) *Limiter { return &Limiter{rdb: rdb, prefix: prefix} }

var countScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return count`)

// Allow counts a call against the budget of userID.
func (l *Limiter) Allow(ctx context.Context, b Budget, userID string) (bool, error) {
	n, err := countScript.Run(ctx, l.rdb, []string{l.prefix + "rl:" + b.Name + ":" + userID}, b.Window.Milliseconds()).Int64()
	return n <= b.Limit, err
}

var unlockScript = redis.NewScript(`if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) end return 0`)

// Lock takes a short lock and returns its release, or false when somebody else holds it. The lock
// ends by itself after ttl.
func (l *Limiter) Lock(ctx context.Context, name string, ttl time.Duration) (release func(), ok bool, err error) {
	b := make([]byte, 16)
	if _, err = rand.Read(b); err != nil {
		return nil, false, err
	}
	key, token := l.prefix+"lock:"+name, hex.EncodeToString(b)
	ok, err = l.rdb.SetNX(ctx, key, token, ttl).Result()
	if err != nil || !ok {
		return nil, false, err
	}
	return func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = unlockScript.Run(rctx, l.rdb, []string{key}, token).Err()
	}, true, nil
}
