// Package config is the flight service configuration. It has no database or
// object storage section: the service reads one local catalog file.
package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/servicetoken"
)

// Catalog modes.
const (
	// ModeStatic (the default) serves the file at catalog.path exactly as before: it is read at
	// start, a missing or invalid file stops the start, and the file may be mounted read-only.
	ModeStatic = "static"
	// ModeManaged lets the controlled release identity replace the catalog at run time
	// (CatalogSnapshotService). catalog.path becomes the last-known-good file, written atomically
	// by the service, so its directory must be writable.
	ModeManaged = "managed"
)

// CatalogConfig names the airport catalog file.
type CatalogConfig struct {
	// Path is the JSON written by cmd/flight-import-airports (static) or the last-known-good
	// snapshot (managed). The service loads and validates it at startup.
	Path string `yaml:"path"`
	// Mode is "static" (default) or "managed".
	Mode string `yaml:"mode"`
	// MaxBytes bounds one received snapshot in managed mode (default 32 MiB).
	MaxBytes int64 `yaml:"max_bytes"`
	// MaxAge, managed mode only, makes a local snapshot older than this (by file modification time)
	// count as expired at start. Zero disables the check. The check is made at start; a running
	// service keeps serving the snapshot it has.
	MaxAge time.Duration `yaml:"max_age"`
}

// Managed reports whether the catalog can be replaced at run time.
func (c CatalogConfig) Managed() bool { return c.Mode == ModeManaged }

// AirlinesConfig names the optional airline catalog seed.
type AirlinesConfig struct {
	// Path is a seed validated by internal/flight/airlines (see cmd/flight-check-airlines).
	// Empty means no airline catalog: the airport service is unaffected and the airline
	// methods answer FAILED_PRECONDITION. A configured file that is missing or breaks a
	// rule stops the start, like the airport catalog.
	Path string `yaml:"path"`
}

// AirportDirectoryConfig names the optional global airport directory.
type AirportDirectoryConfig struct {
	// Path is one version directory written by cmd/flight-import-ourairports. Empty means no
	// global directory: its methods answer FAILED_PRECONDITION. Unlike the pilot catalog, a
	// configured version that fails verification does not stop the start: it is logged, the
	// directory methods answer UNAVAILABLE, and the pilot catalog and airlines are unaffected.
	Path string `yaml:"path"`
	// MaxBytes bounds the bytes read from one version (default 256 MiB). It is unrelated to
	// the 32 MiB pilot-snapshot limit of catalog.max_bytes.
	MaxBytes int64 `yaml:"max_bytes"`
}

// AppConfig is the flight configuration.
type AppConfig struct {
	// GRPC is the listener the BFF calls; every RPC is served only here.
	GRPC grpcx.ServerConfig `yaml:"grpc"`
	// InternalAuth lists the BFF public keys that may call this service.
	InternalAuth servicetoken.VerifyConfig `yaml:"internal_auth"`
	Catalog      CatalogConfig             `yaml:"catalog"`
	// Airlines is optional.
	Airlines AirlinesConfig `yaml:"airlines"`
	// AirportDirectory is optional.
	AirportDirectory AirportDirectoryConfig `yaml:"airport_directory"`
}

func (c *AppConfig) Print() {}

// Validate checks the settings the service cannot start without.
func (c *AppConfig) Validate() error {
	if c.Catalog.Path == "" {
		return errors.New("catalog.path is required")
	}
	switch c.Catalog.Mode {
	case "", ModeStatic, ModeManaged:
	default:
		return fmt.Errorf("catalog.mode %q must be %q or %q", c.Catalog.Mode, ModeStatic, ModeManaged)
	}
	if c.Catalog.MaxBytes < 0 || c.Catalog.MaxAge < 0 {
		return errors.New("catalog.max_bytes and catalog.max_age must not be negative")
	}
	if !c.Catalog.Managed() && (c.Catalog.MaxBytes != 0 || c.Catalog.MaxAge != 0) {
		return errors.New("catalog.max_bytes and catalog.max_age apply to catalog.mode managed only")
	}
	if c.AirportDirectory.MaxBytes < 0 {
		return errors.New("airport_directory.max_bytes must not be negative")
	}
	if c.AirportDirectory.Path == "" && c.AirportDirectory.MaxBytes != 0 {
		return errors.New("airport_directory.max_bytes needs airport_directory.path")
	}
	if err := c.GRPC.Validate(); err != nil {
		return err
	}
	if c.InternalAuth.Issuer == "" || c.InternalAuth.Audience == "" || len(c.InternalAuth.TrustedKeys) == 0 {
		return fmt.Errorf("internal_auth requires issuer, audience and at least one trusted_keys entry")
	}
	return nil
}
