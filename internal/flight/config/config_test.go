package config

import (
	"os"
	"testing"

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
