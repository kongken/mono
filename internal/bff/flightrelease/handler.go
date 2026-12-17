package flightrelease

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kongken/mono/internal/bff/adminguard"
	"github.com/kongken/mono/internal/bff/config"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Path is the prefix of the release routes.
const Path = "/ops/flight/catalog"

// Handler serves the controlled release routes:
//
//	GET  /ops/flight/catalog                         versions, the active one and what flight serves
//	POST /ops/flight/catalog/versions                publish a catalog (body: the catalog JSON)
//	POST /ops/flight/catalog/versions/{id}/activate  load into flight, then make active
//	POST /ops/flight/catalog/rollback                back to the previous (or a named) version
//	POST /ops/flight/catalog/sync                    load filesrv's active version into flight again
//
// It is a machine interface of the release operators and nothing else. A request has to come from the
// configured networks, carry the bearer token of a configured publisher, and not look like a browser
// (no Origin, no Fetch Metadata). It never reads a cookie, never answers CORS, and never returns a
// storage address.
type Handler struct {
	orch       *Orchestrator
	source     *adminguard.Source
	publishers []publisher
	maxBytes   int64
	timeout    time.Duration
}

type publisher struct {
	id   string
	hash [sha256.Size]byte
}

// NewHandler builds the handler from the validated configuration.
func NewHandler(orch *Orchestrator, cfg config.FlightReleaseConfig) (*Handler, error) {
	src, err := adminguard.NewSource("flight_release", cfg.Source())
	if err != nil {
		return nil, err
	}
	if !src.Open() {
		slog.Warn("flight_release.allowed_cidrs is empty: every release request is refused until an operator allowlist is configured")
	}
	h := &Handler{orch: orch, source: src, maxBytes: cfg.UploadLimit(), timeout: cfg.OperationTimeout()}
	for _, p := range cfg.Publishers {
		raw, err := hex.DecodeString(p.TokenSHA256)
		if err != nil || len(raw) != sha256.Size {
			return nil, errors.New("flight_release publisher token_sha256 is not a SHA-256")
		}
		var entry publisher
		entry.id = p.ID
		copy(entry.hash[:], raw)
		h.publishers = append(h.publishers, entry)
	}
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip, ok := h.source.Allowed(r.Header, r.RemoteAddr)
	if !ok {
		writeJSON(w, http.StatusForbidden, errorBody{Error: "forbidden"})
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		writeJSON(w, http.StatusForbidden, errorBody{Error: "the release interface is not available to browsers"})
		return
	}
	actorID, ok := h.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="flight-release"`)
		writeJSON(w, http.StatusUnauthorized, errorBody{Error: "unauthorized"})
		return
	}
	actor := Actor{PublisherID: actorID, ClientIP: ip.String(), RequestID: requestID(r)}
	ctx, cancel := contextWithTimeout(r, h.timeout)
	defer cancel()
	r = r.WithContext(ctx)

	rest := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, Path), "/")
	switch {
	case rest == "":
		if !method(w, r, http.MethodGet) {
			return
		}
		res, err := h.orch.Status(ctx, actor)
		h.reply(w, err, func() any { return statusBody(res) })
	case rest == "/versions":
		if !method(w, r, http.MethodPost) {
			return
		}
		h.publish(w, r, actor)
	case strings.HasPrefix(rest, "/versions/") && strings.HasSuffix(rest, "/activate"):
		if !method(w, r, http.MethodPost) {
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(rest, "/versions/"), "/activate")
		res, err := h.orch.Activate(ctx, actor, id)
		h.reply(w, err, func() any { return switchBody(res) })
	case rest == "/rollback":
		if !method(w, r, http.MethodPost) {
			return
		}
		var req struct {
			TargetVersionID string `json:"target_version_id"`
		}
		if r.ContentLength != 0 {
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				writeJSON(w, http.StatusBadRequest, errorBody{Error: "the body must be {\"target_version_id\": \"...\"} or empty"})
				return
			}
		}
		res, err := h.orch.Rollback(ctx, actor, req.TargetVersionID)
		h.reply(w, err, func() any { return switchBody(res) })
	case rest == "/sync":
		if !method(w, r, http.MethodPost) {
			return
		}
		res, err := h.orch.Sync(ctx, actor)
		h.reply(w, err, func() any { return switchBody(res) })
	default:
		writeJSON(w, http.StatusNotFound, errorBody{Error: "not found"})
	}
}

// authenticate matches the bearer token against every publisher without stopping at the first hit.
func (h *Handler) authenticate(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(token))
	matched := ""
	for _, p := range h.publishers {
		if subtle.ConstantTimeCompare(sum[:], p.hash[:]) == 1 {
			matched = p.id
		}
	}
	return matched, matched != ""
}

func (h *Handler) publish(w http.ResponseWriter, r *http.Request, actor Actor) {
	if mt := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])); mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody{Error: "Content-Type must be application/json"})
		return
	}
	declared := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Content-SHA256")))
	if declared != "" && (len(declared) != 64 || !isHex(declared)) {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "X-Content-SHA256 must be the 64 hex characters of the SHA-256 of the body"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: "the catalog is larger than the configured limit"})
			return
		}
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "the body could not be read"})
		return
	}
	res, err := h.orch.Publish(r.Context(), actor, body, declared)
	code := http.StatusCreated
	if res != nil && !res.Created {
		code = http.StatusOK
	}
	h.replyStatus(w, err, code, func() any {
		return map[string]any{"created": res.Created, "version": versionBody(res.Version)}
	})
}

func (h *Handler) reply(w http.ResponseWriter, err error, body func() any) {
	h.replyStatus(w, err, http.StatusOK, body)
}

func (h *Handler) replyStatus(w http.ResponseWriter, err error, code int, body func() any) {
	if err != nil {
		code, msg := errorStatus(err)
		writeJSON(w, code, errorBody{Error: msg})
		return
	}
	writeJSON(w, code, body())
}

type errorBody struct {
	Error string `json:"error"`
}

// errorStatus maps an orchestration failure to an HTTP status and a message that is safe to show the
// (authenticated) operator: the reasons of rejected input and of state conflicts are theirs to read;
// the details of an internal failure are not.
func errorStatus(err error) (int, string) {
	if errors.Is(err, ErrBusy) {
		return http.StatusConflict, "another release operation is running; retry shortly"
	}
	var partial *PartialError
	if errors.As(err, &partial) {
		return http.StatusConflict, "flight now serves the version but the active pointer did not move; run sync to reconcile"
	}
	st, _ := status.FromError(err)
	switch st.Code() {
	case codes.InvalidArgument:
		return http.StatusUnprocessableEntity, st.Message()
	case codes.NotFound:
		return http.StatusNotFound, st.Message()
	case codes.FailedPrecondition, codes.Aborted, codes.AlreadyExists:
		return http.StatusConflict, st.Message()
	case codes.DataLoss:
		return http.StatusBadGateway, "the stored version failed its integrity check; nothing was changed"
	case codes.PermissionDenied, codes.Unauthenticated:
		return http.StatusBadGateway, "the release identity was refused by an internal service"
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled:
		return http.StatusServiceUnavailable, "an internal service is unavailable; nothing was changed"
	case codes.ResourceExhausted:
		return http.StatusRequestEntityTooLarge, st.Message()
	default:
		return http.StatusBadGateway, "the release failed"
	}
}

func method(w http.ResponseWriter, r *http.Request, want string) bool {
	if r.Method == want {
		return true
	}
	w.Header().Set("Allow", want)
	writeJSON(w, http.StatusMethodNotAllowed, errorBody{Error: "method not allowed"})
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

func requestID(r *http.Request) string {
	id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
	if len(id) > 64 {
		id = id[:64]
	}
	for _, c := range id {
		if c < 0x21 || c > 0x7e {
			return ""
		}
	}
	return id
}

// versionBody is the operator-facing description of a version: identifiers, hashes, dates and the
// catalog's provenance, never an object key or address.
func versionBody(v *Version) map[string]any {
	if v == nil {
		return nil
	}
	out := map[string]any{
		"version_id": v.GetVersionId(),
		"sequence":   v.GetSequence(),
		"sha256":     v.GetSha256(),
		"size_bytes": v.GetSizeBytes(),
		"active":     v.GetActive(),
		"publisher":  v.GetPublisher(),
	}
	if t := v.GetPublishedAt(); t != nil {
		out["published_at"] = t.AsTime().UTC().Format(time.RFC3339)
	}
	if t := v.GetRetainUntil(); t != nil {
		out["retain_until"] = t.AsTime().UTC().Format(time.RFC3339)
	}
	if m := v.GetFlightCatalog(); m != nil {
		out["catalog"] = map[string]any{
			"airport_count": m.GetAirportCount(), "source_name": m.GetSourceName(), "source_version": m.GetSourceVersion(),
			"snapshot_date": m.GetSnapshotDate(), "retrieved_at": m.GetRetrievedAt(), "license": m.GetLicense(),
			"input_sha256": m.GetInputSha256(),
		}
	}
	return out
}

func statusBody(s *StatusResult) any {
	versions := make([]map[string]any, 0, len(s.Versions))
	for _, v := range s.Versions {
		versions = append(versions, versionBody(v))
	}
	out := map[string]any{
		"active_version_id":   s.ActiveVersionID,
		"previous_version_id": s.PreviousVersionID,
		"versions":            versions,
		"in_sync":             s.InSync,
		"flight":              flightBody(s.Flight),
	}
	return out
}

func flightBody(f *flightv1.GetCatalogSnapshotStatusResponse) map[string]any {
	out := map[string]any{"loaded": f.GetLoaded(), "last_refresh_status": f.GetLastRefreshStatus()}
	if a := f.GetActive(); a != nil {
		out["active"] = map[string]any{
			"version_id": a.GetVersionId(), "sequence": a.GetSequence(), "sha256": a.GetSha256(), "size_bytes": a.GetSizeBytes(),
			"airport_count": a.GetAirportCount(), "origin": a.GetOrigin(),
			"loaded_at": a.GetLoadedAt().AsTime().UTC().Format(time.RFC3339),
		}
	}
	if t := f.GetLastRefreshAt(); t != nil {
		out["last_refresh_at"] = t.AsTime().UTC().Format(time.RFC3339)
	}
	if e := f.GetLastRefreshError(); e != "" {
		out["last_refresh_error"] = e
	}
	return out
}

func switchBody(s *SwitchResult) any {
	return map[string]any{
		"version":             versionBody(s.Version),
		"previous_version_id": s.PreviousVersionID,
		"changed":             s.Changed,
		"flight_changed":      s.FlightChanged,
	}
}

func contextWithTimeout(r *http.Request, d time.Duration) (ctx context.Context, cancel context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
