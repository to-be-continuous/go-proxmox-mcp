// Package mcpserver wires read-only Proxmox VE tools onto the official MCP Go SDK server.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/to-be-continuous/proxmox-mcp/internal/pve"
)

const (
	// ServerName identifies the MCP server implementation.
	ServerName = "proxmox-mcp"
	// GuestTypeQEMU selects a QEMU virtual machine.
	GuestTypeQEMU = "qemu"
	// GuestTypeLXC selects an LXC container.
	GuestTypeLXC = "lxc"
)

// ErrInvalidGuestType indicates that the requested guest type is neither qemu nor lxc.
var ErrInvalidGuestType = errors.New("guest type must be qemu or lxc")

type emptyInput struct{}

type nodeInput struct {
	Node string `json:"node" jsonschema:"Proxmox VE node name"`
}

type guestStatusInput struct {
	Node string `json:"node" jsonschema:"Proxmox VE node name"`
	Type string `json:"type" jsonschema:"Guest type: qemu or lxc"`
	VMID int    `json:"vmid" jsonschema:"Numeric VM or container ID"`
}

type listNodesOutput struct {
	Nodes []pve.NodeSummary `json:"nodes" jsonschema:"Cluster nodes"`
}

type listVMsOutput struct {
	VMs []pve.VMSummary `json:"vms" jsonschema:"QEMU virtual machines on the node"`
}

type listContainersOutput struct {
	Containers []pve.ContainerSummary `json:"containers" jsonschema:"LXC containers on the node"`
}

type guestStatusOutput struct {
	Type      string                `json:"type" jsonschema:"Guest type: qemu or lxc"`
	VM        *pve.VMSummary        `json:"vm,omitempty" jsonschema:"VM status when type is qemu"`
	Container *pve.ContainerSummary `json:"container,omitempty" jsonschema:"Container status when type is lxc"`
}

// New creates an MCP server exposing basic read-only Proxmox VE tools.
func New(api pve.API, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    ServerName,
		Version: version,
	}, nil)

	readOnly := &mcp.ToolAnnotations{
		ReadOnlyHint:   true,
		IdempotentHint: true,
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_nodes",
		Description: "List all nodes in the Proxmox VE cluster with basic resource and status metrics.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, listNodesOutput, error) {
		nodes, err := api.ListNodes(ctx)
		if err != nil {
			return nil, listNodesOutput{}, fmt.Errorf("list nodes: %w", err)
		}
		if nodes == nil {
			nodes = make([]pve.NodeSummary, 0)
		}
		return nil, listNodesOutput{Nodes: nodes}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_node_status",
		Description: "Get detailed CPU, memory, swap, rootfs, version, and uptime status for a Proxmox VE node.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeInput) (*mcp.CallToolResult, pve.NodeDetails, error) {
		status, err := api.GetNodeStatus(ctx, in.Node)
		if err != nil {
			return nil, pve.NodeDetails{}, fmt.Errorf("get node status: %w", err)
		}
		return nil, status, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_vms",
		Description: "List QEMU virtual machines on a Proxmox VE node.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeInput) (*mcp.CallToolResult, listVMsOutput, error) {
		vms, err := api.ListVMs(ctx, in.Node)
		if err != nil {
			return nil, listVMsOutput{}, fmt.Errorf("list VMs: %w", err)
		}
		if vms == nil {
			vms = make([]pve.VMSummary, 0)
		}
		return nil, listVMsOutput{VMs: vms}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_containers",
		Description: "List LXC containers on a Proxmox VE node.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeInput) (*mcp.CallToolResult, listContainersOutput, error) {
		containers, err := api.ListContainers(ctx, in.Node)
		if err != nil {
			return nil, listContainersOutput{}, fmt.Errorf("list containers: %w", err)
		}
		if containers == nil {
			containers = make([]pve.ContainerSummary, 0)
		}
		return nil, listContainersOutput{Containers: containers}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_guest_status",
		Description: "Get status for a specific QEMU virtual machine (type=qemu) or LXC container (type=lxc).",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in guestStatusInput) (*mcp.CallToolResult, guestStatusOutput, error) {
		return handleGuestStatus(ctx, api, in)
	})

	return server
}

func handleGuestStatus(ctx context.Context, api pve.API, in guestStatusInput) (*mcp.CallToolResult, guestStatusOutput, error) {
	switch strings.ToLower(strings.TrimSpace(in.Type)) {
	case GuestTypeQEMU:
		vm, err := api.GetVMStatus(ctx, in.Node, in.VMID)
		if err != nil {
			return nil, guestStatusOutput{}, fmt.Errorf("get VM status: %w", err)
		}
		return nil, guestStatusOutput{
			Type: GuestTypeQEMU,
			VM:   &vm,
		}, nil
	case GuestTypeLXC:
		ct, err := api.GetContainerStatus(ctx, in.Node, in.VMID)
		if err != nil {
			return nil, guestStatusOutput{}, fmt.Errorf("get container status: %w", err)
		}
		return nil, guestStatusOutput{
			Type:      GuestTypeLXC,
			Container: &ct,
		}, nil
	default:
		return nil, guestStatusOutput{}, fmt.Errorf("%w: %q", ErrInvalidGuestType, in.Type)
	}
}
