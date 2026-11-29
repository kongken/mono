package filesrv

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/bff/ent"
	"github.com/kongken/mono/internal/bff/ent/filereleaseoutbox"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc/status"
)

// Release names one claim to give back to filesrv.
type Release struct {
	FileRef     string
	Consumer    string
	ConsumerRef string
}

func (r Release) message() *filesrvv1.ClaimRef {
	return &filesrvv1.ClaimRef{FileRef: r.FileRef, Consumer: r.Consumer, ConsumerRef: r.ConsumerRef}
}

const (
	leaseFor     = 2 * time.Minute
	batchSize    = 50
	baseBackoff  = 5 * time.Second
	maxBackoff   = time.Hour
	attemptLimit = 60 * time.Second
)

// Outbox makes releases survive a failure between the business service and filesrv.
// A release is committed to the BFF database first, then delivered; the runner retries
// what is still pending. ReleaseClaim is idempotent at filesrv, so repeating or racing a
// delivery is harmless, and a file is never deleted before its last claim is released.
type Outbox struct {
	db    *ent.Client
	files filesrvv1.FileServiceClient
	now   func() time.Time
}

func NewOutbox(db *ent.Client, c *Client) *Outbox {
	return &Outbox{db: db, files: c.files, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; tests use it to step through backoff.
func (o *Outbox) SetClock(now func() time.Time) { o.now = now }

// Enqueue records the releases durably without contacting filesrv. Enqueueing a claim
// that is already pending changes nothing.
func (o *Outbox) Enqueue(ctx context.Context, releases ...Release) error {
	now := o.now()
	for _, r := range releases {
		if r.FileRef == "" || r.Consumer == "" || r.ConsumerRef == "" {
			return errors.New("release requires file_ref, consumer and consumer_ref")
		}
		err := o.db.FileReleaseOutbox.Create().
			SetFileRef(r.FileRef).SetConsumer(r.Consumer).SetConsumerRef(r.ConsumerRef).
			SetNextAttemptAt(now).SetCreatedAt(now).
			OnConflictColumns(filereleaseoutbox.FieldFileRef, filereleaseoutbox.FieldConsumer, filereleaseoutbox.FieldConsumerRef).
			Ignore().Exec(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}

// Release enqueues the releases and delivers them right away. A delivery failure is not
// an error for the caller: the rows stay and the runner finishes the job. Only a failure
// to record them is returned, because then nothing would ever compensate.
func (o *Outbox) Release(ctx context.Context, releases ...Release) error {
	if len(releases) == 0 {
		return nil
	}
	if err := o.Enqueue(ctx, releases...); err != nil {
		return err
	}
	// Delivery is best effort and bounded: the user's response never waits on it for long.
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), attemptLimit)
	defer cancel()
	rows := make([]*ent.FileReleaseOutbox, 0, len(releases))
	for _, r := range releases {
		row, err := o.db.FileReleaseOutbox.Query().Where(
			filereleaseoutbox.FileRef(r.FileRef), filereleaseoutbox.Consumer(r.Consumer), filereleaseoutbox.ConsumerRef(r.ConsumerRef)).Only(dctx)
		if err != nil {
			continue
		}
		rows = append(rows, row)
	}
	o.deliver(dctx, rows)
	return nil
}

// RunOnce delivers the releases whose retry time has come and returns how many it
// delivered.
func (o *Outbox) RunOnce(ctx context.Context) (int, error) {
	now := o.now()
	rows, err := o.db.FileReleaseOutbox.Query().
		Where(filereleaseoutbox.NextAttemptAtLTE(now),
			filereleaseoutbox.Or(filereleaseoutbox.LeaseUntilIsNil(), filereleaseoutbox.LeaseUntilLT(now))).
		Order(ent.Asc(filereleaseoutbox.FieldNextAttemptAt)).Limit(batchSize).All(ctx)
	if err != nil {
		return 0, err
	}
	return o.deliver(ctx, rows), nil
}

// Pending counts the releases still waiting for filesrv.
func (o *Outbox) Pending(ctx context.Context) (int, error) {
	return o.db.FileReleaseOutbox.Query().Count(ctx)
}

// Run delivers pending releases every interval until ctx ends.
func (o *Outbox) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := o.RunOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("file release outbox", "error", err)
			}
		}
	}
}

// deliver leases the rows, releases them in one filesrv call and deletes them on
// success; on failure each row backs off. It returns how many rows were delivered.
func (o *Outbox) deliver(ctx context.Context, rows []*ent.FileReleaseOutbox) int {
	now := o.now()
	var leased []*ent.FileReleaseOutbox
	for _, row := range rows {
		// The conditional update is the lease: only one runner wins a row.
		n, err := o.db.FileReleaseOutbox.Update().
			Where(filereleaseoutbox.ID(row.ID),
				filereleaseoutbox.Or(filereleaseoutbox.LeaseUntilIsNil(), filereleaseoutbox.LeaseUntilLT(now))).
			SetLeaseUntil(now.Add(leaseFor)).Save(ctx)
		if err == nil && n == 1 {
			leased = append(leased, row)
		}
	}
	if len(leased) == 0 {
		return 0
	}
	claims := make([]*filesrvv1.ClaimRef, len(leased))
	for i, row := range leased {
		claims[i] = Release{FileRef: row.FileRef, Consumer: row.Consumer, ConsumerRef: row.ConsumerRef}.message()
	}
	if _, err := o.files.BatchReleaseClaims(ctx, &filesrvv1.BatchReleaseClaimsRequest{Claims: claims}); err != nil {
		class := errClass(err)
		for _, row := range leased {
			next := now.Add(backoff(row.Attempts + 1))
			if uerr := o.db.FileReleaseOutbox.UpdateOneID(row.ID).AddAttempts(1).SetLastError(class).
				ClearLeaseUntil().SetNextAttemptAt(next).Exec(ctx); uerr != nil {
				slog.Warn("file release outbox backoff", "error", uerr)
			}
		}
		slog.Warn("file release delivery failed; will retry", "claims", len(leased), "class", class)
		return 0
	}
	ids := make([]string, len(leased))
	for i, row := range leased {
		ids[i] = row.ID
	}
	if _, err := o.db.FileReleaseOutbox.Delete().Where(filereleaseoutbox.IDIn(ids...)).Exec(ctx); err != nil {
		// The release itself succeeded; the rows are repeated harmlessly once the lease ends.
		slog.Warn("file release outbox cleanup", "error", err)
	}
	return len(leased)
}

func backoff(attempt int) time.Duration {
	d := baseBackoff
	for i := 1; i < attempt && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}

func errClass(err error) string {
	if st, ok := status.FromError(err); ok {
		return st.Code().String()
	}
	return "error"
}
