# proxmox-mcp

Read-only Model Context Protocol (MCP) server for Proxmox VE over stdio.

Built with the official [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) and [luthermonson/go-proxmox](https://github.com/luthermonson/go-proxmox).

- Module: `github.com/to-be-continuous/proxmox-mcp`
- License: `GPL-3.0-or-later` (see `LICENSE`)
- Minimum statement coverage: `85%`

## Tools

| Tool | Description | Inputs |
|---|---|---|
| `list_nodes` | List all nodes in the Proxmox VE cluster | none |
| `get_node_status` | Get detailed CPU, memory, swap, rootfs, version, and uptime for a node | `node` |
| `list_vms` | List QEMU virtual machines on a node | `node` |
| `list_containers` | List LXC containers on a node | `node` |
| `get_guest_status` | Get status for a QEMU VM or LXC container | `node`, `type` (`qemu` or `lxc`), `vmid` |

All tools are read-only (`ReadOnlyHint: true`).

## Configuration

Set the Proxmox VE API URL and either an API token (recommended) or username/password credentials:

| Variable | Required | Description |
|---|---|---|
| `PROXMOX_URL` | Yes | Proxmox API base URL (example: `https://pve.example.com:8006/api2/json`) |
| `PROXMOX_TOKEN_ID` | With token | API token ID (example: `mcp@pam!readonly`) |
| `PROXMOX_TOKEN_SECRET` | With token | API token secret UUID |
| `PROXMOX_USERNAME` | With password | Username (example: `audit@pam`) |
| `PROXMOX_PASSWORD` | With password | User password |
| `PROXMOX_REALM` | No | Optional realm when `PROXMOX_USERNAME` has no `@realm` suffix |
| `PROXMOX_CA_FILE` | No | Path to a custom PEM root CA bundle |
| `PROXMOX_TIMEOUT` | No | HTTP timeout Go duration (default: `30s`) |
| `PROXMOX_INSECURE_SKIP_VERIFY` | No | Set to `true` to disable TLS verification (lab use only) |

## Build and Run

```bash
go build -o proxmox-mcp ./cmd/proxmox-mcp

PROXMOX_URL="https://pve.example.com:8006/api2/json" \
PROXMOX_TOKEN_ID="mcp@pam!readonly" \
PROXMOX_TOKEN_SECRET="<token-secret>" \
./proxmox-mcp
```

Example MCP client entry:

```json
{
  "mcpServers": {
    "proxmox": {
      "command": "/path/to/proxmox-mcp",
      "env": {
        "PROXMOX_URL": "https://pve.example.com:8006/api2/json",
        "PROXMOX_TOKEN_ID": "mcp@pam!readonly",
        "PROXMOX_TOKEN_SECRET": "<token-secret>"
      }
    }
  }
}
```

## Development and Quality Gates (Nix + Go)

```bash
nix flake check
nix develop --command lefthook install
nix develop --command ./scripts/verify-golang.sh --all
```

Available gates:

- `./scripts/verify-golang.sh --lint` — Nix (`treefmt`, `statix`, `deadnix`, `nixf-tidy`, `flake-checker`), Shell, YAML, secrets, CI schemas & `zizmor`, `go vet`, `golangci-lint` v2 (`gofumpt` + `gci` + strict linters), `nilaway`, and `deadcode`.
- `./scripts/verify-golang.sh --unit` — `CGO_ENABLED=1 go test -mod=readonly -race -shuffle=on -count=1 -covermode=atomic`, coverage threshold check (`>= 85%`), and hardened static build verification.
- `./scripts/verify-golang.sh --security` — `gosec` (SARIF), `govulncheck`, `osv-scanner` (SARIF), `semgrep`, `conftest`, and `trivy fs` (CycloneDX SBOM + CVE/secret/misconfig scan).
- `./scripts/verify-golang.sh --deep` — Native fuzzing across all `Fuzz*` targets and `staticcheck -checks=all ./...`.
