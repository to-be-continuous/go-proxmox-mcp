package pve_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/to-be-continuous/proxmox-mcp/internal/pve"
)

func envLookup(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

func TestLoadConfig(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		env     map[string]string
		want    pve.Config
		wantErr error
	}{
		{
			name: "api token auth with defaults",
			env: map[string]string{
				"PROXMOX_URL":          "https://pve.example.com:8006/api2/json/",
				"PROXMOX_TOKEN_ID":     "mcp@pam!readonly",
				"PROXMOX_TOKEN_SECRET": "secret-value",
			},
			want: pve.Config{
				BaseURL:     "https://pve.example.com:8006/api2/json",
				TokenID:     "mcp@pam!readonly",
				TokenSecret: "secret-value",
				Timeout:     pve.DefaultTimeout,
			},
		},
		{
			name: "password auth with custom options",
			env: map[string]string{
				"PROXMOX_URL":                  "https://pve.local:8006/api2/json",
				"PROXMOX_USERNAME":             "audit",
				"PROXMOX_PASSWORD":             "pass",
				"PROXMOX_REALM":                "pve",
				"PROXMOX_CA_FILE":              "/etc/ssl/pve-ca.pem",
				"PROXMOX_TIMEOUT":              "15s",
				"PROXMOX_INSECURE_SKIP_VERIFY": "true",
			},
			want: pve.Config{
				BaseURL:            "https://pve.local:8006/api2/json",
				Username:           "audit",
				Password:           "pass",
				Realm:              "pve",
				CAFile:             "/etc/ssl/pve-ca.pem",
				Timeout:            15 * time.Second,
				InsecureSkipVerify: true,
			},
		},
		{
			name:    "missing URL",
			env:     map[string]string{},
			wantErr: pve.ErrMissingURL,
		},
		{
			name: "unsupported scheme",
			env: map[string]string{
				"PROXMOX_URL":          "ftp://pve.example.com",
				"PROXMOX_TOKEN_ID":     "id",
				"PROXMOX_TOKEN_SECRET": "sec",
			},
			wantErr: pve.ErrInvalidURL,
		},
		{
			name: "missing host",
			env: map[string]string{
				"PROXMOX_URL":          "https:///api2/json",
				"PROXMOX_TOKEN_ID":     "id",
				"PROXMOX_TOKEN_SECRET": "sec",
			},
			wantErr: pve.ErrInvalidURL,
		},
		{
			name: "missing auth",
			env: map[string]string{
				"PROXMOX_URL":      "https://pve.example.com:8006/api2/json",
				"PROXMOX_TOKEN_ID": "only-id",
			},
			wantErr: pve.ErrMissingAuth,
		},
		{
			name: "invalid timeout format",
			env: map[string]string{
				"PROXMOX_URL":          "https://pve.example.com:8006/api2/json",
				"PROXMOX_TOKEN_ID":     "id",
				"PROXMOX_TOKEN_SECRET": "sec",
				"PROXMOX_TIMEOUT":      "not-a-duration",
			},
			wantErr: pve.ErrInvalidTimeout,
		},
		{
			name: "non-positive timeout",
			env: map[string]string{
				"PROXMOX_URL":          "https://pve.example.com:8006/api2/json",
				"PROXMOX_TOKEN_ID":     "id",
				"PROXMOX_TOKEN_SECRET": "sec",
				"PROXMOX_TIMEOUT":      "0s",
			},
			wantErr: pve.ErrInvalidTimeout,
		},
		{
			name: "invalid insecure skip verify bool",
			env: map[string]string{
				"PROXMOX_URL":                  "https://pve.example.com:8006/api2/json",
				"PROXMOX_TOKEN_ID":             "id",
				"PROXMOX_TOKEN_SECRET":         "sec",
				"PROXMOX_INSECURE_SKIP_VERIFY": "maybe",
			},
			wantErr: pve.ErrInvalidBool,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := pve.LoadConfig(envLookup(tc.env))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("LoadConfig() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadConfig() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("LoadConfig() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestValidateNodeName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "simple", input: "pve1", wantErr: false},
		{name: "hyphen and dot", input: "pve-node.01", wantErr: false},
		{name: "single char", input: "a", wantErr: false},
		{name: "empty", input: "", wantErr: true},
		{name: "leading hyphen", input: "-pve1", wantErr: true},
		{name: "trailing dot", input: "pve1.", wantErr: true},
		{name: "path traversal", input: "pve/../etc", wantErr: true},
		{name: "double dot", input: "pve..1", wantErr: true},
		{name: "slash", input: "pve/1", wantErr: true},
		{name: "too long", input: strings.Repeat("a", 64), wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := pve.ValidateNodeName(tc.input)
			if tc.wantErr && !errors.Is(err, pve.ErrInvalidNode) {
				t.Fatalf("ValidateNodeName(%q) error = %v, want %v", tc.input, err, pve.ErrInvalidNode)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateNodeName(%q) unexpected error: %v", tc.input, err)
			}
		})
	}
}

func TestValidateVMID(t *testing.T) {
	t.Parallel()

	if err := pve.ValidateVMID(100); err != nil {
		t.Fatalf("ValidateVMID(100) unexpected error: %v", err)
	}
	for _, invalid := range []int{0, -1, -100} {
		if err := pve.ValidateVMID(invalid); !errors.Is(err, pve.ErrInvalidVMID) {
			t.Fatalf("ValidateVMID(%d) error = %v, want %v", invalid, err, pve.ErrInvalidVMID)
		}
	}
}

func FuzzValidateNodeName(f *testing.F) {
	f.Add("pve1")
	f.Add("node-01.lab")
	f.Add("")
	f.Add("../etc/passwd")
	f.Add("a..b")
	f.Add("pve/2")

	f.Fuzz(func(t *testing.T, name string) {
		err := pve.ValidateNodeName(name)
		if err != nil {
			return
		}
		if name == "" || len(name) > 63 {
			t.Fatalf("accepted out-of-range node name %q", name)
		}
		if strings.Contains(name, "/") || strings.Contains(name, "..") {
			t.Fatalf("accepted unsafe node name %q", name)
		}
	})
}
