// Package pve wraps the Proxmox VE API client with validated configuration and read models.
package pve

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeout is the default HTTP timeout for Proxmox VE API requests.
const DefaultTimeout = 30 * time.Second

const maxNodeNameLength = 63

var (
	// ErrMissingURL indicates that PROXMOX_URL is empty.
	ErrMissingURL = errors.New("PROXMOX_URL is required")
	// ErrInvalidURL indicates that PROXMOX_URL is not a valid http or https URL.
	ErrInvalidURL = errors.New("PROXMOX_URL must be a valid http or https URL with a host")
	// ErrMissingAuth indicates that neither API token nor username/password credentials were set.
	ErrMissingAuth = errors.New("set PROXMOX_TOKEN_ID and PROXMOX_TOKEN_SECRET, or PROXMOX_USERNAME and PROXMOX_PASSWORD")
	// ErrInvalidTimeout indicates that PROXMOX_TIMEOUT is not a positive duration.
	ErrInvalidTimeout = errors.New("PROXMOX_TIMEOUT must be a positive Go duration")
	// ErrInvalidBool indicates that a boolean environment variable cannot be parsed.
	ErrInvalidBool = errors.New("invalid boolean value")
	// ErrInvalidNode indicates that a Proxmox node name is empty or contains unsafe characters.
	ErrInvalidNode = errors.New("invalid node name")
	// ErrInvalidVMID indicates that a Proxmox VM or container ID is not positive.
	ErrInvalidVMID = errors.New("vmid must be greater than zero")
	// ErrEmptyResponse indicates that the Proxmox API returned an unexpected nil object.
	ErrEmptyResponse = errors.New("proxmox API returned empty response")
	// ErrInvalidCAFile indicates that a custom CA file cannot be loaded or parsed as PEM.
	ErrInvalidCAFile = errors.New("invalid CA certificate file")
)

// Config holds connection settings for the Proxmox VE API.
type Config struct {
	BaseURL            string
	TokenID            string
	TokenSecret        string
	Username           string
	Password           string
	Realm              string
	CAFile             string
	Timeout            time.Duration
	InsecureSkipVerify bool
}

// LoadConfig reads and validates Proxmox VE settings from lookup (typically os.Getenv).
func LoadConfig(lookup func(string) string) (Config, error) {
	baseURL, err := normalizeBaseURL(strings.TrimSpace(lookup("PROXMOX_URL")))
	if err != nil {
		return Config{}, err
	}

	timeout, err := parseTimeout(strings.TrimSpace(lookup("PROXMOX_TIMEOUT")))
	if err != nil {
		return Config{}, err
	}

	insecure, err := parseBoolEnv("PROXMOX_INSECURE_SKIP_VERIFY", strings.TrimSpace(lookup("PROXMOX_INSECURE_SKIP_VERIFY")))
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		BaseURL:            baseURL,
		TokenID:            strings.TrimSpace(lookup("PROXMOX_TOKEN_ID")),
		TokenSecret:        strings.TrimSpace(lookup("PROXMOX_TOKEN_SECRET")),
		Username:           strings.TrimSpace(lookup("PROXMOX_USERNAME")),
		Password:           lookup("PROXMOX_PASSWORD"),
		Realm:              strings.TrimSpace(lookup("PROXMOX_REALM")),
		CAFile:             strings.TrimSpace(lookup("PROXMOX_CA_FILE")),
		Timeout:            timeout,
		InsecureSkipVerify: insecure,
	}

	if !cfg.hasTokenAuth() && !cfg.hasPasswordAuth() {
		return Config{}, ErrMissingAuth
	}

	return cfg, nil
}

func (c Config) hasTokenAuth() bool {
	return c.TokenID != "" && c.TokenSecret != ""
}

func (c Config) hasPasswordAuth() bool {
	return c.Username != "" && c.Password != ""
}

func normalizeBaseURL(raw string) (string, error) {
	if raw == "" {
		return "", ErrMissingURL
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", ErrInvalidURL
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", ErrInvalidURL
	}

	return strings.TrimRight(raw, "/"), nil
}

func parseTimeout(raw string) (time.Duration, error) {
	if raw == "" {
		return DefaultTimeout, nil
	}

	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidTimeout, raw)
	}
	return d, nil
}

func parseBoolEnv(name, raw string) (bool, error) {
	if raw == "" {
		return false, nil
	}

	val, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%w for %s: %w", ErrInvalidBool, name, err)
	}
	return val, nil
}

// ValidateNodeName verifies that name is a safe Proxmox VE node identifier.
func ValidateNodeName(name string) error {
	if name == "" || len(name) > maxNodeNameLength {
		return ErrInvalidNode
	}
	if strings.Contains(name, "..") {
		return ErrInvalidNode
	}
	if !isAlphaNum(name[0]) || !isAlphaNum(name[len(name)-1]) {
		return ErrInvalidNode
	}

	for i := range len(name) {
		ch := name[i]
		if !isAlphaNum(ch) && ch != '-' && ch != '.' {
			return ErrInvalidNode
		}
	}
	return nil
}

func isAlphaNum(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
}

// ValidateVMID verifies that vmid is a positive Proxmox guest identifier.
func ValidateVMID(vmid int) error {
	if vmid <= 0 {
		return ErrInvalidVMID
	}
	return nil
}
