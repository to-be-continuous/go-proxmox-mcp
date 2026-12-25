// Command proxmox-mcp runs a read-only Model Context Protocol server for Proxmox VE over stdio.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/proxmox-mcp/internal/mcpserver"
	"github.com/to-be-continuous/proxmox-mcp/internal/pve"
)

const appVersion = "0.1.0"

func run(ctx context.Context, lookupEnv func(string) string, transport mcp.Transport) error {
	cfg, err := pve.LoadConfig(lookupEnv)
	if err != nil {
		return fmt.Errorf("load proxmox config: %w", err)
	}

	client, err := pve.NewClient(cfg)
	if err != nil {
		return fmt.Errorf("create proxmox client: %w", err)
	}

	server := mcpserver.New(client, appVersion)
	if err := server.Run(ctx, transport); err != nil {
		return fmt.Errorf("run mcp server: %w", err)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Getenv, &mcp.StdioTransport{})
	stop()

	if err != nil && !errors.Is(err, context.Canceled) {
		logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
		logger.ErrorContext(ctx, "server stopped with error", slog.Any("error", err))
		os.Exit(1)
	}
}
