package flightrelease

import (
	"context"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/bff/ent"
)

// Record is one audited release operation.
type Record struct {
	// Actor is the configured publisher ID, never a token.
	Actor string
	// Action is publish, activate, rollback or sync.
	Action string
	// Result is ok, noop, partial or failed.
	Result string
	// Target is the version acted on, Previous the one active before, SHA256 the target's artifact hash.
	Target, Previous, SHA256 string
	// ErrorClass is a short class (a gRPC code name), never a service message.
	ErrorClass string
	ClientIP   string
	RequestID  string
}

// Results of an operation.
const (
	ResultOK      = "ok"
	ResultNoop    = "noop"
	ResultPartial = "partial"
	ResultFailed  = "failed"
)

// Auditor records release operations.
type Auditor interface {
	Record(ctx context.Context, r Record)
}

// LogAuditor writes the record to the structured log.
type LogAuditor struct{}

func (LogAuditor) Record(ctx context.Context, r Record) {
	level := slog.LevelInfo
	if r.Result == ResultFailed || r.Result == ResultPartial {
		level = slog.LevelWarn
	}
	slog.Log(ctx, level, "flight catalog release", "actor", r.Actor, "action", r.Action, "result", r.Result,
		"target_version_id", r.Target, "previous_version_id", r.Previous, "sha256", r.SHA256, "error_class", r.ErrorClass,
		"client_ip", r.ClientIP, "request_id", r.RequestID)
}

// DBAuditor stores the record in the BFF database and always logs it as well. A database failure is
// logged and never fails or hides the operation that was already done.
type DBAuditor struct{ DB *ent.Client }

func (a DBAuditor) Record(ctx context.Context, r Record) {
	LogAuditor{}.Record(ctx, r)
	if a.DB == nil {
		return
	}
	// The operation may have outlived the request: record it regardless.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := a.DB.FlightReleaseAudit.Create().SetActor(r.Actor).SetAction(r.Action).SetResult(r.Result).SetTargetVersionID(r.Target).
		SetPreviousVersionID(r.Previous).SetSha256(r.SHA256).SetErrorClass(r.ErrorClass).SetClientIP(r.ClientIP).SetRequestID(r.RequestID).Exec(ctx)
	if err != nil {
		slog.Error("flight catalog release audit record could not be stored", "error", err, "action", r.Action, "actor", r.Actor)
	}
}
