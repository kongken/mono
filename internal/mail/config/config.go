// Package config is the mail service configuration. It shares the YAML file with Butterfly's
// store and log settings.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/kongken/mono/internal/mail/google"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/servicetoken"
)

type AppConfig struct {
	DBStore      string                    `yaml:"db_store"`
	RedisStore   string                    `yaml:"redis_store"`
	KeyPrefix    string                    `yaml:"key_prefix"`
	AutoMigrate  bool                      `yaml:"auto_migrate"`
	GRPC         grpcx.ServerConfig        `yaml:"grpc"`
	InternalAuth servicetoken.VerifyConfig `yaml:"internal_auth"`
	// Domains are the mail domains this service manages in Workspace. Together with the custom
	// domains it registered itself they are the only targets it ever touches.
	Domains []Domain `yaml:"domains"`
	Google  Google   `yaml:"google"`
}

// Domain is one mail domain.
type Domain struct {
	// Domain is the mail domain, lower case.
	Domain string `yaml:"domain"`
	// AdminSubject is the Workspace administrator the directory calls act as.
	AdminSubject string `yaml:"admin_subject"`
	// MaxAccounts limits the Workspace accounts on the domain. It has no default: the service
	// does not start without it.
	MaxAccounts int `yaml:"max_accounts"`
}

// Google holds the service account key: exactly one of the two.
type Google struct {
	ServiceAccountFile string `yaml:"service_account_file"`
	ServiceAccountJSON string `yaml:"service_account_json"`
}

// ServiceAccount reads the key.
func (g Google) ServiceAccount() (google.ServiceAccount, error) {
	if (g.ServiceAccountFile == "") == (g.ServiceAccountJSON == "") {
		return google.ServiceAccount{}, errors.New("google requires exactly one of service_account_file or service_account_json")
	}
	raw := []byte(g.ServiceAccountJSON)
	if g.ServiceAccountFile != "" {
		b, err := os.ReadFile(g.ServiceAccountFile)
		if err != nil {
			return google.ServiceAccount{}, fmt.Errorf("google.service_account_file: %w", err)
		}
		raw = b
	}
	acct, err := google.ParseServiceAccount(raw)
	if err != nil {
		return google.ServiceAccount{}, fmt.Errorf("google: %w", err)
	}
	return acct, nil
}

func (c *AppConfig) Print() {}

var domainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])$`)

// ValidDomain reports whether d is a lower-case DNS name with at least two labels.
func ValidDomain(d string) bool { return len(d) <= 253 && domainPattern.MatchString(d) }

func (c *AppConfig) Validate() error {
	if c.DBStore == "" || c.RedisStore == "" {
		return errors.New("db_store and redis_store are required")
	}
	if err := c.GRPC.Validate(); err != nil {
		return err
	}
	if c.InternalAuth.Issuer == "" || c.InternalAuth.Audience == "" || len(c.InternalAuth.TrustedKeys) == 0 {
		return errors.New("internal_auth requires issuer, audience and at least one trusted_keys entry")
	}
	return c.ValidateDomains()
}

// ValidateDomains checks the domain list on its own.
func (c *AppConfig) ValidateDomains() error {
	if len(c.Domains) == 0 {
		return errors.New("domains needs at least one mail domain")
	}
	seen := map[string]bool{}
	for i, d := range c.Domains {
		switch {
		case !ValidDomain(d.Domain):
			return fmt.Errorf("domains[%d].domain must be a lower-case domain name", i)
		case seen[d.Domain]:
			return fmt.Errorf("domains[%d].domain is listed twice", i)
		case strings.Count(d.AdminSubject, "@") != 1 || strings.HasPrefix(d.AdminSubject, "@") || strings.HasSuffix(d.AdminSubject, "@"):
			return fmt.Errorf("domains[%d].admin_subject must be the address of a Workspace administrator", i)
		case d.MaxAccounts <= 0:
			return fmt.Errorf("domains[%d].max_accounts is required and must be greater than 0", i)
		}
		seen[d.Domain] = true
	}
	return nil
}
