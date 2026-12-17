// Package config is the filesrv service configuration. It shares the YAML file
// with Butterfly's store.db / store.s3 definitions.
package config

import (
	"fmt"
	"time"

	"github.com/kongken/mono/internal/filesrv/artifacts"
	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/servicetoken"
)

// StorageConfig names the S3 client holding every business file. filesrv is the
// only service with this section.
type StorageConfig struct {
	S3Store   string `yaml:"s3_store"`
	KeyPrefix string `yaml:"key_prefix"`
}

// NamespaceConfig overrides the built-in policy of one namespace. Zero values
// keep the default.
type NamespaceConfig = files.Override

// ProcessingConfig bounds image work.
type ProcessingConfig struct {
	// MaxConcurrent caps simultaneous image decodes (default 2).
	MaxConcurrent int `yaml:"max_concurrent"`
	// CompleteTimeout bounds one upload confirmation (default 60s).
	CompleteTimeout time.Duration `yaml:"complete_timeout"`
}

// SystemArtifactsConfig tunes the system artifact store (the flight airport catalog). It has no
// effect on user files. Zero values keep the defaults.
type SystemArtifactsConfig struct {
	// MaxBytes bounds one artifact (default 32 MiB).
	MaxBytes int64 `yaml:"max_bytes"`
	// Retention is how long a published version stays available for rollback (default 30 days).
	Retention time.Duration `yaml:"retention"`
	// KeepVersions is how many of the newest verified versions are kept regardless of age
	// (default 3). The active version is never purged.
	KeepVersions int `yaml:"keep_versions"`
}

// Service converts the section to the artifact service configuration.
func (c SystemArtifactsConfig) Service() artifacts.Config {
	return artifacts.Config{MaxBytes: c.MaxBytes, Retention: c.Retention, KeepVersions: c.KeepVersions}
}

// AppConfig is the filesrv configuration.
type AppConfig struct {
	// DBStore names the store.db client of the filesrv PostgreSQL database, a
	// database of its own.
	DBStore string `yaml:"db_store"`
	// AutoMigrate lets Ent create tables at startup. Production applies
	// migrations/filesrv/ and leaves it off.
	AutoMigrate bool `yaml:"auto_migrate"`
	// GRPC is the listener the BFF calls; every RPC is served only here.
	GRPC grpcx.ServerConfig `yaml:"grpc"`
	// InternalAuth lists the BFF public keys that may call this service.
	InternalAuth servicetoken.VerifyConfig `yaml:"internal_auth"`
	Storage      StorageConfig             `yaml:"storage"`
	// Namespaces overrides the built-in tripmap and timeline policies.
	Namespaces map[string]NamespaceConfig `yaml:"namespaces"`
	Processing ProcessingConfig           `yaml:"processing"`
	// SystemArtifacts tunes retention and size of platform artifacts; user files are not affected.
	SystemArtifacts SystemArtifactsConfig `yaml:"system_artifacts"`
}

func (c *AppConfig) Print() {}

// Validate checks the settings the service cannot start without.
func (c *AppConfig) Validate() error {
	if c.DBStore == "" {
		return fmt.Errorf("db_store is required")
	}
	if c.Storage.S3Store == "" {
		return fmt.Errorf("storage.s3_store is required")
	}
	if err := c.GRPC.Validate(); err != nil {
		return err
	}
	if c.InternalAuth.Issuer == "" || c.InternalAuth.Audience == "" || len(c.InternalAuth.TrustedKeys) == 0 {
		return fmt.Errorf("internal_auth requires issuer, audience and at least one trusted_keys entry")
	}
	if _, err := c.Policies(); err != nil {
		return err
	}
	if sa := c.SystemArtifacts; sa.MaxBytes < 0 || sa.Retention < 0 || sa.KeepVersions < 0 {
		return fmt.Errorf("system_artifacts.max_bytes, retention and keep_versions must not be negative")
	}
	return nil
}

// Policies resolves the namespace policies: built-in defaults plus overrides.
func (c *AppConfig) Policies() (files.Policies, error) {
	return files.DefaultPolicies().WithOverrides(c.Namespaces)
}

// ServiceConfig is what the file service needs from the configuration.
func (c *AppConfig) ServiceConfig() (files.Config, error) {
	policies, err := c.Policies()
	if err != nil {
		return files.Config{}, err
	}
	return files.Config{Policies: policies, MaxConcurrent: c.Processing.MaxConcurrent, CompleteTimeout: c.Processing.CompleteTimeout}, nil
}
