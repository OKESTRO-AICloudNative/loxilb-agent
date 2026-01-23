# mTLS Data Structures - Go Layer

**Part 5 of 15** | [← C Data Structures](04_DATA_STRUCTURES_C.md) | [Index](00_INDEX.md) | [Next: CGO Bridge →](06_CGO_BRIDGE.md)

---

## Overview

This document defines the Go data structures and validation logic for mTLS configuration in the control plane.

---

## Core Configuration Types

### 1. MTLSFrontendConfig (common/common.go)

**Location**: `common/common.go` (add after `LbServiceArg` definition)

```go
// MTLSFrontendConfig - Client certificate verification configuration
type MTLSFrontendConfig struct {
	// Client certificate requirement level
	// "disabled" = No client cert verification (default)
	// "optional" = Accept connections with or without client cert
	// "required" = Reject connections without valid client cert
	ClientCertMode string `json:"client_cert_mode"`

	// Client CA certificate bundle (PEM format)
	// Path to CA bundle file on loxilb host
	// Example: "/opt/loxilb/cert/client_ca_bundle.crt"
	ClientCAPath string `json:"client_ca_path,omitempty"`

	// Alternative: Inline CA certificate data (base64-encoded PEM)
	// Use this for Kubernetes secrets or dynamic configuration
	// If both ClientCAPath and ClientCACertData are provided, path takes precedence
	ClientCACertData string `json:"client_ca_cert_data,omitempty"`

	// Optional: Require specific CN pattern in client certificate
	// Provides additional security by restricting accepted certificates
	RequireClientCN bool `json:"require_client_cn,omitempty"`

	// Required CN pattern (e.g., "*.corp.example.com", "client-*.internal")
	// Supports wildcard matching (*, ?)
	// Only used if RequireClientCN is true
	ClientCNPattern string `json:"client_cn_pattern,omitempty"`
}

// Validate validates MTLSFrontendConfig
func (m *MTLSFrontendConfig) Validate() error {
	if m == nil {
		return nil // nil config is valid (no mTLS)
	}

	// Validate client_cert_mode
	validModes := map[string]bool{
		"disabled": true,
		"optional": true,
		"required": true,
	}
	if m.ClientCertMode == "" {
		m.ClientCertMode = "disabled" // Default
	}
	if !validModes[m.ClientCertMode] {
		return fmt.Errorf("invalid client_cert_mode: %s (must be disabled/optional/required)", 
		                  m.ClientCertMode)
	}

	// If mode is not disabled, require CA path or data
	if m.ClientCertMode != "disabled" {
		if m.ClientCAPath == "" && m.ClientCACertData == "" {
			return fmt.Errorf("client_ca_path or client_ca_cert_data required when client_cert_mode is %s", 
			                  m.ClientCertMode)
		}

		// Validate CA path if provided
		if m.ClientCAPath != "" {
			if !fileExists(m.ClientCAPath) {
				return fmt.Errorf("client CA file not found: %s", m.ClientCAPath)
			}

			// Validate PEM format
			if err := validatePEMFile(m.ClientCAPath); err != nil {
				return fmt.Errorf("invalid client CA file: %w", err)
			}
		}

		// Validate CA data if provided
		if m.ClientCACertData != "" {
			if err := validatePEMData(m.ClientCACertData); err != nil {
				return fmt.Errorf("invalid client CA certificate data: %w", err)
			}
		}
	}

	// Validate CN pattern if required
	if m.RequireClientCN && m.ClientCNPattern == "" {
		return fmt.Errorf("client_cn_pattern required when require_client_cn is true")
	}

	// Validate CN pattern syntax (basic check)
	if m.ClientCNPattern != "" {
		if len(m.ClientCNPattern) > 255 {
			return fmt.Errorf("client_cn_pattern too long (max 255 characters)")
		}
		// Pattern should be a valid hostname pattern
		if !isValidHostnamePattern(m.ClientCNPattern) {
			return fmt.Errorf("invalid client_cn_pattern: %s", m.ClientCNPattern)
		}
	}

	return nil
}

// ToC converts MTLSFrontendConfig to C-compatible byte values
func (m *MTLSFrontendConfig) ToC() (mode uint8, requireCN uint8) {
	if m == nil {
		return 0, 0 // Disabled
	}

	// Map mode to C constant
	switch m.ClientCertMode {
	case "optional":
		mode = 1
	case "required":
		mode = 2
	default:
		mode = 0 // Disabled
	}

	// Require CN flag
	if m.RequireClientCN {
		requireCN = 1
	} else {
		requireCN = 0
	}

	return mode, requireCN
}
```

---

### 2. MTLSBackendConfig (common/common.go)

```go
// MTLSBackendConfig - Backend server certificate verification + client cert
type MTLSBackendConfig struct {
	// Enable backend server certificate verification
	// true = verify backend server cert (SSL_VERIFY_PEER)
	// false = skip verification (SSL_VERIFY_NONE, default for backward compatibility)
	VerifyServerCert bool `json:"verify_server_cert"`

	// Backend CA certificate bundle (PEM format)
	// Path to CA bundle file on loxilb host
	// Example: "/opt/loxilb/cert/backend_ca_bundle.crt"
	// If empty, uses system CA store (/etc/ssl/certs/)
	BackendCAPath string `json:"backend_ca_path,omitempty"`

	// Client certificate for backend mTLS (loxilb authenticates to backend)
	// Path to certificate file on loxilb host
	// Example: "/opt/loxilb/cert/loxilb_client.crt"
	// If empty, no client cert is sent to backend
	ClientCertPath string `json:"client_cert_path,omitempty"`

	// Client private key for backend mTLS
	// Path to private key file on loxilb host
	// Example: "/opt/loxilb/cert/loxilb_client.key"
	// Must be provided if ClientCertPath is set
	ClientKeyPath string `json:"client_key_path,omitempty"`

	// Alternative: Inline client certificate data (base64-encoded PEM)
	// Use this for Kubernetes secrets or dynamic configuration
	ClientCertData string `json:"client_cert_data,omitempty"`

	// Alternative: Inline client private key data (base64-encoded PEM)
	// Use this for Kubernetes secrets or dynamic configuration
	ClientKeyData string `json:"client_key_data,omitempty"`
}

// Validate validates MTLSBackendConfig
func (m *MTLSBackendConfig) Validate() error {
	if m == nil {
		return nil // nil config is valid (no backend mTLS)
	}

	// Check client cert/key consistency (path-based)
	hasCertPath := m.ClientCertPath != ""
	hasKeyPath := m.ClientKeyPath != ""
	if hasCertPath != hasKeyPath {
		return fmt.Errorf("both client_cert_path and client_key_path must be provided together")
	}

	// Check client cert/key consistency (data-based)
	hasCertData := m.ClientCertData != ""
	hasKeyData := m.ClientKeyData != ""
	if hasCertData != hasKeyData {
		return fmt.Errorf("both client_cert_data and client_key_data must be provided together")
	}

	// Can't mix path and data
	if (hasCertPath || hasKeyPath) && (hasCertData || hasKeyData) {
		return fmt.Errorf("cannot mix path-based and data-based client certificate configuration")
	}

	// Validate path-based config
	if hasCertPath {
		if !fileExists(m.ClientCertPath) {
			return fmt.Errorf("client certificate file not found: %s", m.ClientCertPath)
		}
		if !fileExists(m.ClientKeyPath) {
			return fmt.Errorf("client key file not found: %s", m.ClientKeyPath)
		}

		// Validate PEM format
		if err := validatePEMFile(m.ClientCertPath); err != nil {
			return fmt.Errorf("invalid client certificate file: %w", err)
		}
		if err := validatePEMKeyFile(m.ClientKeyPath); err != nil {
			return fmt.Errorf("invalid client key file: %w", err)
		}

		// Validate cert/key matching (load and compare)
		if err := validateCertKeyMatch(m.ClientCertPath, m.ClientKeyPath); err != nil {
			return fmt.Errorf("client certificate and key do not match: %w", err)
		}
	}

	// Validate data-based config
	if hasCertData {
		if err := validatePEMData(m.ClientCertData); err != nil {
			return fmt.Errorf("invalid client certificate data: %w", err)
		}
		if err := validatePEMKeyData(m.ClientKeyData); err != nil {
			return fmt.Errorf("invalid client key data: %w", err)
		}

		// Validate cert/key matching
		if err := validateCertKeyMatchData(m.ClientCertData, m.ClientKeyData); err != nil {
			return fmt.Errorf("client certificate and key do not match: %w", err)
		}
	}

	// Validate backend CA if verification is enabled
	if m.VerifyServerCert {
		if m.BackendCAPath != "" {
			// Validate CA path
			if !fileExists(m.BackendCAPath) {
				// Try system CA paths as fallback
				systemCAs := []string{
					"/etc/ssl/certs/ca-certificates.crt",  // Debian/Ubuntu
					"/etc/pki/tls/certs/ca-bundle.crt",    // CentOS/RHEL
					"/etc/ssl/ca-bundle.pem",              // OpenSUSE
				}
				found := false
				for _, sysCA := range systemCAs {
					if fileExists(sysCA) {
						tk.LogIt(tk.LogInfo, "[mTLS] Using system CA: %s", sysCA)
						m.BackendCAPath = sysCA
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("backend CA file not found: %s", m.BackendCAPath)
				}
			}

			// Validate PEM format
			if err := validatePEMFile(m.BackendCAPath); err != nil {
				return fmt.Errorf("invalid backend CA file: %w", err)
			}
		} else {
			// No explicit CA path, verify system CA store exists
			hasSystemCA := false
			systemCAs := []string{
				"/etc/ssl/certs/ca-certificates.crt",
				"/etc/pki/tls/certs/ca-bundle.crt",
				"/etc/ssl/ca-bundle.pem",
			}
			for _, sysCA := range systemCAs {
				if fileExists(sysCA) {
					hasSystemCA = true
					break
				}
			}
			if !hasSystemCA {
				return fmt.Errorf("backend certificate verification enabled but no CA store found (system or custom)")
			}
		}
	}

	return nil
}

// ToC converts MTLSBackendConfig to C-compatible byte values
func (m *MTLSBackendConfig) ToC() (verifyCert uint8) {
	if m == nil {
		return 0 // Disabled
	}

	if m.VerifyServerCert {
		verifyCert = 1
	} else {
		verifyCert = 0
	}

	return verifyCert
}
```

---

### 3. LbServiceArg Extension (common/common.go)

**Update existing `LbServiceArg` structure**:

```go
// LbServiceArg - Information related to load-balancer service
type LbServiceArg struct {
	// Existing fields (unchanged)
	ServIP          string   `json:"externalIP"`
	ServPort        uint16   `json:"port"`
	ServPortMax     uint16   `json:"portMax"`
	Proto           string   `json:"protocol"`
	BlockNum        uint32   `json:"block"`
	Sel             EpSelect `json:"sel"`
	Bgp             bool     `json:"bgp"`
	Monitor         bool     `json:"monitor"`
	Oper            LBOp     `json:"oper"`
	Security        LBSec    `json:"lbsec"`  // Existing: Plain/HTTPS/E2EHTTPS
	Mode            LBMode   `json:"mode"`
	InactiveTimeout uint32   `json:"inactiveTimeout"`
	Managed         bool     `json:"managed"`
	ProbeType       string   `json:"probetype"`
	ProbePort       uint16   `json:"probeport"`
	ProbeReq        string   `json:"probereq"`
	ProbeResp       string   `json:"proberesp"`
	ProbeTimeout    uint32   `json:"probeTimeout"`
	ProbeRetries    int      `json:"probeRetries"`
	Name            string   `json:"name"`
	PersistTimeout  uint32   `json:"persistTimeout"`
	Snat            bool     `json:"snat"`
	HostUrl         string   `json:"path"`
	PathPrefix      string   `json:"path_prefix,omitempty"`
	PathMatchMode   string   `json:"path_match_mode,omitempty"`
	ProxyProtocolV2 bool     `json:"proxyprotocolv2"`
	Egress          bool     `json:"egress"`
	LLMType         string   `json:"llm_type,omitempty"`
	TraceType       string   `json:"trace_type,omitempty"`
	BackendProtocol string   `json:"backend_protocol,omitempty"`
	SessionHeaderName string `json:"session_header_name,omitempty"`
	
	// CHWBL configuration (existing)
	CHWBLPrefixHashLevel int  `json:"chwbl_prefix_hash_level,omitempty"`
	CHWBLPrefixHashFlags int  `json:"chwbl_prefix_hash_flags,omitempty"`
	CHWBLMeanLoadFactor  int  `json:"chwbl_mean_load_factor,omitempty"`
	CHWBLReplication     int  `json:"chwbl_replication,omitempty"`
	CHWBLEnableCacheSalt bool `json:"chwbl_enable_cache_salt,omitempty"`
	
	// ============================================================================
	// mTLS Configuration (NEW)
	// ============================================================================
	
	// Frontend mTLS configuration (client certificate verification)
	// Optional: If nil, no frontend mTLS (backward compatible)
	MTLSFrontend *MTLSFrontendConfig `json:"mtls_frontend,omitempty"`
	
	// Backend mTLS configuration (backend cert verification + client cert)
	// Optional: If nil, no backend mTLS (backward compatible)
	MTLSBackend *MTLSBackendConfig `json:"mtls_backend,omitempty"`
}
```

---

## Validation Helper Functions

### 4. PEM Validation Utilities

**Location**: `common/mtls_utils.go` (NEW FILE)

```go
/*
 * Copyright (c) 2026 NetLOX Inc
 * mTLS Utility Functions
 */

package common

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// fileExists checks if a file exists and is readable
func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

// validatePEMFile validates that a file contains valid PEM-encoded certificate(s)
func validatePEMFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read file: %w", err)
	}
	
	return validatePEMData(string(data))
}

// validatePEMData validates PEM-encoded certificate data
func validatePEMData(data string) error {
	if data == "" {
		return fmt.Errorf("empty PEM data")
	}
	
	// Try to decode at least one PEM block
	block, rest := pem.Decode([]byte(data))
	if block == nil {
		return fmt.Errorf("no valid PEM block found")
	}
	
	// Verify it's a certificate
	if block.Type != "CERTIFICATE" {
		return fmt.Errorf("expected CERTIFICATE block, got %s", block.Type)
	}
	
	// Parse the certificate
	_, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("failed to parse certificate: %w", err)
	}
	
	// If there are more blocks, validate them recursively
	if len(rest) > 0 {
		return validatePEMData(string(rest))
	}
	
	return nil
}

// validatePEMKeyFile validates that a file contains a valid PEM-encoded private key
func validatePEMKeyFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read key file: %w", err)
	}
	
	return validatePEMKeyData(string(data))
}

// validatePEMKeyData validates PEM-encoded private key data
func validatePEMKeyData(data string) error {
	if data == "" {
		return fmt.Errorf("empty key data")
	}
	
	// Try to decode PEM block
	block, _ := pem.Decode([]byte(data))
	if block == nil {
		return fmt.Errorf("no valid PEM block found in key data")
	}
	
	// Verify it's a private key (various types)
	validKeyTypes := []string{
		"RSA PRIVATE KEY",
		"EC PRIVATE KEY",
		"PRIVATE KEY",
		"ENCRYPTED PRIVATE KEY",
	}
	
	isValidType := false
	for _, keyType := range validKeyTypes {
		if block.Type == keyType {
			isValidType = true
			break
		}
	}
	
	if !isValidType {
		return fmt.Errorf("invalid key type: %s (expected RSA/EC/PRIVATE KEY)", block.Type)
	}
	
	// Note: We don't parse the key here because it might be encrypted
	// The actual parsing will happen in C layer with password prompt if needed
	
	return nil
}

// validateCertKeyMatch validates that a certificate and private key match
func validateCertKeyMatch(certPath, keyPath string) error {
	// Load certificate and key using Go's tls package
	_, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return fmt.Errorf("certificate and key do not match: %w", err)
	}
	return nil
}

// validateCertKeyMatchData validates that certificate and key data match
func validateCertKeyMatchData(certData, keyData string) error {
	// Create temporary files for validation
	certFile, err := os.CreateTemp("", "cert-*.pem")
	if err != nil {
		return fmt.Errorf("failed to create temp cert file: %w", err)
	}
	defer os.Remove(certFile.Name())
	defer certFile.Close()
	
	keyFile, err := os.CreateTemp("", "key-*.pem")
	if err != nil {
		return fmt.Errorf("failed to create temp key file: %w", err)
	}
	defer os.Remove(keyFile.Name())
	defer keyFile.Close()
	
	// Write data to temp files
	if _, err := certFile.WriteString(certData); err != nil {
		return fmt.Errorf("failed to write cert data: %w", err)
	}
	if _, err := keyFile.WriteString(keyData); err != nil {
		return fmt.Errorf("failed to write key data: %w", err)
	}
	
	// Validate using file-based function
	return validateCertKeyMatch(certFile.Name(), keyFile.Name())
}

// isValidHostnamePattern validates a hostname pattern (supports wildcards)
func isValidHostnamePattern(pattern string) bool {
	if pattern == "" {
		return false
	}
	
	// Pattern should not start/end with dot
	if strings.HasPrefix(pattern, ".") || strings.HasSuffix(pattern, ".") {
		return false
	}
	
	// Pattern should not have consecutive dots
	if strings.Contains(pattern, "..") {
		return false
	}
	
	// Basic length check
	if len(pattern) > 255 {
		return false
	}
	
	// Allow alphanumeric, dots, hyphens, and wildcards
	for _, ch := range pattern {
		if !((ch >= 'a' && ch <= 'z') ||
		     (ch >= 'A' && ch <= 'Z') ||
		     (ch >= '0' && ch <= '9') ||
		     ch == '.' || ch == '-' || ch == '*' || ch == '?') {
			return false
		}
	}
	
	return true
}

// WriteTempFile writes data to a temporary file for C layer consumption
// Used for inline certificate data (e.g., Kubernetes secrets)
func WriteTempFile(prefix, data string) (string, error) {
	tempFile, err := os.CreateTemp("/tmp/loxilb-mtls", prefix+"-*.pem")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	
	if _, err := tempFile.WriteString(data); err != nil {
		os.Remove(tempFile.Name())
		return "", fmt.Errorf("failed to write temp file: %w", err)
	}
	
	if err := tempFile.Close(); err != nil {
		os.Remove(tempFile.Name())
		return "", fmt.Errorf("failed to close temp file: %w", err)
	}
	
	// Set restrictive permissions
	if err := os.Chmod(tempFile.Name(), 0600); err != nil {
		os.Remove(tempFile.Name())
		return "", fmt.Errorf("failed to set file permissions: %w", err)
	}
	
	return tempFile.Name(), nil
}
```

---

## Integration with Existing Code

### 5. Service Validation Enhancement

**Location**: `pkg/loxinet/rules.go` (AddLbRule function)

```go
// AddLbRule - Add a service LB rule with mTLS support
func (R *RuleH) AddLbRule(serv cmn.LbServiceArg, servSecIPs []cmn.LbSecIPArg, 
                          allowedSources []cmn.LbAllowedSrcIPArg, 
                          servEndPoints []cmn.LbEndPointArg) (int, error) {
	
	// Existing validation... (unchanged)
	
	// ============================================================================
	// mTLS Configuration Validation (NEW)
	// ============================================================================
	
	// Validate mTLS frontend configuration
	if serv.MTLSFrontend != nil {
		if err := serv.MTLSFrontend.Validate(); err != nil {
			tk.LogIt(tk.LogError, "[mTLS] Frontend configuration validation failed: %v", err)
			return RuleArgsErr, fmt.Errorf("mtls_frontend validation failed: %w", err)
		}
		
		// mTLS frontend only valid with HTTPS or E2EHTTPS mode
		if serv.Security != cmn.LBServHTTPS && serv.Security != cmn.LBServE2EHTTPS {
			tk.LogIt(tk.LogError, "[mTLS] Frontend mTLS requires security mode https or e2ehttps")
			return RuleArgsErr, errors.New("mtls_frontend requires lbsec=https or e2ehttps")
		}
		
		// mTLS only valid with FullProxy mode
		if serv.Mode != cmn.LBModeFullProxy {
			tk.LogIt(tk.LogError, "[mTLS] Frontend mTLS requires mode=fullproxy")
			return RuleArgsErr, errors.New("mtls_frontend requires mode=fullproxy")
		}
		
		tk.LogIt(tk.LogInfo, "[mTLS] Frontend mTLS enabled: mode=%s ca=%s", 
		         serv.MTLSFrontend.ClientCertMode, serv.MTLSFrontend.ClientCAPath)
	}
	
	// Validate mTLS backend configuration
	if serv.MTLSBackend != nil {
		if err := serv.MTLSBackend.Validate(); err != nil {
			tk.LogIt(tk.LogError, "[mTLS] Backend configuration validation failed: %v", err)
			return RuleArgsErr, fmt.Errorf("mtls_backend validation failed: %w", err)
		}
		
		// Backend mTLS only valid with E2EHTTPS mode
		if serv.Security != cmn.LBServE2EHTTPS {
			tk.LogIt(tk.LogError, "[mTLS] Backend mTLS requires security mode e2ehttps")
			return RuleArgsErr, errors.New("mtls_backend requires lbsec=e2ehttps")
		}
		
		// Backend mTLS only valid with FullProxy mode
		if serv.Mode != cmn.LBModeFullProxy {
			tk.LogIt(tk.LogError, "[mTLS] Backend mTLS requires mode=fullproxy")
			return RuleArgsErr, errors.New("mtls_backend requires mode=fullproxy")
		}
		
		tk.LogIt(tk.LogInfo, "[mTLS] Backend mTLS enabled: verify=%v ca=%s", 
		         serv.MTLSBackend.VerifyServerCert, serv.MTLSBackend.BackendCAPath)
	}
	
	// Existing rule creation logic... (unchanged)
	
	return 0, nil
}
```

---

## Kubernetes Secret Integration

### 6. Secret Loading Helper

**Location**: `pkg/loxinet/mtls_k8s.go` (NEW FILE)

```go
/*
 * Copyright (c) 2026 NetLOX Inc
 * mTLS Kubernetes Integration
 */

package loxinet

import (
	"context"
	"fmt"
	
	cmn "github.com/loxilb-io/loxilb/common"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// LoadMTLSConfigFromK8sSecrets loads mTLS configuration from Kubernetes secrets
func LoadMTLSConfigFromK8sSecrets(clientset *kubernetes.Clientset, namespace, serviceName string) (*cmn.MTLSFrontendConfig, *cmn.MTLSBackendConfig, error) {
	
	// Load frontend mTLS config from secret annotation
	frontendConfig, err := loadFrontendMTLSSecret(clientset, namespace, serviceName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load frontend mTLS config: %w", err)
	}
	
	// Load backend mTLS config from secret annotation
	backendConfig, err := loadBackendMTLSSecret(clientset, namespace, serviceName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load backend mTLS config: %w", err)
	}
	
	return frontendConfig, backendConfig, nil
}

// loadFrontendMTLSSecret loads frontend mTLS config from K8s secret
func loadFrontendMTLSSecret(clientset *kubernetes.Clientset, namespace, serviceName string) (*cmn.MTLSFrontendConfig, error) {
	// Get service to find secret name from annotations
	svc, err := clientset.CoreV1().Services(namespace).Get(context.TODO(), serviceName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	
	// Check for mTLS frontend annotation
	secretName, ok := svc.Annotations["loxilb.io/mtls-client-ca-secret"]
	if !ok {
		return nil, nil // No frontend mTLS
	}
	
	// Load secret
	secret, err := clientset.CoreV1().Secrets(namespace).Get(context.TODO(), secretName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to load secret %s: %w", secretName, err)
	}
	
	// Extract CA certificate data
	caCertData, ok := secret.Data["ca-bundle.crt"]
	if !ok {
		return nil, fmt.Errorf("secret %s missing ca-bundle.crt key", secretName)
	}
	
	// Get mode from annotation (default: required)
	mode := svc.Annotations["loxilb.io/mtls-frontend-mode"]
	if mode == "" {
		mode = "required"
	}
	
	config := &cmn.MTLSFrontendConfig{
		ClientCertMode:  mode,
		ClientCACertData: string(caCertData),
	}
	
	return config, nil
}

// loadBackendMTLSSecret loads backend mTLS config from K8s secret
func loadBackendMTLSSecret(clientset *kubernetes.Clientset, namespace, serviceName string) (*cmn.MTLSBackendConfig, error) {
	// Similar implementation for backend mTLS
	// ... (omitted for brevity, follows same pattern)
	return nil, nil
}
```

---

**[← C Data Structures](04_DATA_STRUCTURES_C.md)** | **[Index](00_INDEX.md)** | **[Next: CGO Bridge →](06_CGO_BRIDGE.md)**
