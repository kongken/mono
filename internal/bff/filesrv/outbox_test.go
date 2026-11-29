package filesrv

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kongken/mono/internal/bff/testutil"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeFiles struct {
	filesrvv1.FileServiceClient
	mu       sync.Mutex
	fail     error
	released []*filesrvv1.ClaimRef
}

func (f *fakeFiles) BatchReleaseClaims(_ context.Context, in *filesrvv1.BatchReleaseClaimsRequest, _ ...grpc.CallOption) (*filesrvv1.BatchReleaseClaimsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	f.released = append(f.released, in.Claims...)
	return &filesrvv1.BatchReleaseClaimsResponse{}, nil
}

func newOutbox(t *testing.T) (*Outbox, *fakeFiles, *time.Time) {
	t.Helper()
	db, _, _ := testutil.Backing(t)
	fake := &fakeFiles{}
	o := &Outbox{db: db, files: fake}
	clock := time.Now().UTC()
	o.now = func() time.Time { return clock }
	return o, fake, &clock
}

func TestReleaseDeliversImmediatelyAndClearsTheRow(t *testing.T) {
	o, fake, _ := newOutbox(t)
	ctx := context.Background()
	if err := o.Release(ctx, Release{"f1", "tripmap", "m1"}, Release{"f2", "timeline", "e1"}); err != nil {
		t.Fatal(err)
	}
	if len(fake.released) != 2 {
		t.Fatalf("released %d claims", len(fake.released))
	}
	if n, _ := o.Pending(ctx); n != 0 {
		t.Fatalf("pending = %d", n)
	}
}

func TestFailedDeliveryKeepsTheReleaseAndRetriesWithBackoff(t *testing.T) {
	o, fake, clock := newOutbox(t)
	ctx := context.Background()
	fake.fail = status.Error(codes.Unavailable, "down")
	if err := o.Release(ctx, Release{"f1", "tripmap", "m1"}); err != nil {
		t.Fatalf("a delivery failure must not fail the caller: %v", err)
	}
	if n, _ := o.Pending(ctx); n != 1 {
		t.Fatalf("pending = %d, want 1", n)
	}
	// Not yet due: the runner leaves it alone.
	if n, err := o.RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("early run delivered %d (%v)", n, err)
	}
	*clock = clock.Add(10 * time.Second)
	if n, _ := o.RunOnce(ctx); n != 0 {
		t.Fatalf("a still-failing filesrv delivered %d", n)
	}
	row, _ := o.db.FileReleaseOutbox.Query().Only(ctx)
	if row.Attempts != 2 || row.LastError != "Unavailable" {
		t.Fatalf("attempts=%d class=%q", row.Attempts, row.LastError)
	}
	fake.fail = nil
	*clock = clock.Add(time.Minute)
	if n, err := o.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("recovered run delivered %d (%v)", n, err)
	}
	if n, _ := o.Pending(ctx); n != 0 {
		t.Fatalf("pending = %d after recovery", n)
	}
}

func TestEnqueueIsIdempotentPerClaim(t *testing.T) {
	o, fake, _ := newOutbox(t)
	ctx := context.Background()
	fake.fail = errors.New("down")
	for i := 0; i < 3; i++ {
		if err := o.Enqueue(ctx, Release{"f1", "tripmap", "m1"}); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := o.Pending(ctx); n != 1 {
		t.Fatalf("pending = %d, want one row per claim", n)
	}
	if err := o.Enqueue(ctx, Release{"", "tripmap", "m1"}); err == nil {
		t.Fatal("an incomplete release must be rejected")
	}
}

func TestLeasedRowIsNotDeliveredTwice(t *testing.T) {
	o, fake, clock := newOutbox(t)
	ctx := context.Background()
	fake.fail = errors.New("down")
	if err := o.Enqueue(ctx, Release{"f1", "tripmap", "m1"}); err != nil {
		t.Fatal(err)
	}
	row, _ := o.db.FileReleaseOutbox.Query().Only(ctx)
	if err := o.db.FileReleaseOutbox.UpdateOneID(row.ID).SetLeaseUntil(clock.Add(time.Minute)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	fake.fail = nil
	if n, _ := o.RunOnce(ctx); n != 0 || len(fake.released) != 0 {
		t.Fatalf("a leased row was delivered (%d)", n)
	}
	*clock = clock.Add(3 * time.Minute)
	if n, _ := o.RunOnce(ctx); n != 1 {
		t.Fatalf("an expired lease must be retaken, delivered %d", n)
	}
}

func TestBackoffGrowsAndIsCapped(t *testing.T) {
	if backoff(1) != 5*time.Second || backoff(2) != 10*time.Second {
		t.Fatalf("%v %v", backoff(1), backoff(2))
	}
	if backoff(100) != time.Hour {
		t.Fatalf("cap: %v", backoff(100))
	}
}
