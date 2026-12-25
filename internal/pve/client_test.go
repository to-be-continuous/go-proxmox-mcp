package pve_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/to-be-continuous/proxmox-mcp/internal/pve"
)

func writeJSON(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("write mock response: %v", err)
	}
}

func newMockProxmoxServer(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api2/json/nodes", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "PVEAPIToken=mcp@pam!ro=secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		writeJSON(t, w, `{"data":[{"node":"pve1","status":"online","cpu":0.15,"maxcpu":8,"mem":1024,"maxmem":8192,"disk":2048,"maxdisk":16384,"uptime":3600}]}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":{"pveversion":"pve-manager/8.3.0","kversion":"Linux 6.8.12","cpu":0.22,"uptime":7200,"loadavg":["0.10","0.20","0.30"],"memory":{"used":2048,"free":6144,"total":8192},"swap":{"used":0,"free":4096,"total":4096},"rootfs":{"used":1000,"free":9000,"avail":8500,"total":10000}}}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve-empty/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":{"pveversion":"pve-manager/8.3.0","kversion":"Linux 6.8.12","cpu":0.01,"uptime":10}}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/qemu", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":[{"vmid":101,"name":"web-1","status":"running","cpus":2,"cpu":0.05,"mem":512,"maxmem":2048,"disk":100,"maxdisk":10240,"uptime":1200,"tags":"prod;web","template":0}]}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/qemu/101/status/current", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":{"vmid":101,"name":"web-1","status":"running","cpus":2,"cpu":0.08,"mem":600,"maxmem":2048,"disk":100,"maxdisk":10240,"uptime":1250,"tags":"prod"}}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/qemu/101/config", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":{"name":"web-1","cores":2,"memory":2048}}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/lxc", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":[{"vmid":201,"name":"dns-1","status":"running","cpus":1,"maxmem":512,"maxswap":256,"maxdisk":4096,"uptime":500,"tags":"infra"}]}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/lxc/201/status/current", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":{"vmid":201,"name":"dns-1","status":"running","cpus":1,"maxmem":512,"maxswap":256,"maxdisk":4096,"uptime":520,"tags":"infra"}}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/pve1/lxc/201/config", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, `{"data":{"hostname":"dns-1","cores":1,"memory":512}}`)
	})
	mux.HandleFunc("GET /api2/json/nodes/broken/status", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /api2/json/nodes/broken/qemu", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /api2/json/nodes/broken/qemu/101/status/current", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /api2/json/nodes/broken/lxc", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /api2/json/nodes/broken/lxc/201/status/current", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func writeTestCAFile(t *testing.T) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-proxmox-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	caPath := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write CA file: %v", err)
	}
	return caPath
}

func TestNewClientValidationAndOptions(t *testing.T) {
	t.Parallel()

	t.Run("invalid URL", func(t *testing.T) {
		t.Parallel()
		_, err := pve.NewClient(pve.Config{BaseURL: "invalid"})
		if !errors.Is(err, pve.ErrInvalidURL) {
			t.Fatalf("NewClient() error = %v, want %v", err, pve.ErrInvalidURL)
		}
	})

	t.Run("missing auth", func(t *testing.T) {
		t.Parallel()
		_, err := pve.NewClient(pve.Config{BaseURL: "https://pve.local:8006/api2/json"})
		if !errors.Is(err, pve.ErrMissingAuth) {
			t.Fatalf("NewClient() error = %v, want %v", err, pve.ErrMissingAuth)
		}
	})

	t.Run("missing CA file", func(t *testing.T) {
		t.Parallel()
		_, err := pve.NewClient(pve.Config{
			BaseURL:     "https://pve.local:8006/api2/json",
			TokenID:     "mcp@pam!ro",
			TokenSecret: "secret",
			CAFile:      filepath.Join(t.TempDir(), "missing.pem"),
		})
		if !errors.Is(err, pve.ErrInvalidCAFile) {
			t.Fatalf("NewClient() error = %v, want %v", err, pve.ErrInvalidCAFile)
		}
	})

	t.Run("missing CA directory", func(t *testing.T) {
		t.Parallel()
		_, err := pve.NewClient(pve.Config{
			BaseURL:     "https://pve.local:8006/api2/json",
			TokenID:     "mcp@pam!ro",
			TokenSecret: "secret",
			CAFile:      filepath.Join(t.TempDir(), "no-such-dir", "ca.pem"),
		})
		if !errors.Is(err, pve.ErrInvalidCAFile) {
			t.Fatalf("NewClient() error = %v, want %v", err, pve.ErrInvalidCAFile)
		}
	})

	t.Run("invalid PEM in CA file", func(t *testing.T) {
		t.Parallel()
		badPath := filepath.Join(t.TempDir(), "bad.pem")
		if err := os.WriteFile(badPath, []byte("not a certificate"), 0o600); err != nil {
			t.Fatalf("write bad CA file: %v", err)
		}
		_, err := pve.NewClient(pve.Config{
			BaseURL:     "https://pve.local:8006/api2/json",
			TokenID:     "mcp@pam!ro",
			TokenSecret: "secret",
			CAFile:      badPath,
		})
		if !errors.Is(err, pve.ErrInvalidCAFile) {
			t.Fatalf("NewClient() error = %v, want %v", err, pve.ErrInvalidCAFile)
		}
	})

	t.Run("password auth with CA file and insecure skip verify", func(t *testing.T) {
		t.Parallel()
		caPath := writeTestCAFile(t)
		client, err := pve.NewClient(pve.Config{
			BaseURL:            "https://pve.local:8006/api2/json",
			Username:           "audit",
			Password:           "pass",
			Realm:              "pam",
			CAFile:             caPath,
			InsecureSkipVerify: true,
		})
		if err != nil {
			t.Fatalf("NewClient() unexpected error: %v", err)
		}
		if client == nil {
			t.Fatal("NewClient() returned nil client")
		}
	})
}

func TestClientReadOperations(t *testing.T) {
	t.Parallel()

	srv := newMockProxmoxServer(t)
	client, err := pve.NewClient(pve.Config{
		BaseURL:     srv.URL + "/api2/json",
		TokenID:     "mcp@pam!ro",
		TokenSecret: "secret",
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient() unexpected error: %v", err)
	}

	t.Run("ListNodes", func(t *testing.T) {
		t.Parallel()
		nodes, err := client.ListNodes(t.Context())
		if err != nil {
			t.Fatalf("ListNodes() unexpected error: %v", err)
		}
		if len(nodes) != 1 || nodes[0].Node != "pve1" || nodes[0].MaxCPU != 8 {
			t.Fatalf("ListNodes() = %+v, want single node pve1", nodes)
		}
	})

	t.Run("GetNodeStatus", func(t *testing.T) {
		t.Parallel()
		status, err := client.GetNodeStatus(t.Context(), "pve1")
		if err != nil {
			t.Fatalf("GetNodeStatus() unexpected error: %v", err)
		}
		if status.Name != "pve1" || status.PVEVersion != "pve-manager/8.3.0" || len(status.LoadAvg) != 3 {
			t.Fatalf("GetNodeStatus() = %+v", status)
		}
		if status.Memory.Total != 8192 || status.RootFS.Avail != 8500 {
			t.Fatalf("GetNodeStatus() stats mismatch: %+v", status)
		}
	})

	t.Run("GetNodeStatus nil LoadAvg becomes empty slice", func(t *testing.T) {
		t.Parallel()
		status, err := client.GetNodeStatus(t.Context(), "pve-empty")
		if err != nil {
			t.Fatalf("GetNodeStatus() unexpected error: %v", err)
		}
		if status.LoadAvg == nil || len(status.LoadAvg) != 0 {
			t.Fatalf("LoadAvg = %#v, want non-nil empty slice", status.LoadAvg)
		}
	})

	t.Run("ListVMs", func(t *testing.T) {
		t.Parallel()
		vms, err := client.ListVMs(t.Context(), "pve1")
		if err != nil {
			t.Fatalf("ListVMs() unexpected error: %v", err)
		}
		if len(vms) != 1 || vms[0].VMID != 101 || vms[0].Name != "web-1" || vms[0].Node != "pve1" {
			t.Fatalf("ListVMs() = %+v", vms)
		}
	})

	t.Run("GetVMStatus", func(t *testing.T) {
		t.Parallel()
		vm, err := client.GetVMStatus(t.Context(), "pve1", 101)
		if err != nil {
			t.Fatalf("GetVMStatus() unexpected error: %v", err)
		}
		if vm.VMID != 101 || vm.Status != "running" || vm.Node != "pve1" {
			t.Fatalf("GetVMStatus() = %+v", vm)
		}
	})

	t.Run("ListContainers", func(t *testing.T) {
		t.Parallel()
		cts, err := client.ListContainers(t.Context(), "pve1")
		if err != nil {
			t.Fatalf("ListContainers() unexpected error: %v", err)
		}
		if len(cts) != 1 || cts[0].VMID != 201 || cts[0].Name != "dns-1" || cts[0].Node != "pve1" {
			t.Fatalf("ListContainers() = %+v", cts)
		}
	})

	t.Run("GetContainerStatus", func(t *testing.T) {
		t.Parallel()
		ct, err := client.GetContainerStatus(t.Context(), "pve1", 201)
		if err != nil {
			t.Fatalf("GetContainerStatus() unexpected error: %v", err)
		}
		if ct.VMID != 201 || ct.Status != "running" || ct.Node != "pve1" {
			t.Fatalf("GetContainerStatus() = %+v", ct)
		}
	})

	t.Run("validation and backend errors", func(t *testing.T) {
		t.Parallel()
		if _, err := client.GetNodeStatus(t.Context(), "../bad"); !errors.Is(err, pve.ErrInvalidNode) {
			t.Fatalf("GetNodeStatus invalid node error = %v", err)
		}
		if _, err := client.ListVMs(t.Context(), "../bad"); !errors.Is(err, pve.ErrInvalidNode) {
			t.Fatalf("ListVMs invalid node error = %v", err)
		}
		if _, err := client.GetVMStatus(t.Context(), "../bad", 101); !errors.Is(err, pve.ErrInvalidNode) {
			t.Fatalf("GetVMStatus invalid node error = %v", err)
		}
		if _, err := client.GetVMStatus(t.Context(), "pve1", 0); !errors.Is(err, pve.ErrInvalidVMID) {
			t.Fatalf("GetVMStatus invalid vmid error = %v", err)
		}
		if _, err := client.ListContainers(t.Context(), "../bad"); !errors.Is(err, pve.ErrInvalidNode) {
			t.Fatalf("ListContainers invalid node error = %v", err)
		}
		if _, err := client.GetContainerStatus(t.Context(), "../bad", 201); !errors.Is(err, pve.ErrInvalidNode) {
			t.Fatalf("GetContainerStatus invalid node error = %v", err)
		}
		if _, err := client.GetContainerStatus(t.Context(), "pve1", -5); !errors.Is(err, pve.ErrInvalidVMID) {
			t.Fatalf("GetContainerStatus invalid vmid error = %v", err)
		}
		if _, err := client.GetNodeStatus(t.Context(), "broken"); err == nil {
			t.Fatal("GetNodeStatus(broken) expected error, got nil")
		}
		if _, err := client.ListVMs(t.Context(), "broken"); err == nil {
			t.Fatal("ListVMs(broken) expected error, got nil")
		}
		if _, err := client.GetVMStatus(t.Context(), "broken", 101); err == nil {
			t.Fatal("GetVMStatus(broken) expected error, got nil")
		}
		if _, err := client.ListContainers(t.Context(), "broken"); err == nil {
			t.Fatal("ListContainers(broken) expected error, got nil")
		}
		if _, err := client.GetContainerStatus(t.Context(), "broken", 201); err == nil {
			t.Fatal("GetContainerStatus(broken) expected error, got nil")
		}
	})

	t.Run("ListNodes unauthorized error", func(t *testing.T) {
		t.Parallel()
		badClient, err := pve.NewClient(pve.Config{
			BaseURL:     srv.URL + "/api2/json",
			TokenID:     "mcp@pam!ro",
			TokenSecret: "wrong",
			Timeout:     5 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewClient() unexpected error: %v", err)
		}
		if _, err := badClient.ListNodes(t.Context()); err == nil {
			t.Fatal("ListNodes() expected unauthorized error, got nil")
		}
	})
}
