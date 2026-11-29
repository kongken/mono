package filesrv

import (
	"context"
	"errors"
	"log/slog"
	"time"

	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	timelinev1 "github.com/kongken/mono/pkg/proto/timeline/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
)

// ClaimReconciler checks exact references against the business services. Only a
// successful response that a reference has gone permits a release.
type ClaimReconciler struct {
	Files    filesrvv1.FileServiceClient
	Tripmap  tripmapv1.MediaServiceClient
	Timeline timelinev1.MediaServiceClient
	Releases Releaser
}

func (r ClaimReconciler) ReconcilePage(ctx context.Context, cursor string) (string, error) {
	page, err := r.Files.ListClaims(ctx, &filesrvv1.ListClaimsRequest{Cursor: cursor})
	if err != nil {
		return cursor, err
	}
	var stale []Release
	var failures []error
	for _, c := range page.GetClaims() {
		exists, err := r.exists(ctx, c)
		if err != nil {
			failures = append(failures, err)
		} else if !exists {
			stale = append(stale, Release{FileRef: c.GetFileRef(), Consumer: c.GetConsumer(), ConsumerRef: c.GetConsumerRef()})
		}
	}
	if err := r.Releases.Release(ctx, stale...); err != nil {
		return cursor, errors.Join(append(failures, err)...)
	}
	return page.GetNextCursor(), errors.Join(failures...)
}

func (r ClaimReconciler) exists(ctx context.Context, c *filesrvv1.ClaimRef) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	switch c.GetConsumer() {
	case NamespaceTripmap:
		if r.Tripmap != nil {
			result, err := r.Tripmap.HasMediaClaim(ctx, &tripmapv1.HasMediaClaimRequest{MediaRef: c.GetConsumerRef(), FileRef: c.GetFileRef()})
			return result.GetExists(), err
		}
	case NamespaceTimeline:
		if r.Timeline != nil {
			result, err := r.Timeline.HasMediaClaim(ctx, &timelinev1.HasMediaClaimRequest{MediaRef: c.GetConsumerRef(), FileRef: c.GetFileRef()})
			return result.GetExists(), err
		}
	}
	return true, nil
}

func (r ClaimReconciler) Run(ctx context.Context) {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	cursor := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			pageCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			next, err := r.ReconcilePage(pageCtx, cursor)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.Warn("reconcile file claims", "error", err)
			}
			delay := time.Minute
			if next != "" && next != cursor {
				delay = time.Second
			}
			cursor = next
			timer.Reset(delay)
		}
	}
}
