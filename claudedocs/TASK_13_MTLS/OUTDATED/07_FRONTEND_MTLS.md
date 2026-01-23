# mTLS Frontend Implementation

**Part 7 of 15** | [← CGO Bridge](06_CGO_BRIDGE.md) | [Index](00_INDEX.md) | [Next: Backend mTLS Implementation →](08_BACKEND_MTLS.md)

---

## Overview

This document details the implementation of frontend (client-facing) mTLS, including client certificate verification, CN pattern matching, and SSL context initialization.

---

## SSL Context Initialization

### 1. Server SSL Context Enhancement (loxilb-ebpf/common/sockproxy.c)

**Update existing `proxy_server_ssl_ctx_init` function**:

```c
/**
 * proxy_server_ssl_ctx_init - Initialize server-side SSL context with mTLS support
 * @arg: Proxy configuration (includes mTLS settings)
 * 
 * Returns: SSL_CTX* on success, NULL on failure
 * 
 * Enhancements:
 * - Configures client certificate verification based on frontend_mtls_mode
 * - Loads client CA bundle if specified
 * - Sets up custom verification callback for CN pattern matching
 */
static SSL_CTX *proxy_server_ssl_ctx_init(struct proxy_arg *arg)
{
    SSL_CTX *ctx = NULL;
    int ret;

    // Create SSL context (TLS 1.2+ required)
    const SSL_METHOD *method = TLS_server_method();
    ctx = SSL_CTX_new(method);
    if (!ctx) {
        fprintf(stderr, "[Proxy] Failed to create SSL context\n");
        ERR_print_errors_fp(stderr);
        return NULL;
    }

    // Set minimum TLS version (TLS 1.2 required for modern security)
    SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);

    // Load server certificate and private key (existing logic)
    char cert_path[512];
    char key_path[512];
    
    if (arg->host_url[0] != '\0') {
        // SNI-based certificate loading
        snprintf(cert_path, sizeof(cert_path), "%s/%s.crt", 
                 LOXILB_CERT_DIR, arg->host_url);
        snprintf(key_path, sizeof(key_path), "%s/%s.key", 
                 LOXILB_CERT_DIR, arg->host_url);
    } else {
        // Default certificate
        snprintf(cert_path, sizeof(cert_path), "%s/server.crt", LOXILB_CERT_DIR);
        snprintf(key_path, sizeof(key_path), "%s/server.key", LOXILB_CERT_DIR);
    }

    // Load server certificate chain
    ret = SSL_CTX_use_certificate_chain_file(ctx, cert_path);
    if (ret != 1) {
        fprintf(stderr, "[Proxy] Failed to load server certificate: %s\n", cert_path);
        ERR_print_errors_fp(stderr);
        SSL_CTX_free(ctx);
        return NULL;
    }

    // Load server private key
    ret = SSL_CTX_use_PrivateKey_file(ctx, key_path, SSL_FILETYPE_PEM);
    if (ret != 1) {
        fprintf(stderr, "[Proxy] Failed to load server private key: %s\n", key_path);
        ERR_print_errors_fp(stderr);
        SSL_CTX_free(ctx);
        return NULL;
    }

    // Verify certificate and key match
    ret = SSL_CTX_check_private_key(ctx);
    if (ret != 1) {
        fprintf(stderr, "[Proxy] Server certificate and key do not match\n");
        ERR_print_errors_fp(stderr);
        SSL_CTX_free(ctx);
        return NULL;
    }

    // ========================================================================
    // mTLS Frontend Configuration (NEW)
    // ========================================================================

    // Configure client certificate verification based on mTLS mode
    if (arg->frontend_mtls_mode > 0) {
        int verify_mode;
        
        switch (arg->frontend_mtls_mode) {
        case 1:  // Optional: Accept clients with or without certificates
            verify_mode = SSL_VERIFY_PEER;
            fprintf(stdout, "[mTLS] Frontend mode: OPTIONAL\n");
            break;
        case 2:  // Required: Reject clients without valid certificates
            verify_mode = SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT;
            fprintf(stdout, "[mTLS] Frontend mode: REQUIRED\n");
            break;
        default:
            verify_mode = SSL_VERIFY_NONE;
            break;
        }

        // Set verification mode
        SSL_CTX_set_verify(ctx, verify_mode, mtls_client_verify_callback);

        // Set verification depth (reasonable limit to prevent long chain attacks)
        SSL_CTX_set_verify_depth(ctx, MTLS_VERIFY_DEPTH_MAX);

        // Load client CA certificate bundle
        if (arg->client_ca_path[0] != '\0') {
            ret = SSL_CTX_load_verify_locations(ctx, arg->client_ca_path, NULL);
            if (ret != 1) {
                fprintf(stderr, "[mTLS] Failed to load client CA bundle: %s\n", 
                        arg->client_ca_path);
                ERR_print_errors_fp(stderr);
                SSL_CTX_free(ctx);
                __sync_fetch_and_add(&global_stats.mtls_client_verify_failures, 1);
                return NULL;
            }
            fprintf(stdout, "[mTLS] Loaded client CA bundle: %s\n", arg->client_ca_path);

            // Set client CA list (for TLS client certificate request)
            STACK_OF(X509_NAME) *ca_list = SSL_load_client_CA_file(arg->client_ca_path);
            if (ca_list) {
                SSL_CTX_set_client_CA_list(ctx, ca_list);
            } else {
                fprintf(stderr, "[mTLS] Warning: Failed to set client CA list\n");
            }
        } else {
            fprintf(stderr, "[mTLS] Warning: Client cert verification enabled but no CA specified\n");
        }

        // Store proxy_arg pointer in SSL_CTX for callback access
        SSL_CTX_set_ex_data(ctx, ssl_ctx_proxy_arg_index, arg);

        fprintf(stdout, "[mTLS] Frontend client certificate verification enabled\n");
    } else {
        // No client certificate verification (backward compatible default)
        SSL_CTX_set_verify(ctx, SSL_VERIFY_NONE, NULL);
    }

    // Set cipher suites (prefer strong ciphers, no RC4/DES/MD5)
    const char *cipher_list = 
        "ECDHE-ECDSA-AES256-GCM-SHA384:"
        "ECDHE-RSA-AES256-GCM-SHA384:"
        "ECDHE-ECDSA-CHACHA20-POLY1305:"
        "ECDHE-RSA-CHACHA20-POLY1305:"
        "ECDHE-ECDSA-AES128-GCM-SHA256:"
        "ECDHE-RSA-AES128-GCM-SHA256";
    
    ret = SSL_CTX_set_cipher_list(ctx, cipher_list);
    if (ret != 1) {
        fprintf(stderr, "[Proxy] Warning: Failed to set cipher list\n");
    }

    // Enable TLS 1.3 cipher suites (if available)
#ifdef TLS1_3_VERSION
    const char *ciphersuites = 
        "TLS_AES_256_GCM_SHA384:"
        "TLS_CHACHA20_POLY1305_SHA256:"
        "TLS_AES_128_GCM_SHA256";
    
    ret = SSL_CTX_set_ciphersuites(ctx, ciphersuites);
    if (ret != 1) {
        fprintf(stderr, "[Proxy] Warning: Failed to set TLS 1.3 cipher suites\n");
    }
#endif

    // Enable session resumption for performance
    SSL_CTX_set_session_cache_mode(ctx, SSL_SESS_CACHE_SERVER);
    SSL_CTX_set_session_id_context(ctx, (unsigned char *)"loxilb", 6);

    // Set SNI callback (existing functionality, unchanged)
    SSL_CTX_set_tlsext_servername_callback(ctx, sni_servername_callback);
    SSL_CTX_set_tlsext_servername_arg(ctx, arg);

    return ctx;
}
```

---

## Client Certificate Verification Callback

### 2. Custom Verification Callback with CN Pattern Matching

**Location**: `loxilb-ebpf/common/sockproxy.c` (add after proxy_server_ssl_ctx_init)

```c
// Global index for storing proxy_arg in SSL_CTX
static int ssl_ctx_proxy_arg_index = -1;

// Initialize SSL_CTX ex_data index (call during proxy initialization)
void mtls_init_ssl_ctx_index(void)
{
    if (ssl_ctx_proxy_arg_index == -1) {
        ssl_ctx_proxy_arg_index = SSL_CTX_get_ex_new_index(0, NULL, NULL, NULL, NULL);
        if (ssl_ctx_proxy_arg_index == -1) {
            fprintf(stderr, "[mTLS] Failed to allocate SSL_CTX ex_data index\n");
        }
    }
}

/**
 * mtls_client_verify_callback - Custom client certificate verification callback
 * @preverify_ok: Pre-verification result from OpenSSL (1=ok, 0=failed)
 * @x509_ctx: X509 store context containing certificate chain
 * 
 * Returns: 1 to accept connection, 0 to reject
 * 
 * This callback is invoked during TLS handshake when client sends certificate.
 * It performs additional verification beyond OpenSSL's built-in checks:
 * - Validates certificate chain against loaded CA bundle
 * - Checks certificate expiration
 * - Optionally enforces CN (Common Name) pattern matching
 * - Rate limits failed verification attempts per client IP
 */
static int mtls_client_verify_callback(int preverify_ok, X509_STORE_CTX *x509_ctx)
{
    SSL *ssl = NULL;
    SSL_CTX *ctx = NULL;
    struct proxy_arg *arg = NULL;
    X509 *cert = NULL;
    char cn_buf[256] = {0};
    int depth;
    int verify_result;

    // Get SSL object and depth
    ssl = X509_STORE_CTX_get_ex_data(x509_ctx, SSL_get_ex_data_X509_STORE_CTX_idx());
    depth = X509_STORE_CTX_get_error_depth(x509_ctx);

    if (!ssl) {
        fprintf(stderr, "[mTLS] Verify callback: NULL SSL object\n");
        return 0;
    }

    // Get SSL_CTX and retrieve proxy_arg
    ctx = SSL_get_SSL_CTX(ssl);
    arg = (struct proxy_arg *)SSL_CTX_get_ex_data(ctx, ssl_ctx_proxy_arg_index);
    if (!arg) {
        fprintf(stderr, "[mTLS] Verify callback: NULL proxy_arg\n");
        return 0;
    }

    // Get client certificate (depth 0 = end-entity cert)
    cert = X509_STORE_CTX_get_current_cert(x509_ctx);
    if (!cert) {
        fprintf(stderr, "[mTLS] Verify callback: NULL certificate at depth %d\n", depth);
        __sync_fetch_and_add(&global_stats.mtls_client_verify_failures, 1);
        return 0;
    }

    // Check pre-verification result (OpenSSL's built-in validation)
    if (!preverify_ok) {
        int err = X509_STORE_CTX_get_error(x509_ctx);
        const char *err_str = X509_verify_cert_error_string(err);
        
        // Get certificate subject for logging
        X509_NAME *subject = X509_get_subject_name(cert);
        char subject_buf[512];
        X509_NAME_oneline(subject, subject_buf, sizeof(subject_buf));
        
        fprintf(stderr, "[mTLS] Certificate verification failed at depth %d\n", depth);
        fprintf(stderr, "[mTLS]   Subject: %s\n", subject_buf);
        fprintf(stderr, "[mTLS]   Error: %s (code %d)\n", err_str, err);
        
        __sync_fetch_and_add(&global_stats.mtls_client_verify_failures, 1);
        
        // For optional mode, continue processing (log but don't reject)
        if (arg->frontend_mtls_mode == 1) {
            fprintf(stdout, "[mTLS] Optional mode: Accepting connection despite verification failure\n");
            return 1;
        }
        
        return 0;  // Reject in required mode
    }

    // ========================================================================
    // CN Pattern Matching (depth 0 only - end-entity certificate)
    // ========================================================================
    
    if (depth == 0 && arg->require_client_cn && arg->client_cn_pattern[0] != '\0') {
        // Extract Common Name (CN) from certificate subject
        X509_NAME *subject = X509_get_subject_name(cert);
        int cn_len = X509_NAME_get_text_by_NID(subject, NID_commonName, 
                                                cn_buf, sizeof(cn_buf));
        
        if (cn_len < 0) {
            fprintf(stderr, "[mTLS] Failed to extract CN from client certificate\n");
            __sync_fetch_and_add(&global_stats.mtls_client_verify_failures, 1);
            return 0;
        }

        // Null-terminate CN string
        cn_buf[cn_len] = '\0';

        // Perform pattern matching (supports wildcards)
        int pattern_match = mtls_hostname_pattern_match(arg->client_cn_pattern, cn_buf);
        
        if (!pattern_match) {
            fprintf(stderr, "[mTLS] CN pattern mismatch: got '%s', expected '%s'\n",
                    cn_buf, arg->client_cn_pattern);
            __sync_fetch_and_add(&global_stats.mtls_client_verify_failures, 1);
            return 0;
        }

        fprintf(stdout, "[mTLS] CN pattern matched: '%s' matches '%s'\n", 
                cn_buf, arg->client_cn_pattern);
    }

    // ========================================================================
    // Rate Limiting Check (Optional Defense Against Brute Force)
    // ========================================================================
    
    // Get client IP address from SSL connection
    struct sockaddr_storage client_addr;
    socklen_t addr_len = sizeof(client_addr);
    int fd = SSL_get_fd(ssl);
    
    if (getpeername(fd, (struct sockaddr *)&client_addr, &addr_len) == 0) {
        // Check rate limit for this client IP
        if (!mtls_check_rate_limit(&client_addr, preverify_ok)) {
            fprintf(stderr, "[mTLS] Rate limit exceeded for client\n");
            __sync_fetch_and_add(&global_stats.mtls_rate_limited, 1);
            return 0;
        }
    }

    // ========================================================================
    // Verification Success
    // ========================================================================
    
    if (depth == 0) {
        __sync_fetch_and_add(&global_stats.mtls_client_verify_success, 1);
        fprintf(stdout, "[mTLS] Client certificate verification successful: CN=%s\n", cn_buf);
    }

    return 1;  // Accept connection
}

/**
 * mtls_hostname_pattern_match - Match hostname against pattern with wildcards
 * @pattern: Pattern string (e.g., "*.example.com", "client-*")
 * @hostname: Hostname to match (e.g., "api.example.com", "client-123")
 * 
 * Returns: 1 if match, 0 if no match
 * 
 * Supports:
 * - '*' matches zero or more characters
 * - '?' matches exactly one character
 * - Case-insensitive comparison
 */
static int mtls_hostname_pattern_match(const char *pattern, const char *hostname)
{
    if (!pattern || !hostname) {
        return 0;
    }

    // Use fnmatch for pattern matching (POSIX)
#ifdef _GNU_SOURCE
    return (fnmatch(pattern, hostname, FNM_CASEFOLD) == 0);
#else
    // Fallback: Simple wildcard matching without fnmatch
    return mtls_simple_wildcard_match(pattern, hostname);
#endif
}

/**
 * mtls_simple_wildcard_match - Simple wildcard pattern matching fallback
 * @pattern: Pattern with * and ? wildcards
 * @str: String to match
 * 
 * Returns: 1 if match, 0 if no match
 */
static int mtls_simple_wildcard_match(const char *pattern, const char *str)
{
    const char *p = pattern;
    const char *s = str;
    const char *star = NULL;
    const char *ss = NULL;

    while (*s) {
        if (*p == '*') {
            // Remember star position for backtracking
            star = p++;
            ss = s;
        } else if (*p == '?' || tolower(*p) == tolower(*s)) {
            // Match single character or '?'
            p++;
            s++;
        } else if (star) {
            // Backtrack to last star
            p = star + 1;
            s = ++ss;
        } else {
            return 0;  // No match
        }
    }

    // Skip remaining stars in pattern
    while (*p == '*') {
        p++;
    }

    return (*p == '\0');
}
```

---

## Rate Limiting Implementation

### 3. Per-Client-IP Rate Limiting

**Location**: `loxilb-ebpf/common/sockproxy.c` (add after verification callback)

```c
// Rate limit map: Simple hash table for tracking failed attempts per IP
// In production, use eBPF map for better performance
#define MTLS_RATE_LIMIT_BUCKETS  1024
#define MTLS_RATE_LIMIT_WINDOW   60    // seconds
#define MTLS_RATE_LIMIT_MAX_FAILS 10   // max failures per window

static struct mtls_rate_limit_entry rate_limit_map[MTLS_RATE_LIMIT_BUCKETS];
static pthread_mutex_t rate_limit_mutex = PTHREAD_MUTEX_INITIALIZER;

/**
 * mtls_check_rate_limit - Check if client IP is within rate limit
 * @client_addr: Client IP address
 * @success: Whether current verification succeeded (1=success, 0=failure)
 * 
 * Returns: 1 if allowed, 0 if rate limited
 */
static int mtls_check_rate_limit(struct sockaddr_storage *client_addr, int success)
{
    uint32_t hash;
    uint32_t index;
    time_t now = time(NULL);
    struct mtls_rate_limit_entry *entry;
    int allowed = 1;

    // Compute hash of client IP
    if (client_addr->ss_family == AF_INET) {
        struct sockaddr_in *sin = (struct sockaddr_in *)client_addr;
        hash = jhash(&sin->sin_addr.s_addr, sizeof(sin->sin_addr.s_addr), 0);
    } else if (client_addr->ss_family == AF_INET6) {
        struct sockaddr_in6 *sin6 = (struct sockaddr_in6 *)client_addr;
        hash = jhash(&sin6->sin6_addr, sizeof(sin6->sin6_addr), 0);
    } else {
        return 1;  // Unknown address family, allow
    }

    index = hash % MTLS_RATE_LIMIT_BUCKETS;

    pthread_mutex_lock(&rate_limit_mutex);

    entry = &rate_limit_map[index];

    // Check if entry expired (outside time window)
    if (now - entry->last_update > MTLS_RATE_LIMIT_WINDOW) {
        // Reset entry
        entry->fail_count = 0;
        entry->last_update = now;
        memcpy(&entry->client_ip, client_addr, sizeof(*client_addr));
    }

    // Verify entry matches current client (handle hash collisions)
    if (memcmp(&entry->client_ip, client_addr, sizeof(*client_addr)) != 0) {
        // Different client, reset entry
        entry->fail_count = 0;
        entry->last_update = now;
        memcpy(&entry->client_ip, client_addr, sizeof(*client_addr));
    }

    // Update failure count
    if (!success) {
        entry->fail_count++;
        entry->last_update = now;
        
        if (entry->fail_count > MTLS_RATE_LIMIT_MAX_FAILS) {
            allowed = 0;  // Rate limit exceeded
            fprintf(stderr, "[mTLS] Rate limit exceeded: %u failures in %ld seconds\n",
                    entry->fail_count, MTLS_RATE_LIMIT_WINDOW);
        }
    } else {
        // Success: decay failure count
        if (entry->fail_count > 0) {
            entry->fail_count--;
        }
    }

    pthread_mutex_unlock(&rate_limit_mutex);

    return allowed;
}

/**
 * mtls_clear_rate_limit_entry - Clear rate limit entry for IP (manual override)
 * @client_addr: Client IP address to unblock
 */
void mtls_clear_rate_limit_entry(struct sockaddr_storage *client_addr)
{
    uint32_t hash;
    uint32_t index;

    if (client_addr->ss_family == AF_INET) {
        struct sockaddr_in *sin = (struct sockaddr_in *)client_addr;
        hash = jhash(&sin->sin_addr.s_addr, sizeof(sin->sin_addr.s_addr), 0);
    } else if (client_addr->ss_family == AF_INET6) {
        struct sockaddr_in6 *sin6 = (struct sockaddr_in6 *)client_addr;
        hash = jhash(&sin6->sin6_addr, sizeof(sin6->sin6_addr), 0);
    } else {
        return;
    }

    index = hash % MTLS_RATE_LIMIT_BUCKETS;

    pthread_mutex_lock(&rate_limit_mutex);
    memset(&rate_limit_map[index], 0, sizeof(struct mtls_rate_limit_entry));
    pthread_mutex_unlock(&rate_limit_mutex);

    fprintf(stdout, "[mTLS] Cleared rate limit entry for client\n");
}
```

---

## SNI-Aware mTLS Configuration

### 4. Per-Hostname mTLS Settings

**Location**: `loxilb-ebpf/common/sockproxy.c` (update SNI callback)

```c
/**
 * sni_servername_callback - SNI callback with per-hostname mTLS support
 * @ssl: SSL connection object
 * @al: Alert code (output parameter)
 * @arg: Proxy configuration
 * 
 * Returns: SSL_TLSEXT_ERR_OK on success, SSL_TLSEXT_ERR_ALERT_FATAL on error
 * 
 * Enhancement: Load per-hostname mTLS configuration from LL_DP_SNI_MTLS_MAP
 */
static int sni_servername_callback(SSL *ssl, int *al, void *arg)
{
    const char *servername = NULL;
    struct proxy_arg *proxy_arg = (struct proxy_arg *)arg;
    struct ssl_cert_entry_mtls_key key = {0};
    struct ssl_cert_entry_mtls *mtls_cfg = NULL;
    int ret;

    // Get SNI hostname from client hello
    servername = SSL_get_servername(ssl, TLSEXT_NAMETYPE_host_name);
    if (!servername || servername[0] == '\0') {
        // No SNI, use default configuration
        return SSL_TLSEXT_ERR_OK;
    }

    fprintf(stdout, "[SNI] Client requested hostname: %s\n", servername);

    // Existing SNI certificate loading logic... (unchanged)
    // Load host-specific certificate/key from /opt/loxilb/cert/<hostname>.{crt,key}

    // ========================================================================
    // SNI-Specific mTLS Configuration (NEW)
    // ========================================================================

    // Check if there's a per-hostname mTLS configuration
    strncpy(key.hostname, servername, sizeof(key.hostname) - 1);
    key.hostname[sizeof(key.hostname) - 1] = '\0';

    ret = llb_fetch_map_elem(LL_DP_SNI_MTLS_MAP, &key, (void **)&mtls_cfg);
    if (ret == 0 && mtls_cfg) {
        // Found hostname-specific mTLS config, apply it
        SSL_CTX *ctx = SSL_get_SSL_CTX(ssl);
        int verify_mode;

        switch (mtls_cfg->client_cert_mode) {
        case 1:  // Optional
            verify_mode = SSL_VERIFY_PEER;
            break;
        case 2:  // Required
            verify_mode = SSL_VERIFY_PEER | SSL_VERIFY_FAIL_IF_NO_PEER_CERT;
            break;
        default:
            verify_mode = SSL_VERIFY_NONE;
            break;
        }

        // Update SSL context verification mode
        SSL_CTX_set_verify(ctx, verify_mode, mtls_client_verify_callback);

        // Load hostname-specific client CA if specified
        if (mtls_cfg->client_ca_path[0] != '\0') {
            ret = SSL_CTX_load_verify_locations(ctx, mtls_cfg->client_ca_path, NULL);
            if (ret != 1) {
                fprintf(stderr, "[SNI mTLS] Failed to load CA for %s: %s\n",
                        servername, mtls_cfg->client_ca_path);
                *al = SSL_AD_INTERNAL_ERROR;
                return SSL_TLSEXT_ERR_ALERT_FATAL;
            }

            // Update client CA list
            STACK_OF(X509_NAME) *ca_list = SSL_load_client_CA_file(mtls_cfg->client_ca_path);
            if (ca_list) {
                SSL_CTX_set_client_CA_list(ctx, ca_list);
            }
        }

        // Store SNI-specific mTLS config for verification callback
        // (Use SSL_set_ex_data to pass mtls_cfg to callback)
        SSL_set_ex_data(ssl, ssl_mtls_cfg_index, mtls_cfg);

        fprintf(stdout, "[SNI mTLS] Applied hostname-specific mTLS config for %s: mode=%u\n",
                servername, mtls_cfg->client_cert_mode);
    }

    return SSL_TLSEXT_ERR_OK;
}
```

---

## Initialization and Cleanup

### 5. Module Initialization

**Location**: `loxilb-ebpf/common/sockproxy.c` (add to proxy initialization)

```c
/**
 * mtls_module_init - Initialize mTLS subsystem
 * 
 * Call this during proxy subsystem initialization
 */
void mtls_module_init(void)
{
    // Initialize SSL_CTX ex_data index for storing proxy_arg
    mtls_init_ssl_ctx_index();

    // Initialize SSL ex_data index for SNI mTLS config
    ssl_mtls_cfg_index = SSL_get_ex_new_index(0, NULL, NULL, NULL, NULL);
    if (ssl_mtls_cfg_index == -1) {
        fprintf(stderr, "[mTLS] Failed to allocate SSL ex_data index\n");
    }

    // Initialize rate limit map
    memset(rate_limit_map, 0, sizeof(rate_limit_map));

    fprintf(stdout, "[mTLS] Module initialized\n");
}

/**
 * mtls_module_cleanup - Cleanup mTLS subsystem
 * 
 * Call this during proxy shutdown
 */
void mtls_module_cleanup(void)
{
    // Clean up rate limit map
    pthread_mutex_destroy(&rate_limit_mutex);

    fprintf(stdout, "[mTLS] Module cleaned up\n");
}
```

---

**[← CGO Bridge](06_CGO_BRIDGE.md)** | **[Index](00_INDEX.md)** | **[Next: Backend mTLS Implementation →](08_BACKEND_MTLS.md)**
