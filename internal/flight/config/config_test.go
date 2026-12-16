package config

import (
	"os"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func exampleConfig(t *testing.T) *AppConfig {
	t.Helper()
	raw, err := os.ReadFile("../../../config.flight.example.yaml")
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
	if c.InternalAuth.Audience != "flight" || c.Catalog.Path == "" || c.GRPC.Transport != "h2c" {
		t.Fatalf("example drifted: %+v", c)
	}
}

func TestValidateRejectsMissingSettings(t *testing.T) {
	for name, mutate := range map[string]func(*AppConfig){
		"catalog path": func(c *AppConfig) { c.Catalog.Path = "" },
		"listen":       func(c *AppConfig) { c.GRPC.Listen = "" },
		"transport":    func(c *AppConfig) { c.GRPC.Transport = "plain" },
		"issuer":       func(c *AppConfig) { c.InternalAuth.Issuer = "" },
		"audience":     func(c *AppConfig) { c.InternalAuth.Audience = "" },
		"keys":         func(c *AppConfig) { c.InternalAuth.TrustedKeys = nil },
	} {
		c := exampleConfig(t)
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

func TestCatalogModeSettings(t *testing.T) {
	ok := func(mutate func(*AppConfig)) {
		t.Helper()
		c := exampleConfig(t)
		mutate(c)
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	bad := func(name string, mutate func(*AppConfig)) {
		t.Helper()
		c := exampleConfig(t)
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
	if c := exampleConfig(t); c.Catalog.Managed() {
		t.Fatal("the shipped example must keep the static catalog")
	}
	ok(func(c *AppConfig) { c.Catalog.Mode = ModeStatic })
	ok(func(c *AppConfig) {
		c.Catalog.Mode = ModeManaged
		c.Catalog.MaxBytes = 1 << 20
		c.Catalog.MaxAge = 720 * time.Hour
	})
	bad("unknown mode", func(c *AppConfig) { c.Catalog.Mode = "live" })
	bad("negative max_bytes", func(c *AppConfig) { c.Catalog.Mode = ModeManaged; c.Catalog.MaxBytes = -1 })
	bad("negative max_age", func(c *AppConfig) { c.Catalog.Mode = ModeManaged; c.Catalog.MaxAge = -time.Hour })
	bad("max_age without managed", func(c *AppConfig) { c.Catalog.MaxAge = time.Hour })
	bad("max_bytes without managed", func(c *AppConfig) { c.Catalog.MaxBytes = 10 })
}

func TestAirlineCatalogIsOptional(t *testing.T) {
	c := exampleConfig(t)
	if c.Airlines.Path != "" {
		t.Fatalf("the shipped example must not enable the airline catalog: %q", c.Airlines.Path)
	}
	c.Airlines.Path = "./airlines.pilot.json"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	var parsed AppConfig
	if err := yaml.Unmarshal([]byte("airlines:\n  path: /catalog/airlines.pilot.json\n"), &parsed); err != nil || parsed.Airlines.Path != "/catalog/airlines.pilot.json" {
		t.Fatalf("airlines.path did not parse: %+v %v", parsed, err)
	}
}

func TestAirportDirectoryIsOptionalAndIndependent(t *testing.T) {
	c := exampleConfig(t)
	if c.AirportDirectory.Path != "" {
		t.Fatalf("the shipped example must not enable the global directory: %q", c.AirportDirectory.Path)
	}
	c.AirportDirectory = AirportDirectoryConfig{Path: "/data/v1", MaxBytes: 64 << 20}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	// Its limit is its own: it neither needs nor changes catalog.max_bytes (managed mode only, 32 MiB).
	if c.Catalog.MaxBytes != 0 {
		t.Fatalf("catalog.max_bytes changed to %d", c.Catalog.MaxBytes)
	}
	c.AirportDirectory.MaxBytes = -1
	if err := c.Validate(); err == nil {
		t.Fatal("negative max_bytes accepted")
	}
	c.AirportDirectory = AirportDirectoryConfig{MaxBytes: 1}
	if err := c.Validate(); err == nil {
		t.Fatal("max_bytes without a path accepted")
	}
	var parsed AppConfig
	if err := yaml.Unmarshal([]byte("airport_directory:\n  path: /data/v1\n  max_bytes: 1024\n"), &parsed); err != nil ||
		parsed.AirportDirectory.Path != "/data/v1" || parsed.AirportDirectory.MaxBytes != 1024 {
		t.Fatalf("airport_directory did not parse: %+v %v", parsed, err)
	}
}
