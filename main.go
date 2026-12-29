package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func main() {
	info := sdk.FromEnv()
	if info.ServiceIdentifier == "" || info.InstanceID == "" {
		slog.Error("CONNECTOR_SERVICE_IDENTIFIER and CONNECTOR_INSTANCE_ID are required")
		os.Exit(1)
	}
	h := newHandler(info)
	server := sdk.NewServer(info, h)
	// Explicitly review-only. Stock v1.4.9 must never write even if this flag is set.
	if info.BackendURL != "" && info.RuntimeToken != "" && os.Getenv("ECHONET_MANAGED_CONTROL_TEST") == "true" {
		owner, err := newACControlOwner(server.Platform(), os.Getenv("ECHONET_CONTROL_BINDINGS"))
		if err != nil {
			slog.Warn("ECHONET managed review control disabled: invalid operator bindings")
		} else {
			h.controlOwner = owner
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go h.runTelemetry(ctx)
	go startReconciliation(ctx, server.Platform(), h)
	if err := server.Run(ctx); err != nil {
		slog.Error("connector stopped", "error", err)
		os.Exit(1)
	}
}
