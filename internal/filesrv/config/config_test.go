package config

import (
	"os"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func exampleConfig(t *testing.T) *AppConfig {
	t.Helper()
	raw, err := os.ReadFile("../../../config.filesrv.example.yaml")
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
	c := exampleConfig(t)
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.InternalAuth.Audience != "filesrv" || c.Storage.S3Store != "files" || c.DBStore != "filesrv" {
		t.Fatalf("example drifted: %+v", c)
	}
	if _, err := c.ServiceConfig(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsMissingSettings(t *testing.T) {
	for name, mutate := range map[string]func(*AppConfig){
		"db":       func(c *AppConfig) { c.DBStore = "" },
		"s3":       func(c *AppConfig) { c.Storage.S3Store = "" },
		"audience": func(c *AppConfig) { c.InternalAuth.Audience = "" },
		"keys":     func(c *AppConfig) { c.InternalAuth.TrustedKeys = nil },
		"negative limit": func(c *AppConfig) {
			c.Namespaces = map[string]NamespaceConfig{"tripmap": {MaxBytes: -1}}
		},
	} {
		c := exampleConfig(t)
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

func TestNamespaceOverridesApply(t *testing.T) {
	c := exampleConfig(t)
	err := yaml.Unmarshal([]byte(`namespaces:
  tripmap:
    allowed_mime: [image/png]
    max_side: 1200
    max_pixels: 900000
    reencode: false
    thumbnail: true
    thumbnail_side: 240
    issue_limit_per_hour: 7
    download_ttl: 1m
`), c)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Policies()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := p["tripmap"]
	if !ok || got.IssueLimitPerHour != 7 || got.DownloadTTL != time.Minute {
		t.Fatalf("tripmap policy: %+v", got)
	}
	if got.MaxSide != 1200 || got.MaxPixels != 900000 || got.Reencode || !got.Thumbnail || got.ThumbnailSide != 240 ||
		len(got.AllowedMIME) != 1 || !got.AllowedMIME["image/png"] || !p["timeline"].Reencode {
		t.Fatalf("image overrides or namespace isolation: %+v", p)
	}
}
