package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The values are put together so that nothing in the repository looks like a key.
func key(kind, mode string) string { return kind + "_" + mode + "_" + "made-up" }

const secret = "whsec_" + "made-up-secret"

func TestKeyAndModeMustAgree(t *testing.T) {
	for _, c := range []struct {
		name string
		in   Stripe
		live bool
		err  string
	}{
		{"test key in test mode", Stripe{Mode: "test", SecretKey: key("sk", "test"), WebhookSecrets: []string{secret}}, false, ""},
		{"restricted test key", Stripe{Mode: "test", SecretKey: key("rk", "test"), WebhookSecrets: []string{secret}}, false, ""},
		{"live key in live mode", Stripe{Mode: "live", SecretKey: key("sk", "live"), WebhookSecrets: []string{secret}}, true, ""},
		{"live key in test mode", Stripe{Mode: "test", SecretKey: key("sk", "live"), WebhookSecrets: []string{secret}}, false, "mode"},
		{"test key in live mode", Stripe{Mode: "live", SecretKey: key("rk", "test"), WebhookSecrets: []string{secret}}, false, "mode"},
		{"no mode", Stripe{SecretKey: key("sk", "test"), WebhookSecrets: []string{secret}}, false, "stripe.mode"},
		{"a publishable key", Stripe{Mode: "test", SecretKey: key("pk", "test"), WebhookSecrets: []string{secret}}, false, "neither"},
		{"a key without an ID", Stripe{Mode: "test", SecretKey: "sk_test_", WebhookSecrets: []string{secret}}, false, "neither"},
		{"no key", Stripe{Mode: "test", WebhookSecrets: []string{secret}}, false, "secret_key"},
		{"two keys", Stripe{Mode: "test", SecretKey: key("sk", "test"), SecretKeyFile: "x", WebhookSecrets: []string{secret}}, false, "secret_key"},
		{"no webhook secret", Stripe{Mode: "test", SecretKey: key("sk", "test")}, false, "webhook_secrets"},
		{"something else as webhook secret", Stripe{Mode: "test", SecretKey: key("sk", "test"), WebhookSecrets: []string{key("sk", "test")}}, false, "signing secret"},
		{"too many webhook secrets", Stripe{Mode: "test", SecretKey: key("sk", "test"), WebhookSecrets: []string{secret, secret, secret, secret}}, false, "rolling"},
	} {
		got, err := c.in.Load()
		if c.err == "" {
			if err != nil || got.Live != c.live || got.SecretKey != c.in.SecretKey {
				t.Errorf("%s: %+v %v", c.name, got.Live, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
		if err != nil && strings.Contains(err.Error(), "made-up") {
			t.Errorf("%s: the error repeats a secret", c.name)
		}
	}
}

func TestSecretsFromFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	got, err := Stripe{Mode: "test", SecretKeyFile: write("key", key("sk", "test")+"\n"), WebhookSecretsFile: write("hooks", secret+"-old\n"+secret+"-new\n")}.Load()
	if err != nil || got.SecretKey != key("sk", "test") || len(got.WebhookSecrets) != 2 {
		t.Fatalf("%d secrets, %v", len(got.WebhookSecrets), err)
	}
}

func TestShippedExampleIsValid(t *testing.T) {
	raw, err := os.ReadFile("../../../config.billing.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := new(AppConfig)
	if err = yaml.Unmarshal(raw, c); err != nil {
		t.Fatal(err)
	}
	if err = c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.InternalAuth.Audience != "billing" || c.DBStore != "billing" || c.Stripe.Mode != ModeTest {
		t.Fatalf("example drifted: %+v", c)
	}
	// The repository is public: the example names files, never a key.
	if c.Stripe.SecretKey != "" || len(c.Stripe.WebhookSecrets) != 0 || c.Stripe.SecretKeyFile == "" || c.Stripe.WebhookSecretsFile == "" {
		t.Fatal("the example must not hold a secret")
	}
	if strings.Contains(string(raw), "_test_") || strings.Contains(string(raw), "whsec_") {
		t.Fatal("the example holds something that looks like a key")
	}
}
