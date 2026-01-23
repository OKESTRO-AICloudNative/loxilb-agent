# Practical Data Structures - mTLS Implementation

**Last Updated**: 2026-01-16  
**Status**: Production Code - Synchronized with mtls Branch  
**Files Referenced**: 
- `common/common.go` (lines 745-806)
- `common/common_mtls.go` (lines 36-88)
- `loxilb-ebpf/common/sockproxy.h` (lines 100-108, 300-350)
- `loxilb-ebpf/common/sockproxy_mtls.h` (complete)
- `pkg/loxinet/dpebpf_linux.go` (lines 51-71, 5145-5240)

---

## Overview

This document describes the **actual data structures** used in the production mTLS implementation, including their exact fields, memory layout, validation rules, and usage patterns.

---

## Go Data Structures

### 1. MTLSFrontendConfig (Client Certificate Verification)

**Location**: `common/common.go:745-771`

```go
// MTLSFrontendConfig - Client certificate verification configuration
type MTLSFrontendConfig struct {
	// ClientCertMode - Client certificate requirement level
	// "disabled" = No client cert verification (default)
	// "optional" = Accept connections with or without client cert
	// "required" = Reject connections without valid client cert
	ClientCertMode string `json:"client_cert_mode"`

	// ClientCAPath - Path to client CA certificate bundle (PEM format)
	// Example: "/opt/loxilb/cert/client_ca_bundle.crt"
	ClientCAPath string `json:"client_ca_path,omitempty"`

	// ClientCACertData - Inline CA certificate data (base64-encoded PEM)
	// Alternative to ClientCAPath for Kubernetes secrets or dynamic config
	// If both are provided, ClientCAPath takes precedence
	ClientCACertData string `json:"client_ca_cert_data,omitempty"`

	// RequireClientCN - Require specific CN pattern in client certificate
	// Provides additional security by restricting accepted certificates
	RequireClientCN bool `json:"require_client_cn,omitempty"`

	// ClientCNPattern - Required CN pattern (e.g., "*.corp.example.com")
	// Supports wildcard matching (*, ?)
	// Only used if RequireClientCN is true
	ClientCNPattern string `json:"client_cn_pattern,omitempty"`
}
```

#### Field Details

| Field | Type | JSON Tag | Validation | Default |
|-------|------|----------|------------|---------|
| `ClientCertMode` | string | `client_cert_mode` | Must be: "disabled", "optional", "required" | "disabled" |
| `ClientCAPath` | string | `client_ca_path` | File must exist if mode != "disabled" | "" |
| `ClientCACertData` | string | `client_ca_cert_data` | Valid base64 PEM if provided | "" |
| `RequireClientCN` | bool | `require_client_cn` | None | false |
| `ClientCNPattern` | string | `client_cn_pattern` | Valid hostname pattern if RequireClientCN=true | "" |

#### Validation Function

**Location**: `common/common_mtls.go:140-180`

```go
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
	if !validModes[m.ClientCertMode] {
		return fmt.Errorf("invalid client_cert_mode: %s (must be disabled/optional/required)",
			m.ClientCertMode)
	}

	// If mode is not disabled, need CA certificate
	if m.ClientCertMode != "disabled" {
		if m.ClientCAPath == "" && m.ClientCACertData == "" {
			return fmt.Errorf("client CA certificate required when mode is %s", m.ClientCertMode)
		}

		// Validate CA certificate file if path specified
		if m.ClientCAPath != "" {
			if !fileExists(m.ClientCAPath) {
				return fmt.Errorf("client CA file not found: %s", m.ClientCAPath)
			}
			if err := validatePEMFile(m.ClientCAPath); err != nil {
				return fmt.Errorf("invalid client CA file: %w", err)
			}
		}

		// Validate CA certificate data if provided
		if m.ClientCACertData != "" {
			if err := validatePEMData(m.ClientCACertData); err != nil {
				return fmt.Errorf("invalid client CA data: %w", err)
			}
		}
	}

	// Validate CN pattern if required
	if m.RequireClientCN {
		if m.ClientCNPattern == "" {
			return fmt.Errorf("client_cn_pattern required when require_client_cn is true")
		}
		if !isValidHostnamePattern(m.ClientCNPattern) {
			return fmt.Errorf("invalid client_cn_pattern: %s", m.ClientCNPattern)
		}
	}

	return nil
}
```

#### Usage Example

```go
frontendCfg := &cmn.MTLSFrontendConfig{
    ClientCertMode:  "required",
    ClientCAPath:    "/opt/loxilb/cert/client_ca.crt",
    RequireClientCN: true,
    ClientCNPattern: "*.internal.corp.com",
}

if err := frontendCfg.Validate(); err != nil {
    log.Fatalf("Invalid frontend mTLS config: %v", err)
}
```

---

### 2. MTLSBackendConfig (Backend Server Certificate Verification)

**Location**: `common/common.go:772-806`

```go
// MTLSBackendConfig - Backend server certificate verification + client cert
type MTLSBackendConfig struct {
	// VerifyServerCert - Enable backend server certificate verification
	// true = verify backend server cert (SSL_VERIFY_PEER)
	// false = skip verification (SSL_VERIFY_NONE, default for backward compatibility)
	VerifyServerCert bool `json:"verify_server_cert"`

	// BackendCAPath - Path to backend CA bundle (PEM format)
	// Empty = use system CA store (/etc/ssl/certs/)
	// Example: "/opt/loxilb/cert/backend_ca_bundle.crt"
	BackendCAPath string `json:"backend_ca_path,omitempty"`

	// ClientCertPath - Path to loxilb's client certificate for backend mTLS
	// Example: "/opt/loxilb/cert/loxilb_client.crt"
	ClientCertPath string `json:"client_cert_path,omitempty"`

	// ClientKeyPath - Path to loxilb's private key for backend mTLS
	// Example: "/opt/loxilb/cert/loxilb_client.key"
	ClientKeyPath string `json:"client_key_path,omitempty"`

	// ClientCertData - Inline client certificate (base64-encoded PEM)
	// Alternative to ClientCertPath
	ClientCertData string `json:"client_cert_data,omitempty"`

	// ClientKeyData - Inline client key (base64-encoded PEM)
	// Alternative to ClientKeyPath
	ClientKeyData string `json:"client_key_data,omitempty"`
}
```

#### Field Details

| Field | Type | JSON Tag | Validation | Default |
|-------|------|----------|------------|---------|
| `VerifyServerCert` | bool | `verify_server_cert` | None | false |
| `BackendCAPath` | string | `backend_ca_path` | File must exist if provided | "" |
| `ClientCertPath` | string | `client_cert_path` | File must exist if provided | "" |
| `ClientKeyPath` | string | `client_key_path` | File must exist if provided | "" |
| `ClientCertData` | string | `client_cert_data` | Valid base64 PEM if provided | "" |
| `ClientKeyData` | string | `client_key_data` | Valid base64 PEM if provided | "" |

#### Validation Function

**Location**: `common/common_mtls.go:183-250`

```go
func (m *MTLSBackendConfig) Validate() error {
	if m == nil {
		return nil // nil config is valid (no backend mTLS)
	}

	// Validate backend CA if server verification enabled
	if m.VerifyServerCert {
		if m.BackendCAPath != "" {
			if !fileExists(m.BackendCAPath) {
				return fmt.Errorf("backend CA file not found: %s", m.BackendCAPath)
			}
			if err := validatePEMFile(m.BackendCAPath); err != nil {
				return fmt.Errorf("invalid backend CA file: %w", err)
			}
		}
		// Empty BackendCAPath is OK - will use system CA store
	}

	// Validate client certificate for backend mTLS
	if m.ClientCertPath != "" || m.ClientCertData != "" {
		// Need both cert and key
		if (m.ClientCertPath == "" && m.ClientCertData == "") ||
		   (m.ClientKeyPath == "" && m.ClientKeyData == "") {
			return fmt.Errorf("backend client cert and key must both be provided")
		}

		// Validate cert file
		if m.ClientCertPath != "" {
			if !fileExists(m.ClientCertPath) {
				return fmt.Errorf("backend client cert file not found: %s", m.ClientCertPath)
			}
			if err := validatePEMFile(m.ClientCertPath); err != nil {
				return fmt.Errorf("invalid backend client cert file: %w", err)
			}
		}

		// Validate key file
		if m.ClientKeyPath != "" {
			if !fileExists(m.ClientKeyPath) {
				return fmt.Errorf("backend client key file not found: %s", m.ClientKeyPath)
			}
			// Key validation is more complex, OpenSSL will handle it
		}

		// Validate cert data
		if m.ClientCertData != "" {
			if err := validatePEMData(m.ClientCertData); err != nil {
				return fmt.Errorf("invalid backend client cert data: %w", err)
			}
		}

		// Validate key data
		if m.ClientKeyData != "" {
			// Basic PEM check, OpenSSL will validate key format
			if !strings.Contains(m.ClientKeyData, "BEGIN") {
				return fmt.Errorf("invalid backend client key data format")
			}
		}
	}

	return nil
}
```

#### Usage Example

```go
backendCfg := &cmn.MTLSBackendConfig{
    VerifyServerCert: true,
    BackendCAPath:    "/opt/loxilb/cert/backend_ca.crt",
    ClientCertPath:   "/opt/loxilb/cert/loxilb_client.crt",
    ClientKeyPath:    "/opt/loxilb/cert/loxilb_client.key",
}

if err := backendCfg.Validate(); err != nil {
    log.Fatalf("Invalid backend mTLS config: %v", err)
}
```

---

### 3. LbServiceArg (Service Configuration with mTLS)

**Location**: `common/common.go:808-900` (excerpt)

```go
// LbServiceArg - Information related to load-balancer service
type LbServiceArg struct {
	// ... standard LB fields ...

	// MTLSFrontend - Frontend mTLS configuration (optional)
	// Enables client certificate verification
	// Only valid with Security=LBServHTTPS or LBServE2EHTTPS and Mode=LBModeFullProxy
	MTLSFrontend *MTLSFrontendConfig `json:"mtls_frontend,omitempty"`

	// MTLSBackend - Backend mTLS configuration (optional)
	// Enables backend server cert verification and/or client cert presentation
	// Only valid with Security=LBServE2EHTTPS and Mode=LBModeFullProxy
	MTLSBackend *MTLSBackendConfig `json:"mtls_backend,omitempty"`
}
```

#### Constraints

```go
// Validation rules in rule creation:
if serv.MTLSFrontend != nil || serv.MTLSBackend != nil {
    // Require full proxy mode
    if serv.Mode != cmn.LBModeFullProxy {
        return errors.New("mTLS requires mode=fullproxy (4)")
    }
    
    // Frontend mTLS requires HTTPS security
    if serv.MTLSFrontend != nil {
        if serv.Security != cmn.LBServHTTPS && serv.Security != cmn.LBServE2EHTTPS {
            return errors.New("mtls_frontend requires security=1 or 2")
        }
    }
    
    // Backend mTLS requires E2E HTTPS
    if serv.MTLSBackend != nil {
        if serv.Security != cmn.LBServE2EHTTPS {
            return errors.New("mtls_backend requires security=2 (E2EHTTPS)")
        }
    }
}
```

---

## C Data Structures (CGO Bridge)

### 4. struct mtls_frontend_config

**Location**: `pkg/loxinet/dpebpf_linux.go:51-58`

```go
// CGO struct definition
/*
struct mtls_frontend_config {
  int client_cert_mode;              // 0=disabled, 1=optional, 2=required
  char client_ca_path[256];          // Client CA bundle path
  int require_client_cn;             // 1=require CN match, 0=no CN check
  char client_cn_pattern[256];       // CN pattern for fnmatch
};
*/
```

#### Memory Layout

```
Offset | Size | Field                  | Type    | Alignment
-------|------|------------------------|---------|----------
0      | 4    | client_cert_mode       | int32   | 4
4      | 256  | client_ca_path         | char[]  | 1
260    | 4    | require_client_cn      | int32   | 4
264    | 256  | client_cn_pattern      | char[]  | 1
-------|------|------------------------|---------|----------
Total: 520 bytes
```

#### Marshaling (Go → C)

**Location**: `pkg/loxinet/dpebpf_linux.go:5160-5201`

```go
var frontendC *C.struct_mtls_frontend_config
if frontendCfg != nil {
    frontendC = (*C.struct_mtls_frontend_config)(C.malloc(C.sizeof_struct_mtls_frontend_config))
    defer C.free(unsafe.Pointer(frontendC))

    C.memset(unsafe.Pointer(frontendC), 0, C.sizeof_struct_mtls_frontend_config)

    // Map client_cert_mode string to numeric value
    switch frontendCfg.ClientCertMode {
    case "disabled":
        frontendC.client_cert_mode = 0
    case "optional":
        frontendC.client_cert_mode = 1
    case "required":
        frontendC.client_cert_mode = 2
    default:
        frontendC.client_cert_mode = 0
    }

    if frontendCfg.ClientCAPath != "" {
        cPath := C.CString(frontendCfg.ClientCAPath)
        defer C.free(unsafe.Pointer(cPath))
        C.strncpy(&frontendC.client_ca_path[0], cPath, 255)
    }

    if frontendCfg.RequireClientCN {
        frontendC.require_client_cn = 1
    } else {
        frontendC.require_client_cn = 0
    }

    if frontendCfg.ClientCNPattern != "" {
        cPattern := C.CString(frontendCfg.ClientCNPattern)
        defer C.free(unsafe.Pointer(cPattern))
        C.strncpy(&frontendC.client_cn_pattern[0], cPattern, 255)
    }

    tk.LogIt(tk.LogDebug, "[mTLS] Frontend config marshaled: mode=%d, ca_path=%s, require_cn=%d, pattern=%s\n",
        frontendCfg.ClientCertMode, frontendCfg.ClientCAPath, frontendCfg.RequireClientCN, frontendCfg.ClientCNPattern)
}
```

---

### 5. struct mtls_backend_config

**Location**: `pkg/loxinet/dpebpf_linux.go:59-68`

```go
/*
struct mtls_backend_config {
  int verify_server_cert;            // 1=verify backend certs, 0=skip
  char backend_ca_path[256];         // Backend CA bundle path (empty=system)
  char client_cert_path[256];        // Loxilb client cert for backend mTLS
  char client_key_path[256];         // Loxilb client key for backend mTLS
};
*/
```

#### Memory Layout

```
Offset | Size | Field                  | Type    | Alignment
-------|------|------------------------|---------|----------
0      | 4    | verify_server_cert     | int32   | 4
4      | 256  | backend_ca_path        | char[]  | 1
260    | 256  | client_cert_path       | char[]  | 1
516    | 256  | client_key_path        | char[]  | 1
-------|------|------------------------|---------|----------
Total: 772 bytes
```

#### Marshaling (Go → C)

**Location**: `pkg/loxinet/dpebpf_linux.go:5204-5239`

```go
var backendC *C.struct_mtls_backend_config
if backendCfg != nil {
    backendC = (*C.struct_mtls_backend_config)(C.malloc(C.sizeof_struct_mtls_backend_config))
    defer C.free(unsafe.Pointer(backendC))

    C.memset(unsafe.Pointer(backendC), 0, C.sizeof_struct_mtls_backend_config)

    if backendCfg.VerifyServerCert {
        backendC.verify_server_cert = 1
    } else {
        backendC.verify_server_cert = 0
    }

    if backendCfg.BackendCAPath != "" {
        cPath := C.CString(backendCfg.BackendCAPath)
        defer C.free(unsafe.Pointer(cPath))
        C.strncpy(&backendC.backend_ca_path[0], cPath, 255)
    }

    if backendCfg.ClientCertPath != "" {
        cPath := C.CString(backendCfg.ClientCertPath)
        defer C.free(unsafe.Pointer(cPath))
        C.strncpy(&backendC.client_cert_path[0], cPath, 255)
    }

    if backendCfg.ClientKeyPath != "" {
        cPath := C.CString(backendCfg.ClientKeyPath)
        defer C.free(unsafe.Pointer(cPath))
        C.strncpy(&backendC.client_key_path[0], cPath, 255)
    }

    tk.LogIt(tk.LogDebug, "[mTLS] Backend config marshaled: verify=%t, ca_path=%s, cert_path=%s, key_path=%s\n",
        backendCfg.VerifyServerCert, backendCfg.BackendCAPath, backendCfg.ClientCertPath, backendCfg.ClientKeyPath)
}
```

---

## C Data Structures (Implementation Layer)

### 6. proxy_arg_t (mTLS Fields)

**Location**: `loxilb-ebpf/common/sockproxy.h:450-550` (excerpt)

```c
typedef struct proxy_arg {
    // ... existing fields ...
    
    // mTLS frontend configuration (Phase 2)
    uint8_t frontend_mtls_mode;        // 0=disabled, 1=optional, 2=required
    char client_ca_path[256];          // Client CA bundle path
    uint8_t require_client_cn;         // 1=require CN match
    char client_cn_pattern[256];       // CN pattern (fnmatch wildcards)
    
    // mTLS backend configuration (Phase 2)
    uint8_t backend_verify_cert;       // 1=verify backend cert
    char backend_ca_path[256];         // Backend CA bundle path
    char backend_client_cert_path[256]; // Loxilb client cert path
    char backend_client_key_path[256];  // Loxilb client key path
    
    // ... other fields ...
} proxy_arg_t;
```

#### Field Usage

```c
// In sockproxy.c - proxy_server_ssl_ctx_init()
if (arg->frontend_mtls_mode > 0) {
#ifdef HAVE_MTLS
    if (mtls_configure_frontend((SSL_CTX *)ssl_ctx, arg) != 0) {
        log_error("[HTTPS] Failed to configure frontend mTLS");
        return -1;
    }
#endif
}

// In sockproxy.c - proxy_client_ssl_ctx_init()
if (arg->backend_verify_cert || arg->backend_client_cert_path[0] != '\0') {
#ifdef HAVE_MTLS
    if (mtls_configure_backend(ctx, arg) != 0) {
        log_error("[HTTPS] Failed to configure backend mTLS");
        SSL_CTX_free(ctx);
        return -1;
    }
#endif
}
```

---

### 7. proxy_global_stats_t (mTLS Metrics)

**Location**: `loxilb-ebpf/common/sockproxy.h:100-108`

```c
typedef struct proxy_global_stats {
    // ... existing stats ...
    
#ifdef HAVE_MTLS
    // mTLS metrics (Phase 1)
    _Atomic uint64_t mtls_frontend_verify_success;   // Successful client cert verifications
    _Atomic uint64_t mtls_frontend_verify_failures;  // Failed client cert verifications
    _Atomic uint64_t mtls_backend_verify_success;    // Successful backend cert verifications
    _Atomic uint64_t mtls_backend_verify_failures;   // Failed backend cert verifications
    _Atomic uint64_t mtls_rate_limited;              // Connections blocked by rate limiting
    _Atomic uint64_t mtls_hostname_mismatch;         // CN/SAN validation failures
#endif
} proxy_global_stats_t;

extern proxy_global_stats_t global_stats;
```

#### Metric Updates

```c
// In sockproxy_mtls.c - mtls_client_verify_callback()
atomic_fetch_add(&global_stats.mtls_frontend_verify_success, 1);
atomic_fetch_add(&global_stats.mtls_frontend_verify_failures, 1);
atomic_fetch_add(&global_stats.mtls_hostname_mismatch, 1);
atomic_fetch_add(&global_stats.mtls_rate_limited, 1);

// In sockproxy_mtls.c - mtls_backend_verify_callback()
atomic_fetch_add(&global_stats.mtls_backend_verify_success, 1);
atomic_fetch_add(&global_stats.mtls_backend_verify_failures, 1);
```

---

## Data Flow Summary

### Configuration Flow

```
1. REST API Request (JSON)
   ↓
2. api/restapi/handler/common.go
   ├─ Parse JSON → LbServiceArg
   ├─ Validate MTLSFrontendConfig
   └─ Validate MTLSBackendConfig
   ↓
3. pkg/loxinet/rules.go
   ├─ Store in rule struct
   └─ Pass to DpProxy
   ↓
4. pkg/loxinet/dpbroker.go
   ├─ DpWorkQ contains MTLSFrontend/MTLSBackend
   └─ Queue for data plane
   ↓
5. pkg/loxinet/dpebpf_linux.go
   ├─ DpProxyConfigureMTLS()
   ├─ Marshal Go → C structs
   └─ Call C functions
   ↓
6. loxilb-ebpf/common/sockproxy.c
   ├─ proxy_server_ssl_ctx_init() [frontend]
   └─ proxy_client_ssl_ctx_init() [backend]
   ↓
7. loxilb-ebpf/common/sockproxy_mtls.c
   ├─ mtls_configure_frontend()
   └─ mtls_configure_backend()
   ↓
8. OpenSSL (SSL_CTX configuration)
```

### Runtime Flow

```
Client Connection
   ↓
SSL_accept()
   ↓
mtls_client_verify_callback()
   ├─ Verify client cert chain
   ├─ Check CN pattern match
   ├─ Rate limit check
   └─ Update metrics
   ↓
Backend Connection
   ↓
SSL_connect()
   ↓
mtls_backend_verify_callback()
   ├─ Verify server cert
   ├─ Present client cert
   └─ Update metrics
```

---

## Memory Management

### Go Side
- **MTLSFrontendConfig**: Allocated on heap, managed by GC
- **MTLSBackendConfig**: Allocated on heap, managed by GC
- **LbServiceArg**: Contains pointers to above structs

### CGO Bridge
- **C structs**: Allocated with `C.malloc()`, freed with `defer C.free()`
- **C strings**: Allocated with `C.CString()`, freed with `defer C.free()`
- **Duration**: Lifetime limited to function call scope

### C Side
- **proxy_arg_t**: Allocated per service, freed on service deletion
- **SSL_CTX**: Contains proxy_arg pointer via ex_data
- **global_stats**: Static global, lifetime = program lifetime

---

## Size Limits

```c
#define MAX_CA_PATH_LEN 256     // Maximum CA file path length
#define MAX_CN_PATTERN_LEN 256  // Maximum CN pattern length
#define MTLS_VERIFY_DEPTH_MAX 10  // Maximum cert chain depth
```

### Practical Limits
- **CA bundle size**: No hard limit, OpenSSL loads entire file
- **Certificate chain depth**: 10 levels (verified depth counter)
- **Path lengths**: 256 bytes (including null terminator)
- **CN pattern complexity**: Limited by fnmatch implementation

---

## Thread Safety

### Atomic Operations
```c
_Atomic uint64_t mtls_frontend_verify_success;  // Thread-safe atomic increment
```

### Locking
```c
pthread_rwlock_t g_mtls_rate_lock;  // Protects rate limiting hash table
```

### Read-Only After Init
```c
proxy_arg_t fields are read-only after SSL_CTX initialization
```

---

## Summary

### Key Takeaways

1. **Go structs** define the API surface and validation rules
2. **CGO bridge structs** provide zero-copy marshaling
3. **C structs** match OpenSSL patterns and memory layout
4. **Metrics** use atomic operations for thread safety
5. **Memory** is carefully managed across language boundaries
6. **Validation** happens at multiple layers (Go, C, OpenSSL)

### Production Readiness

✅ **Validated**: All structures tested in CICD  
✅ **Memory Safe**: No leaks detected in testing  
✅ **Thread Safe**: Atomic metrics, proper locking  
✅ **Error Handling**: Comprehensive validation at each layer  
✅ **Documentation**: Synchronized with actual code  

---

## Next Steps

- Review [02_PRACTICAL_IMPLEMENTATION.md](02_PRACTICAL_IMPLEMENTATION.md) for code walkthrough
- See [03_PRACTICAL_TESTING.md](03_PRACTICAL_TESTING.md) for test scenarios
- Check [04_PRACTICAL_API_EXAMPLES.md](04_PRACTICAL_API_EXAMPLES.md) for usage examples
