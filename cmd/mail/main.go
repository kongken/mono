// Command mail runs OzMail's backend: the only service that holds Google credentials. It serves
// internal gRPC to the BFF and the health endpoints, nothing public.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"butterfly.orx.me/core"
	butterflyapp "butterfly.orx.me/core/app"
	mailapp "github.com/kongken/mono/internal/mail/app"
	"github.com/kongken/mono/internal/mail/config"
)

func main() {
	cfg := new(config.AppConfig)
	h := mailapp.New(cfg)
	ns := os.Getenv("BUTTERFLY_NAMESPACE")
	if ns == "" {
		ns = "apps"
	}
	svc := core.New(&butterflyapp.Config{
		Service: "mail", Namespace: ns, Config: cfg, Router: h.Routes,
		InitFunc:     []func() error{func() error { return h.Bootstrap(context.Background()) }},
		TeardownFunc: []func() error{h.Shutdown},
	})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		if err := h.Shutdown(); err != nil {
			slog.Error("close backend resources", "error", err)
		}
		os.Exit(0)
	}()
	svc.Run()
}
