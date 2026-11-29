// Command filesrv is the internal file platform: the only service that holds S3
// credentials. It validates and processes uploads, issues short-lived download
// URLs and owns the physical object cleanup queue. It is reached only through
// the BFF over gRPC; HTTP serves just /ping and /readyz.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"butterfly.orx.me/core"
	butterflyapp "butterfly.orx.me/core/app"
	filesrvapp "github.com/kongken/mono/internal/filesrv/app"
	"github.com/kongken/mono/internal/filesrv/config"
)

func main() {
	cfg := new(config.AppConfig)
	handlers := filesrvapp.New(cfg)
	namespace := os.Getenv("BUTTERFLY_NAMESPACE")
	if namespace == "" {
		namespace = "apps"
	}
	service := core.New(&butterflyapp.Config{Service: "filesrv", Namespace: namespace, Config: cfg, Router: handlers.Routes, InitFunc: []func() error{func() error { return handlers.Bootstrap(context.Background()) }}, TeardownFunc: []func() error{handlers.Shutdown}})
	// This Butterfly version does not invoke TeardownFunc on OS signals itself.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		if err := handlers.Shutdown(); err != nil {
			slog.Error("close backend resources", "error", err)
		}
		os.Exit(0)
	}()
	slog.Info("starting filesrv backend", "namespace", namespace)
	service.Run()
}
