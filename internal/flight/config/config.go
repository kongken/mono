// Package config is the flight service configuration. It has no database or
// object storage section: the service reads one local catalog file.
package config

import (
	"errors"
	"fmt"

	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/servicetoken"
)

// CatalogConfig names the airport catalog file.
type CatalogConfig struct {
	// Path is the JSON written by cmd/flight-import-airports. The service loads and validates it at
	// startup; a missing or invalid file stops the start instead of leaving a half-ready service.
	Path string `yaml:"path"`
}

// AirlinesConfig names the optional airline catalog seed.
type AirlinesConfig struct {
	// Path is a seed validated by internal/flight/airlines (see cmd/flight-check-airlines).
	// Empty means no airline catalog: the airport service is unaffected and the airline
	// methods answer FAILED_PRECONDITION. A configured file that is missing or breaks a
	// rule stops the start, like the airport catalog.
	Path string `yaml:"path"`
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
}

func (c *AppConfig) Print() {}

// Validate checks the settings the service cannot start without.
func (c *AppConfig) Validate() error {
	if c.Catalog.Path == "" {
		return errors.New("catalog.path is required")
	}
	if err := c.GRPC.Validate(); err != nil {
		return err
	}
	if c.InternalAuth.Issuer == "" || c.InternalAuth.Audience == "" || len(c.InternalAuth.TrustedKeys) == 0 {
		return fmt.Errorf("internal_auth requires issuer, audience and at least one trusted_keys entry")
	}
	return nil
}
