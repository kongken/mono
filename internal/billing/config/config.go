// Package config is the billing service configuration. It shares the YAML file with Butterfly's
// store and log settings.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/servicetoken"
)

type AppConfig struct {
	DBStore      string                    `yaml:"db_store"`
	AutoMigrate  bool                      `yaml:"auto_migrate"`
	GRPC         grpcx.ServerConfig        `yaml:"grpc"`
	InternalAuth servicetoken.VerifyConfig `yaml:"internal_auth"`
	Stripe       Stripe                    `yaml:"stripe"`
}

// The modes of a Stripe account.
const (
	ModeTest = "test"
	ModeLive = "live"
)

// Stripe holds the credentials. Every secret has an inline and a file form; exactly one is set.
type Stripe struct {
	// Mode is "test" or "live". It has no default: the service does not start when the key is of
	// the other kind, so test and live can never be mixed.
	Mode          string `yaml:"mode"`
	SecretKey     string `yaml:"secret_key"`
	SecretKeyFile string `yaml:"secret_key_file"`
	// WebhookSecrets are the signing secrets of the webhook endpoint: one, or two while it is
	// being rolled.
	WebhookSecrets     []string `yaml:"webhook_secrets"`
	WebhookSecretsFile string   `yaml:"webhook_secrets_file"`
}

// Credentials are the checked Stripe settings.
type Credentials struct {
	Live           bool
	SecretKey      string
	WebhookSecrets []string
}

// maxWebhookSecrets is enough for rolling one.
const maxWebhookSecrets = 3

// Load reads and checks the credentials. No error repeats any part of a secret.
func (s Stripe) Load() (Credentials, error) {
	if s.Mode != ModeTest && s.Mode != ModeLive {
		return Credentials{}, errors.New(`stripe.mode must be "test" or "live"`)
	}
	if (s.SecretKey == "") == (s.SecretKeyFile == "") {
		return Credentials{}, errors.New("stripe requires exactly one of secret_key or secret_key_file")
	}
	if (len(s.WebhookSecrets) == 0) == (s.WebhookSecretsFile == "") {
		return Credentials{}, errors.New("stripe requires exactly one of webhook_secrets or webhook_secrets_file")
	}
	key := s.SecretKey
	if s.SecretKeyFile != "" {
		b, err := os.ReadFile(s.SecretKeyFile)
		if err != nil {
			return Credentials{}, fmt.Errorf("stripe.secret_key_file: %w", err)
		}
		key = strings.TrimSpace(string(b))
	}
	if kind := keyMode(key); kind == "" {
		return Credentials{}, errors.New("stripe: the key is neither a secret nor a restricted API key")
	} else if kind != s.Mode {
		return Credentials{}, fmt.Errorf("stripe: mode is %q but the key is a %s key", s.Mode, kind)
	}
	secrets := s.WebhookSecrets
	if s.WebhookSecretsFile != "" {
		b, err := os.ReadFile(s.WebhookSecretsFile)
		if err != nil {
			return Credentials{}, fmt.Errorf("stripe.webhook_secrets_file: %w", err)
		}
		secrets = strings.Fields(string(b))
	}
	if len(secrets) == 0 || len(secrets) > maxWebhookSecrets {
		return Credentials{}, fmt.Errorf("stripe needs one webhook secret, or up to %d while rolling", maxWebhookSecrets)
	}
	for i, secret := range secrets {
		if !strings.HasPrefix(secret, "whsec_") || len(secret) < len("whsec_")+8 {
			return Credentials{}, fmt.Errorf("stripe: webhook secret %d is not a signing secret", i+1)
		}
	}
	return Credentials{Live: s.Mode == ModeLive, SecretKey: key, WebhookSecrets: secrets}, nil
}

// keyMode tells a test key from a live one by its prefix; anything else, a publishable key
// included, is "".
func keyMode(key string) string {
	if strings.ContainsAny(key, " \t\r\n") {
		return ""
	}
	for _, kind := range []string{"sk_", "rk_"} {
		if rest, ok := strings.CutPrefix(key, kind); ok {
			for _, mode := range []string{ModeTest, ModeLive} {
				if id, ok := strings.CutPrefix(rest, mode+"_"); ok && id != "" {
					return mode
				}
			}
		}
	}
	return ""
}

func (c *AppConfig) Print() {}

func (c *AppConfig) Validate() error {
	if c.DBStore == "" {
		return errors.New("db_store is required")
	}
	if err := c.GRPC.Validate(); err != nil {
		return err
	}
	if c.InternalAuth.Issuer == "" || c.InternalAuth.Audience == "" || len(c.InternalAuth.TrustedKeys) == 0 {
		return errors.New("internal_auth requires issuer, audience and at least one trusted_keys entry")
	}
	return nil
}
