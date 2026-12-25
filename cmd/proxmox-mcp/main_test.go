package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/proxmox-mcp/internal/pve"
)

func TestRunConfigAndClientErrors(t *testing.T) {
	t.Parallel()

	t.Run("missing config", func(t *testing.T) {
		t.Parallel()
		_, st := mcp.NewInMemoryTransports()
		err := run(t.Context(), func(string) string { return "" }, st)
		if !errors.Is(err, pve.ErrMissingURL) {
			t.Fatalf("run() error = %v, want %v", err, pve.ErrMissingURL)
		}
	})

	t.Run("invalid CA file", func(t *testing.T) {
		t.Parallel()
		_, st := mcp.NewInMemoryTransports()
		env := map[string]string{
			"PROXMOX_URL":          "https://pve.local:8006/api2/json",
			"PROXMOX_TOKEN_ID":     "mcp@pam!ro",
			"PROXMOX_TOKEN_SECRET": "secret",
			"PROXMOX_CA_FILE":      filepath.Join(t.TempDir(), "missing.pem"),
		}
		err := run(t.Context(), func(k string) string { return env[k] }, st)
		if !errors.Is(err, pve.ErrInvalidCAFile) {
			t.Fatalf("run() error = %v, want %v", err, pve.ErrInvalidCAFile)
		}
	})
}

func TestRunEndToEnd(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api2/json/nodes" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"data":[{"node":"pve1","status":"online","maxcpu":4}]}`)); err != nil {
			t.Errorf("write mock response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	env := map[string]string{
		"PROXMOX_URL":          srv.URL + "/api2/json",
		"PROXMOX_TOKEN_ID":     "mcp@pam!ro",
		"PROXMOX_TOKEN_SECRET": "secret",
	}

	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() {
		done <- run(ctx, func(k string) string { return env[k] }, st)
	}()
	t.Cleanup(func() {
		cancel()
		if runErr := <-done; runErr != nil && !errors.Is(runErr, context.Canceled) {
			t.Errorf("run() unexpected error: %v", runErr)
		}
	})

	client := mcp.NewClient(&mcp.Implementation{Name: "e2e-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client.Connect() failed: %v", err)
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "list_nodes",
		Arguments: map[string]any{},
	})
	if err != nil {
		if closeErr := session.Close(); closeErr != nil {
			t.Logf("session.Close(): %v", closeErr)
		}
		t.Fatalf("CallTool(list_nodes) failed: %v", err)
	}
	if res.IsError {
		if closeErr := session.Close(); closeErr != nil {
			t.Logf("session.Close(): %v", closeErr)
		}
		t.Fatal("CallTool(list_nodes) returned IsError=true")
	}

	if err := session.Close(); err != nil {
		t.Fatalf("session.Close() failed: %v", err)
	}
}
