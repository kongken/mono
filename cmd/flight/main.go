// Command flight is the internal flight data service. This first slice loads a
// local airport catalog (the JSON written by cmd/flight-import-airports) into
// memory and answers GetAirport and ListAirports over internal gRPC for the BFF.
// HTTP serves just /ping and /readyz. See docs/flight/service.md.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"butterfly.orx.me/core"
	butterflyapp "butterfly.orx.me/core/app"
	flightapp "github.com/kongken/mono/internal/flight/app"
	"github.com/kongken/mono/internal/flight/config"
)

func main() {
	cfg := new(config.AppConfig)
	handlers := flightapp.New(cfg)
	namespace := os.Getenv("BUTTERFLY_NAMESPACE")
	if namespace == "" {
		namespace = "apps"
	}
	service := core.New(&butterflyapp.Config{Service: "flight", Namespace: namespace, Config: cfg, Router: handlers.Routes, InitFunc: []func() error{func() error { return handlers.Bootstrap(context.Background()) }}, TeardownFunc: []func() error{handlers.Shutdown}})
	// This Butterfly version does not invoke TeardownFunc on OS signals itself.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		if err := handlers.Shutdown(); err != nil {
			slog.Error("stop flight", "error", err)
		}
		os.Exit(0)
	}()
	slog.Info("starting flight service", "namespace", namespace)
	service.Run()
}
