package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func example(t *testing.T) *AppConfig {
	t.Helper()
	raw, err := os.ReadFile("../../../config.mail.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := &AppConfig{}
	if err = yaml.Unmarshal(raw, c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestShippedExampleIsValid(t *testing.T) {
	c := example(t)
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.InternalAuth.Audience != "mail" || c.DBStore != "mail" || c.RedisStore != "mail" {
		t.Fatalf("example drifted: %+v", c)
	}
	if err := ValidateDomains(c.Domains); err != nil {
		t.Fatal(err)
	}
	// The repository is public: the example names reserved domains only.
	for _, d := range c.Domains {
		if d.Domain != "mail.example.test" || !strings.HasSuffix(d.AdminSubject, "@mail.example.test") {
			t.Fatalf("the example names %q and %q", d.Domain, d.AdminSubject)
		}
	}
}

// Domains are only taken over from an old configuration, and not looked at afterwards: neither their
// absence nor what is left of them matters to the start of the service.
func TestDomainsAreOptional(t *testing.T) {
	c := example(t)
	for _, list := range [][]Domain{nil, {{Domain: "no longer used"}}} {
		c.Domains = list
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

// A list without a limit, or with a domain that could be misread, is not taken over.
func TestValidateRejects(t *testing.T) {
	for name, change := range map[string]func(*AppConfig){
		"no db":             func(c *AppConfig) { c.DBStore = "" },
		"no redis":          func(c *AppConfig) { c.RedisStore = "" },
		"no internal auth":  func(c *AppConfig) { c.InternalAuth.TrustedKeys = nil },
		"missing limit":     func(c *AppConfig) { c.Domains[0].MaxAccounts = 0 },
		"negative limit":    func(c *AppConfig) { c.Domains[0].MaxAccounts = -1 },
		"upper case":        func(c *AppConfig) { c.Domains[0].Domain = "Mail.example.test" },
		"wildcard":          func(c *AppConfig) { c.Domains[0].Domain = "*.example.test" },
		"single label":      func(c *AppConfig) { c.Domains[0].Domain = "localhost" },
		"no admin subject":  func(c *AppConfig) { c.Domains[0].AdminSubject = "" },
		"bad admin subject": func(c *AppConfig) { c.Domains[0].AdminSubject = "admin" },
		"two at signs":      func(c *AppConfig) { c.Domains[0].AdminSubject = "a@b@mail.example.test" },
		"spaces inside":     func(c *AppConfig) { c.Domains[0].AdminSubject = "a b@mail.example.test" },
		"listed twice":      func(c *AppConfig) { c.Domains = append(c.Domains, c.Domains[0]) },
	} {
		c := example(t)
		change(c)
		if c.Validate() == nil && ValidateDomains(c.Domains) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestGoogleKeySources(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key.json")
	if err := os.WriteFile(file, []byte(`{"type":"service_account","private_key":"top-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, g := range map[string]Google{
		"neither": {}, "both": {ServiceAccountFile: file, ServiceAccountJSON: "{}"}, "missing file": {ServiceAccountFile: file + ".none"}, "unusable": {ServiceAccountFile: file},
	} {
		if _, err := g.ServiceAccount(); err == nil || strings.Contains(err.Error(), "top-secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
