package mcpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/proxmox-mcp/internal/mcpserver"
	"github.com/to-be-continuous/proxmox-mcp/internal/pve"
)

type stubAPI struct {
	nodes      []pve.NodeSummary
	nodeDetail pve.NodeDetails
	vms        []pve.VMSummary
	vm         pve.VMSummary
	containers []pve.ContainerSummary
	container  pve.ContainerSummary
	err        error
}

func (s *stubAPI) ListNodes(_ context.Context) ([]pve.NodeSummary, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.nodes, nil
}

func (s *stubAPI) GetNodeStatus(_ context.Context, _ string) (pve.NodeDetails, error) {
	if s.err != nil {
		return pve.NodeDetails{}, s.err
	}
	return s.nodeDetail, nil
}

func (s *stubAPI) ListVMs(_ context.Context, _ string) ([]pve.VMSummary, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.vms, nil
}

func (s *stubAPI) GetVMStatus(_ context.Context, _ string, _ int) (pve.VMSummary, error) {
	if s.err != nil {
		return pve.VMSummary{}, s.err
	}
	return s.vm, nil
}

func (s *stubAPI) ListContainers(_ context.Context, _ string) ([]pve.ContainerSummary, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.containers, nil
}

func (s *stubAPI) GetContainerStatus(_ context.Context, _ string, _ int) (pve.ContainerSummary, error) {
	if s.err != nil {
		return pve.ContainerSummary{}, s.err
	}
	return s.container, nil
}

func connectTestSession(t *testing.T, api pve.API) *mcp.ClientSession {
	t.Helper()

	ctx := t.Context()
	ct, st := mcp.NewInMemoryTransports()

	server := mcpserver.New(api, "test")
	serverSession, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server.Connect() failed: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := serverSession.Close(); closeErr != nil {
			t.Logf("serverSession.Close(): %v", closeErr)
		}
	})

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	clientSession, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client.Connect() failed: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := clientSession.Close(); closeErr != nil {
			t.Logf("clientSession.Close(): %v", closeErr)
		}
	})

	return clientSession
}

func TestServerToolsSuccess(t *testing.T) {
	t.Parallel()

	api := &stubAPI{
		nodes: []pve.NodeSummary{{Node: "pve1", Status: "online", MaxCPU: 8}},
		nodeDetail: pve.NodeDetails{
			Name:       "pve1",
			PVEVersion: "8.3.0",
			LoadAvg:    []string{"0.1", "0.2", "0.3"},
		},
		vms:        []pve.VMSummary{{VMID: 101, Name: "web-1", Node: "pve1", Status: "running"}},
		vm:         pve.VMSummary{VMID: 101, Name: "web-1", Node: "pve1", Status: "running"},
		containers: []pve.ContainerSummary{{VMID: 201, Name: "dns-1", Node: "pve1", Status: "running"}},
		container:  pve.ContainerSummary{VMID: 201, Name: "dns-1", Node: "pve1", Status: "running"},
	}

	session := connectTestSession(t, api)

	toolsRes, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() failed: %v", err)
	}
	if len(toolsRes.Tools) != 5 {
		t.Fatalf("ListTools() returned %d tools, want 5", len(toolsRes.Tools))
	}
	for _, tool := range toolsRes.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("tool %q missing ReadOnlyHint=true", tool.Name)
		}
	}

	cases := []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{name: "list_nodes", tool: "list_nodes", args: map[string]any{}, want: `"pve1"`},
		{name: "get_node_status", tool: "get_node_status", args: map[string]any{"node": "pve1"}, want: `"8.3.0"`},
		{name: "list_vms", tool: "list_vms", args: map[string]any{"node": "pve1"}, want: `"web-1"`},
		{name: "list_containers", tool: "list_containers", args: map[string]any{"node": "pve1"}, want: `"dns-1"`},
		{name: "get_guest_status qemu", tool: "get_guest_status", args: map[string]any{"node": "pve1", "type": "qemu", "vmid": 101}, want: `"web-1"`},
		{name: "get_guest_status lxc", tool: "get_guest_status", args: map[string]any{"node": "pve1", "type": "lxc", "vmid": 201}, want: `"dns-1"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{
				Name:      tc.tool,
				Arguments: tc.args,
			})
			if err != nil {
				t.Fatalf("CallTool(%s) failed: %v", tc.tool, err)
			}
			if res.IsError {
				t.Fatalf("CallTool(%s) returned IsError=true", tc.tool)
			}

			raw, err := json.Marshal(res.StructuredContent)
			if err != nil {
				t.Fatalf("marshal structured content: %v", err)
			}
			if len(raw) == 0 || !strings.Contains(string(raw), tc.want) {
				t.Fatalf("CallTool(%s) structured content = %s, want substring %s", tc.tool, raw, tc.want)
			}
		})
	}
}

func TestServerEmptySlicesAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("nil slices serialize as empty arrays", func(t *testing.T) {
		t.Parallel()
		session := connectTestSession(t, &stubAPI{})

		for _, tc := range []struct {
			tool string
			args map[string]any
		}{
			{tool: "list_nodes", args: map[string]any{}},
			{tool: "list_vms", args: map[string]any{"node": "pve1"}},
			{tool: "list_containers", args: map[string]any{"node": "pve1"}},
		} {
			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{
				Name:      tc.tool,
				Arguments: tc.args,
			})
			if err != nil {
				t.Fatalf("CallTool(%s) failed: %v", tc.tool, err)
			}
			if res.IsError {
				t.Fatalf("CallTool(%s) returned IsError=true", tc.tool)
			}
		}
	})

	t.Run("invalid guest type returns tool error", func(t *testing.T) {
		t.Parallel()
		session := connectTestSession(t, &stubAPI{})

		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{
			Name:      "get_guest_status",
			Arguments: map[string]any{"node": "pve1", "type": "docker", "vmid": 100},
		})
		if err != nil {
			t.Fatalf("CallTool() protocol error: %v", err)
		}
		if !res.IsError {
			t.Fatal("CallTool() expected IsError=true for invalid guest type")
		}
	})

	t.Run("backend API errors propagate as tool errors", func(t *testing.T) {
		t.Parallel()
		session := connectTestSession(t, &stubAPI{err: errors.New("api unavailable")})

		calls := []*mcp.CallToolParams{
			{Name: "list_nodes", Arguments: map[string]any{}},
			{Name: "get_node_status", Arguments: map[string]any{"node": "pve1"}},
			{Name: "list_vms", Arguments: map[string]any{"node": "pve1"}},
			{Name: "list_containers", Arguments: map[string]any{"node": "pve1"}},
			{Name: "get_guest_status", Arguments: map[string]any{"node": "pve1", "type": "qemu", "vmid": 101}},
			{Name: "get_guest_status", Arguments: map[string]any{"node": "pve1", "type": "lxc", "vmid": 201}},
		}

		for _, params := range calls {
			res, err := session.CallTool(t.Context(), params)
			if err != nil {
				t.Fatalf("CallTool(%s) protocol error: %v", params.Name, err)
			}
			if !res.IsError {
				t.Fatalf("CallTool(%s) expected IsError=true on backend failure", params.Name)
			}
		}
	})
}
