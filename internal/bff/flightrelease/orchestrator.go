// Package flightrelease is the BFF's controlled release path of the flight airport catalog. It is the
// only code that moves catalog bytes between services: filesrv stores and verifies immutable versions,
// flight validates and atomically loads one, and neither talks to the other. Every call carries the
// release identity ("release:<publisher>" with the platform-release role) that the configured
// publisher authenticated as; nothing here is reachable by an anonymous caller, a signed-in user or a
// browser, and no storage address is ever returned to a caller.
package flightrelease

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"sync"

	"github.com/kongken/mono/internal/platform/rpcauth"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ArtifactType is the filesrv artifact type of the airport catalog.
const ArtifactType = "flight_airport_catalog"

// chunkBytes is the size of one relayed message.
const chunkBytes = 256 << 10

// Orchestrator runs the release operations. One operation runs at a time per BFF process; filesrv's
// expected-active guard protects against a second BFF.
type Orchestrator struct {
	artifacts filesrvv1.SystemArtifactServiceClient
	snapshots flightv1.CatalogSnapshotServiceClient
	audit     Auditor
	mu        sync.Mutex
}

// New builds the orchestrator. audit may be nil (log only).
func New(artifacts filesrvv1.SystemArtifactServiceClient, snapshots flightv1.CatalogSnapshotServiceClient, audit Auditor) *Orchestrator {
	if audit == nil {
		audit = LogAuditor{}
	}
	return &Orchestrator{artifacts: artifacts, snapshots: snapshots, audit: audit}
}

// Actor is who is calling: the configured publisher and where from.
type Actor struct {
	PublisherID string
	ClientIP    string
	RequestID   string
}

// ErrBusy is returned when another release operation is already running in this process.
var ErrBusy = errors.New("another release operation is running")

// context returns ctx carrying the release identity for the downstream calls.
func (a Actor) context(ctx context.Context) context.Context {
	return rpcauth.WithCall(ctx, rpcauth.Call{UserID: rpcauth.ReleaseSubject(a.PublisherID), Roles: []string{rpcauth.ReleaseRole}, ClientIP: a.ClientIP, RequestID: a.RequestID})
}

func (o *Orchestrator) lock() (func(), error) {
	if !o.mu.TryLock() {
		return nil, ErrBusy
	}
	return o.mu.Unlock, nil
}

// Version is the description of one version, as the operator sees it.
type Version = filesrvv1.ArtifactVersion

// PublishResult is the outcome of Publish.
type PublishResult struct {
	Version *Version
	Created bool
}

// Publish stores data as a version of the catalog. The BFF computes the SHA-256 itself, so the digest
// filesrv checks is the digest of exactly the bytes relayed; expectedSHA, when non-empty, is the
// operator's own digest of the file and a mismatch is refused before anything is sent.
func (o *Orchestrator) Publish(ctx context.Context, actor Actor, data []byte, expectedSHA string) (*PublishResult, error) {
	unlock, err := o.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	rec := Record{Actor: actor.PublisherID, Action: "publish", SHA256: digest, ClientIP: actor.ClientIP, RequestID: actor.RequestID}
	if expectedSHA != "" && expectedSHA != digest {
		err := status.Error(codes.InvalidArgument, "the upload does not match the X-Content-SHA256 you declared")
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	ctx = actor.context(ctx)
	stream, err := o.artifacts.Publish(ctx)
	if err != nil {
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	hdr := &filesrvv1.PublishRequest{Payload: &filesrvv1.PublishRequest_Header{Header: &filesrvv1.PublishHeader{ArtifactType: ArtifactType, SizeBytes: int64(len(data)), Sha256: digest}}}
	sendErr := stream.Send(hdr)
	for rest := data; sendErr == nil && len(rest) > 0; {
		n := min(len(rest), chunkBytes)
		sendErr = stream.Send(&filesrvv1.PublishRequest{Payload: &filesrvv1.PublishRequest_Chunk{Chunk: rest[:n]}})
		rest = rest[n:]
	}
	// When the server ended the stream early, its status is what CloseAndRecv returns.
	res, err := stream.CloseAndRecv()
	if err != nil {
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	rec.Target = res.GetVersion().GetVersionId()
	result := ResultOK
	if !res.GetCreated() {
		result = ResultNoop
	}
	o.finish(ctx, rec, result, nil)
	return &PublishResult{Version: res.GetVersion(), Created: res.GetCreated()}, nil
}

// Listing is what filesrv and flight report.
type Listing struct {
	Versions          []*Version
	ActiveVersionID   string
	PreviousVersionID string
}

// Versions lists the retained versions.
func (o *Orchestrator) Versions(ctx context.Context, actor Actor) (*Listing, error) {
	res, err := o.artifacts.ListVersions(actor.context(ctx), &filesrvv1.ListVersionsRequest{ArtifactType: ArtifactType})
	if err != nil {
		return nil, err
	}
	return &Listing{Versions: res.GetVersions(), ActiveVersionID: res.GetActiveVersionId(), PreviousVersionID: res.GetPreviousVersionId()}, nil
}

// StatusResult compares filesrv's active version with what flight serves.
type StatusResult struct {
	Listing
	Flight *flightv1.GetCatalogSnapshotStatusResponse
	// InSync is true when flight serves exactly the bytes of filesrv's active version.
	InSync bool
}

// Status reports both sides. A flight outage is reported as an error of the whole call.
func (o *Orchestrator) Status(ctx context.Context, actor Actor) (*StatusResult, error) {
	list, err := o.Versions(ctx, actor)
	if err != nil {
		return nil, err
	}
	fs, err := o.snapshots.GetCatalogSnapshotStatus(actor.context(ctx), &flightv1.GetCatalogSnapshotStatusRequest{})
	if err != nil {
		return nil, err
	}
	out := &StatusResult{Listing: *list, Flight: fs}
	for _, v := range list.Versions {
		if v.GetVersionId() == list.ActiveVersionID {
			out.InSync = fs.GetLoaded() && fs.GetActive().GetSha256() == v.GetSha256()
		}
	}
	return out, nil
}

// SwitchResult is the outcome of Activate, Rollback and Sync.
type SwitchResult struct {
	Version           *Version
	PreviousVersionID string
	// Changed says whether filesrv's pointer moved; FlightChanged whether flight replaced its catalog.
	Changed       bool
	FlightChanged bool
}

// PartialError means flight already serves the version but filesrv's pointer did not move: the two
// disagree until Sync (or a retry of the same operation) puts filesrv's active version into flight
// again. filesrv stays the source of truth.
type PartialError struct{ Err error }

func (e *PartialError) Error() string {
	return "flight loaded the version but the active pointer did not move; run sync: " + e.Err.Error()
}
func (e *PartialError) Unwrap() error { return e.Err }

// Activate loads a version into flight and, only after flight accepted it, makes it the active
// version in filesrv. A version flight refuses therefore never becomes active.
func (o *Orchestrator) Activate(ctx context.Context, actor Actor, versionID string) (*SwitchResult, error) {
	return o.switchTo(ctx, actor, "activate", versionID)
}

// Rollback does the same for an earlier retained version: the explicit target, or the previously
// active one. Nothing is deleted or re-created in filesrv.
func (o *Orchestrator) Rollback(ctx context.Context, actor Actor, targetVersionID string) (*SwitchResult, error) {
	return o.switchTo(ctx, actor, "rollback", targetVersionID)
}

func (o *Orchestrator) switchTo(ctx context.Context, actor Actor, action, target string) (*SwitchResult, error) {
	unlock, err := o.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	rec := Record{Actor: actor.PublisherID, Action: action, Target: target, ClientIP: actor.ClientIP, RequestID: actor.RequestID}
	ctx = actor.context(ctx)
	list, err := o.artifacts.ListVersions(ctx, &filesrvv1.ListVersionsRequest{ArtifactType: ArtifactType})
	if err != nil {
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	rec.Previous = list.GetActiveVersionId()
	if target == "" {
		if action == "activate" {
			err := status.Error(codes.InvalidArgument, "a version_id is required")
			o.finish(ctx, rec, ResultFailed, err)
			return nil, err
		}
		if target = list.GetPreviousVersionId(); target == "" {
			err := status.Error(codes.FailedPrecondition, "there is no previous version to roll back to")
			o.finish(ctx, rec, ResultFailed, err)
			return nil, err
		}
		rec.Target = target
	}
	loaded, version, err := o.relay(ctx, target)
	if err != nil {
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	rec.SHA256 = version.GetSha256()
	expected := list.GetActiveVersionId()
	var (
		moved   *Version
		prev    string
		changed bool
	)
	if action == "rollback" {
		var res *filesrvv1.RollbackResponse
		res, err = o.artifacts.Rollback(ctx, &filesrvv1.RollbackRequest{ArtifactType: ArtifactType, TargetVersionId: target, ExpectedActiveVersionId: &expected})
		moved, prev, changed = res.GetVersion(), res.GetPreviousVersionId(), res.GetChanged()
	} else {
		var res *filesrvv1.ActivateResponse
		res, err = o.artifacts.Activate(ctx, &filesrvv1.ActivateRequest{ArtifactType: ArtifactType, VersionId: target, ExpectedActiveVersionId: &expected})
		moved, prev, changed = res.GetVersion(), res.GetPreviousVersionId(), res.GetChanged()
	}
	if err != nil {
		// flight already serves the target; if nothing changed there, nothing diverged.
		if loaded.GetChanged() {
			o.finish(ctx, rec, ResultPartial, err)
			return nil, &PartialError{Err: err}
		}
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	result := ResultOK
	if !changed && !loaded.GetChanged() {
		result = ResultNoop
	}
	o.finish(ctx, rec, result, nil)
	return &SwitchResult{Version: moved, PreviousVersionID: prev, Changed: changed, FlightChanged: loaded.GetChanged()}, nil
}

// Sync loads filesrv's active version into flight again when flight serves something else (a restart
// with an older local file, a partial operation). When they already agree it does nothing.
func (o *Orchestrator) Sync(ctx context.Context, actor Actor) (*SwitchResult, error) {
	unlock, err := o.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	rec := Record{Actor: actor.PublisherID, Action: "sync", ClientIP: actor.ClientIP, RequestID: actor.RequestID}
	ctx = actor.context(ctx)
	list, err := o.artifacts.ListVersions(ctx, &filesrvv1.ListVersionsRequest{ArtifactType: ArtifactType})
	if err != nil {
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	rec.Target = list.GetActiveVersionId()
	if rec.Target == "" {
		err := status.Error(codes.FailedPrecondition, "no version is active yet")
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	loaded, version, err := o.relay(ctx, rec.Target)
	if err != nil {
		o.finish(ctx, rec, ResultFailed, err)
		return nil, err
	}
	rec.SHA256 = version.GetSha256()
	result := ResultOK
	if !loaded.GetChanged() {
		result = ResultNoop
	}
	o.finish(ctx, rec, result, nil)
	return &SwitchResult{Version: version, PreviousVersionID: list.GetPreviousVersionId(), FlightChanged: loaded.GetChanged()}, nil
}

// relay streams one version from filesrv into flight, chunk by chunk, without a storage address or a
// copy outside this call. filesrv has checked the bytes against the hash recorded at publication
// before it sends the first chunk; flight checks the hash again and the catalog rules. A failure on
// either side abandons the other.
func (o *Orchestrator) relay(ctx context.Context, versionID string) (*flightv1.LoadCatalogSnapshotResponse, *Version, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	down, err := o.artifacts.Download(ctx, &filesrvv1.DownloadRequest{ArtifactType: ArtifactType, VersionId: versionID})
	if err != nil {
		return nil, nil, err
	}
	first, err := down.Recv()
	if err != nil {
		return nil, nil, err
	}
	version := first.GetVersion()
	if version == nil {
		return nil, nil, status.Error(codes.Internal, "the version description did not come first")
	}
	up, err := o.snapshots.LoadCatalogSnapshot(ctx)
	if err != nil {
		return nil, nil, err
	}
	hdr := &flightv1.LoadCatalogSnapshotRequest{Payload: &flightv1.LoadCatalogSnapshotRequest_Header{Header: &flightv1.SnapshotHeader{
		VersionId: version.GetVersionId(), Sequence: version.GetSequence(), SizeBytes: version.GetSizeBytes(), Sha256: version.GetSha256()}}}
	sendErr := up.Send(hdr)
	for sendErr == nil {
		msg, rerr := down.Recv()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			// filesrv failed midway: flight must never see a complete-looking stream.
			cancel()
			return nil, nil, rerr
		}
		sendErr = up.Send(&flightv1.LoadCatalogSnapshotRequest{Payload: &flightv1.LoadCatalogSnapshotRequest_Chunk{Chunk: msg.GetChunk()}})
	}
	res, err := up.CloseAndRecv()
	if err != nil {
		return nil, nil, err
	}
	return res, version, nil
}

// finish records the operation. err is classified, never copied into the record.
func (o *Orchestrator) finish(ctx context.Context, rec Record, result string, err error) {
	rec.Result = result
	if err != nil {
		var partial *PartialError
		if errors.As(err, &partial) {
			err = partial.Err
		}
		rec.ErrorClass = status.Code(err).String()
		if errors.Is(err, ErrBusy) {
			rec.ErrorClass = "Busy"
		}
	}
	o.audit.Record(ctx, rec)
}
