# mTLS CGO Bridge Interface

**Part 6 of 15** | [← Go Data Structures](05_DATA_STRUCTURES_GO.md) | [Index](00_INDEX.md) | [Next: Frontend mTLS Implementation →](07_FRONTEND_MTLS.md)

---

## Overview

This document defines the CGO interface between Go control plane and C/eBPF data plane for mTLS configuration.

---

## CGO Function Declarations

### 1. Core CGO Functions (pkg/loxinet/dpebpf_linux.go)

**Location**: `pkg/loxinet/dpebpf_linux.go` (existing file, add to CGO preamble)

```go
/*
#cgo CFLAGS: -I../../loxilb-ebpf/common -I../../loxilb-ebpf/kernel
#include "dpdef.h"
#include "sockproxy.h"
#include <stdlib.h>

// Existing CGO functions...
// (llb_add_map_elem, llb_del_map_elem, etc.)

// ============================================================================
// mTLS CGO Function Declarations (NEW)
// ============================================================================

// proxy_set_mtls_frontend - Configure frontend mTLS for a service
// Returns: 0 on success, negative on error
extern int proxy_set_mtls_frontend(
    uint32_t service_id,            // Service identifier (from proxy_arg_t)
    uint8_t  client_cert_mode,      // 0=disabled, 1=optional, 2=required
    const char *client_ca_path,     // Path to client CA bundle
    uint8_t  require_client_cn,     // 0=no, 1=yes
    const char *client_cn_pattern   // CN pattern (NULL if not required)
);

// proxy_set_mtls_backend - Configure backend mTLS for a service
// Returns: 0 on success, negative on error
extern int proxy_set_mtls_backend(
    uint32_t service_id,            // Service identifier
    uint8_t  verify_cert,           // 0=no verify (SSL_VERIFY_NONE), 1=verify (SSL_VERIFY_PEER)
    const char *backend_ca_path,    // Path to backend CA bundle (NULL for system default)
    const char *client_cert_path,   // Path to loxilb's client cert (NULL if none)
    const char *client_key_path     // Path to loxilb's client key (NULL if none)
);

// proxy_get_mtls_stats - Get mTLS-specific statistics
// Returns: 0 on success, negative on error
extern int proxy_get_mtls_stats(
    uint64_t *frontend_verify_success,
    uint64_t *frontend_verify_failures,
    uint64_t *backend_verify_success,
    uint64_t *backend_verify_failures,
    uint64_t *rate_limited_connections
);

// proxy_clear_mtls_config - Clear mTLS config for a service
// Returns: 0 on success, negative on error
extern int proxy_clear_mtls_config(uint32_t service_id);

// proxy_update_sni_mtls - Update per-hostname mTLS config (SNI-aware)
// Returns: 0 on success, negative on error
extern int proxy_update_sni_mtls(
    const char *hostname,           // Hostname (SNI)
    uint8_t  client_cert_mode,      // 0=disabled, 1=optional, 2=required
    const char *client_ca_path,     // Path to client CA bundle
    uint8_t  require_client_cn,     // 0=no, 1=yes
    const char *client_cn_pattern   // CN pattern (NULL if not required)
);
*/
import "C"
```

---

### 2. C Function Implementations (loxilb-ebpf/common/sockproxy.c)

**Location**: `loxilb-ebpf/common/sockproxy.c` (add after existing proxy functions)

```c
// ============================================================================
// mTLS Configuration Functions (NEW)
// ============================================================================

/**
 * proxy_set_mtls_frontend - Configure frontend (client-facing) mTLS
 * @service_id: Service identifier (from proxy_arg_t.service_id)
 * @client_cert_mode: 0=disabled, 1=optional, 2=required
 * @client_ca_path: Path to client CA bundle (must exist on filesystem)
 * @require_client_cn: Whether to enforce CN pattern matching
 * @client_cn_pattern: CN pattern for validation (e.g., "*.corp.example.com")
 * 
 * Returns: 0 on success, negative error code on failure
 */
int proxy_set_mtls_frontend(uint32_t service_id, uint8_t client_cert_mode,
                             const char *client_ca_path, uint8_t require_client_cn,
                             const char *client_cn_pattern)
{
    struct proxy_arg key = {0};
    struct proxy_arg *arg = NULL;
    int ret;

    // Find existing proxy entry by service_id
    // (Iterate through LL_DP_SOCKPROXY_MAP to find matching service)
    ret = proxy_find_entry_by_service_id(service_id, &arg);
    if (ret < 0) {
        fprintf(stderr, "[mTLS] Service ID %u not found\n", service_id);
        return -ENOENT;
    }

    // Update mTLS frontend configuration
    arg->frontend_mtls_mode = client_cert_mode;
    arg->require_client_cn = require_client_cn;

    // Copy CA path (validate length)
    if (client_ca_path) {
        size_t path_len = strlen(client_ca_path);
        if (path_len >= sizeof(arg->client_ca_path)) {
            fprintf(stderr, "[mTLS] CA path too long: %zu bytes (max %zu)\n",
                    path_len, sizeof(arg->client_ca_path) - 1);
            return -ENAMETOOLONG;
        }
        strncpy(arg->client_ca_path, client_ca_path, sizeof(arg->client_ca_path) - 1);
        arg->client_ca_path[sizeof(arg->client_ca_path) - 1] = '\0';
    } else {
        arg->client_ca_path[0] = '\0';
    }

    // Copy CN pattern (validate length)
    if (client_cn_pattern && require_client_cn) {
        size_t pattern_len = strlen(client_cn_pattern);
        if (pattern_len >= sizeof(arg->client_cn_pattern)) {
            fprintf(stderr, "[mTLS] CN pattern too long: %zu bytes (max %zu)\n",
                    pattern_len, sizeof(arg->client_cn_pattern) - 1);
            return -ENAMETOOLONG;
        }
        strncpy(arg->client_cn_pattern, client_cn_pattern, sizeof(arg->client_cn_pattern) - 1);
        arg->client_cn_pattern[sizeof(arg->client_cn_pattern) - 1] = '\0';
    } else {
        arg->client_cn_pattern[0] = '\0';
    }

    // Update eBPF map with modified configuration
    ret = llb_add_map_elem(LL_DP_SOCKPROXY_MAP, &key, arg);
    if (ret != 0) {
        fprintf(stderr, "[mTLS] Failed to update proxy map\n");
        return -EIO;
    }

    // Reload SSL context if service is already running
    if (arg->have_ssl) {
        ret = proxy_reload_ssl_ctx(service_id);
        if (ret < 0) {
            fprintf(stderr, "[mTLS] Failed to reload SSL context\n");
            return ret;
        }
    }

    fprintf(stdout, "[mTLS] Frontend mTLS configured for service %u: mode=%u ca=%s\n",
            service_id, client_cert_mode, client_ca_path ? client_ca_path : "(none)");

    return 0;
}

/**
 * proxy_set_mtls_backend - Configure backend (upstream) mTLS
 * @service_id: Service identifier
 * @verify_cert: 0=no verification (SSL_VERIFY_NONE), 1=verify (SSL_VERIFY_PEER)
 * @backend_ca_path: Path to backend CA bundle (NULL uses system CA store)
 * @client_cert_path: Path to loxilb's client certificate (NULL if not needed)
 * @client_key_path: Path to loxilb's private key (NULL if not needed)
 * 
 * Returns: 0 on success, negative error code on failure
 */
int proxy_set_mtls_backend(uint32_t service_id, uint8_t verify_cert,
                            const char *backend_ca_path,
                            const char *client_cert_path,
                            const char *client_key_path)
{
    struct proxy_arg *arg = NULL;
    int ret;

    // Find existing proxy entry
    ret = proxy_find_entry_by_service_id(service_id, &arg);
    if (ret < 0) {
        fprintf(stderr, "[mTLS] Service ID %u not found\n", service_id);
        return -ENOENT;
    }

    // Validate cert/key consistency
    if ((client_cert_path != NULL) != (client_key_path != NULL)) {
        fprintf(stderr, "[mTLS] Backend client cert and key must be provided together\n");
        return -EINVAL;
    }

    // Update backend verification flag
    arg->backend_verify_cert = verify_cert;

    // Copy backend CA path
    if (backend_ca_path) {
        size_t path_len = strlen(backend_ca_path);
        if (path_len >= sizeof(arg->backend_ca_path)) {
            fprintf(stderr, "[mTLS] Backend CA path too long: %zu bytes\n", path_len);
            return -ENAMETOOLONG;
        }
        strncpy(arg->backend_ca_path, backend_ca_path, sizeof(arg->backend_ca_path) - 1);
        arg->backend_ca_path[sizeof(arg->backend_ca_path) - 1] = '\0';
    } else {
        arg->backend_ca_path[0] = '\0';
    }

    // Copy backend client certificate path
    if (client_cert_path) {
        size_t path_len = strlen(client_cert_path);
        if (path_len >= sizeof(arg->backend_client_cert_path)) {
            fprintf(stderr, "[mTLS] Backend client cert path too long: %zu bytes\n", path_len);
            return -ENAMETOOLONG;
        }
        strncpy(arg->backend_client_cert_path, client_cert_path, 
                sizeof(arg->backend_client_cert_path) - 1);
        arg->backend_client_cert_path[sizeof(arg->backend_client_cert_path) - 1] = '\0';
    } else {
        arg->backend_client_cert_path[0] = '\0';
    }

    // Copy backend client key path
    if (client_key_path) {
        size_t path_len = strlen(client_key_path);
        if (path_len >= sizeof(arg->backend_client_key_path)) {
            fprintf(stderr, "[mTLS] Backend client key path too long: %zu bytes\n", path_len);
            return -ENAMETOOLONG;
        }
        strncpy(arg->backend_client_key_path, client_key_path, 
                sizeof(arg->backend_client_key_path) - 1);
        arg->backend_client_key_path[sizeof(arg->backend_client_key_path) - 1] = '\0';
    } else {
        arg->backend_client_key_path[0] = '\0';
    }

    // Update eBPF map
    ret = llb_add_map_elem(LL_DP_SOCKPROXY_MAP, &arg->key, arg);
    if (ret != 0) {
        fprintf(stderr, "[mTLS] Failed to update proxy map\n");
        return -EIO;
    }

    // Reload SSL context if service is already running
    if (arg->have_epssl) {
        ret = proxy_reload_backend_ssl_ctx(service_id);
        if (ret < 0) {
            fprintf(stderr, "[mTLS] Failed to reload backend SSL context\n");
            return ret;
        }
    }

    fprintf(stdout, "[mTLS] Backend mTLS configured for service %u: verify=%u ca=%s\n",
            service_id, verify_cert, backend_ca_path ? backend_ca_path : "(system)");

    return 0;
}

/**
 * proxy_get_mtls_stats - Retrieve mTLS-specific statistics
 * @frontend_verify_success: Output - successful client cert verifications
 * @frontend_verify_failures: Output - failed client cert verifications
 * @backend_verify_success: Output - successful backend cert verifications
 * @backend_verify_failures: Output - failed backend cert verifications
 * @rate_limited_connections: Output - connections rejected by rate limiting
 * 
 * Returns: 0 on success, negative error code on failure
 */
int proxy_get_mtls_stats(uint64_t *frontend_verify_success,
                          uint64_t *frontend_verify_failures,
                          uint64_t *backend_verify_success,
                          uint64_t *backend_verify_failures,
                          uint64_t *rate_limited_connections)
{
    // Read global statistics structure
    if (!frontend_verify_success || !frontend_verify_failures ||
        !backend_verify_success || !backend_verify_failures ||
        !rate_limited_connections) {
        return -EINVAL;
    }

    // Access global stats (assuming single global instance)
    *frontend_verify_success = global_stats.mtls_client_verify_success;
    *frontend_verify_failures = global_stats.mtls_client_verify_failures;
    *backend_verify_success = global_stats.mtls_backend_verify_success;
    *backend_verify_failures = global_stats.mtls_backend_verify_failures;
    *rate_limited_connections = global_stats.mtls_rate_limited;

    return 0;
}

/**
 * proxy_clear_mtls_config - Clear mTLS configuration for a service
 * @service_id: Service identifier
 * 
 * Returns: 0 on success, negative error code on failure
 */
int proxy_clear_mtls_config(uint32_t service_id)
{
    struct proxy_arg *arg = NULL;
    int ret;

    // Find existing proxy entry
    ret = proxy_find_entry_by_service_id(service_id, &arg);
    if (ret < 0) {
        fprintf(stderr, "[mTLS] Service ID %u not found\n", service_id);
        return -ENOENT;
    }

    // Clear frontend mTLS config
    arg->frontend_mtls_mode = 0;
    arg->require_client_cn = 0;
    arg->client_ca_path[0] = '\0';
    arg->client_cn_pattern[0] = '\0';

    // Clear backend mTLS config
    arg->backend_verify_cert = 0;
    arg->backend_ca_path[0] = '\0';
    arg->backend_client_cert_path[0] = '\0';
    arg->backend_client_key_path[0] = '\0';

    // Update eBPF map
    ret = llb_add_map_elem(LL_DP_SOCKPROXY_MAP, &arg->key, arg);
    if (ret != 0) {
        fprintf(stderr, "[mTLS] Failed to clear mTLS config\n");
        return -EIO;
    }

    fprintf(stdout, "[mTLS] mTLS config cleared for service %u\n", service_id);
    return 0;
}

/**
 * proxy_update_sni_mtls - Update per-hostname mTLS configuration (SNI-aware)
 * @hostname: Hostname for SNI matching (e.g., "api.example.com")
 * @client_cert_mode: 0=disabled, 1=optional, 2=required
 * @client_ca_path: Path to client CA bundle
 * @require_client_cn: Whether to enforce CN pattern matching
 * @client_cn_pattern: CN pattern for validation
 * 
 * Returns: 0 on success, negative error code on failure
 */
int proxy_update_sni_mtls(const char *hostname, uint8_t client_cert_mode,
                           const char *client_ca_path, uint8_t require_client_cn,
                           const char *client_cn_pattern)
{
    struct ssl_cert_entry_mtls key = {0};
    struct ssl_cert_entry_mtls entry = {0};
    int ret;

    if (!hostname) {
        return -EINVAL;
    }

    // Validate hostname length
    size_t hostname_len = strlen(hostname);
    if (hostname_len >= sizeof(key.hostname)) {
        fprintf(stderr, "[mTLS] Hostname too long: %zu bytes (max %zu)\n",
                hostname_len, sizeof(key.hostname) - 1);
        return -ENAMETOOLONG;
    }

    // Set key (hostname)
    strncpy(key.hostname, hostname, sizeof(key.hostname) - 1);
    key.hostname[sizeof(key.hostname) - 1] = '\0';

    // Set mTLS configuration
    entry.client_cert_mode = client_cert_mode;
    entry.require_client_cn = require_client_cn;

    // Copy CA path
    if (client_ca_path) {
        strncpy(entry.client_ca_path, client_ca_path, sizeof(entry.client_ca_path) - 1);
        entry.client_ca_path[sizeof(entry.client_ca_path) - 1] = '\0';
    }

    // Copy CN pattern
    if (client_cn_pattern && require_client_cn) {
        strncpy(entry.client_cn_pattern, client_cn_pattern, sizeof(entry.client_cn_pattern) - 1);
        entry.client_cn_pattern[sizeof(entry.client_cn_pattern) - 1] = '\0';
    }

    // Update SNI mTLS map
    ret = llb_add_map_elem(LL_DP_SNI_MTLS_MAP, &key, &entry);
    if (ret != 0) {
        fprintf(stderr, "[mTLS] Failed to update SNI mTLS map for %s\n", hostname);
        return -EIO;
    }

    fprintf(stdout, "[mTLS] SNI mTLS config updated for %s: mode=%u\n",
            hostname, client_cert_mode);

    return 0;
}

// Helper function: Find proxy entry by service_id
static int proxy_find_entry_by_service_id(uint32_t service_id, struct proxy_arg **out_arg)
{
    // This requires iterating through LL_DP_SOCKPROXY_MAP
    // Implementation depends on how service_id is stored/indexed
    // For now, placeholder returning error
    
    // TODO: Implement proper lookup based on your indexing scheme
    // Option 1: Add service_id to proxy_key for direct lookup
    // Option 2: Iterate through all entries to find match
    
    return -ENOENT;
}
```

---

## Go Integration Functions

### 3. Go-Side CGO Wrapper (pkg/loxinet/dpebpf_mtls.go - NEW FILE)

**Location**: `pkg/loxinet/dpebpf_mtls.go` (NEW)

```go
/*
 * Copyright (c) 2026 NetLOX Inc
 * mTLS Data Plane Integration
 */

package loxinet

/*
#cgo CFLAGS: -I../../loxilb-ebpf/common -I../../loxilb-ebpf/kernel
#include "dpdef.h"
#include "sockproxy.h"
#include <stdlib.h>

extern int proxy_set_mtls_frontend(uint32_t, uint8_t, const char*, uint8_t, const char*);
extern int proxy_set_mtls_backend(uint32_t, uint8_t, const char*, const char*, const char*);
extern int proxy_get_mtls_stats(uint64_t*, uint64_t*, uint64_t*, uint64_t*, uint64_t*);
extern int proxy_clear_mtls_config(uint32_t);
extern int proxy_update_sni_mtls(const char*, uint8_t, const char*, uint8_t, const char*);
*/
import "C"
import (
	"fmt"
	"unsafe"
	
	cmn "github.com/loxilb-io/loxilb/common"
	tk "github.com/loxilb-io/loxilib"
)

// DpMTLSFrontendCfg - Configure frontend mTLS via data plane
func (e *DpEbpfH) DpMTLSFrontendCfg(serviceID uint32, cfg *cmn.MTLSFrontendConfig) error {
	if cfg == nil {
		// Clear configuration
		return e.DpMTLSClearCfg(serviceID)
	}

	// Convert Go config to C types
	mode, requireCN := cfg.ToC()

	// Prepare CA path
	var caPath *C.char
	if cfg.ClientCAPath != "" {
		caPath = C.CString(cfg.ClientCAPath)
		defer C.free(unsafe.Pointer(caPath))
	} else if cfg.ClientCACertData != "" {
		// Write inline cert data to temp file
		tempPath, err := cmn.WriteTempFile("client-ca", cfg.ClientCACertData)
		if err != nil {
			return fmt.Errorf("failed to write client CA data: %w", err)
		}
		caPath = C.CString(tempPath)
		defer C.free(unsafe.Pointer(caPath))
	}

	// Prepare CN pattern
	var cnPattern *C.char
	if cfg.ClientCNPattern != "" {
		cnPattern = C.CString(cfg.ClientCNPattern)
		defer C.free(unsafe.Pointer(cnPattern))
	}

	// Call C function
	ret := C.proxy_set_mtls_frontend(
		C.uint32_t(serviceID),
		C.uint8_t(mode),
		caPath,
		C.uint8_t(requireCN),
		cnPattern,
	)

	if ret != 0 {
		tk.LogIt(tk.LogError, "[DP] mTLS frontend config failed: %d\n", ret)
		return fmt.Errorf("data plane mTLS frontend configuration failed: %d", ret)
	}

	tk.LogIt(tk.LogInfo, "[DP] mTLS frontend configured for service %d\n", serviceID)
	return nil
}

// DpMTLSBackendCfg - Configure backend mTLS via data plane
func (e *DpEbpfH) DpMTLSBackendCfg(serviceID uint32, cfg *cmn.MTLSBackendConfig) error {
	if cfg == nil {
		// Clear configuration
		return e.DpMTLSClearCfg(serviceID)
	}

	// Convert Go config to C types
	verifyCert := cfg.ToC()

	// Prepare backend CA path
	var backendCAPath *C.char
	if cfg.BackendCAPath != "" {
		backendCAPath = C.CString(cfg.BackendCAPath)
		defer C.free(unsafe.Pointer(backendCAPath))
	}

	// Prepare client cert path
	var clientCertPath *C.char
	if cfg.ClientCertPath != "" {
		clientCertPath = C.CString(cfg.ClientCertPath)
		defer C.free(unsafe.Pointer(clientCertPath))
	} else if cfg.ClientCertData != "" {
		// Write inline cert data to temp file
		tempPath, err := cmn.WriteTempFile("backend-client-cert", cfg.ClientCertData)
		if err != nil {
			return fmt.Errorf("failed to write backend client cert data: %w", err)
		}
		clientCertPath = C.CString(tempPath)
		defer C.free(unsafe.Pointer(clientCertPath))
	}

	// Prepare client key path
	var clientKeyPath *C.char
	if cfg.ClientKeyPath != "" {
		clientKeyPath = C.CString(cfg.ClientKeyPath)
		defer C.free(unsafe.Pointer(clientKeyPath))
	} else if cfg.ClientKeyData != "" {
		// Write inline key data to temp file
		tempPath, err := cmn.WriteTempFile("backend-client-key", cfg.ClientKeyData)
		if err != nil {
			return fmt.Errorf("failed to write backend client key data: %w", err)
		}
		clientKeyPath = C.CString(tempPath)
		defer C.free(unsafe.Pointer(clientKeyPath))
	}

	// Call C function
	ret := C.proxy_set_mtls_backend(
		C.uint32_t(serviceID),
		C.uint8_t(verifyCert),
		backendCAPath,
		clientCertPath,
		clientKeyPath,
	)

	if ret != 0 {
		tk.LogIt(tk.LogError, "[DP] mTLS backend config failed: %d\n", ret)
		return fmt.Errorf("data plane mTLS backend configuration failed: %d", ret)
	}

	tk.LogIt(tk.LogInfo, "[DP] mTLS backend configured for service %d\n", serviceID)
	return nil
}

// DpMTLSGetStats - Get mTLS statistics from data plane
func (e *DpEbpfH) DpMTLSGetStats() (*MTLSStats, error) {
	var (
		frontendSuccess   C.uint64_t
		frontendFailures  C.uint64_t
		backendSuccess    C.uint64_t
		backendFailures   C.uint64_t
		rateLimited       C.uint64_t
	)

	ret := C.proxy_get_mtls_stats(
		&frontendSuccess,
		&frontendFailures,
		&backendSuccess,
		&backendFailures,
		&rateLimited,
	)

	if ret != 0 {
		return nil, fmt.Errorf("failed to get mTLS stats: %d", ret)
	}

	return &MTLSStats{
		FrontendVerifySuccess:   uint64(frontendSuccess),
		FrontendVerifyFailures:  uint64(frontendFailures),
		BackendVerifySuccess:    uint64(backendSuccess),
		BackendVerifyFailures:   uint64(backendFailures),
		RateLimitedConnections:  uint64(rateLimited),
	}, nil
}

// DpMTLSClearCfg - Clear mTLS configuration for a service
func (e *DpEbpfH) DpMTLSClearCfg(serviceID uint32) error {
	ret := C.proxy_clear_mtls_config(C.uint32_t(serviceID))
	if ret != 0 {
		return fmt.Errorf("failed to clear mTLS config: %d", ret)
	}
	tk.LogIt(tk.LogInfo, "[DP] mTLS config cleared for service %d\n", serviceID)
	return nil
}

// DpMTLSSNICfg - Configure per-hostname (SNI) mTLS
func (e *DpEbpfH) DpMTLSSNICfg(hostname string, cfg *cmn.MTLSFrontendConfig) error {
	if cfg == nil {
		// TODO: Implement SNI mTLS config deletion
		return nil
	}

	// Convert Go config to C types
	mode, requireCN := cfg.ToC()

	// Prepare parameters
	cHostname := C.CString(hostname)
	defer C.free(unsafe.Pointer(cHostname))

	var caPath *C.char
	if cfg.ClientCAPath != "" {
		caPath = C.CString(cfg.ClientCAPath)
		defer C.free(unsafe.Pointer(caPath))
	}

	var cnPattern *C.char
	if cfg.ClientCNPattern != "" {
		cnPattern = C.CString(cfg.ClientCNPattern)
		defer C.free(unsafe.Pointer(cnPattern))
	}

	// Call C function
	ret := C.proxy_update_sni_mtls(
		cHostname,
		C.uint8_t(mode),
		caPath,
		C.uint8_t(requireCN),
		cnPattern,
	)

	if ret != 0 {
		tk.LogIt(tk.LogError, "[DP] SNI mTLS config failed for %s: %d\n", hostname, ret)
		return fmt.Errorf("SNI mTLS configuration failed: %d", ret)
	}

	tk.LogIt(tk.LogInfo, "[DP] SNI mTLS configured for %s\n", hostname)
	return nil
}

// MTLSStats - mTLS statistics structure
type MTLSStats struct {
	FrontendVerifySuccess  uint64
	FrontendVerifyFailures uint64
	BackendVerifySuccess   uint64
	BackendVerifyFailures  uint64
	RateLimitedConnections uint64
}
```

---

## Integration with Existing Rule Processing

### 4. Rule Processing Update (pkg/loxinet/dpebpf_linux.go)

**Update existing `DpLBRuleMod` function**:

```go
// DpLBRuleMod - Modify a load-balancer rule in the data plane
func (e *DpEbpfH) DpLBRuleMod(rule *ruleEnt, lbArgs *LbArgs) error {
	// Existing rule processing... (unchanged)
	
	// ============================================================================
	// mTLS Configuration Processing (NEW)
	// ============================================================================
	
	// Configure frontend mTLS if specified
	if lbArgs.serv.MTLSFrontend != nil {
		if err := e.DpMTLSFrontendCfg(rule.ServiceID, lbArgs.serv.MTLSFrontend); err != nil {
			tk.LogIt(tk.LogError, "[DP] Failed to configure frontend mTLS: %v", err)
			return err
		}
	}
	
	// Configure backend mTLS if specified
	if lbArgs.serv.MTLSBackend != nil {
		if err := e.DpMTLSBackendCfg(rule.ServiceID, lbArgs.serv.MTLSBackend); err != nil {
			tk.LogIt(tk.LogError, "[DP] Failed to configure backend mTLS: %v", err)
			return err
		}
	}
	
	// Existing post-processing... (unchanged)
	
	return nil
}
```

---

**[← Go Data Structures](05_DATA_STRUCTURES_GO.md)** | **[Index](00_INDEX.md)** | **[Next: Frontend mTLS Implementation →](07_FRONTEND_MTLS.md)**
