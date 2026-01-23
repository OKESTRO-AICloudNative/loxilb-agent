/**
 * sockmap_race_condition_demo.c
 *
 * Demonstrates the fundamental race conditions between eBPF sockmap and
 * userspace backpressure system.
 *
 * COMPILATION:
 *   gcc -o sockmap_demo sockmap_race_condition_demo.c -lpthread
 *
 * USAGE:
 *   ./sockmap_demo --scenario <1|2|3>
 *
 * SCENARIOS:
 *   1. Data loss due to ENOBUFS (sockmap buffer full, no fallback)
 *   2. Out-of-order delivery (sockmap bypass during cache drain)
 *   3. Backpressure ineffective (kernel continues accepting despite EPOLLIN disable)
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <pthread.h>
#include <sys/epoll.h>
#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <errno.h>
#include <time.h>
#include <stdbool.h>
#include <stdatomic.h>

// Simulated sockmap behavior flags
#define SOCKMAP_ENABLED 1
#define BACKPRESSURE_THRESHOLD (768 * 1024)  // 768KB (chunked threshold)
#define KERNEL_BUFFER_SIZE (32 * 1024)       // Typical socket buffer size

// Packet sequence tracking
typedef struct {
    uint32_t seq_num;
    uint32_t chunk_size;
    char data[4096];
} packet_t;

// Cache queue entry (userspace buffering)
typedef struct cache_entry {
    packet_t packet;
    struct cache_entry *next;
} cache_entry_t;

// Connection state (simplified proxy_fd_ent)
typedef struct {
    int client_fd;
    int backend_fd;

    // Cache state
    cache_entry_t *cache_head;
    size_t cache_total_size;
    int cache_backpressure;
    int cache_draining;

    // Sockmap state
    int sockmap_registered;

    // Flow control
    int read_paused;
    int epollin_disabled;

    // Statistics
    atomic_uint_fast64_t packets_via_sockmap;
    atomic_uint_fast64_t packets_via_userspace;
    atomic_uint_fast64_t packets_dropped;
    atomic_uint_fast64_t packets_reordered;

    pthread_mutex_t cache_lock;
    pthread_mutex_t state_lock;
} connection_t;

// Kernel buffer simulation (represents socket send buffer)
typedef struct {
    char buffer[KERNEL_BUFFER_SIZE];
    size_t used;
    pthread_mutex_t lock;
} kernel_buffer_t;

// Global state
static kernel_buffer_t g_backend_kernel_buffer = { .used = 0 };
static bool g_slow_backend = false;  // Simulate slow backend drain

//-----------------------------------------------------------------------------
// Helper Functions
//-----------------------------------------------------------------------------

static uint64_t get_time_us() {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000 + ts.tv_nsec / 1000;
}

static void print_stats(connection_t *conn) {
    printf("\n=== Connection Statistics ===\n");
    printf("Packets via sockmap:    %lu\n",
           atomic_load(&conn->packets_via_sockmap));
    printf("Packets via userspace:  %lu\n",
           atomic_load(&conn->packets_via_userspace));
    printf("Packets dropped:        %lu ❌\n",
           atomic_load(&conn->packets_dropped));
    printf("Packets reordered:      %lu ❌\n",
           atomic_load(&conn->packets_reordered));
    printf("Cache size:             %zu bytes\n", conn->cache_total_size);
    printf("Backpressure active:    %s\n",
           conn->cache_backpressure ? "YES" : "NO");
    printf("============================\n\n");
}

//-----------------------------------------------------------------------------
// Simulated Kernel Sockmap Functions
//-----------------------------------------------------------------------------

/**
 * Simulates bpf_sk_redirect_map() - kernel-space packet redirection
 *
 * This runs in kernel context (simulated), NOT userspace.
 * Key point: Userspace has ZERO visibility into this!
 */
static int kernel_sockmap_redirect(packet_t *pkt, kernel_buffer_t *backend_buf) {
    pthread_mutex_lock(&backend_buf->lock);

    size_t pkt_size = sizeof(packet_t);

    // Check if kernel buffer has space
    if (backend_buf->used + pkt_size > KERNEL_BUFFER_SIZE) {
        pthread_mutex_unlock(&backend_buf->lock);
        // CRITICAL: Kernel returns ENOBUFS, packet is LOST
        // Userspace never sees this packet!
        return -ENOBUFS;
    }

    // Copy packet directly to backend socket buffer (zero-copy in real kernel)
    memcpy(backend_buf->buffer + backend_buf->used, pkt, pkt_size);
    backend_buf->used += pkt_size;

    pthread_mutex_unlock(&backend_buf->lock);
    return 0;  // Success
}

/**
 * Simulates slow backend draining kernel buffer
 */
static void* backend_drain_thread(void *arg) {
    kernel_buffer_t *buf = (kernel_buffer_t*)arg;

    while (1) {
        pthread_mutex_lock(&buf->lock);

        if (buf->used > 0) {
            // Simulate slow backend: drain only 1KB per cycle
            size_t drain_size = g_slow_backend ? 1024 : KERNEL_BUFFER_SIZE;
            drain_size = (drain_size < buf->used) ? drain_size : buf->used;

            // Move remaining data forward
            memmove(buf->buffer, buf->buffer + drain_size, buf->used - drain_size);
            buf->used -= drain_size;
        }

        pthread_mutex_unlock(&buf->lock);

        // Simulate backend processing time
        usleep(g_slow_backend ? 100000 : 1000);  // 100ms slow, 1ms fast
    }

    return NULL;
}

//-----------------------------------------------------------------------------
// Userspace Cache Functions (Existing Backpressure System)
//-----------------------------------------------------------------------------

static int userspace_add_cache(connection_t *conn, packet_t *pkt) {
    pthread_mutex_lock(&conn->cache_lock);

    // Allocate cache entry
    cache_entry_t *entry = malloc(sizeof(cache_entry_t));
    if (!entry) {
        pthread_mutex_unlock(&conn->cache_lock);
        return -ENOMEM;
    }

    memcpy(&entry->packet, pkt, sizeof(packet_t));
    entry->next = NULL;

    // Add to tail (FIFO)
    cache_entry_t **tail = &conn->cache_head;
    while (*tail) {
        tail = &(*tail)->next;
    }
    *tail = entry;

    conn->cache_total_size += sizeof(packet_t);

    // Check backpressure threshold
    if (conn->cache_total_size >= BACKPRESSURE_THRESHOLD &&
        !conn->cache_backpressure) {

        conn->cache_backpressure = 1;
        printf("⚠️  [BACKPRESSURE] Activated at %zu bytes\n",
               conn->cache_total_size);

        // CRITICAL: Disable EPOLLIN on source (client)
        conn->read_paused = 1;
        conn->epollin_disabled = 1;
        printf("🛑 [EPOLLIN] Disabled on client FD (source reads paused)\n");
    }

    pthread_mutex_unlock(&conn->cache_lock);
    return 0;
}

static int userspace_drain_cache(connection_t *conn) {
    pthread_mutex_lock(&conn->cache_lock);

    // Set draining flag (prevents bypass)
    conn->cache_draining = 1;

    cache_entry_t *curr = conn->cache_head;
    int drained_count = 0;

    while (curr) {
        // Try to send to backend kernel buffer
        pthread_mutex_lock(&g_backend_kernel_buffer.lock);

        size_t pkt_size = sizeof(packet_t);
        if (g_backend_kernel_buffer.used + pkt_size <= KERNEL_BUFFER_SIZE) {
            // Space available, send packet
            memcpy(g_backend_kernel_buffer.buffer + g_backend_kernel_buffer.used,
                   &curr->packet, pkt_size);
            g_backend_kernel_buffer.used += pkt_size;

            pthread_mutex_unlock(&g_backend_kernel_buffer.lock);

            // Remove from cache
            cache_entry_t *next = curr->next;
            free(curr);
            curr = next;

            conn->cache_total_size -= pkt_size;
            drained_count++;
        } else {
            // Buffer full, stop draining
            pthread_mutex_unlock(&g_backend_kernel_buffer.lock);
            printf("⏸️  [DRAIN_PAUSED] Backend buffer full, cache_draining flag STAYS SET\n");
            break;
        }
    }

    conn->cache_head = curr;

    // Check if fully drained
    if (!curr) {
        conn->cache_draining = 0;
        printf("✅ [DRAIN_COMPLETE] Cache fully drained, cache_draining = 0\n");

        // Release backpressure if below threshold
        if (conn->cache_total_size == 0 && conn->cache_backpressure) {
            conn->cache_backpressure = 0;
            conn->read_paused = 0;
            conn->epollin_disabled = 0;
            printf("🔓 [BACKPRESSURE] Released, re-enabled EPOLLIN\n");
        }
    }

    pthread_mutex_unlock(&conn->cache_lock);
    return drained_count;
}

//-----------------------------------------------------------------------------
// Scenario Demonstrations
//-----------------------------------------------------------------------------

/**
 * SCENARIO 1: Data Loss Due to ENOBUFS
 *
 * Demonstrates:
 * - Sockmap registered (HTTP→HTTP plaintext)
 * - Backend slower than client (buffer fills up)
 * - Sockmap returns ENOBUFS → packet dropped
 * - No fallback to userspace cache
 */
static void demo_scenario1_data_loss(void) {
    printf("\n╔═══════════════════════════════════════════════════════════╗\n");
    printf("║ SCENARIO 1: Data Loss Due to ENOBUFS                     ║\n");
    printf("╚═══════════════════════════════════════════════════════════╝\n\n");

    g_slow_backend = true;  // Enable slow backend

    connection_t conn = {
        .sockmap_registered = 1,  // Sockmap is active
        .cache_backpressure = 0,
        .cache_draining = 0,
        .read_paused = 0,
        .cache_head = NULL,
        .cache_total_size = 0
    };

    pthread_mutex_init(&conn.cache_lock, NULL);
    pthread_mutex_init(&conn.state_lock, NULL);
    pthread_mutex_init(&g_backend_kernel_buffer.lock, NULL);

    // Start backend drain thread (slow)
    pthread_t drain_tid;
    pthread_create(&drain_tid, NULL, backend_drain_thread, &g_backend_kernel_buffer);

    printf("Setup:\n");
    printf("  - Sockmap registered: YES\n");
    printf("  - Backend speed: SLOW (100ms per 1KB)\n");
    printf("  - Client sending: 100KB total (100 packets)\n\n");

    printf("Timeline:\n");

    // Send packets (client → proxy)
    for (int i = 0; i < 100; i++) {
        packet_t pkt = {
            .seq_num = i,
            .chunk_size = 1024
        };
        snprintf(pkt.data, sizeof(pkt.data), "Packet %d data", i);

        // CRITICAL: Sockmap tries kernel path FIRST
        int ret = kernel_sockmap_redirect(&pkt, &g_backend_kernel_buffer);

        if (ret == 0) {
            // Success via sockmap
            atomic_fetch_add(&conn.packets_via_sockmap, 1);

            if (i < 5 || i % 20 == 0) {
                printf("  [%3d] ✅ Sockmap redirect success (kernel buffer: %zu/%d)\n",
                       i, g_backend_kernel_buffer.used, KERNEL_BUFFER_SIZE);
            }
        } else if (ret == -ENOBUFS) {
            // PROBLEM: Kernel buffer full, sockmap returns ENOBUFS
            // Current code has NO FALLBACK, packet is LOST!
            atomic_fetch_add(&conn.packets_dropped, 1);

            printf("  [%3d] ❌ ENOBUFS! Kernel buffer full (%zu/%d) → PACKET DROPPED\n",
                   i, g_backend_kernel_buffer.used, KERNEL_BUFFER_SIZE);
            printf("         └─> No fallback to userspace cache (sockmap-only path)\n");
        }

        usleep(1000);  // 1ms between packets (1MB/s client speed)
    }

    sleep(1);  // Let backend drain finish

    print_stats(&conn);

    printf("Analysis:\n");
    printf("  ❌ CRITICAL BUG: Packets dropped when kernel buffer full\n");
    printf("  ❌ No fallback to userspace cache implemented\n");
    printf("  ❌ Silent data loss (application never knows)\n");
    printf("  ✅ FIX: Deregister from sockmap when first ENOBUFS occurs\n\n");
}

/**
 * SCENARIO 2: Out-of-Order Delivery
 *
 * Demonstrates:
 * - Userspace cache draining (packets 1-10 queued)
 * - cache_draining = 1 (prevent bypass)
 * - BUT sockmap bypasses this check (kernel-space)
 * - Packet 11 delivered BEFORE packets 1-10
 * - Corrupts chunked encoding
 */
static void demo_scenario2_reordering(void) {
    printf("\n╔═══════════════════════════════════════════════════════════╗\n");
    printf("║ SCENARIO 2: Out-of-Order Delivery (Chunked Corruption)   ║\n");
    printf("╚═══════════════════════════════════════════════════════════╝\n\n");

    g_slow_backend = false;  // Fast backend (so drain can proceed)

    connection_t conn = {
        .sockmap_registered = 1,
        .cache_backpressure = 0,
        .cache_draining = 0,
        .read_paused = 0,
        .cache_head = NULL,
        .cache_total_size = 0
    };

    pthread_mutex_init(&conn.cache_lock, NULL);
    pthread_mutex_init(&conn.state_lock, NULL);

    // Reset backend buffer
    pthread_mutex_lock(&g_backend_kernel_buffer.lock);
    g_backend_kernel_buffer.used = 0;
    pthread_mutex_unlock(&g_backend_kernel_buffer.lock);

    printf("Setup:\n");
    printf("  - Sockmap registered: YES\n");
    printf("  - Response type: Chunked encoding (order critical)\n\n");

    printf("Timeline:\n");

    // STEP 1: Queue packets 1-10 in userspace cache (backend was temporarily slow)
    printf("\n[Phase 1] Queuing packets 1-10 in userspace cache (backend slow moment)\n");
    for (int i = 1; i <= 10; i++) {
        packet_t pkt = {
            .seq_num = i,
            .chunk_size = 1024
        };
        snprintf(pkt.data, sizeof(pkt.data), "400\\r\\n[Chunk %d data]\\r\\n", i);

        userspace_add_cache(&conn, &pkt);
        atomic_fetch_add(&conn.packets_via_userspace, 1);

        printf("  [%2d] 📦 Added to cache (cache size: %zu bytes)\n",
               i, conn.cache_total_size);
    }

    // STEP 2: Start draining cache
    printf("\n[Phase 2] Starting cache drain (cache_draining = 1)\n");
    conn.cache_draining = 1;
    printf("  🔄 cache_draining flag SET (prevents userspace bypass)\n");

    // Simulate partial drain (packets 1-5 sent, 6-10 still queued)
    printf("  🔄 Draining... (sending packets 1-5)\n");
    for (int i = 0; i < 5; i++) {
        cache_entry_t *curr = conn.cache_head;
        if (curr) {
            printf("  [%2d] ✅ Drained from cache (seq=%d)\n",
                   curr->packet.seq_num, curr->packet.seq_num);

            conn.cache_head = curr->next;
            conn.cache_total_size -= sizeof(packet_t);
            free(curr);
        }
    }

    printf("  ⏸️  Drain PAUSED (backend buffer full again)\n");
    printf("  ⚠️  Cache still has packets 6-10 queued\n");
    printf("  ⚠️  cache_draining = 1 (still set, prevents userspace bypass)\n\n");

    // STEP 3: New packet 11 arrives
    printf("[Phase 3] New packet 11 arrives from backend\n");
    packet_t pkt11 = {
        .seq_num = 11,
        .chunk_size = 1024
    };
    snprintf(pkt11.data, sizeof(pkt11.data), "400\\r\\n[Chunk 11 data]\\r\\n");

    printf("  📨 Packet 11 arrives at network layer\n");

    // CRITICAL: Sockmap check happens in KERNEL, before userspace check
    printf("  🔍 Kernel sockmap check: Is peer registered? YES\n");
    printf("  ⚡ Sockmap redirects packet 11 DIRECTLY to backend (bypasses userspace)\n");

    int ret = kernel_sockmap_redirect(&pkt11, &g_backend_kernel_buffer);
    if (ret == 0) {
        atomic_fetch_add(&conn.packets_via_sockmap, 1);
        printf("  ✅ Packet 11 delivered to client IMMEDIATELY\n");
    }

    // Userspace check (too late!)
    printf("\n  ⏱️  Userspace check (AFTER kernel already forwarded):\n");
    printf("     cache_draining = %d\n", conn.cache_draining);
    printf("     cache_head = %p (packets 6-10 still queued)\n", (void*)conn.cache_head);
    printf("     ❌ BUT TOO LATE! Packet 11 already sent via sockmap!\n\n");

    // STEP 4: Resume drain (packets 6-10 sent AFTER packet 11)
    printf("[Phase 4] Resuming cache drain (packets 6-10)\n");
    int seq_num = 6;
    while (conn.cache_head) {
        cache_entry_t *curr = conn.cache_head;
        printf("  [%2d] 📤 Drained from cache (seq=%d) - sent AFTER packet 11!\n",
               curr->packet.seq_num, curr->packet.seq_num);

        conn.cache_head = curr->next;
        free(curr);
        seq_num++;
    }

    conn.cache_draining = 0;
    conn.cache_total_size = 0;

    printf("\n[Result] Client receives packets in order:\n");
    printf("  1 → 2 → 3 → 4 → 5 → 11 ❌ → 6 → 7 → 8 → 9 → 10\n");
    printf("  └─────────────────────┘  └────────────────────┘\n");
    printf("    First drain batch      Second batch (late)\n\n");

    atomic_store(&conn.packets_reordered, 1);

    print_stats(&conn);

    printf("Chunked Encoding Impact:\n");
    printf("  Client expects:  Chunk 6 (400\\r\\n) → 1024 bytes\n");
    printf("  Client receives: Chunk 6 header → Chunk 11 data (1024 bytes)\n");
    printf("  Result: Size mismatch → ERR_INVALID_CHUNKED_ENCODING ❌\n\n");

    printf("Analysis:\n");
    printf("  ❌ cache_draining flag CANNOT prevent sockmap bypass\n");
    printf("  ❌ Sockmap operates in kernel (no visibility to userspace flags)\n");
    printf("  ❌ Race window: kernel redirect ← happens before → userspace check\n");
    printf("  ✅ FIX: Deregister from sockmap when cache_draining is set\n\n");
}

/**
 * SCENARIO 3: Backpressure Ineffective
 *
 * Demonstrates:
 * - Backpressure activates (cache ≥ 768KB)
 * - EPOLLIN disabled (source reads paused)
 * - BUT kernel continues accepting packets (TCP layer)
 * - Sockmap continues redirecting → backend buffer fills → ENOBUFS
 */
static void demo_scenario3_backpressure_bypass(void) {
    printf("\n╔═══════════════════════════════════════════════════════════╗\n");
    printf("║ SCENARIO 3: Backpressure Ineffective (Kernel Bypass)     ║\n");
    printf("╚═══════════════════════════════════════════════════════════╝\n\n");

    g_slow_backend = true;

    connection_t conn = {
        .sockmap_registered = 1,
        .cache_backpressure = 0,
        .cache_draining = 0,
        .read_paused = 0,
        .epollin_disabled = 0,
        .cache_head = NULL,
        .cache_total_size = 0
    };

    pthread_mutex_init(&conn.cache_lock, NULL);

    // Reset backend buffer
    pthread_mutex_lock(&g_backend_kernel_buffer.lock);
    g_backend_kernel_buffer.used = 0;
    pthread_mutex_unlock(&g_backend_kernel_buffer.lock);

    // Start slow backend drain
    pthread_t drain_tid;
    pthread_create(&drain_tid, NULL, backend_drain_thread, &g_backend_kernel_buffer);

    printf("Setup:\n");
    printf("  - Sockmap registered: YES\n");
    printf("  - Backend speed: SLOW (100ms per 1KB)\n");
    printf("  - Cache threshold: 768KB (chunked encoding)\n\n");

    printf("Timeline:\n");

    // Fill cache to trigger backpressure
    printf("\n[Phase 1] Filling cache to trigger backpressure\n");
    int pkt_count = 0;
    while (conn.cache_total_size < BACKPRESSURE_THRESHOLD) {
        packet_t pkt = {
            .seq_num = pkt_count++,
            .chunk_size = 1024
        };

        userspace_add_cache(&conn, &pkt);
        atomic_fetch_add(&conn.packets_via_userspace, 1);

        if (pkt_count % 100 == 0) {
            printf("  [%3d packets] Cache: %.2f KB / %.2f KB\n",
                   pkt_count,
                   conn.cache_total_size / 1024.0,
                   BACKPRESSURE_THRESHOLD / 1024.0);
        }
    }

    printf("\n✅ Backpressure activated!\n");
    printf("  - cache_backpressure = %d\n", conn.cache_backpressure);
    printf("  - read_paused = %d\n", conn.read_paused);
    printf("  - epollin_disabled = %d\n", conn.epollin_disabled);
    printf("  - Expected: No more data enters system\n\n");

    // But kernel continues accepting!
    printf("[Phase 2] New packets arrive (kernel layer)\n");
    for (int i = 0; i < 50; i++) {
        packet_t pkt = {
            .seq_num = pkt_count++,
            .chunk_size = 1024
        };

        printf("  [%3d] 📨 Packet arrives at TCP layer\n", pkt.seq_num);

        // Userspace check
        if (conn.epollin_disabled) {
            printf("       🛑 Userspace: EPOLLIN disabled, would skip epoll_wait()\n");
            printf("       ⚠️  BUT kernel already accepted packet into socket buffer!\n");
        }

        // Kernel sockmap check (independent of userspace!)
        printf("       🔍 Kernel sockmap: Is peer registered? YES\n");
        int ret = kernel_sockmap_redirect(&pkt, &g_backend_kernel_buffer);

        if (ret == 0) {
            atomic_fetch_add(&conn.packets_via_sockmap, 1);
            printf("       ⚡ Sockmap redirect SUCCESS (bypassed backpressure)\n");
        } else if (ret == -ENOBUFS) {
            atomic_fetch_add(&conn.packets_dropped, 1);
            printf("       ❌ ENOBUFS! Backend buffer full → DROPPED\n");
        }

        if (i < 5 || i % 10 == 0) {
            printf("\n");
        }

        usleep(10000);  // 10ms between packets
    }

    sleep(1);

    print_stats(&conn);

    printf("Analysis:\n");
    printf("  ❌ EPOLLIN disable affects only epoll_wait() (userspace)\n");
    printf("  ❌ TCP layer continues accepting packets (kernel space)\n");
    printf("  ❌ Sockmap operates at sk_skb layer (below socket API)\n");
    printf("  ❌ Backpressure has ZERO effect on sockmap forwarding\n");
    printf("  ✅ FIX: Deregister sockmap when backpressure activates\n\n");
}

//-----------------------------------------------------------------------------
// Main Entry Point
//-----------------------------------------------------------------------------

int main(int argc, char *argv[]) {
    if (argc < 3 || strcmp(argv[1], "--scenario") != 0) {
        printf("Usage: %s --scenario <1|2|3>\n\n", argv[0]);
        printf("Scenarios:\n");
        printf("  1 - Data loss due to ENOBUFS (no fallback)\n");
        printf("  2 - Out-of-order delivery (chunked corruption)\n");
        printf("  3 - Backpressure ineffective (kernel bypass)\n\n");
        return 1;
    }

    int scenario = atoi(argv[2]);

    switch (scenario) {
    case 1:
        demo_scenario1_data_loss();
        break;
    case 2:
        demo_scenario2_reordering();
        break;
    case 3:
        demo_scenario3_backpressure_bypass();
        break;
    default:
        printf("Invalid scenario: %d (must be 1, 2, or 3)\n", scenario);
        return 1;
    }

    return 0;
}
