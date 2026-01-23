# SNI-Based Multi-Certificate Support - Implementation Guide

**Document Version:** 1.0
**Last Updated:** 2025-11-17
**Target Audience:** Development Team
**Component:** loxilb-ebpf/common/sockproxy.c

---

## Table of Contents

1. [Overview](#overview)
2. [Architecture](#architecture)
3. [Data Structures](#data-structures)
4. [Implementation Steps](#implementation-steps)
5. [Code Modifications](#code-modifications)
6. [Error Handling](#error-handling)
7. [Thread Safety](#thread-safety)
8. [Memory Management](#memory-management)
9. [Integration Points](#integration-points)

---

## Overview

### Problem Statement

The current loxilb sockproxy implementation loads **one SSL certificate per listening IP:port**. When multiple services (different hostnames) share the same IP:port, they all receive the same SSL certificate, causing TLS verification failures for clients.

**Example Failure:**
```
Service A: 192.168.1.100:443 → api.example.com (needs api.example.com certificate)
Service B: 192.168.1.100:443 → web.example.com (needs web.example.com certificate)

Current behavior:
  - Both services get the SAME certificate (first one loaded)
  - Clients connecting to web.example.com receive api.example.com certificate
  - TLS handshake fails due to hostname mismatch ❌
```

### Solution: SNI-Based Certificate Selection with Minimal API

Implement **Server Name Indication (SNI)** callback (RFC 6066) to dynamically select SSL certificates based on the hostname requested by the client during TLS handshake.

**After Implementation:**
```
Client → TLS ClientHello with SNI: "web.example.com"
  → SNI callback triggered
  → Lookup "web.example.com" in certificate map
  → Select correct SSL_CTX for web.example.com
  → Return web.example.com certificate ✅
```

### Design Principles

**Minimal API Approach:**
- ✅ **Separate concerns** - Loadbalancer config (existing API) vs. SNI certificates (new minimal API)
- ✅ **No breaking changes** - Existing loadbalancer REST API remains unchanged
- ✅ **Only 3 new endpoints** - Register, unregister, list SNI certificates
- ✅ **Filesystem-based** - Certificates deployed to filesystem, API registers them

### Key Features

✅ **Multi-hostname support** - Different certificates per hostname on same IP:port

✅ **Minimal API integration** - Only 3 new endpoints, no changes to existing API

✅ **RFC 6066 compliant** - Standard SNI protocol, works with all modern clients

✅ **Thread-safe** - Reader-writer locks protect concurrent access

✅ **Backward compatible** - Default certificate for clients without SNI

✅ **Separation of concerns** - Loadbalancer config vs. certificate management

---

## Architecture

### High-Level Design

```
┌──────────────────────────────────────────────────────────┐
│ Client TLS Handshake (SNI: "api.example.com")            │
└────────────────────┬─────────────────────────────────────┘
                     │
                     ▼
┌──────────────────────────────────────────────────────────┐
│ OpenSSL SNI Callback (sni_servername_callback)           │
│  - Extract hostname from SNI extension                   │
│  - Lookup hostname in cert_map hash table                │
└────────────────────┬─────────────────────────────────────┘
                     │
                     ▼
┌──────────────────────────────────────────────────────────┐
│ Certificate Map (cert_map)                               │
│  Key: hostname (string)                                  │
│  Value: ssl_cert_entry_t { hostname, SSL_CTX* }          │
│                                                          │
│  "api.example.com"  → SSL_CTX_1 (api certificate)        │
│  "web.example.com"  → SSL_CTX_2 (web certificate)        │
│  "app.example.com"  → SSL_CTX_3 (app certificate)        │
└────────────────────┬─────────────────────────────────────┘
                     │
                     ▼
┌──────────────────────────────────────────────────────────┐
│ SSL_set_SSL_CTX(ssl, selected_ctx)                       │
│  - Switch current SSL connection to selected context     │
│  - Client receives correct certificate                   │
└──────────────────────────────────────────────────────────┘
```

### Certificate Storage Structure

```
/opt/loxilb/cert/
├── server.crt              # Default certificate (no SNI)
├── server.key
│
├── api.example.com/        # Service-specific certificates
│   ├── server.crt
│   └── server.key
│
├── web.example.com/
│   ├── server.crt
│   └── server.key
│
└── app.example.com/
    ├── server.crt
    └── server.key
```

---

## Data Structures

### 1. SSL Certificate Entry (sockproxy.h)

Add new structure to represent individual hostname certificate:

```c
/**
 * SSL certificate entry for SNI-based selection
 * Each entry maps a hostname to its dedicated SSL_CTX
 */
typedef struct ssl_cert_entry {
  char hostname[256];          // Hostname (e.g., "api.example.com")
  SSL_CTX *ssl_ctx;           // Dedicated SSL context for this hostname
  UT_hash_handle hh;          // uthash handle for hash table
} ssl_cert_entry_t;
```

**Field Descriptions:**
- `hostname`: Fully qualified domain name (FQDN) for this certificate
- `ssl_ctx`: OpenSSL SSL_CTX containing certificate, private key, and cipher configuration
- `hh`: uthash handle for efficient hostname → SSL_CTX lookup

### 2. Modified proxy_val Structure (sockproxy.h)

Extend `proxy_val` structure to support certificate map:

```c
struct proxy_val {
  int proxy_mode;
  int main_fd;
  int have_ssl;
  int have_epssl;
  int sched_free;

  void *ssl_ctx;                    // Default SSL context (for unknown SNI)
  void *ssl_epctx;

  // ===== NEW FIELDS FOR SNI SUPPORT =====
  ssl_cert_entry_t *cert_map;       // Hash map: hostname → SSL_CTX
  pthread_rwlock_t cert_lock;       // RW lock for cert_map concurrent access
  // ======================================

  uint32_t nfds;
  struct proxy_epval *ephash;
  struct proxy_fd_ent *fdlist;
  conversation_mapping_t *conv_map;
  pthread_rwlock_t conv_lock;
};
```

**New Field Descriptions:**
- `cert_map`: Hash table mapping hostnames to SSL contexts (uses uthash)
- `cert_lock`: Reader-writer lock for thread-safe cert_map access
  - Multiple readers allowed simultaneously (SSL handshake lookups)
  - Single writer for add/remove operations (REST API calls)

---

## Implementation Steps (Minimal API Approach)

### Phase 1: Data Structure Initialization

**File:** `loxilb-ebpf/common/sockproxy.h`

**Changes Required:**
1. Add `ssl_cert_entry_t` structure definition (after line 133)
2. Add `cert_map` and `cert_lock` fields to `proxy_val` structure (after line 120)

### Phase 2: SNI Callback Implementation

**File:** `loxilb-ebpf/common/sockproxy.c`

**Location:** Add after `proxy_client_ssl_ctx_init()` (after line 1521)

**Purpose:** OpenSSL calls this function during TLS handshake when client sends SNI extension

### Phase 3: Certificate Management Functions (NEW - Minimal API)

**File:** `loxilb-ebpf/common/sockproxy.c`

**Functions to Add (3 new functions for minimal API):**
1. **`proxy_add_sni_certificate()`** - Register SNI certificate for existing proxy
2. **`proxy_remove_sni_certificate()`** - Unregister SNI certificate
3. **`proxy_list_sni_certificates()`** - List all SNI certificates for proxy

**Purpose:** These functions are called by the minimal REST API endpoints

**Design Rationale:**
- Separate from loadbalancer API - no changes to proxy_add_entry()
- Operate on existing proxy entries
- Called from new /api/v1/sni/certificates endpoints
- Filesystem-based certificate loading (certificates must exist before registration)

### Phase 4: Minimal API Implementation Functions

**File:** `loxilb-ebpf/common/sockproxy.c`

**Add these 3 new functions for minimal API:**

**Location:** Add after helper functions (before proxy_add_entry)

**Function 1: proxy_add_sni_certificate()**
```c
/**
 * Register SNI certificate for existing proxy entry
 * Called by REST API: POST /api/v1/sni/certificates
 *
 * @param proxy_ip    Proxy IP address
 * @param proxy_port  Proxy port
 * @param hostname    Hostname for SNI matching
 * @param cert_path   Optional certificate path (defaults to /opt/loxilb/cert/{hostname})
 * @return 0 on success, negative error code on failure
 */
int proxy_add_sni_certificate(uint32_t proxy_ip, uint16_t proxy_port,
                               const char *hostname, const char *cert_path) {
  proxy_map_ent_t *node = NULL;
  ssl_cert_entry_t *cert_entry = NULL;
  proxy_ent_t key;

  if (!hostname || hostname[0] == '\0') {
    log_error("proxy_add_sni_certificate: Invalid hostname");
    return -EINVAL;
  }

  // Find existing proxy entry
  memset(&key, 0, sizeof(key));
  key.xip = proxy_ip;
  key.xport = proxy_port;

  PROXY_LOCK();
  HASH_FIND(hh, proxy_struct->head, &key, sizeof(key), node);
  PROXY_UNLOCK();

  if (!node) {
    log_error("proxy_add_sni_certificate: Proxy entry %u:%u not found",
              proxy_ip, ntohs(proxy_port));
    return -ENOENT;  // Proxy must exist first
  }

  if (!node->val.have_ssl) {
    log_error("proxy_add_sni_certificate: Proxy %u:%u not SSL-enabled",
              proxy_ip, ntohs(proxy_port));
    return -EINVAL;
  }

  // Check if certificate already registered
  pthread_rwlock_rdlock(&node->val.cert_lock);
  HASH_FIND_STR(node->val.cert_map, hostname, cert_entry);
  pthread_rwlock_unlock(&node->val.cert_lock);

  if (cert_entry) {
    log_warn("proxy_add_sni_certificate: Certificate for '%s' already registered",
             hostname);
    return -EEXIST;
  }

  // Create new certificate entry
  cert_entry = calloc(1, sizeof(*cert_entry));
  if (!cert_entry) {
    log_error("proxy_add_sni_certificate: Memory allocation failed");
    return -ENOMEM;
  }

  strncpy(cert_entry->hostname, hostname, sizeof(cert_entry->hostname) - 1);
  cert_entry->hostname[sizeof(cert_entry->hostname) - 1] = '\0';

  // Load certificate from filesystem
  // If cert_path provided, use it; otherwise default to /opt/loxilb/cert/{hostname}
  cert_entry->ssl_ctx = proxy_load_ssl_ctx_for_host(
    cert_path ? cert_path : hostname, 0
  );

  if (!cert_entry->ssl_ctx) {
    log_error("proxy_add_sni_certificate: Failed to load certificate for '%s'",
              hostname);
    free(cert_entry);
    return -ENOENT;  // Certificate files not found
  }

  // Add to certificate map (thread-safe)
  pthread_rwlock_wrlock(&node->val.cert_lock);
  HASH_ADD_STR(node->val.cert_map, hostname, cert_entry);
  pthread_rwlock_unlock(&node->val.cert_lock);

  log_info("proxy_add_sni_certificate: Registered certificate for '%s' on %u:%u",
           hostname, proxy_ip, ntohs(proxy_port));

  return 0;
}
```

**Function 2: proxy_remove_sni_certificate()**
```c
/**
 * Unregister SNI certificate from proxy entry
 * Called by REST API: DELETE /api/v1/sni/certificates
 *
 * @param proxy_ip    Proxy IP address
 * @param proxy_port  Proxy port
 * @param hostname    Hostname to remove
 * @return 0 on success, negative error code on failure
 */
int proxy_remove_sni_certificate(uint32_t proxy_ip, uint16_t proxy_port,
                                  const char *hostname) {
  proxy_map_ent_t *node = NULL;
  ssl_cert_entry_t *cert_entry = NULL;
  proxy_ent_t key;

  if (!hostname || hostname[0] == '\0') {
    log_error("proxy_remove_sni_certificate: Invalid hostname");
    return -EINVAL;
  }

  // Find existing proxy entry
  memset(&key, 0, sizeof(key));
  key.xip = proxy_ip;
  key.xport = proxy_port;

  PROXY_LOCK();
  HASH_FIND(hh, proxy_struct->head, &key, sizeof(key), node);
  PROXY_UNLOCK();

  if (!node) {
    log_error("proxy_remove_sni_certificate: Proxy entry %u:%u not found",
              proxy_ip, ntohs(proxy_port));
    return -ENOENT;
  }

  // Find and remove certificate entry
  pthread_rwlock_wrlock(&node->val.cert_lock);
  HASH_FIND_STR(node->val.cert_map, hostname, cert_entry);

  if (cert_entry) {
    HASH_DEL(node->val.cert_map, cert_entry);
    pthread_rwlock_unlock(&node->val.cert_lock);

    // Free resources outside lock
    if (cert_entry->ssl_ctx) {
      SSL_CTX_free(cert_entry->ssl_ctx);
    }
    free(cert_entry);

    log_info("proxy_remove_sni_certificate: Removed certificate for '%s' from %u:%u",
             hostname, proxy_ip, ntohs(proxy_port));
    return 0;
  } else {
    pthread_rwlock_unlock(&node->val.cert_lock);
    log_warn("proxy_remove_sni_certificate: Certificate for '%s' not found",
             hostname);
    return -ENOENT;
  }
}
```

**Function 3: proxy_list_sni_certificates()**
```c
/**
 * List all SNI certificates for proxy entry
 * Called by REST API: GET /api/v1/sni/certificates
 *
 * @param proxy_ip    Proxy IP address
 * @param proxy_port  Proxy port
 * @param callback    Callback function called for each certificate
 * @param user_data   User data passed to callback
 * @return Number of certificates listed, or negative error code
 */
int proxy_list_sni_certificates(uint32_t proxy_ip, uint16_t proxy_port,
                                void (*callback)(const char *hostname, void *data),
                                void *user_data) {
  proxy_map_ent_t *node = NULL;
  ssl_cert_entry_t *cert_entry, *tmp;
  proxy_ent_t key;
  int count = 0;

  if (!callback) {
    log_error("proxy_list_sni_certificates: Invalid callback");
    return -EINVAL;
  }

  // Find existing proxy entry
  memset(&key, 0, sizeof(key));
  key.xip = proxy_ip;
  key.xport = proxy_port;

  PROXY_LOCK();
  HASH_FIND(hh, proxy_struct->head, &key, sizeof(key), node);
  PROXY_UNLOCK();

  if (!node) {
    log_error("proxy_list_sni_certificates: Proxy entry %u:%u not found",
              proxy_ip, ntohs(proxy_port));
    return -ENOENT;
  }

  // Iterate through certificate map
  pthread_rwlock_rdlock(&node->val.cert_lock);
  HASH_ITER(hh, node->val.cert_map, cert_entry, tmp) {
    callback(cert_entry->hostname, user_data);
    count++;
  }
  pthread_rwlock_unlock(&node->val.cert_lock);

  log_debug("proxy_list_sni_certificates: Listed %d certificates for %u:%u",
            count, proxy_ip, ntohs(proxy_port));

  return count;
}
```

### Phase 5: Helper Functions

**File:** `loxilb-ebpf/common/sockproxy.c`

**Functions to Add:**
1. `proxy_load_ssl_ctx_for_host()` - Load SSL context for specific hostname
2. `proxy_cleanup_ssl_certs()` - Free all SSL contexts in cert_map

### Phase 6: Initialize cert_map in Existing proxy_add_entry()

**File:** `loxilb-ebpf/common/sockproxy.c`

**Minimal Modification to proxy_add_entry():**
- Only initialize `cert_map = NULL` and `cert_lock` when creating new proxy entry
- **No certificate loading in proxy_add_entry()**
- Certificates are loaded separately via `proxy_add_sni_certificate()`
- SNI callback registration for default certificate handling

### Phase 7: Cleanup Integration

**File:** `loxilb-ebpf/common/sockproxy.c`

**Modification:** Add `proxy_cleanup_ssl_certs()` call to `proxy_delete_entry__()`

---

## Code Modifications

### 1. SNI Callback Function

**Location:** `loxilb-ebpf/common/sockproxy.c` (add after line 1521)

```c
/**
 * SNI (Server Name Indication) callback for dynamic certificate selection
 *
 * Called by OpenSSL during TLS handshake when client sends SNI extension.
 * Selects appropriate SSL_CTX based on requested hostname.
 *
 * @param ssl    OpenSSL SSL connection object
 * @param ad     Alert descriptor (unused)
 * @param arg    User-defined argument (proxy_map_ent_t* for this connection)
 * @return SSL_TLSEXT_ERR_OK (certificate found) or SSL_TLSEXT_ERR_NOACK (use default)
 */
static int sni_servername_callback(SSL *ssl, int *ad, void *arg) {
  proxy_map_ent_t *node = (proxy_map_ent_t *)arg;
  ssl_cert_entry_t *cert_entry = NULL;
  const char *servername = NULL;

  if (!ssl || !node) {
    log_error("SNI callback: Invalid parameters");
    return SSL_TLSEXT_ERR_ALERT_FATAL;
  }

  // Extract hostname from SNI extension
  servername = SSL_get_servername(ssl, TLSEXT_NAMETYPE_host_name);

  if (!servername || servername[0] == '\0') {
    // No SNI provided - use default certificate
    log_debug("SNI callback: No servername provided, using default certificate");
    return SSL_TLSEXT_ERR_NOACK;
  }

  // Lookup hostname in certificate map (read lock for concurrent lookups)
  pthread_rwlock_rdlock(&node->val.cert_lock);
  HASH_FIND_STR(node->val.cert_map, servername, cert_entry);
  pthread_rwlock_unlock(&node->val.cert_lock);

  if (cert_entry && cert_entry->ssl_ctx) {
    // Found certificate for this hostname - switch SSL context
    SSL_set_SSL_CTX(ssl, cert_entry->ssl_ctx);
    log_info("SNI: Selected certificate for hostname '%s'", servername);
    return SSL_TLSEXT_ERR_OK;
  }

  // Hostname not found in map - use default certificate
  log_debug("SNI: No certificate for hostname '%s', using default", servername);
  return SSL_TLSEXT_ERR_NOACK;
}
```

**Error Handling:**
- `SSL_TLSEXT_ERR_OK`: Certificate found and selected
- `SSL_TLSEXT_ERR_NOACK`: Use default certificate (not an error)
- `SSL_TLSEXT_ERR_ALERT_FATAL`: Critical error (abort handshake)

**Thread Safety:**
- Uses read lock (`pthread_rwlock_rdlock`) for cert_map lookup
- Multiple concurrent SNI callbacks can read simultaneously
- Won't block during certificate additions (write lock is separate)

---

### 2. Helper Function: Load SSL Context for Hostname

**Location:** Add before `proxy_add_entry()` (before line 1524)

```c
/**
 * Load SSL context for specific hostname
 *
 * Creates new SSL_CTX and loads certificate/key from hostname-specific directory:
 * /opt/loxilb/cert/{host_url}/server.crt
 * /opt/loxilb/cert/{host_url}/server.key
 *
 * @param host_url  Hostname (e.g., "api.example.com")
 * @param mtls_en   Enable mutual TLS (client certificate verification)
 * @return Configured SSL_CTX on success, NULL on failure
 */
static SSL_CTX* proxy_load_ssl_ctx_for_host(const char *host_url, int mtls_en) {
  SSL_CTX *ctx = NULL;

  if (!host_url || host_url[0] == '\0') {
    log_error("proxy_load_ssl_ctx_for_host: Invalid hostname");
    return NULL;
  }

  // Create new SSL context with kTLS support
  ctx = proxy_server_ssl_ctx_init();
  if (!ctx) {
    log_error("Failed to create SSL context for hostname '%s'", host_url);
    return NULL;
  }

  // Load certificates from /opt/loxilb/cert/{host_url}/
  if (proxy_ssl_cfg_opts(ctx, host_url, mtls_en) != 0) {
    log_error("Failed to load certificates for hostname '%s'", host_url);
    SSL_CTX_free(ctx);
    return NULL;
  }

  log_info("Loaded SSL certificates for hostname '%s'", host_url);
  return ctx;
}
```

**Certificate Path Resolution:**
- Calls existing `proxy_ssl_cfg_opts()` with `host_url`
- `proxy_ssl_cfg_opts()` builds path: `/opt/loxilb/cert/{host_url}/server.crt`
- Reuses existing kTLS configuration (TLS 1.2, AES-GCM-128)

---

### 3. Helper Function: Cleanup Certificate Map

**Location:** Add before `proxy_delete_entry__()` (before line 1321)

```c
/**
 * Free all SSL contexts in certificate map
 *
 * Called during proxy entry deletion to prevent memory leaks.
 * Iterates through cert_map and frees each SSL_CTX.
 *
 * @param node  Proxy map entry containing certificate map
 */
static void proxy_cleanup_ssl_certs(proxy_map_ent_t *node) {
  ssl_cert_entry_t *cert_entry, *tmp;

  if (!node) return;

  // Acquire write lock (exclusive access)
  pthread_rwlock_wrlock(&node->val.cert_lock);

  // Iterate and free all certificate entries
  HASH_ITER(hh, node->val.cert_map, cert_entry, tmp) {
    HASH_DEL(node->val.cert_map, cert_entry);

    if (cert_entry->ssl_ctx) {
      SSL_CTX_free(cert_entry->ssl_ctx);
      log_info("Freed SSL context for hostname '%s'", cert_entry->hostname);
    }

    free(cert_entry);
  }

  node->val.cert_map = NULL;

  pthread_rwlock_unlock(&node->val.cert_lock);
  pthread_rwlock_destroy(&node->val.cert_lock);
}
```

**Memory Safety:**
- Write lock ensures no concurrent access during cleanup
- `HASH_ITER` safely iterates during deletion
- `SSL_CTX_free()` releases OpenSSL resources
- Lock destroyed after cleanup complete

---

### 4. Modify proxy_add_entry() - Initialize cert_map Only (Minimal API Approach)

**Location:** Modify lines 1581-1589 in `loxilb-ebpf/common/sockproxy.c`

**IMPORTANT:** With minimal API approach, proxy_add_entry() does NOT load certificates. Only initialization.

```c
  if (arg->have_ssl) {
    // Create default SSL context (for connections without SNI)
    ssl_ctx = proxy_server_ssl_ctx_init();
    assert(ssl_ctx);

    // Load default certificate from /opt/loxilb/cert/server.crt
    if (proxy_ssl_cfg_opts(ssl_ctx, NULL, 0)) {
      PROXY_UNLOCK();
      return -EINVAL;
    }

    // Register SNI callback for dynamic certificate selection
    SSL_CTX_set_tlsext_servername_callback(ssl_ctx, sni_servername_callback);
    SSL_CTX_set_tlsext_servername_arg(ssl_ctx, node);
    log_info("Registered SNI callback for proxy entry");

    // Initialize certificate map and lock (EMPTY - no certificates loaded yet)
    pthread_rwlock_init(&node->val.cert_lock, NULL);
    node->val.cert_map = NULL;

    // NOTE: With minimal API approach, certificates are NOT loaded here
    // Certificates must be registered separately via proxy_add_sni_certificate()
    // which is called from POST /api/v1/sni/certificates REST API endpoint
  }
```

**Key Changes:**
1. **Default SSL context:** Created for clients without SNI (existing behavior)
2. **SNI callback registration:** Links callback to this proxy entry
3. **Lock initialization:** `cert_lock` ready for concurrent access
4. **NO certificate loading:** cert_map remains NULL, populated by minimal API

**Design Rationale:**
- Existing loadbalancer API unchanged - no new parameters
- Certificates registered separately through minimal API
- Separation of concerns: proxy config vs. certificate management

---

### 5. No Changes to "Add Host to Existing Entry" Branch

**Location:** Lines 1538-1565 (inside existing entry branch)

**With minimal API approach:** NO changes needed in this branch.

**Why:**
- Existing loadbalancer API behavior unchanged
- host_url parameter continues to work for routing
- Certificates registered separately via POST /api/v1/sni/certificates

**Original tepval creation logic remains:**
```c
    HASH_FIND_STR(ent->val.ephash, arg->host_url, tepval);
    if (tepval != NULL) {
      PROXY_UNLOCK();
      log_info("sockproxy : %s:%u exists",
        inet_ntoa(*(struct in_addr *)&ent->key.xip), ntohs(ent->key.xport));
      return -EEXIST;
    } else {
      // Add new host_url to existing proxy entry
      // (NO certificate loading - that's done via minimal API)

      tepval = calloc(1, sizeof(*tepval));
      assert(tepval);
      tepval->n_eps = arg->n_eps;
      tepval->_id = arg->_id;
      tepval->select = arg->select;
      strncpy(tepval->host_url, arg->host_url, sizeof(tepval->host_url) - 1);
      memcpy(tepval->eps, arg->eps, sizeof(arg->eps));

      // P2 Phase 2: Initialize draining fields
      tepval->drain_policy = DRAIN_POLICY_GRACEFUL;
      tepval->drain_timeout_sec = 60;
      memset(tepval->drain_state, 0, sizeof(tepval->drain_state));

      HASH_ADD_STR(ent->val.ephash, host_url, tepval);

      log_info("sockproxy : %s:%u (%s) added %s",
        inet_ntoa(*(struct in_addr *)&ent->key.xip), ntohs(ent->key.xport),
        arg->host_url ? arg->host_url: "",
        ent->val.ssl_ctx ? "ssl-en":"ssl-dis");
      PROXY_UNLOCK();
      return 0;
    }
```

**Behavior:**
- Host URL added to proxy entry as before
- NO certificate loading in this path
- Certificates registered via minimal API after proxy exists

---

### 6. Integrate Cleanup Function

**Location:** Modify `proxy_delete_entry__()` function

Add cleanup call before freeing node:

```c
static int
proxy_delete_entry__(proxy_ent_t *ent, proxy_arg_t *arg, int *mfd,
                     void **ssl_ctx, void **ssl_epctx)
{
  // ... existing code ...

  // Find matching proxy entry
  proxy_map_ent_t *node = proxy_struct->head;
  proxy_map_ent_t *prev = NULL;

  while (node) {
    if (cmp_proxy_ent(&node->key, ent)) {
      // Entry found - clean up certificates before deletion

      // ===== NEW: Clean up SSL certificate map =====
      if (node->val.have_ssl && node->val.cert_map) {
        proxy_cleanup_ssl_certs(node);
      }
      // ==============================================

      // ... rest of existing cleanup code ...

      // Remove node from linked list
      if (prev) {
        prev->next = node->next;
      } else {
        proxy_struct->head = node->next;
      }

      free(node);
      return 0;
    }
    prev = node;
    node = node->next;
  }

  return -ENOENT;
}
```

---

## Error Handling

### Certificate Loading Errors

**Scenario:** Certificate file not found or invalid format

**Handling:**
```c
cert_entry->ssl_ctx = proxy_load_ssl_ctx_for_host(arg->host_url, 0);

if (cert_entry->ssl_ctx) {
  // Success - add to map
  HASH_ADD_STR(node->val.cert_map, hostname, cert_entry);
} else {
  // Failure - log warning and use default certificate
  free(cert_entry);
  log_warn("Failed to load certificate for hostname '%s', will use default",
           arg->host_url);
  // Connection continues with default certificate
}
```

**Behavior:**
- Service addition succeeds even if certificate loading fails
- Clients to this hostname receive default certificate
- Warning logged for troubleshooting

### SNI Callback Errors

**Scenario:** Invalid parameters or hostname not found

**Handling:**
```c
if (!ssl || !node) {
  log_error("SNI callback: Invalid parameters");
  return SSL_TLSEXT_ERR_ALERT_FATAL;  // Abort handshake
}

if (!servername) {
  log_debug("SNI callback: No servername, using default certificate");
  return SSL_TLSEXT_ERR_NOACK;  // Use default cert
}

HASH_FIND_STR(node->val.cert_map, servername, cert_entry);
if (!cert_entry) {
  log_debug("SNI: No certificate for '%s', using default", servername);
  return SSL_TLSEXT_ERR_NOACK;  // Use default cert
}
```

**Return Values:**
- `SSL_TLSEXT_ERR_OK`: Certificate found (normal path)
- `SSL_TLSEXT_ERR_NOACK`: Use default (backward compatible)
- `SSL_TLSEXT_ERR_ALERT_FATAL`: Critical error (abort handshake)

### Memory Allocation Errors

**Scenario:** `calloc()` fails for `ssl_cert_entry_t`

**Handling:**
```c
ssl_cert_entry_t *cert_entry = calloc(1, sizeof(*cert_entry));
assert(cert_entry);  // Critical error - abort process
```

**Rationale:**
- Memory exhaustion is critical system failure
- `assert()` causes immediate process termination
- Prevents undefined behavior from NULL pointer dereference

---

## Thread Safety

### Concurrent Access Patterns

**Read Operations (High Frequency):**
- SNI callback lookups during TLS handshakes
- Multiple concurrent SSL connections

**Write Operations (Low Frequency):**
- Adding new hostname certificates (REST API)
- Removing certificates during service deletion

### Lock Strategy: Reader-Writer Lock

```c
pthread_rwlock_t cert_lock;  // In proxy_val structure
```

**Read Lock (SNI Callback):**
```c
pthread_rwlock_rdlock(&node->val.cert_lock);
HASH_FIND_STR(node->val.cert_map, servername, cert_entry);
pthread_rwlock_unlock(&node->val.cert_lock);
```

**Write Lock (Certificate Addition):**
```c
pthread_rwlock_wrlock(&node->val.cert_lock);
HASH_ADD_STR(node->val.cert_map, hostname, cert_entry);
pthread_rwlock_unlock(&node->val.cert_lock);
```

**Performance Characteristics:**
- Multiple concurrent readers (no blocking)
- Writer blocks readers (exclusive access)
- Readers block writers (wait for exclusive access)

### Lock Granularity

**Per-Proxy Entry Locks:**
- Each `proxy_map_ent_t` has its own `cert_lock`
- Certificate lookups on different proxy entries don't block each other
- Fine-grained locking minimizes contention

**Example:**
```
Proxy 1 (192.168.1.100:443) → cert_lock_1
Proxy 2 (192.168.1.101:443) → cert_lock_2

SNI lookup on Proxy 1 does NOT block SNI lookup on Proxy 2 ✅
```

---

## Memory Management

### Resource Lifecycle

**Allocation:**
1. `ssl_cert_entry_t` allocated via `calloc()` in `proxy_add_entry()`
2. `SSL_CTX` created via `proxy_server_ssl_ctx_init()`
3. Certificates loaded via `proxy_ssl_cfg_opts()`

**Deallocation:**
1. `proxy_cleanup_ssl_certs()` called during `proxy_delete_entry__()`
2. `SSL_CTX_free()` releases OpenSSL resources
3. `free(cert_entry)` releases structure memory
4. `pthread_rwlock_destroy()` releases lock resources

### Memory Leak Prevention

**Checklist:**
- ✅ `SSL_CTX_free()` called for every `SSL_CTX_new()`
- ✅ `free()` called for every `calloc()`
- ✅ `pthread_rwlock_destroy()` called after lock no longer needed
- ✅ `HASH_DEL()` before freeing hash table entries

**Failure Paths:**
```c
// Certificate loading failure - free entry immediately
cert_entry->ssl_ctx = proxy_load_ssl_ctx_for_host(arg->host_url, 0);
if (!cert_entry->ssl_ctx) {
  free(cert_entry);  // Prevent leak
  return;
}
```

### Memory Usage Estimation

**Per Hostname:**
- `ssl_cert_entry_t`: ~280 bytes (256 hostname + 8 SSL_CTX* + 16 uthash)
- `SSL_CTX`: ~10-50 KB (OpenSSL internal structures + certificate)
- **Total: ~50 KB per hostname**

**Example Deployment:**
- 100 hostnames → ~5 MB total
- 1000 hostnames → ~50 MB total

---

## Integration Points

### REST API Integration (Minimal API Approach)

**3 New API Endpoints:**

**1. POST /api/v1/sni/certificates** - Register certificate
```json
Request:
{
  "proxy_ip": "192.168.1.100",
  "proxy_port": 443,
  "hostname": "api.example.com",
  "cert_path": "/opt/loxilb/cert/api.example.com"  // Optional
}

Response (200 OK):
{
  "status": "success",
  "message": "Certificate registered for api.example.com on 192.168.1.100:443",
  "certificate_loaded": true,
  "certificate_cn": "api.example.com",
  "certificate_expiry": "2026-01-15T00:00:00Z"
}

Response (404 Not Found):
{
  "status": "error",
  "error_code": "PROXY_NOT_FOUND",
  "message": "Proxy entry 192.168.1.100:443 does not exist. Create proxy first."
}
```

**2. DELETE /api/v1/sni/certificates** - Unregister certificate
```json
Request:
{
  "proxy_ip": "192.168.1.100",
  "proxy_port": 443,
  "hostname": "api.example.com"
}

Response (200 OK):
{
  "status": "success",
  "message": "Certificate unregistered for api.example.com",
  "certificate_cleanup": true
}
```

**3. GET /api/v1/sni/certificates** - List certificates
```
Query: ?proxy_ip=192.168.1.100&proxy_port=443

Response (200 OK):
{
  "proxy_ip": "192.168.1.100",
  "proxy_port": 443,
  "certificates": [
    {
      "hostname": "api.example.com",
      "cert_path": "/opt/loxilb/cert/api.example.com/server.crt",
      "certificate_cn": "api.example.com",
      "expiry_date": "2026-01-15T00:00:00Z"
    }
  ],
  "total_certificates": 1
}
```

**Implementation Flow:**
1. REST API handler receives request
2. Validate proxy_ip, proxy_port, hostname
3. Call corresponding C function:
   - POST → `proxy_add_sni_certificate()`
   - DELETE → `proxy_remove_sni_certificate()`
   - GET → `proxy_list_sni_certificates()`
4. Return success/failure to API client

### Go Control Plane Integration (Minimal API)

**Required Changes in Go Code:**
1. Add 3 new REST API handlers for /api/v1/sni/certificates
2. Wrap calls to new C functions
3. No changes to existing loadbalancer API

**Example Go Code:**
```go
// pkg/loxinet/sni_certificates.go (NEW FILE)
package loxinet

import (
    "fmt"
    "net"
)

// SNICertificateAPI handles SNI certificate management
type SNICertificateAPI struct {
    // API implementation
}

// RegisterSNICertificate registers certificate for existing proxy
// Calls C function: proxy_add_sni_certificate()
func (api *SNICertificateAPI) RegisterSNICertificate(
    proxyIP net.IP,
    proxyPort uint16,
    hostname string,
    certPath string,
) error {
    // Convert Go types to C types
    ip := ipToUint32(proxyIP)
    port := htons(proxyPort)

    // Call C API function
    ret := C.proxy_add_sni_certificate(
        C.uint32_t(ip),
        C.uint16_t(port),
        C.CString(hostname),
        C.CString(certPath),
    )

    if ret != 0 {
        switch ret {
        case -C.ENOENT:
            return fmt.Errorf("proxy entry %s:%d not found - create proxy first",
                             proxyIP, proxyPort)
        case -C.EEXIST:
            return fmt.Errorf("certificate for %s already registered", hostname)
        case -C.EINVAL:
            return fmt.Errorf("proxy not SSL-enabled or invalid parameters")
        default:
            return fmt.Errorf("failed to register certificate: error %d", ret)
        }
    }

    return nil
}

// UnregisterSNICertificate removes certificate from proxy
// Calls C function: proxy_remove_sni_certificate()
func (api *SNICertificateAPI) UnregisterSNICertificate(
    proxyIP net.IP,
    proxyPort uint16,
    hostname string,
) error {
    ip := ipToUint32(proxyIP)
    port := htons(proxyPort)

    ret := C.proxy_remove_sni_certificate(
        C.uint32_t(ip),
        C.uint16_t(port),
        C.CString(hostname),
    )

    if ret != 0 {
        return fmt.Errorf("failed to unregister certificate: error %d", ret)
    }

    return nil
}

// ListSNICertificates lists all certificates for proxy
// Calls C function: proxy_list_sni_certificates()
func (api *SNICertificateAPI) ListSNICertificates(
    proxyIP net.IP,
    proxyPort uint16,
) ([]string, error) {
    var hostnames []string

    // Callback function for C to call
    callback := func(hostname string) {
        hostnames = append(hostnames, hostname)
    }

    ip := ipToUint32(proxyIP)
    port := htons(proxyPort)

    ret := C.proxy_list_sni_certificates(
        C.uint32_t(ip),
        C.uint16_t(port),
        // ... callback wrapper ...
    )

    if ret < 0 {
        return nil, fmt.Errorf("failed to list certificates: error %d", ret)
    }

    return hostnames, nil
}
```

**REST API Handlers (api/restapi/):**
```go
// POST /api/v1/sni/certificates
func (h *Handler) RegisterSNICertificate(w http.ResponseWriter, r *http.Request) {
    var req struct {
        ProxyIP   string `json:"proxy_ip"`
        ProxyPort int    `json:"proxy_port"`
        Hostname  string `json:"hostname"`
        CertPath  string `json:"cert_path"`
    }

    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        http.Error(w, "Invalid request", http.StatusBadRequest)
        return
    }

    ip := net.ParseIP(req.ProxyIP)
    if ip == nil {
        http.Error(w, "Invalid IP address", http.StatusBadRequest)
        return
    }

    err := h.sniAPI.RegisterSNICertificate(
        ip,
        uint16(req.ProxyPort),
        req.Hostname,
        req.CertPath,
    )

    if err != nil {
        // Handle error codes appropriately
        if strings.Contains(err.Error(), "not found") {
            http.Error(w, err.Error(), http.StatusNotFound)
        } else {
            http.Error(w, err.Error(), http.StatusBadRequest)
        }
        return
    }

    json.NewEncoder(w).Encode(map[string]interface{}{
        "status": "success",
        "message": fmt.Sprintf("Certificate registered for %s", req.Hostname),
    })
}
```

### Kubernetes Integration

**Certificate Management via ConfigMaps:**
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: loxilb-certificates
data:
  api.example.com-crt: |
    -----BEGIN CERTIFICATE-----
    ...
    -----END CERTIFICATE-----
  api.example.com-key: |
    -----BEGIN PRIVATE KEY-----
    ...
    -----END PRIVATE KEY-----
```

**Mount to Certificate Directory:**
```yaml
volumeMounts:
- name: certificates
  mountPath: /opt/loxilb/cert/api.example.com
  readOnly: true
```

---

## Appendix

### A. OpenSSL SNI API Reference

**SSL_CTX_set_tlsext_servername_callback:**
```c
int SSL_CTX_set_tlsext_servername_callback(
    SSL_CTX *ctx,
    int (*callback)(SSL *, int *, void *)
);
```

**SSL_get_servername:**
```c
const char *SSL_get_servername(
    const SSL *s,
    int type  // TLSEXT_NAMETYPE_host_name
);
```

**SSL_set_SSL_CTX:**
```c
SSL_CTX *SSL_set_SSL_CTX(SSL *ssl, SSL_CTX *ctx);
```

### B. uthash API Reference

**HASH_ADD_STR:**
```c
HASH_ADD_STR(head, keyfield, item);
// head: pointer to hash table head
// keyfield: name of string key field in structure
// item: pointer to structure to add
```

**HASH_FIND_STR:**
```c
HASH_FIND_STR(head, key_string, result);
// head: hash table head
// key_string: string to search for
// result: output pointer (NULL if not found)
```

**HASH_ITER:**
```c
HASH_ITER(hh, head, item, tmp) {
    // Safe iteration during deletion
}
```

### C. Compilation Notes

**No Additional Dependencies:**
- Uses existing OpenSSL (already linked)
- Uses existing uthash (already included)
- Uses existing pthread (already linked)

**Compiler Flags:**
- No new flags required
- Existing flags support SNI callbacks

### D. Backward Compatibility

**Clients Without SNI:**
- Receive default certificate from `/opt/loxilb/cert/server.crt`
- Handshake succeeds if default certificate is valid for client's expectations
- Example: Old browsers, embedded devices

**Single-Hostname Deployments:**
- Behavior unchanged - default certificate used
- No performance impact (SNI callback returns early)

**Existing API Calls:**
- No breaking changes to `proxy_add_entry()` signature
- `host_url` parameter already exists in `proxy_arg_t`

---

## Summary

This implementation adds production-ready SNI-based multi-certificate support to loxilb sockproxy:

✅ **Industry-standard approach** (RFC 6066 SNI)

✅ **Thread-safe** (RW locks for concurrent access)

✅ **Memory-safe** (proper cleanup, leak prevention)

✅ **Backward compatible** (default certificate fallback)

✅ **REST API ready** (dynamic certificate management)

✅ **No new dependencies** (uses existing OpenSSL, uthash, pthread)

**Next Steps:**
1. Review implementation guide with team
2. Implement code changes following this guide
3. Refer to separate test documentation for validation
4. Deploy with REST API integration