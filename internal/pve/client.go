package pve

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/luthermonson/go-proxmox"
)

// NodeSummary describes a Proxmox VE node returned by cluster node listing.
type NodeSummary struct {
	Node    string  `json:"node" jsonschema:"Node name"`
	Status  string  `json:"status" jsonschema:"Node online or offline status"`
	CPU     float64 `json:"cpu" jsonschema:"Current CPU utilization ratio (0 to 1)"`
	MaxCPU  int     `json:"max_cpu" jsonschema:"Total CPU cores on the node"`
	Mem     uint64  `json:"mem" jsonschema:"Used memory in bytes"`
	MaxMem  uint64  `json:"max_mem" jsonschema:"Total memory in bytes"`
	Disk    uint64  `json:"disk" jsonschema:"Used root filesystem disk in bytes"`
	MaxDisk uint64  `json:"max_disk" jsonschema:"Total root filesystem disk in bytes"`
	Uptime  uint64  `json:"uptime" jsonschema:"Node uptime in seconds"`
}

// MemoryStats holds memory or swap counters in bytes.
type MemoryStats struct {
	Used  uint64 `json:"used" jsonschema:"Used bytes"`
	Free  uint64 `json:"free" jsonschema:"Free bytes"`
	Total uint64 `json:"total" jsonschema:"Total bytes"`
}

// RootFSStats holds root filesystem usage counters in bytes.
type RootFSStats struct {
	Used  uint64 `json:"used" jsonschema:"Used bytes"`
	Free  uint64 `json:"free" jsonschema:"Free bytes"`
	Avail uint64 `json:"avail" jsonschema:"Available bytes"`
	Total uint64 `json:"total" jsonschema:"Total bytes"`
}

// NodeDetails holds detailed status information for a single Proxmox VE node.
type NodeDetails struct {
	Name          string      `json:"name" jsonschema:"Node name"`
	PVEVersion    string      `json:"pve_version" jsonschema:"Proxmox VE version string"`
	KernelVersion string      `json:"kernel_version" jsonschema:"Linux kernel version"`
	CPU           float64     `json:"cpu" jsonschema:"Current CPU utilization ratio (0 to 1)"`
	Uptime        uint64      `json:"uptime" jsonschema:"Node uptime in seconds"`
	LoadAvg       []string    `json:"load_avg" jsonschema:"1, 5, and 15 minute load averages"`
	Memory        MemoryStats `json:"memory" jsonschema:"RAM usage"`
	Swap          MemoryStats `json:"swap" jsonschema:"Swap usage"`
	RootFS        RootFSStats `json:"rootfs" jsonschema:"Root filesystem usage"`
}

// VMSummary describes a QEMU virtual machine on a Proxmox VE node.
type VMSummary struct {
	VMID     uint64  `json:"vmid" jsonschema:"Numeric VM ID"`
	Name     string  `json:"name" jsonschema:"VM name"`
	Node     string  `json:"node" jsonschema:"Proxmox node hosting the VM"`
	Status   string  `json:"status" jsonschema:"Current VM status (running, stopped, etc.)"`
	CPUs     int     `json:"cpus" jsonschema:"Allocated virtual CPUs"`
	CPU      float64 `json:"cpu" jsonschema:"Current CPU utilization ratio"`
	Mem      uint64  `json:"mem" jsonschema:"Used memory in bytes"`
	MaxMem   uint64  `json:"max_mem" jsonschema:"Configured maximum memory in bytes"`
	Disk     uint64  `json:"disk" jsonschema:"Used disk space in bytes"`
	MaxDisk  uint64  `json:"max_disk" jsonschema:"Configured disk size in bytes"`
	Uptime   uint64  `json:"uptime" jsonschema:"VM uptime in seconds"`
	Tags     string  `json:"tags,omitempty" jsonschema:"Semicolon-separated VM tags"`
	Template bool    `json:"template" jsonschema:"Whether the VM is a template"`
}

// ContainerSummary describes an LXC container on a Proxmox VE node.
type ContainerSummary struct {
	VMID    uint64 `json:"vmid" jsonschema:"Numeric container ID"`
	Name    string `json:"name" jsonschema:"Container hostname or name"`
	Node    string `json:"node" jsonschema:"Proxmox node hosting the container"`
	Status  string `json:"status" jsonschema:"Current container status (running, stopped, etc.)"`
	CPUs    int    `json:"cpus" jsonschema:"Allocated CPU cores"`
	MaxMem  uint64 `json:"max_mem" jsonschema:"Configured maximum memory in bytes"`
	MaxSwap uint64 `json:"max_swap" jsonschema:"Configured maximum swap in bytes"`
	MaxDisk uint64 `json:"max_disk" jsonschema:"Configured root disk size in bytes"`
	Uptime  uint64 `json:"uptime" jsonschema:"Container uptime in seconds"`
	Tags    string `json:"tags,omitempty" jsonschema:"Semicolon-separated container tags"`
}

// API defines the read-only Proxmox VE operations exposed by the MCP server.
type API interface {
	ListNodes(ctx context.Context) ([]NodeSummary, error)
	GetNodeStatus(ctx context.Context, node string) (NodeDetails, error)
	ListVMs(ctx context.Context, node string) ([]VMSummary, error)
	GetVMStatus(ctx context.Context, node string, vmid int) (VMSummary, error)
	ListContainers(ctx context.Context, node string) ([]ContainerSummary, error)
	GetContainerStatus(ctx context.Context, node string, vmid int) (ContainerSummary, error)
}

// Client implements API using github.com/luthermonson/go-proxmox.
type Client struct {
	client *proxmox.Client
}

// NewClient builds a Proxmox VE API client from cfg.
func NewClient(cfg Config) (*Client, error) {
	baseURL, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if !cfg.hasTokenAuth() && !cfg.hasPasswordAuth() {
		return nil, ErrMissingAuth
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	httpClient := &http.Client{Timeout: timeout}
	opts := make([]proxmox.Option, 0, 4)
	opts = append(opts, proxmox.WithHTTPClient(httpClient))

	if cfg.hasTokenAuth() {
		opts = append(opts, proxmox.WithAPIToken(cfg.TokenID, cfg.TokenSecret))
	} else {
		opts = append(opts, proxmox.WithCredentials(&proxmox.Credentials{
			Username: cfg.Username,
			Password: cfg.Password,
			Realm:    cfg.Realm,
		}))
	}

	if cfg.CAFile != "" {
		pool, err := loadRootCAs(cfg.CAFile)
		if err != nil {
			return nil, err
		}
		opts = append(opts, proxmox.WithRootCAs(pool))
	}

	if cfg.InsecureSkipVerify {
		opts = append(opts, proxmox.WithInsecureSkipVerify())
	}

	return &Client{
		client: proxmox.NewClient(baseURL, opts...),
	}, nil
}

func loadRootCAs(path string) (pool *x509.CertPool, err error) {
	cleanPath := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return nil, fmt.Errorf("%w: open directory: %w", ErrInvalidCAFile, err)
	}
	defer func() {
		err = errors.Join(err, root.Close())
	}()

	pemBytes, err := root.ReadFile(filepath.Base(cleanPath))
	if err != nil {
		return nil, fmt.Errorf("%w: read file: %w", ErrInvalidCAFile, err)
	}

	pool, err = x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("%w: no valid PEM certificates found", ErrInvalidCAFile)
	}
	return pool, nil
}

// ListNodes returns all nodes in the Proxmox VE cluster.
func (c *Client) ListNodes(ctx context.Context) ([]NodeSummary, error) {
	nodes, err := c.client.Nodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list proxmox nodes: %w", err)
	}

	out := make([]NodeSummary, 0, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		out = append(out, NodeSummary{
			Node:    n.Node,
			Status:  n.Status,
			CPU:     n.CPU,
			MaxCPU:  n.MaxCPU,
			Mem:     n.Mem,
			MaxMem:  n.MaxMem,
			Disk:    n.Disk,
			MaxDisk: n.MaxDisk,
			Uptime:  n.Uptime,
		})
	}
	return out, nil
}

// GetNodeStatus returns detailed status metrics for a specific node.
func (c *Client) GetNodeStatus(ctx context.Context, node string) (NodeDetails, error) {
	if err := ValidateNodeName(node); err != nil {
		return NodeDetails{}, err
	}

	n, err := c.client.Node(ctx, node)
	if err != nil {
		return NodeDetails{}, fmt.Errorf("get status for node %q: %w", node, err)
	}
	if n == nil {
		return NodeDetails{}, ErrEmptyResponse
	}

	loadAvg := slices.Clone(n.LoadAvg)
	if loadAvg == nil {
		loadAvg = make([]string, 0)
	}

	return NodeDetails{
		Name:          n.Name,
		PVEVersion:    n.PVEVersion,
		KernelVersion: n.Kversion,
		CPU:           n.CPU,
		Uptime:        n.Uptime,
		LoadAvg:       loadAvg,
		Memory: MemoryStats{
			Used:  n.Memory.Used,
			Free:  n.Memory.Free,
			Total: n.Memory.Total,
		},
		Swap: MemoryStats{
			Used:  n.Swap.Used,
			Free:  n.Swap.Free,
			Total: n.Swap.Total,
		},
		RootFS: RootFSStats{
			Used:  n.RootFS.Used,
			Free:  n.RootFS.Free,
			Avail: n.RootFS.Avail,
			Total: n.RootFS.Total,
		},
	}, nil
}

// ListVMs returns all QEMU virtual machines on the specified node.
func (c *Client) ListVMs(ctx context.Context, node string) ([]VMSummary, error) {
	if err := ValidateNodeName(node); err != nil {
		return nil, err
	}

	vms, err := c.client.NodeRef(node).VirtualMachines(ctx)
	if err != nil {
		return nil, fmt.Errorf("list VMs on node %q: %w", node, err)
	}

	out := make([]VMSummary, 0, len(vms))
	for _, vm := range vms {
		if vm == nil {
			continue
		}
		out = append(out, mapVM(node, vm))
	}
	return out, nil
}

// GetVMStatus returns status details for a single QEMU virtual machine.
func (c *Client) GetVMStatus(ctx context.Context, node string, vmid int) (VMSummary, error) {
	if err := ValidateNodeName(node); err != nil {
		return VMSummary{}, err
	}
	if err := ValidateVMID(vmid); err != nil {
		return VMSummary{}, err
	}

	vm, err := c.client.NodeRef(node).VirtualMachine(ctx, vmid)
	if err != nil {
		return VMSummary{}, fmt.Errorf("get VM %d on node %q: %w", vmid, node, err)
	}
	if vm == nil {
		return VMSummary{}, ErrEmptyResponse
	}

	return mapVM(node, vm), nil
}

// ListContainers returns all LXC containers on the specified node.
func (c *Client) ListContainers(ctx context.Context, node string) ([]ContainerSummary, error) {
	if err := ValidateNodeName(node); err != nil {
		return nil, err
	}

	containers, err := c.client.NodeRef(node).Containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers on node %q: %w", node, err)
	}

	out := make([]ContainerSummary, 0, len(containers))
	for _, ct := range containers {
		if ct == nil {
			continue
		}
		out = append(out, mapContainer(node, ct))
	}
	return out, nil
}

// GetContainerStatus returns status details for a single LXC container.
func (c *Client) GetContainerStatus(ctx context.Context, node string, vmid int) (ContainerSummary, error) {
	if err := ValidateNodeName(node); err != nil {
		return ContainerSummary{}, err
	}
	if err := ValidateVMID(vmid); err != nil {
		return ContainerSummary{}, err
	}

	ct, err := c.client.NodeRef(node).Container(ctx, vmid)
	if err != nil {
		return ContainerSummary{}, fmt.Errorf("get container %d on node %q: %w", vmid, node, err)
	}
	if ct == nil {
		return ContainerSummary{}, ErrEmptyResponse
	}

	return mapContainer(node, ct), nil
}

func mapVM(fallbackNode string, vm *proxmox.VirtualMachine) VMSummary {
	nodeName := vm.Node
	if nodeName == "" {
		nodeName = fallbackNode
	}

	return VMSummary{
		VMID:     uint64(vm.VMID),
		Name:     vm.Name,
		Node:     nodeName,
		Status:   vm.Status,
		CPUs:     vm.CPUs,
		CPU:      vm.CPU,
		Mem:      vm.Mem,
		MaxMem:   vm.MaxMem,
		Disk:     vm.Disk,
		MaxDisk:  vm.MaxDisk,
		Uptime:   vm.Uptime,
		Tags:     vm.Tags,
		Template: bool(vm.Template),
	}
}

func mapContainer(fallbackNode string, ct *proxmox.Container) ContainerSummary {
	nodeName := ct.Node
	if nodeName == "" {
		nodeName = fallbackNode
	}

	return ContainerSummary{
		VMID:    uint64(ct.VMID),
		Name:    ct.Name,
		Node:    nodeName,
		Status:  ct.Status,
		CPUs:    ct.CPUs,
		MaxMem:  ct.MaxMem,
		MaxSwap: ct.MaxSwap,
		MaxDisk: ct.MaxDisk,
		Uptime:  ct.Uptime,
		Tags:    ct.Tags,
	}
}
