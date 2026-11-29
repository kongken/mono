// Package config is the filesrv service configuration. It shares the YAML file
// with Butterfly's store.db / store.s3 definitions.
package config

import (
	"fmt"
	"time"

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
type NamespaceConfig struct {
	MaxBytes          int64         `yaml:"max_bytes"`
	IssueLimitPerHour int           `yaml:"issue_limit_per_hour"`
	UploadTTL         time.Duration `yaml:"upload_ttl"`
	DownloadTTL       time.Duration `yaml:"download_ttl"`
}

// ProcessingConfig bounds image work.
type ProcessingConfig struct {
	// MaxConcurrent caps simultaneous image decodes (default 2).
	MaxConcurrent int `yaml:"max_concurrent"`
	// CompleteTimeout bounds one upload confirmation (default 60s).
	CompleteTimeout time.Duration `yaml:"complete_timeout"`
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
	return nil
}

// Policies resolves the namespace policies: built-in defaults plus overrides.
func (c *AppConfig) Policies() (files.Policies, error) {
	overrides := make(map[string]files.Override, len(c.Namespaces))
	for name, n := range c.Namespaces {
		overrides[name] = files.Override{MaxBytes: n.MaxBytes, IssueLimitPerHour: n.IssueLimitPerHour, UploadTTL: n.UploadTTL, DownloadTTL: n.DownloadTTL}
	}
	return files.DefaultPolicies().WithOverrides(overrides)
}

// ServiceConfig is what the file service needs from the configuration.
func (c *AppConfig) ServiceConfig() (files.Config, error) {
	policies, err := c.Policies()
	if err != nil {
		return files.Config{}, err
	}
	return files.Config{Policies: policies, MaxConcurrent: c.Processing.MaxConcurrent, CompleteTimeout: c.Processing.CompleteTimeout}, nil
}
