# mTLS Backend Implementation

**Part 8 of 15** | [← Frontend mTLS](07_FRONTEND_MTLS.md) | [Index](00_INDEX.md) | [Next: Metrics & Monitoring →](09_METRICS_MONITORING.md)

---

## Overview

Backend mTLS implementation for verifying upstream server certificates and presenting client certificates to backends.

---

## Client SSL Context with mTLS

### 1. Client SSL Context Enhancement (loxilb-ebpf/common/sockproxy.c)

**Update existing `proxy_client_ssl_ctx_init` function**:

```c
/**
 * proxy_client_ssl_ctx_init - Initialize client-side SSL context with mTLS support
 * @arg: Proxy configuration (includes backend mTLS settings)
 * 
 * Enhancements:
 * - Enables backend server certificate verification (SSL_VERIFY_PEER)
 * - Loads custom backend CA bundle or uses system CA store
 * - Loads loxilb client certificate for backend authentication
 */
static SSL_CTX *proxy_client_ssl_ctx_init(struct proxy_arg *arg)
{
    SSL_CTX *ctx = NULL;
    int ret;

    // Create SSL context (TLS 1.2+ required)
    const SSL_METHOD *method = TLS_client_method();
    ctx = SSL_CTX_new(method);
    if (!ctx) {
        fprintf(stderr, "[Proxy] Failed to create client SSL context\n");
        ERR_print_errors_fp(stderr);
        return NULL;
    }

    // Set minimum TLS version
    SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);

    // ========================================================================
    // Backend Server Certificate Verification (NEW)
    // ========================================================================

    if (arg->backend_verify_cert) {
        // Enable peer verification
        SSL_CTX_set_verify(ctx, SSL_VERIFY_PEER, mtls_backend_verify_callback);
        SSL_CTX_set_verify_depth(ctx, MTLS_VERIFY_DEPTH_MAX);

        // Load backend CA bundle
        if (arg->backend_ca_path[0] != '\0') {
            ret = SSL_CTX_load_verify_locations(ctx, arg->backend_ca_path, NULL);
            if (ret != 1) {
                fprintf(stderr, "[mTLS] Failed to load backend CA: %s\n", 
                        arg->backend_ca_path);
                ERR_print_errors_fp(stderr);
                SSL_CTX_free(ctx);
                __sync_fetch_and_add(&global_stats.mtls_backend_verify_failures, 1);
                return NULL;
            }
            fprintf(stdout, "[mTLS] Loaded backend CA: %s\n", arg->backend_ca_path);
        } else {
            // Use system default CA store
            ret = SSL_CTX_set_default_verify_paths(ctx);
            if (ret != 1) {
                fprintf(stderr, "[mTLS] Failed to load system CA store\n");
                ERR_print_errors_fp(stderr);
                SSL_CTX_free(ctx);
                return NULL;
            }
            fprintf(stdout, "[mTLS] Using system CA store for backend verification\n");
        }

        // Store proxy_arg for callback access
        SSL_CTX_set_ex_data(ctx, ssl_ctx_proxy_arg_index, arg);

        fprintf(stdout, "[mTLS] Backend server certificate verification enabled\n");
    } else {
        // No verification (backward compatible default)
        SSL_CTX_set_verify(ctx, SSL_VERIFY_NONE, NULL);
    }

    // ========================================================================
    // Backend Client Certificate (mTLS to Backend)
    // ========================================================================

    if (arg->backend_client_cert_path[0] != '\0') {
        // Load loxilb's client certificate
        ret = SSL_CTX_use_certificate_chain_file(ctx, arg->backend_client_cert_path);
        if (ret != 1) {
            fprintf(stderr, "[mTLS] Failed to load backend client cert: %s\n",
                    arg->backend_client_cert_path);
            ERR_print_errors_fp(stderr);
            SSL_CTX_free(ctx);
            return NULL;
        }

        // Load loxilb's private key
        ret = SSL_CTX_use_PrivateKey_file(ctx, arg->backend_client_key_path, 
                                          SSL_FILETYPE_PEM);
        if (ret != 1) {
            fprintf(stderr, "[mTLS] Failed to load backend client key: %s\n",
                    arg->backend_client_key_path);
            ERR_print_errors_fp(stderr);
            SSL_CTX_free(ctx);
            return NULL;
        }

        // Verify certificate and key match
        ret = SSL_CTX_check_private_key(ctx);
        if (ret != 1) {
            fprintf(stderr, "[mTLS] Backend client cert and key do not match\n");
            ERR_print_errors_fp(stderr);
            SSL_CTX_free(ctx);
            return NULL;
        }

        fprintf(stdout, "[mTLS] Backend client certificate loaded: %s\n",
                arg->backend_client_cert_path);
    }

    // Set cipher suites (same as server-side)
    const char *cipher_list = 
        "ECDHE-ECDSA-AES256-GCM-SHA384:"
        "ECDHE-RSA-AES256-GCM-SHA384:"
        "ECDHE-ECDSA-CHACHA20-POLY1305:"
        "ECDHE-RSA-CHACHA20-POLY1305:"
        "ECDHE-ECDSA-AES128-GCM-SHA256:"
        "ECDHE-RSA-AES128-GCM-SHA256";
    SSL_CTX_set_cipher_list(ctx, cipher_list);

#ifdef TLS1_3_VERSION
    const char *ciphersuites = 
        "TLS_AES_256_GCM_SHA384:"
        "TLS_CHACHA20_POLY1305_SHA256:"
        "TLS_AES_128_GCM_SHA256";
    SSL_CTX_set_ciphersuites(ctx, ciphersuites);
#endif

    // Enable session resumption for performance
    SSL_CTX_set_session_cache_mode(ctx, SSL_SESS_CACHE_CLIENT);

    return ctx;
}
```

---

## Backend Verification Callback

### 2. Backend Server Certificate Verification

**Location**: `loxilb-ebpf/common/sockproxy.c` (add after frontend verification)

```c
/**
 * mtls_backend_verify_callback - Verify backend server certificate
 * @preverify_ok: OpenSSL pre-verification result
 * @x509_ctx: X509 store context
 * 
 * Returns: 1 to accept, 0 to reject
 */
static int mtls_backend_verify_callback(int preverify_ok, X509_STORE_CTX *x509_ctx)
{
    SSL *ssl = NULL;
    X509 *cert = NULL;
    int depth;

    ssl = X509_STORE_CTX_get_ex_data(x509_ctx, SSL_get_ex_data_X509_STORE_CTX_idx());
    depth = X509_STORE_CTX_get_error_depth(x509_ctx);
    cert = X509_STORE_CTX_get_current_cert(x509_ctx);

    if (!preverify_ok) {
        int err = X509_STORE_CTX_get_error(x509_ctx);
        const char *err_str = X509_verify_cert_error_string(err);
        
        X509_NAME *subject = X509_get_subject_name(cert);
        char subject_buf[512];
        X509_NAME_oneline(subject, subject_buf, sizeof(subject_buf));
        
        fprintf(stderr, "[mTLS] Backend cert verification failed at depth %d\n", depth);
        fprintf(stderr, "[mTLS]   Subject: %s\n", subject_buf);
        fprintf(stderr, "[mTLS]   Error: %s (code %d)\n", err_str, err);
        
        __sync_fetch_and_add(&global_stats.mtls_backend_verify_failures, 1);
        return 0;
    }

    // Success
    if (depth == 0) {
        __sync_fetch_and_add(&global_stats.mtls_backend_verify_success, 1);
        
        X509_NAME *subject = X509_get_subject_name(cert);
        char subject_buf[512];
        X509_NAME_oneline(subject, subject_buf, sizeof(subject_buf));
        fprintf(stdout, "[mTLS] Backend cert verified: %s\n", subject_buf);
    }

    return 1;
}
```

---

## SNI for Backend Connections

### 3. Backend SNI Support

**Location**: `loxilb-ebpf/common/sockproxy.c` (update backend connection logic)

```c
/**
 * proxy_connect_to_backend_ssl - Connect to backend with SSL/TLS + SNI
 * @ssl: SSL object
 * @backend_addr: Backend server address
 * @hostname: Hostname for SNI (from Host header or config)
 * 
 * Returns: 0 on success, negative on error
 */
static int proxy_connect_to_backend_ssl(SSL *ssl, 
                                         struct sockaddr_storage *backend_addr,
                                         const char *hostname)
{
    int ret;

    // Set SNI hostname for backend connection
    if (hostname && hostname[0] != '\0') {
        ret = SSL_set_tlsext_host_name(ssl, hostname);
        if (ret != 1) {
            fprintf(stderr, "[mTLS] Failed to set backend SNI: %s\n", hostname);
            return -1;
        }
        fprintf(stdout, "[mTLS] Set backend SNI: %s\n", hostname);
    }

    // Connect to backend (non-blocking socket assumed)
    int fd = SSL_get_fd(ssl);
    ret = connect(fd, (struct sockaddr *)backend_addr, sizeof(*backend_addr));
    if (ret < 0 && errno != EINPROGRESS) {
        fprintf(stderr, "[mTLS] Backend connect failed: %s\n", strerror(errno));
        return -1;
    }

    // Perform SSL handshake
    ret = SSL_connect(ssl);
    if (ret <= 0) {
        int ssl_err = SSL_get_error(ssl, ret);
        if (ssl_err == SSL_ERROR_WANT_READ || ssl_err == SSL_ERROR_WANT_WRITE) {
            // Non-blocking handshake in progress
            return -EAGAIN;
        }
        
        fprintf(stderr, "[mTLS] Backend SSL handshake failed: error %d\n", ssl_err);
        ERR_print_errors_fp(stderr);
        __sync_fetch_and_add(&global_stats.mtls_backend_verify_failures, 1);
        return -1;
    }

    fprintf(stdout, "[mTLS] Backend SSL connection established\n");
    return 0;
}
```

---

## Certificate Reloading

### 4. Dynamic Certificate Reload

**Location**: `loxilb-ebpf/common/sockproxy.c`

```c
/**
 * proxy_reload_ssl_ctx - Reload SSL context (e.g., after cert update)
 * @service_id: Service identifier
 * 
 * Returns: 0 on success, negative on error
 */
static int proxy_reload_ssl_ctx(uint32_t service_id)
{
    struct proxy_arg *arg = NULL;
    int ret;

    // Find service
    ret = proxy_find_entry_by_service_id(service_id, &arg);
    if (ret < 0) {
        return -ENOENT;
    }

    // Reload server SSL context
    if (arg->have_ssl) {
        if (arg->server_ssl_ctx) {
            SSL_CTX_free(arg->server_ssl_ctx);
        }
        arg->server_ssl_ctx = proxy_server_ssl_ctx_init(arg);
        if (!arg->server_ssl_ctx) {
            fprintf(stderr, "[mTLS] Failed to reload server SSL context\n");
            return -1;
        }
    }

    fprintf(stdout, "[mTLS] SSL context reloaded for service %u\n", service_id);
    return 0;
}

/**
 * proxy_reload_backend_ssl_ctx - Reload backend SSL context
 * @service_id: Service identifier
 * 
 * Returns: 0 on success, negative on error
 */
static int proxy_reload_backend_ssl_ctx(uint32_t service_id)
{
    struct proxy_arg *arg = NULL;
    int ret;

    ret = proxy_find_entry_by_service_id(service_id, &arg);
    if (ret < 0) {
        return -ENOENT;
    }

    // Reload client SSL context
    if (arg->have_epssl) {
        if (arg->client_ssl_ctx) {
            SSL_CTX_free(arg->client_ssl_ctx);
        }
        arg->client_ssl_ctx = proxy_client_ssl_ctx_init(arg);
        if (!arg->client_ssl_ctx) {
            fprintf(stderr, "[mTLS] Failed to reload backend SSL context\n");
            return -1;
        }
    }

    fprintf(stdout, "[mTLS] Backend SSL context reloaded for service %u\n", service_id);
    return 0;
}
```

---

## Error Handling

### 5. Enhanced Error Logging

**Location**: `loxilb-ebpf/common/sockproxy.c`

```c
/**
 * mtls_log_ssl_error - Log detailed SSL error information
 * @prefix: Log message prefix
 * @ssl: SSL object (NULL if not available)
 */
static void mtls_log_ssl_error(const char *prefix, SSL *ssl)
{
    unsigned long err;
    char err_buf[256];

    fprintf(stderr, "[mTLS] %s:\n", prefix);

    // Print OpenSSL error queue
    while ((err = ERR_get_error()) != 0) {
        ERR_error_string_n(err, err_buf, sizeof(err_buf));
        fprintf(stderr, "[mTLS]   %s\n", err_buf);
    }

    // Print SSL state if available
    if (ssl) {
        int state = SSL_get_state(ssl);
        fprintf(stderr, "[mTLS]   SSL state: %d\n", state);
    }
}
```

---

**[← Frontend mTLS](07_FRONTEND_MTLS.md)** | **[Index](00_INDEX.md)** | **[Next: Metrics & Monitoring →](09_METRICS_MONITORING.md)**
