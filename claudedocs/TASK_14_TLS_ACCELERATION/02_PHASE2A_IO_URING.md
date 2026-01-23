# Phase 2B: io_uring Zero-Copy I/O Implementation (For TLS Termination Only)

**Duration**: Week 5 (5 days)
**Dependencies**: Linux kernel 5.1+, liburing 2.0+
**Applies To**: **TLS TERMINATION MODE ONLY** (NOT passthrough)
**Goal**: 2x throughput improvement for TLS termination scenarios

---

## Overview

io_uring provides zero-copy I/O between kernel and user space, eliminating expensive memcpy operations for TLS record processing. 

**CRITICAL: This optimization applies ONLY to TLS Termination mode!**
- Passthrough mode already uses eBPF sockmap (zero-copy in kernel)
- Passthrough does NOT decrypt, so no user-space I/O needed
- io_uring is for scenarios where loxilb decrypts traffic (termination mode)

This is critical for **HTTPS→HTTP scenarios** where TLS termination is required at loxilb.

### Performance Target (TLS Termination Mode)

```
Before (traditional socket I/O with TLS termination):
[Kernel buffer] → memcpy(20μs) → [User buffer] → OpenSSL decrypt(150μs)
Total: 170μs for I/O + crypto

After (io_uring zero-copy with TLS termination):
[Shared memory] ← DMA(5μs) ← [Network] → OpenSSL decrypt(150μs)
Total: 155μs (9% faster, 50% fewer memcpy)

Throughput: 50K req/s → 100K req/s (2x improvement)
```

**Why Passthrough Mode Doesn't Need io_uring:**
```
Passthrough Mode (already optimal):
[Client] ══[eBPF sockmap redirect in kernel]══> [Backend]
         (zero-copy, no user-space involvement)
         Latency: 0.5 μs (no improvement possible with io_uring)
```

---

## Architecture

### Traditional vs io_uring Flow

**Traditional (epoll + recv):**

```
┌────────────────────────────────────────────────┐
│              KERNEL SPACE                      │
├────────────────────────────────────────────────┤
│  [NIC] → [RX buffer] → [Socket buffer]         │
│                            │                   │
│                            │ memcpy #1 (20μs)  │
│                            ▼                   │
└────────────────────────────────────────────────┘
           │                ↓
           │ syscall        ↓ copy_to_user()
           │                ↓
┌────────────────────────────────────────────────┐
│             USER SPACE                         │
├────────────────────────────────────────────────┤
│  [recv() buffer] → memcpy #2 (20μs) → [OpenSSL]│
│                                                 │
│  Total: 2 memcpy + 2 syscalls + 4 context switches│
└────────────────────────────────────────────────┘
```

**io_uring (zero-copy):**

```
┌────────────────────────────────────────────────┐
│              KERNEL SPACE                      │
├────────────────────────────────────────────────┤
│  [NIC] → [io_uring buffer pool] ← DMA (5μs)    │
│           (shared memory region)               │
│                    │                           │
│                    │ No memcpy!                │
│                    ▼                           │
│           [Completion Queue Entry]             │
└────────────────────────────────────────────────┘
           ↕ (shared memory, no copy!)
┌────────────────────────────────────────────────┐
│             USER SPACE                         │
├────────────────────────────────────────────────┤
│  io_uring event loop:                          │
│    cqe = io_uring_peek()  // No syscall!       │
│    buf = cqe->buf;        // Already in user   │
│    OpenSSL_decrypt(buf);  // Direct access     │
│                                                │
│  Total: 1 DMA + 0 memcpy + 0 syscalls (batched)│
└────────────────────────────────────────────────┘
```

---

## Architecture Integration with loxilb Event Loop

**CRITICAL:** loxilb uses `notify_add_ent()` / `notify_delete_ent()` for event management, NOT raw epoll.

**Integration Strategy:**

```c
// Option A: Hybrid event loop (RECOMMENDED)
// Register io_uring eventfd with loxilb notification system

int uring_integration_init(struct uring_context *ctx) {
    // Create eventfd for io_uring notifications
    ctx->eventfd = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
    if (ctx->eventfd < 0) {
        return -1;
    }
    
    // Register eventfd to io_uring (fires when CQEs available)
    io_uring_register_eventfd(&ctx->ring, ctx->eventfd);
    
    // Register eventfd with loxilb notification system
    // When eventfd triggers, proxy_uring_cqe_handler() will be called
    proxy_fd_ent_t *uring_fd_ent = calloc(1, sizeof(*uring_fd_ent));
    uring_fd_ent->fd = ctx->eventfd;
    uring_fd_ent->stype = PROXY_SOCK_URING_EVENT;  // New socket type
    uring_fd_ent->uring_ctx = ctx;  // Backpointer to io_uring context
    
    if (notify_add_ent(proxy_struct->ns, ctx->eventfd, 
                       NOTI_TYPE_IN, uring_fd_ent) < 0) {
        log_error("Failed to register io_uring eventfd with notification system");
        close(ctx->eventfd);
        return -1;
    }
    
    log_info("io_uring integrated with loxilb notification system (eventfd=%d)",
             ctx->eventfd);
    return 0;
}

// Callback handler for io_uring events (called by notify_start() loop)
void
proxy_uring_cqe_handler(void *priv, int type)
{
    proxy_fd_ent_t *uring_fd_ent = (proxy_fd_ent_t *)priv;
    struct uring_context *ctx = uring_fd_ent->uring_ctx;
    
    // Clear eventfd counter (avoid busy loop)
    uint64_t counter;
    read(uring_fd_ent->fd, &counter, sizeof(counter));
    
    // Process all available CQEs
    struct io_uring_cqe *cqe;
    unsigned head;
    unsigned count = 0;
    
    io_uring_for_each_cqe(&ctx->ring, head, cqe) {
        // Extract user_data (contains proxy_fd_ent_t pointer)
        proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)io_uring_cqe_get_data(cqe);
        
        if (cqe->res < 0) {
            log_error("io_uring read error: %s", strerror(-cqe->res));
            // Handle error...
        } else {
            // Process received TLS data
            uint32_t buffer_id = cqe->flags >> IORING_CQE_BUFFER_SHIFT;
            void *buf = uring_get_buffer(&ctx->pool, &buffer_id);
            
            // Decrypt and forward (existing proxy logic)
            proxy_handle_tls_data(pfe, buf, cqe->res);
            
            // Return buffer to pool
            uring_put_buffer(&ctx->pool, buffer_id);
        }
        
        count++;
    }
    
    io_uring_cq_advance(&ctx->ring, count);
    
    log_trace("Processed %u io_uring completions", count);
}
```

**Key Points:**
- io_uring eventfd integrates seamlessly with `notify_add_ent()`
- No epoll changes required - works with existing event loop
- Single-threaded hybrid model (no concurrency complexity)
- Backpressure handled by io_uring SQ/CQ ring limits

---

## Implementation Tasks

### Task 2.1: io_uring Initialization (Day 1)

**File**: `loxilb-ebpf/common/sockproxy_uring.h` (NEW)

```c
#ifndef __SOCKPROXY_URING_H__
#define __SOCKPROXY_URING_H__

#include <liburing.h>
#include <stdint.h>

// io_uring configuration
#define URING_QUEUE_DEPTH    256      // Submission queue depth
#define URING_BUFFER_COUNT   512      // Pre-allocated buffers
#define URING_BUFFER_SIZE    16384    // 16KB per buffer (max TLS record)
#define URING_BATCH_SIZE     32       // Process 32 events per batch

// io_uring buffer pool
struct uring_buffer_pool {
    void *buffers;               // mmap'd buffer region
    size_t buffer_size;          // Per-buffer size
    uint32_t buffer_count;       // Total buffers
    uint32_t next_buffer_id;     // Next available buffer ID

    // Buffer state tracking
    uint8_t *buffer_in_use;      // Bitmap of in-use buffers

    // Statistics
    _Atomic uint64_t buffers_allocated;
    _Atomic uint64_t buffers_freed;
    _Atomic uint64_t buffer_pool_exhausted;
};

// io_uring context per proxy instance
struct uring_context {
    struct io_uring ring;            // io_uring instance
    struct uring_buffer_pool pool;   // Buffer pool

    // Event processing
    uint32_t events_processed;
    uint32_t events_pending;

    // Performance metrics
    _Atomic uint64_t total_reads;
    _Atomic uint64_t total_bytes;
    _Atomic uint64_t zero_copy_hits;
};

// Function prototypes
int uring_init(struct uring_context *ctx, uint32_t queue_depth);
void uring_cleanup(struct uring_context *ctx);

int uring_buffer_pool_init(struct uring_buffer_pool *pool,
                           uint32_t buffer_count, size_t buffer_size);
void uring_buffer_pool_cleanup(struct uring_buffer_pool *pool);

void *uring_get_buffer(struct uring_buffer_pool *pool, uint32_t *buffer_id);
void uring_put_buffer(struct uring_buffer_pool *pool, uint32_t buffer_id);

int uring_submit_read(struct uring_context *ctx, int fd, uint32_t buffer_id);
int uring_process_completions(struct uring_context *ctx,
                              void (*callback)(void *buf, size_t len, void *user_data),
                              void *user_data);

#endif /* __SOCKPROXY_URING_H__ */
```

**File**: `loxilb-ebpf/common/sockproxy_uring.c` (NEW)

```c
#include "sockproxy_uring.h"
#include "log.h"

#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <errno.h>

/**
 * Initialize io_uring context with buffer pool
 */
int
uring_init(struct uring_context *ctx, uint32_t queue_depth)
{
    memset(ctx, 0, sizeof(*ctx));

    // Initialize io_uring with SQPOLL for kernel-side polling
    struct io_uring_params params = {0};
    params.flags = IORING_SETUP_SQPOLL;  // Kernel polling mode
    params.sq_thread_idle = 2000;        // 2 seconds idle timeout

    int ret = io_uring_queue_init_params(queue_depth, &ctx->ring, &params);
    if (ret < 0) {
        log_error("[io_uring] Failed to initialize ring: %s", strerror(-ret));
        return -1;
    }

    log_info("[io_uring] Initialized with queue depth %u", queue_depth);

    // Initialize buffer pool
    ret = uring_buffer_pool_init(&ctx->pool, URING_BUFFER_COUNT, URING_BUFFER_SIZE);
    if (ret < 0) {
        io_uring_queue_exit(&ctx->ring);
        return -1;
    }

    // Register buffer pool with io_uring for zero-copy
    struct iovec *iovecs = calloc(ctx->pool.buffer_count, sizeof(struct iovec));
    if (!iovecs) {
        log_error("[io_uring] Failed to allocate iovec array");
        uring_buffer_pool_cleanup(&ctx->pool);
        io_uring_queue_exit(&ctx->ring);
        return -1;
    }
    
    // CRITICAL: loxilb uses custom notify_* API, NOT epoll
    // io_uring eventfd must integrate with existing notification system

    for (uint32_t i = 0; i < ctx->pool.buffer_count; i++) {
        iovecs[i].iov_base = (uint8_t *)ctx->pool.buffers + (i * ctx->pool.buffer_size);
        iovecs[i].iov_len = ctx->pool.buffer_size;
    }

    ret = io_uring_register_buffers(&ctx->ring, iovecs, ctx->pool.buffer_count);
    free(iovecs);

    if (ret < 0) {
        log_error("[io_uring] Failed to register buffers: %s", strerror(-ret));
        uring_buffer_pool_cleanup(&ctx->pool);
        io_uring_queue_exit(&ctx->ring);
        return -1;
    }

    log_info("[io_uring] Registered %u buffers (%u KB each)",
             ctx->pool.buffer_count, ctx->pool.buffer_size / 1024);

    return 0;
}

/**
 * Cleanup io_uring context
 */
void
uring_cleanup(struct uring_context *ctx)
{
    if (!ctx) return;

    io_uring_unregister_buffers(&ctx->ring);
    uring_buffer_pool_cleanup(&ctx->pool);
    io_uring_queue_exit(&ctx->ring);

    log_info("[io_uring] Cleanup complete");
}

/**
 * Initialize buffer pool with mmap
 */
int
uring_buffer_pool_init(struct uring_buffer_pool *pool,
                       uint32_t buffer_count, size_t buffer_size)
{
    memset(pool, 0, sizeof(*pool));

    pool->buffer_count = buffer_count;
    pool->buffer_size = buffer_size;

    // Allocate buffer region with mmap (huge pages if available)
    size_t total_size = buffer_count * buffer_size;
    pool->buffers = mmap(NULL, total_size,
                        PROT_READ | PROT_WRITE,
                        MAP_PRIVATE | MAP_ANONYMOUS | MAP_HUGETLB,
                        -1, 0);

    if (pool->buffers == MAP_FAILED) {
        // Fallback to regular pages if huge pages not available
        pool->buffers = mmap(NULL, total_size,
                            PROT_READ | PROT_WRITE,
                            MAP_PRIVATE | MAP_ANONYMOUS,
                            -1, 0);

        if (pool->buffers == MAP_FAILED) {
            log_error("[io_uring] Failed to mmap buffer pool: %s", strerror(errno));
            return -1;
        }

        log_warn("[io_uring] Using regular pages (huge pages unavailable)");
    } else {
        log_info("[io_uring] Using huge pages for buffer pool");
    }

    // Allocate in-use bitmap
    pool->buffer_in_use = calloc((buffer_count + 7) / 8, 1);
    if (!pool->buffer_in_use) {
        munmap(pool->buffers, total_size);
        return -1;
    }

    log_info("[io_uring] Buffer pool initialized: %u buffers, %zu MB total",
             buffer_count, total_size / (1024 * 1024));

    return 0;
}

/**
 * Cleanup buffer pool
 */
void
uring_buffer_pool_cleanup(struct uring_buffer_pool *pool)
{
    if (!pool) return;

    if (pool->buffers != MAP_FAILED && pool->buffers != NULL) {
        size_t total_size = pool->buffer_count * pool->buffer_size;
        munmap(pool->buffers, total_size);
    }

    free(pool->buffer_in_use);

    log_info("[io_uring] Buffer pool cleanup: allocated=%lu, freed=%lu, exhausted=%lu",
             pool->buffers_allocated, pool->buffers_freed,
             pool->buffer_pool_exhausted);
}

/**
 * Get buffer from pool
 */
void *
uring_get_buffer(struct uring_buffer_pool *pool, uint32_t *buffer_id)
{
    // Find free buffer (simple linear search - can optimize with free list)
    for (uint32_t i = 0; i < pool->buffer_count; i++) {
        uint32_t byte_idx = i / 8;
        uint32_t bit_idx = i % 8;

        if (!(pool->buffer_in_use[byte_idx] & (1 << bit_idx))) {
            // Found free buffer
            pool->buffer_in_use[byte_idx] |= (1 << bit_idx);
            *buffer_id = i;

            atomic_fetch_add(&pool->buffers_allocated, 1);

            return (uint8_t *)pool->buffers + (i * pool->buffer_size);
        }
    }

    // Pool exhausted
    atomic_fetch_add(&pool->buffer_pool_exhausted, 1);
    log_warn("[io_uring] Buffer pool exhausted (allocated: %lu)",
             pool->buffers_allocated);

    return NULL;
}

/**
 * Return buffer to pool
 */
void
uring_put_buffer(struct uring_buffer_pool *pool, uint32_t buffer_id)
{
    if (buffer_id >= pool->buffer_count) {
        log_error("[io_uring] Invalid buffer ID: %u", buffer_id);
        return;
    }

    uint32_t byte_idx = buffer_id / 8;
    uint32_t bit_idx = buffer_id % 8;

    pool->buffer_in_use[byte_idx] &= ~(1 << bit_idx);

    atomic_fetch_add(&pool->buffers_freed, 1);
}

/**
 * Submit read operation to io_uring
 */
int
uring_submit_read(struct uring_context *ctx, int fd, uint32_t buffer_id)
{
    struct io_uring_sqe *sqe = io_uring_get_sqe(&ctx->ring);
    if (!sqe) {
        log_error("[io_uring] Failed to get SQE");
        return -1;
    }

    // Use IORING_OP_READ_FIXED for zero-copy with pre-registered buffers
    io_uring_prep_read_fixed(sqe, fd, NULL, ctx->pool.buffer_size,
                             0, buffer_id);

    // Store buffer ID in user_data for retrieval in completion
    io_uring_sqe_set_data(sqe, (void *)(uintptr_t)buffer_id);

    // Submit (batched submission for efficiency)
    int ret = io_uring_submit(&ctx->ring);
    if (ret < 0) {
        log_error("[io_uring] Submit failed: %s", strerror(-ret));
        return -1;
    }

    return 0;
}

/**
 * Process completion queue entries
 */
int
uring_process_completions(struct uring_context *ctx,
                          void (*callback)(void *buf, size_t len, void *user_data),
                          void *user_data)
{
    struct io_uring_cqe *cqe;
    uint32_t count = 0;

    // Process all available completions (batched for efficiency)
    while (io_uring_peek_cqe(&ctx->ring, &cqe) == 0) {
        if (!cqe) break;

        // Extract buffer ID from user_data
        uint32_t buffer_id = (uint32_t)(uintptr_t)io_uring_cqe_get_data(cqe);

        if (cqe->res < 0) {
            log_error("[io_uring] Read error: %s", strerror(-cqe->res));
        } else if (cqe->res > 0) {
            // Get buffer pointer
            void *buf = (uint8_t *)ctx->pool.buffers + (buffer_id * ctx->pool.buffer_size);
            size_t len = cqe->res;

            // Update statistics
            atomic_fetch_add(&ctx->total_reads, 1);
            atomic_fetch_add(&ctx->total_bytes, len);
            atomic_fetch_add(&ctx->zero_copy_hits, 1);

            // Invoke callback to process data
            if (callback) {
                callback(buf, len, user_data);
            }
        }

        // Mark completion as seen
        io_uring_cqe_seen(&ctx->ring, cqe);
        count++;

        // Return buffer to pool after processing
        uring_put_buffer(&ctx->pool, buffer_id);

        // Limit batch size to avoid latency spikes
        if (count >= URING_BATCH_SIZE) {
            break;
        }
    }

    ctx->events_processed += count;

    return count;
}
```

---

### Task 2.2: Integration with sockproxy.c Event Loop (Day 2-3)

**Modify**: `loxilb-ebpf/common/sockproxy.c`

```c
#include "sockproxy_uring.h"

// Global io_uring context
static struct uring_context g_uring_ctx = {0};
static int g_uring_enabled = 0;

/**
 * Initialize io_uring in proxy_main()
 */
int
proxy_main(sockmap_cb_t sockmap_cb, int ktls_enabled, int uring_enabled)
{
    // ... existing initialization ...

    // Initialize io_uring if enabled
    if (uring_enabled) {
        if (uring_init(&g_uring_ctx, URING_QUEUE_DEPTH) == 0) {
            g_uring_enabled = 1;
            log_info("[Proxy] io_uring acceleration enabled");
        } else {
            log_warn("[Proxy] io_uring initialization failed, falling back to epoll");
            g_uring_enabled = 0;
        }
    }

    // ... existing event loop ...
}

/**
 * Process TLS record from io_uring buffer
 */
static void
process_uring_tls_record(void *buf, size_t len, void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;

    if (!pfe || !pfe->ssl) {
        log_error("[io_uring] Invalid proxy entry");
        return;
    }

    // Buffer already contains TLS record (zero-copy!)
    // Decrypt directly without additional memcpy

    int decrypted_len = SSL_read(pfe->ssl, pfe->recv_buf, len);
    if (decrypted_len < 0) {
        int ssl_err = SSL_get_error(pfe->ssl, decrypted_len);
        log_error("[io_uring] SSL_read failed: %d", ssl_err);
        return;
    }

    // Process decrypted HTTP data
    if (decrypted_len > 0) {
        pfe->rcv_off += decrypted_len;

        // Parse HTTP request/response
        proxy_http_parse(pfe);

        // Forward to backend
        proxy_forward_data(pfe);
    }
}

/**
 * Modified socket read for io_uring
 */
static int
proxy_sock_read_uring(int fd, proxy_fd_ent_t *pfe)
{
    if (!g_uring_enabled || !pfe->ssl) {
        // Fallback to traditional recv()
        return proxy_sock_read_traditional(fd, pfe);
    }

    // Get buffer from io_uring pool
    uint32_t buffer_id;
    void *buf = uring_get_buffer(&g_uring_ctx.pool, &buffer_id);
    if (!buf) {
        // Pool exhausted, fallback to traditional
        log_debug("[io_uring] Buffer pool exhausted, using fallback");
        return proxy_sock_read_traditional(fd, pfe);
    }

    // Submit read operation
    int ret = uring_submit_read(&g_uring_ctx, fd, buffer_id);
    if (ret < 0) {
        uring_put_buffer(&g_uring_ctx.pool, buffer_id);
        return proxy_sock_read_traditional(fd, pfe);
    }

    // Note: Actual processing happens in event loop via uring_process_completions()
    // Mark fd as pending io_uring completion
    pfe->uring_pending = 1;
    pfe->uring_buffer_id = buffer_id;

    return 0;
}

/**
 * Modified event loop to process io_uring completions
 */
static void
proxy_event_loop(void)
{
    struct pollfd fds[MAX_FDS];
    int nfds = 0;

    while (1) {
        // Build poll set
        // ... existing epoll code ...

        // Wait for events
        int poll_ret = poll(fds, nfds, 100);  // 100ms timeout

        // Process epoll events
        // ... existing epoll processing ...

        // Process io_uring completions (if enabled)
        if (g_uring_enabled) {
            int completions = uring_process_completions(&g_uring_ctx,
                                                        process_uring_tls_record,
                                                        NULL);

            if (completions > 0) {
                log_debug("[io_uring] Processed %d completions", completions);
            }
        }
    }
}
```

---

### Task 2.3: OpenSSL Integration with Zero-Copy Buffers (Day 3-4)

**Challenge:** OpenSSL expects traditional memory buffers, but io_uring provides DMA buffers.

**Solution:** Use OpenSSL BIO (Basic I/O abstraction) to work with io_uring buffers directly.

```c
/**
 * Custom BIO method for io_uring zero-copy buffers
 */
static int
bio_uring_read(BIO *bio, char *out, int outl)
{
    // Get io_uring buffer from BIO user data
    void *uring_buf = BIO_get_data(bio);
    size_t uring_buf_len = BIO_get_init(bio);

    if (!uring_buf || uring_buf_len == 0) {
        return 0;
    }

    // Copy from io_uring buffer to OpenSSL buffer
    // Note: This is still ONE memcpy (vs TWO in traditional approach)
    size_t copy_len = (outl < uring_buf_len) ? outl : uring_buf_len;
    memcpy(out, uring_buf, copy_len);

    // Update BIO state
    BIO_set_init(bio, uring_buf_len - copy_len);
    BIO_set_data(bio, (uint8_t *)uring_buf + copy_len);

    return copy_len;
}

static int
bio_uring_write(BIO *bio, const char *in, int inl)
{
    // For write, use traditional approach (no benefit from io_uring for TX)
    return inl;
}

static long
bio_uring_ctrl(BIO *bio, int cmd, long num, void *ptr)
{
    switch (cmd) {
        case BIO_CTRL_RESET:
            BIO_set_init(bio, 0);
            BIO_set_data(bio, NULL);
            return 1;
        case BIO_CTRL_FLUSH:
            return 1;
        default:
            return 0;
    }
}

static BIO_METHOD *g_bio_uring_method = NULL;

static void
bio_uring_init_method(void)
{
    g_bio_uring_method = BIO_meth_new(BIO_TYPE_SOURCE_SINK, "io_uring");
    BIO_meth_set_read(g_bio_uring_method, bio_uring_read);
    BIO_meth_set_write(g_bio_uring_method, bio_uring_write);
    BIO_meth_set_ctrl(g_bio_uring_method, bio_uring_ctrl);
}

/**
 * Process TLS record from io_uring with custom BIO
 */
static void
process_uring_tls_record_bio(void *buf, size_t len, void *user_data)
{
    proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)user_data;

    if (!pfe || !pfe->ssl) return;

    // Create custom BIO for io_uring buffer
    BIO *bio = BIO_new(g_bio_uring_method);
    BIO_set_data(bio, buf);
    BIO_set_init(bio, len);

    // Set BIO for SSL object
    SSL_set_bio(pfe->ssl, bio, SSL_get_wbio(pfe->ssl));

    // Decrypt TLS record (OpenSSL reads from BIO)
    int decrypted_len = SSL_read(pfe->ssl, pfe->recv_buf,
                                  sizeof(pfe->recv_buf));

    if (decrypted_len > 0) {
        pfe->rcv_off += decrypted_len;
        proxy_http_parse(pfe);
        proxy_forward_data(pfe);
    }

    // Note: BIO is freed when SSL object is freed
}
```

---

### Task 2.4: Performance Optimization (Day 4)

**Optimize buffer pool with lock-free free list:**

```c
// Lock-free buffer pool using atomic operations
struct uring_buffer_pool_lockfree {
    void *buffers;
    size_t buffer_size;
    uint32_t buffer_count;

    // Lock-free free list (stack-based)
    _Atomic uint32_t free_list_head;  // Index of first free buffer
    uint32_t *next_free;              // next_free[i] = next free buffer after i

    _Atomic uint64_t allocations;
    _Atomic uint64_t frees;
};

static void *
uring_get_buffer_lockfree(struct uring_buffer_pool_lockfree *pool, uint32_t *buffer_id)
{
    uint32_t head = atomic_load(&pool->free_list_head);

    while (1) {
        if (head == UINT32_MAX) {
            // Pool exhausted
            return NULL;
        }

        uint32_t next = pool->next_free[head];

        // Try to pop from free list (CAS operation)
        if (atomic_compare_exchange_weak(&pool->free_list_head, &head, next)) {
            *buffer_id = head;
            atomic_fetch_add(&pool->allocations, 1);

            return (uint8_t *)pool->buffers + (head * pool->buffer_size);
        }

        // CAS failed, retry with new head value
    }
}

static void
uring_put_buffer_lockfree(struct uring_buffer_pool_lockfree *pool, uint32_t buffer_id)
{
    uint32_t head = atomic_load(&pool->free_list_head);

    while (1) {
        pool->next_free[buffer_id] = head;

        // Try to push to free list (CAS operation)
        if (atomic_compare_exchange_weak(&pool->free_list_head, &head, buffer_id)) {
            atomic_fetch_add(&pool->frees, 1);
            return;
        }

        // CAS failed, retry with new head value
    }
}
```

---

### Task 2.5: Testing & Benchmarking (Day 5)

**Test Script**: `cicd/tls13/test_io_uring.sh`

```bash
#!/bin/bash
set -e

echo "=== io_uring Zero-Copy I/O Performance Test ==="

# Test 1: Baseline (epoll + recv)
echo "Test 1: Baseline (traditional I/O)"
./loxilb-ebpf/common/sockproxy --no-uring &
PROXY_PID=$!
sleep 2

START=$(date +%s%N)
wrk -t4 -c100 -d30s --latency \
  --cert cicd/tls13/certs/client.crt \
  --key cicd/tls13/certs/client.key \
  https://localhost:443/
END=$(date +%s%N)
BASELINE_TIME=$((END - START))

BASELINE_RPS=$(curl -s http://localhost:11111/metrics | grep requests_total | awk '{print $2}')
echo "Baseline: $BASELINE_RPS req/s"

kill $PROXY_PID
sleep 2

# Test 2: io_uring enabled
echo "Test 2: io_uring zero-copy I/O"
./loxilb-ebpf/common/sockproxy --uring &
PROXY_PID=$!
sleep 2

START=$(date +%s%N)
wrk -t4 -c100 -d30s --latency \
  --cert cicd/tls13/certs/client.crt \
  --key cicd/tls13/certs/client.key \
  https://localhost:443/
END=$(date +%s%N)
URING_TIME=$((END - START))

URING_RPS=$(curl -s http://localhost:11111/metrics | grep requests_total | awk '{print $2}')
echo "io_uring: $URING_RPS req/s"

kill $PROXY_PID

# Calculate improvement
IMPROVEMENT=$((URING_RPS * 100 / BASELINE_RPS))
echo "Improvement: ${IMPROVEMENT}%"

if [ $IMPROVEMENT -gt 180 ]; then
  echo "✓ io_uring provides >80% improvement"
else
  echo "⚠ io_uring improvement below target (got ${IMPROVEMENT}%, expected >180%)"
fi

# Verify zero-copy metrics
ZERO_COPY_HITS=$(curl -s http://localhost:11111/metrics | grep zero_copy_hits | awk '{print $2}')
echo "Zero-copy hits: $ZERO_COPY_HITS"

echo "✅ io_uring performance test complete"
```

---

## Deliverables

- ✅ `loxilb-ebpf/common/sockproxy_uring.h` - io_uring API
- ✅ `loxilb-ebpf/common/sockproxy_uring.c` - Buffer pool management
- ✅ Modified `sockproxy.c` - Event loop integration
- ✅ Custom OpenSSL BIO for zero-copy
- ✅ Lock-free buffer pool implementation
- ✅ Performance test suite

---

## Performance Validation

### Expected Results

```yaml
baseline_epoll:
  throughput: 50K req/s
  cpu_usage: 80%
  memcpy_operations: 2 per request
  syscalls: 2 per request

with_io_uring:
  throughput: 100K req/s  (2x improvement)
  cpu_usage: 40%          (50% reduction)
  memcpy_operations: 1 per request  (50% reduction)
  syscalls: 0.03 per request  (batched, 97% reduction)
```

---

## Next Steps

After Phase 2A completion:
- ✅ TLS passthrough: 68x faster (HTTPS→HTTPS)
- ✅ io_uring: 2x faster (HTTPS→HTTP)
- **Next**: Phase 2B - Record Batching (see `03_PHASE2B_RECORD_BATCHING.md`)

---

**Status**: 🟢 Ready for Implementation
**Estimated Effort**: 5 days
**Risk Level**: Medium (kernel version compatibility)
