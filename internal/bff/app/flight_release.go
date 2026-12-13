package app

import (
	"log/slog"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/bff/flightrelease"
	"github.com/kongken/mono/internal/bff/upstream"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
)

// startFlightRelease builds the controlled catalog release path when publishers are configured and both
// services it relays between are connected. Without publishers the routes do not exist.
func (h *Handlers) startFlightRelease(clients *upstream.Clients) error {
	cfg := h.cfg.FlightRelease
	if !cfg.Enabled() || clients == nil {
		return nil
	}
	filesConn, flightConn := clients.Conn("filesrv"), clients.Conn("flight")
	if filesConn == nil || flightConn == nil {
		slog.Warn("flight_release is configured but filesrv or flight is not connected: the release routes are not served")
		return nil
	}
	var audit flightrelease.Auditor = flightrelease.LogAuditor{}
	if r := h.resources.Load(); r != nil && r.DB != nil {
		audit = flightrelease.DBAuditor{DB: r.DB}
	} else {
		slog.Warn("the BFF has no database: flight catalog release operations are audited in the log only")
	}
	orch := flightrelease.New(filesrvv1.NewSystemArtifactServiceClient(filesConn), flightv1.NewCatalogSnapshotServiceClient(flightConn), audit)
	handler, err := flightrelease.NewHandler(orch, cfg)
	if err != nil {
		return err
	}
	h.flightRelease.Store(handler)
	return nil
}

func (h *Handlers) mountFlightRelease(r *gin.Engine) {
	handler := h.flightRelease.Load()
	if handler == nil {
		return
	}
	r.Any(flightrelease.Path, gin.WrapH(handler))
	r.Any(flightrelease.Path+"/*rest", gin.WrapH(handler))
}
