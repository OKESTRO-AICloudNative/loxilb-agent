# mTLS Data Structures - C Layer

**Part 4 of 15** | [← Security Model](03_SECURITY_MODEL.md) | [Index](00_INDEX.md) | [Next: Go Data Structures →](05_DATA_STRUCTURES_GO.md)

---

## Overview

This document defines the C data structures in the eBPF data plane layer (`loxilb-ebpf/common/`) required for mTLS support.

---

## Core Structure Extensions

### 1. proxy_arg_t Enhancement (sockproxy.h)

**Location**: `loxilb-ebpf/common/sockproxy.h` (around line 518-542)

**Current Structure** (baseline):
```c
struct proxy_arg {
  char host_url[256];
  char path_prefix[256];
  uint8_t path_match_mode;
  uint32_t _id;
  int have_ssl;           // Frontend TLS enabled (existing)
  int have_epssl;         // Backend TLS enabled (existing)
  int proxy_mode;
  int select;
  int n_eps;
  proxy_ent_t eps[MAX_PROXY_EP];
  int affinity_type;
  int session_timeout;
  char session_header_name[128];
  uint8_t session_header_enabled;
  uint8_t backend_protocol_cap;
};
```

**Extended Structure** (with mTLS):
```c
struct proxy_arg {
  // Existing fields (unchanged)
  char host_url[256];
  char path_prefix[256];
  uint8_t path_match_mode;
  uint32_t _id;
  int have_ssl;
  int have_epssl;
  int proxy_mode;
  int select;
  int n_eps;
  proxy_ent_t eps[MAX_PROXY_EP];
  int affinity_type;
  int session_timeout;
  char session_header_name[128];
  uint8_t session_header_enabled;
  uint8_t backend_protocol_cap;
  
  // ============================================================================
  // mTLS Frontend Configuration (NEW)
  // ============================================================================
  
  // Client certificate verification mode
  // 0 = disabled (default, backward compatible)
  // 1 = optional (accept with/without client cert)
  // 2 = required (reject if no valid client cert)
  uint8_t frontend_mtls_mode;
  
  // Client CA certificate bundle path (PEM format)
  // Example: "/opt/loxilb/cert/client_ca_bundle.crt"
  // Empty string = no client verification
  char client_ca_path[256];
  
  // Optional: Require specific CN pattern in client certificate
  // 0 = disabled, 1 = enabled
  uint8_t require_client_cn;
  
  // Required CN pattern (e.g., "*.corp.example.com")
  // Only used if require_client_cn == 1
  char client_cn_pattern[256];
  
  // ============================================================================
  // mTLS Backend Configuration (NEW)
  // ============================================================================
  
  // Enable backend server certificate verification
  // 0 = disabled (default, SSL_VERIFY_NONE)
  // 1 = enabled (SSL_VERIFY_PEER)
  uint8_t backend_verify_cert;
  
  // Backend CA certificate bundle path (PEM format)
  // Example: "/opt/loxilb/cert/backend_ca_bundle.crt"
  // Empty string = use system CA store (/etc/ssl/certs/)
  char backend_ca_path[256];
  
  // Client certificate for backend mTLS (loxilb authenticates to backend)
  // Example: "/opt/loxilb/cert/loxilb_client.crt"
  // Empty string = no client cert sent to backend
  char backend_client_cert_path[256];
  
  // Client private key for backend mTLS
  // Example: "/opt/loxilb/cert/loxilb_client.key"
  // Empty string = no client cert sent to backend
  char backend_client_key_path[256];
  
  // ============================================================================
  // Advanced Features (Phase 2 - prepare structure now to avoid ABI breaks)
  // ============================================================================
  
  // Certificate Revocation List (CRL) checking
  // 0 = disabled (default), 1 = enabled
  uint8_t crl_check_enabled;
  
  // OCSP (Online Certificate Status Protocol) stapling
  // 0 = disabled (default), 1 = enabled
  uint8_t ocsp_stapling_enabled;
  
  // Certificate pinning (accept only specific cert fingerprints)
  // 0 = disabled (default), 1 = enabled
  uint8_t cert_pinning_enabled;
  
  // ============================================================================
  // Operational Configuration
  // ============================================================================
  
  // mTLS log level
  // 0 = errors only, 1 = info, 2 = debug
  uint8_t mtls_log_level;
  
  // Padding for 8-byte alignment (critical for performance)
  // Add/remove padding bytes to ensure struct size is 8-byte aligned
  uint8_t pad[7];
};
typedef struct proxy_arg proxy_arg_t;
```

**Size Calculation**:
```c
// Before mTLS: ~1400 bytes (approximate)
// After mTLS:  ~2600 bytes (approximate)
// Increase: ~1200 bytes (still reasonable for stack/heap allocation)
```

---

## Global Statistics Extension

### 2. proxy_global_stats_t Enhancement (sockproxy.h)

**Location**: `loxilb-ebpf/common/sockproxy.h` (around line 60-90)

**Extended Structure**:
```c
typedef struct proxy_global_stats {
    // Existing metrics (unchanged)
    _Atomic uint64_t cache_high_water_triggers;
    _Atomic uint64_t conversation_hits;
    _Atomic uint64_t conversation_misses;
    _Atomic uint64_t h2_total_streams;
    _Atomic uint64_t h2_sessions;
    _Atomic uint64_t chunked_responses;
    _Atomic uint64_t cache_drain_partial;
    _Atomic uint64_t peer_eof_graceful;
    _Atomic uint64_t conversation_ttl_expirations;
    
#ifdef HAVE_PII_DETECTION
    _Atomic uint64_t pii_requests_scanned;
    _Atomic uint64_t pii_entities_detected;
    _Atomic uint64_t pii_requests_masked;
    _Atomic uint64_t pii_scan_errors;
    _Atomic uint64_t pii_scan_timeouts;
    _Atomic uint64_t pii_bytes_scanned;
    _Atomic uint64_t pii_bytes_masked;
#endif
    
    // ============================================================================
    // mTLS Frontend Metrics (NEW)
    // ============================================================================
    
    // Successful client certificate verifications
    _Atomic uint64_t mtls_client_verify_success;
    
    // Failed client certificate verifications (total)
    _Atomic uint64_t mtls_client_verify_failures;
    
    // Specific failure reasons
    _Atomic uint64_t mtls_unknown_ca;            // Client cert signed by unknown CA
    _Atomic uint64_t mtls_cert_expired;          // Client cert expired
    _Atomic uint64_t mtls_cert_not_yet_valid;    // Client cert not yet valid
    _Atomic uint64_t mtls_hostname_mismatch;     // CN/SAN doesn't match requirement
    _Atomic uint64_t mtls_client_cert_missing;   // Required but not provided
    
    // ============================================================================
    // mTLS Backend Metrics (NEW)
    // ============================================================================
    
    // Successful backend certificate verifications
    _Atomic uint64_t mtls_backend_verify_success;
    
    // Failed backend certificate verifications (total)
    _Atomic uint64_t mtls_backend_verify_failures;
    
    // Backend-specific failures
    _Atomic uint64_t mtls_backend_hostname_mismatch;  // Backend cert CN/SAN mismatch
    _Atomic uint64_t mtls_backend_cert_expired;       // Backend cert expired
    _Atomic uint64_t mtls_backend_unknown_ca;         // Backend cert unknown CA
    
    // ============================================================================
    // Configuration & Operational Metrics (NEW)
    // ============================================================================
    
    // Configuration errors (CA file not found, invalid format, etc.)
    _Atomic uint64_t mtls_config_errors;
    
    // CA certificate bundle load failures
    _Atomic uint64_t mtls_ca_load_failures;
    
    // Client certificate load failures (for backend mTLS)
    _Atomic uint64_t mtls_client_cert_load_failures;
    
    // Rate limiting triggers (brute-force protection)
    _Atomic uint64_t mtls_rate_limit_triggers;
    
} proxy_global_stats_t;

// Global instance (declared in sockproxy.c)
extern proxy_global_stats_t global_stats;
```

---

## Rate Limiting Data Structures

### 3. mTLS Rate Limiting (sockproxy.c)

**Location**: `loxilb-ebpf/common/sockproxy.c` (insert after global_stats definition)

```c
// ============================================================================
// mTLS Rate Limiting (Brute-Force Protection)
// ============================================================================

// Configuration constants
#define MTLS_MAX_FAILURES_PER_IP 10        // Max failures per IP in window
#define MTLS_FAILURE_WINDOW_SEC 60         // Time window (60 seconds)
#define MTLS_RATE_LIMIT_MAX_ENTRIES 10000  // DoS protection: max hash map entries
#define MTLS_RATE_LIMIT_CLEANUP_INTERVAL 60 // Cleanup every 60 seconds

// Rate limit entry (per source IP)
typedef struct mtls_rate_limit_entry {
    uint32_t ip;                  // Client IP address (host byte order)
    uint32_t failure_count;       // Number of failures in current window
    time_t window_start;          // Window start timestamp (epoch seconds)
    time_t last_failure;          // Last failure timestamp (for debugging)
    UT_hash_handle hh;            // uthash handle for hash map
} mtls_rate_limit_entry_t;

// Global rate limit map (protected by RW lock)
static mtls_rate_limit_entry_t *mtls_rate_limit_map = NULL;
static pthread_rwlock_t mtls_rate_limit_lock = PTHREAD_RWLOCK_INITIALIZER;

// Function prototypes
static int check_mtls_rate_limit(uint32_t client_ip);
static void cleanup_mtls_rate_limit_map(void);
static void record_mtls_failure(uint32_t client_ip);
```

---

## Certificate Pinning Data Structures (Phase 2)

### 4. Certificate Pinning (future)

**Location**: `loxilb-ebpf/common/sockproxy.c`

```c
// ============================================================================
// Certificate Pinning (Phase 2 - Optional Security Enhancement)
// ============================================================================

#ifdef HAVE_CERT_PINNING
// Certificate fingerprint entry
typedef struct mtls_cert_pin {
    char fingerprint_sha256[65];  // SHA-256 fingerprint (64 hex chars + null)
    char description[256];         // Human-readable description
    time_t added_time;             // When this pin was added (epoch)
    uint32_t usage_count;          // How many times this cert was seen
    UT_hash_handle hh;             // uthash handle
} mtls_cert_pin_t;

// Global pin map (protected by RW lock)
static mtls_cert_pin_t *mtls_cert_pin_map = NULL;
static pthread_rwlock_t mtls_cert_pin_lock = PTHREAD_RWLOCK_INITIALIZER;

// Function prototypes
static int check_certificate_pin(X509 *cert);
static int add_certificate_pin(const char *fingerprint, const char *description);
static int remove_certificate_pin(const char *fingerprint);
#endif
```

---

## SSL Context Management

### 5. Per-Hostname mTLS Configuration (SNI Integration)

**Location**: `loxilb-ebpf/common/sockproxy.c` (extend existing ssl_cert_entry_t)

```c
// Existing SNI certificate entry structure
typedef struct ssl_cert_entry {
    char hostname[256];           // SNI hostname
    char cert_path[256];          // Path to server certificate
    SSL_CTX *ctx;                 // Cached SSL context
    UT_hash_handle hh;            // uthash handle
} ssl_cert_entry_t;

// NEW: Extended SNI certificate entry with mTLS support
typedef struct ssl_cert_entry_mtls {
    // Base SNI certificate info (compatible with existing code)
    char hostname[256];
    char cert_path[256];
    SSL_CTX *ctx;
    
    // mTLS Frontend Configuration (per-hostname)
    uint8_t frontend_mtls_mode;   // 0=disabled, 1=optional, 2=required
    char client_ca_path[256];     // Per-hostname client CA bundle
    uint8_t require_client_cn;    // CN validation enabled
    char client_cn_pattern[256];  // Required CN pattern
    
    // mTLS Backend Configuration (per-hostname)
    uint8_t backend_verify_cert;
    char backend_ca_path[256];
    char backend_client_cert_path[256];
    char backend_client_key_path[256];
    
    // Cached SSL contexts (separate for different mTLS modes)
    SSL_CTX *ctx_mtls_optional;   // Context for optional client certs
    SSL_CTX *ctx_mtls_required;   // Context for required client certs
    
    UT_hash_handle hh;
} ssl_cert_entry_mtls_t;

// Global certificate map (existing, will be extended)
extern ssl_cert_entry_t *global_cert_map;
```

**Migration Strategy**:
- Keep existing `ssl_cert_entry_t` for backward compatibility
- Add new `ssl_cert_entry_mtls_t` for mTLS-enabled entries
- Use conditional compilation or runtime detection to use correct type

---

## Helper Structures

### 6. mTLS Configuration Validation

**Location**: `loxilb-ebpf/common/sockproxy.c`

```c
// Configuration validation result
typedef struct mtls_config_validation {
    int valid;                    // 0 = invalid, 1 = valid
    int error_code;               // Error code (0 = no error)
    char error_message[512];      // Human-readable error message
} mtls_config_validation_t;

// Error codes for validation
#define MTLS_ERR_NONE                    0
#define MTLS_ERR_CA_FILE_NOT_FOUND       1
#define MTLS_ERR_CA_FILE_INVALID_FORMAT  2
#define MTLS_ERR_CERT_FILE_NOT_FOUND     3
#define MTLS_ERR_CERT_FILE_INVALID       4
#define MTLS_ERR_KEY_FILE_NOT_FOUND      5
#define MTLS_ERR_KEY_FILE_INVALID        6
#define MTLS_ERR_CERT_KEY_MISMATCH       7
#define MTLS_ERR_INVALID_MODE            8
#define MTLS_ERR_CN_PATTERN_INVALID      9

// Validation function prototype
mtls_config_validation_t validate_mtls_config(proxy_arg_t *arg);
```

---

## Memory Layout Considerations

### 7. Structure Alignment & Padding

```c
// Ensure proper alignment for performance
// Modern CPUs prefer 8-byte aligned structures

// Example: Verify alignment
_Static_assert(sizeof(proxy_arg_t) % 8 == 0, 
               "proxy_arg_t must be 8-byte aligned");

_Static_assert(offsetof(proxy_arg_t, frontend_mtls_mode) % 8 == 0, 
               "mTLS fields should start on 8-byte boundary");

// Padding calculation helper
#define ALIGN_TO_8(size) (((size) + 7) & ~7)
```

---

## Initialization Macros

### 8. Default Values

**Location**: `loxilb-ebpf/common/sockproxy.h`

```c
// Default mTLS configuration values
#define MTLS_MODE_DISABLED  0
#define MTLS_MODE_OPTIONAL  1
#define MTLS_MODE_REQUIRED  2

#define MTLS_LOG_LEVEL_ERROR 0
#define MTLS_LOG_LEVEL_INFO  1
#define MTLS_LOG_LEVEL_DEBUG 2

#define MTLS_DEFAULT_CA_PATH_FRONTEND "/opt/loxilb/cert/client_ca_bundle.crt"
#define MTLS_DEFAULT_CA_PATH_BACKEND  "/opt/loxilb/cert/backend_ca_bundle.crt"
#define MTLS_DEFAULT_CLIENT_CERT      "/opt/loxilb/cert/loxilb_client.crt"
#define MTLS_DEFAULT_CLIENT_KEY       "/opt/loxilb/cert/loxilb_client.key"

// Initialization helper macro
#define INIT_PROXY_ARG_MTLS(arg) do {                    \
    (arg)->frontend_mtls_mode = MTLS_MODE_DISABLED;      \
    (arg)->backend_verify_cert = 0;                      \
    (arg)->require_client_cn = 0;                        \
    (arg)->crl_check_enabled = 0;                        \
    (arg)->ocsp_stapling_enabled = 0;                    \
    (arg)->cert_pinning_enabled = 0;                     \
    (arg)->mtls_log_level = MTLS_LOG_LEVEL_INFO;        \
    memset((arg)->client_ca_path, 0, 256);               \
    memset((arg)->client_cn_pattern, 0, 256);            \
    memset((arg)->backend_ca_path, 0, 256);              \
    memset((arg)->backend_client_cert_path, 0, 256);     \
    memset((arg)->backend_client_key_path, 0, 256);      \
} while (0)
```

---

## OpenSSL Integration Types

### 9. OpenSSL Callback Context

**Location**: `loxilb-ebpf/common/sockproxy.c`

```c
// Context data passed to OpenSSL verification callbacks
typedef struct mtls_verify_context {
    proxy_arg_t *config;          // Original configuration
    uint32_t client_ip;           // Client IP (for rate limiting)
    int is_frontend;              // 1 = frontend verification, 0 = backend
    const char *expected_hostname; // Expected hostname (for backend verification)
} mtls_verify_context_t;

// Attach context to SSL object
#define SSL_VERIFY_CTX_IDX 0  // Custom index for SSL_set_ex_data

static inline void set_mtls_verify_context(SSL *ssl, mtls_verify_context_t *ctx) {
    SSL_set_ex_data(ssl, SSL_VERIFY_CTX_IDX, ctx);
}

static inline mtls_verify_context_t* get_mtls_verify_context(SSL *ssl) {
    return (mtls_verify_context_t *)SSL_get_ex_data(ssl, SSL_VERIFY_CTX_IDX);
}
```

---

## Function Prototypes

### 10. mTLS Function Declarations

**Location**: `loxilb-ebpf/common/sockproxy.h` (public API)

```c
// ============================================================================
// mTLS Public API (sockproxy.h)
// ============================================================================

// Configuration validation
int validate_mtls_frontend_config(proxy_arg_t *arg);
int validate_mtls_backend_config(proxy_arg_t *arg);

// SSL context initialization with mTLS
SSL_CTX *proxy_server_ssl_ctx_init_mtls(proxy_arg_t *arg);
SSL_CTX *proxy_client_ssl_ctx_init_mtls(proxy_arg_t *arg);

// Certificate verification callbacks
int verify_client_cert_callback(int preverify_ok, X509_STORE_CTX *x509_ctx);
int verify_backend_cert_callback(int preverify_ok, X509_STORE_CTX *x509_ctx);

// Rate limiting
int check_mtls_rate_limit(uint32_t client_ip);
void record_mtls_failure(uint32_t client_ip);
void cleanup_mtls_rate_limit_map(void);

// Certificate utilities
int load_ca_certificate_bundle(SSL_CTX *ctx, const char *ca_path);
int load_client_certificate(SSL_CTX *ctx, const char *cert_path, const char *key_path);
int verify_certificate_hostname(X509 *cert, const char *hostname);
int matches_cn_pattern(X509 *cert, const char *pattern);

// Metrics helpers
void mtls_record_success(int is_frontend);
void mtls_record_failure(int is_frontend, int error_type);

// SNI integration with mTLS
SSL_CTX *get_ssl_ctx_for_sni_mtls(const char *hostname, uint8_t mtls_mode);
int add_sni_certificate_mtls(const char *hostname, const char *cert_path, 
                               proxy_arg_t *mtls_config);
```

---

## Structure Size Summary

| Structure | Before mTLS | After mTLS | Increase |
|-----------|-------------|------------|----------|
| `proxy_arg_t` | ~1400 bytes | ~2600 bytes | ~1200 bytes |
| `proxy_global_stats_t` | ~200 bytes | ~300 bytes | ~100 bytes |
| `ssl_cert_entry_t` | ~520 bytes | N/A (replaced) | N/A |
| `ssl_cert_entry_mtls_t` | N/A | ~1800 bytes | New structure |
| `mtls_rate_limit_entry_t` | N/A | ~32 bytes | Per-IP entry |

**Total Memory Impact** (per service):
- Static: ~2900 bytes (proxy_arg_t + stats)
- Dynamic: 32 bytes × tracked IPs (rate limiting)
- SSL_CTX: ~50KB per unique SNI hostname (cached)

---

## Backward Compatibility Strategy

### 11. ABI Compatibility

```c
// Option 1: Conditional compilation (build-time selection)
#ifdef HAVE_MTLS
    uint8_t frontend_mtls_mode;
    char client_ca_path[256];
    // ... more mTLS fields
#endif

// Option 2: Runtime detection (version field)
struct proxy_arg {
    uint32_t version;  // PROXY_ARG_VERSION_MTLS = 2
    // ... existing fields ...
    
    // mTLS fields only present if version >= PROXY_ARG_VERSION_MTLS
    uint8_t frontend_mtls_mode;
    // ...
};

// Option 3: Extension structure (pointer-based)
struct proxy_arg {
    // ... existing fields ...
    struct proxy_arg_mtls_ext *mtls_config;  // NULL if no mTLS
};
```

**Recommendation**: Use **Option 1** (conditional compilation) with `HAVE_MTLS` flag for clean separation and zero overhead when disabled.

---

**[← Security Model](03_SECURITY_MODEL.md)** | **[Index](00_INDEX.md)** | **[Next: Go Data Structures →](05_DATA_STRUCTURES_GO.md)**
