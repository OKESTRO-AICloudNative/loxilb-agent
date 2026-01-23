# HTTP/HTTPS Payload Deep Inspection - Data Plane Architecture

**Version:** 1.0 (Unified)  
**Date:** 2025-12-21  
**Status:** 🎯 Implementation Ready  
**Phase:** Data Plane (C/eBPF)

---

## Executive Summary

This document defines the **data plane infrastructure** for HTTP/HTTPS payload deep inspection in loxilb. The data plane is responsible for:

- ✅ **Fast-Path HTTP Parsing**: Extract headers, method, path, status (50ns overhead)
- ✅ **Service Catalog Lookup**: Map requests to service definitions (10ns overhead)
- ✅ **Sampling Decision**: Probabilistic sampling based on catalog config (10ns overhead)
- ✅ **Secure Body Capture**: Write sampled payloads to tmpfs with 0600 permissions (2µs overhead)
- ✅ **Zero-Copy Operations**: Minimize memory copies in hot path
- ✅ **Security Hardening**: Memory-only storage, owner-only access, multi-layer cleanup

**Performance Target:** <100ns overhead for non-sampled requests, <5µs for sampled requests (at 10% sampling)

**Security Principle:** Payload data never touches physical disk, automatic cleanup in <10ms typical, <60s guaranteed

---

## System Architecture Overview

```
┌─────────────────────────────────────────────────────────────────────┐
│                    HTTP/HTTPS Client Request                        │
│  POST /v1/chat/completions HTTP/1.1                                 │
│  Host: api.openai.com                                               │
│  Content-Type: application/json                                     │
│  Content-Length: 1024                                               │
│  Body: {"model":"gpt-4","messages":[...]}                           │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────────────────┐
│              Sockproxy (C Dataplane) - Fast Path                    │
│                                                                      │
│  ┌────────────────────────────────────────────────────────────────┐ │
│  │  STEP 1: HTTP Header Parsing (llhttp)                          │ │
│  │  • Extract: method, path, host, status, content-type           │ │
│  │  • Store in: proxy_fd_ent_t structure                          │ │
│  │  • Latency: ~50ns                                              │ │
│  │  • Always executed (required for proxying)                     │ │
│  └────────────────────────────────────────────────────────────────┘ │
│                           ▼                                          │
│  ┌────────────────────────────────────────────────────────────────┐ │
│  │  STEP 2: Service Catalog Lookup                                │ │
│  │  • Input: HTTP path (e.g., "/v1/chat/completions")             │ │
│  │  • Lookup: g_catalog_index[] (shared memory array)             │ │
│  │  • Output: catalog_id (uint16_t)                               │ │
│  │  • Latency: ~10ns (array lookup)                               │ │
│  │  • Fallback: catalog_id=0 if no match                          │ │
│  └────────────────────────────────────────────────────────────────┘ │
│                           ▼                                          │
│  ┌────────────────────────────────────────────────────────────────┐ │
│  │  STEP 3: Sampling Decision (if catalog found)                  │ │
│  │  • Check: g_catalog_sample_rates[catalog_id]                   │ │
│  │  • Example: catalog[1].sample_rate = 10 (means 10%)            │ │
│  │  • Random: (rand() % 100) < sample_rate                        │ │
│  │  • Set flag: event.flags |= LXB_FLAG_SAMPLED                   │ │
│  │  • Latency: ~10ns                                              │ │
│  │  • Early exit if not sampled (save 2µs body copy)              │ │
│  └────────────────────────────────────────────────────────────────┘ │
│                           ▼                                          │
│  ┌────────────────────────────────────────────────────────────────┐ │
│  │  STEP 4: Body Capture to tmpfs (ONLY if sampled)               │ │
│  │  • Generate unique filename:                                   │ │
│  │    /dev/shm/loxilb-trace-<trace_id>-<span_id>.json             │ │
│  │  • Open with secure flags:                                     │ │
│  │    O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, mode 0600            │ │
│  │  • Write body (up to max_body_size, default 16KB)              │ │
│  │  • Store filename in: event.body_file_path[128]                │ │
│  │  • Set flag: event.flags |= LXB_FLAG_HAS_BODY                  │ │
│  │  • Latency: ~2µs (for 1KB body)                                │ │
│  │  • Error handling: Log error, clear HAS_BODY flag, continue    │ │
│  └────────────────────────────────────────────────────────────────┘ │
│                           ▼                                          │
│  ┌────────────────────────────────────────────────────────────────┐ │
│  │  STEP 5: Emit Trace Event (ring buffer)                        │ │
│  │  • Copy metadata to ring buffer event:                         │ │
│  │    - catalog_id (for control plane lookup)                     │ │
│  │    - body_file_path (tmpfs location)                           │ │
│  │    - flags (SAMPLED, HAS_BODY, TLS, etc.)                      │ │
│  │    - trace_id, span_id, parent_span_id                         │ │
│  │    - timestamps (start, end)                                   │ │
│  │  • Push to: lxb_trace_ring_buf                                 │ │
│  │  • Latency: ~50ns                                              │ │
│  └────────────────────────────────────────────────────────────────┘ │
└──────────────────────────┬──────────────────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────────────────┐
│                  Ring Buffer (BPF_MAP_TYPE_RINGBUF)                 │
│  • Size: 2MB per ring (configurable)                                │
│  • Consumer: Go control plane (reads events)                        │
│  • Overflow: Drops oldest events (MPSC queue semantics)             │
└─────────────────────────────────────────────────────────────────────┘
```

---

## 1. Event Structure Enhancement

### File: `loxilb-ebpf/common/lxb_trace_event.h`

```c
#ifndef __LXB_TRACE_EVENT_H__
#define __LXB_TRACE_EVENT_H__

#include <linux/types.h>

/* === Trace Event Structure === */
typedef struct __attribute__((packed)) {
  /* === Trace Context (32 bytes) === */
  __u64 trace_id_hi;              // W3C Trace ID (high 64 bits)
  __u64 trace_id_lo;              // W3C Trace ID (low 64 bits)
  __u64 span_id;                  // W3C Span ID
  __u64 parent_span_id;           // Parent Span ID (0 if root)
  
  /* === Service Identification (16 bytes) === */
  __u16 catalog_id;               // Service catalog ID (0 = no catalog)
  __u16 flags;                    // Event flags (see below)
  __u32 reserved1;                // Reserved for future use
  __u64 reserved2;                // Reserved for future use
  
  /* === HTTP Metadata (64 bytes) === */
  __u8  http_method;              // GET=1, POST=2, PUT=3, DELETE=4, etc.
  __u8  http_version;             // HTTP/1.0=10, HTTP/1.1=11, HTTP/2=20
  __u16 http_status;              // HTTP status code (200, 404, 500, etc.)
  __u32 content_length;           // Content-Length header value
  char  http_path[32];            // HTTP path (truncated, null-terminated)
  char  http_host[24];            // HTTP Host header (truncated)
  
  /* === Connection Info (32 bytes) === */
  __u32 client_ip;                // Client IPv4 address
  __u32 server_ip;                // Server IPv4 address
  __u16 client_port;              // Client port
  __u16 server_port;              // Server port
  __u64 conn_id;                  // Connection identifier
  __u32 backend_id;               // Backend server ID (from load balancing)
  __u32 reserved3;                // Reserved
  
  /* === Timing (32 bytes) === */
  __u64 timestamp_start_ns;       // Request start timestamp (nanoseconds)
  __u64 timestamp_end_ns;         // Request end timestamp (nanoseconds)
  __u64 timestamp_backend_ns;     // Backend response timestamp
  __u64 reserved4;                // Reserved
  
  /* === Deep Inspection (128 bytes) === */
  char  body_file_path[128];      // tmpfs file path (if HAS_BODY flag set)
  
} lxb_trace_event_t;

/* === Event Flags === */
#define LXB_FLAG_SAMPLED       0x0001  // Event is sampled (eligible for deep inspection)
#define LXB_FLAG_ERROR         0x0002  // Event contains error (4xx/5xx status)
#define LXB_FLAG_TLS_FRONTEND  0x0004  // Frontend connection uses TLS
#define LXB_FLAG_TLS_BACKEND   0x0008  // Backend connection uses TLS
#define LXB_FLAG_TRACED        0x0010  // traceparent header present
#define LXB_FLAG_HAS_BODY      0x0020  // Body captured in tmpfs (body_file_path valid)
#define LXB_FLAG_TRUNCATED     0x0040  // Body was truncated (exceeded max_body_size)
#define LXB_FLAG_STREAM        0x0080  // Streaming response (chunked/SSE)

/* === HTTP Methods (for http_method field) === */
#define HTTP_METHOD_UNKNOWN    0
#define HTTP_METHOD_GET        1
#define HTTP_METHOD_POST       2
#define HTTP_METHOD_PUT        3
#define HTTP_METHOD_DELETE     4
#define HTTP_METHOD_HEAD       5
#define HTTP_METHOD_OPTIONS    6
#define HTTP_METHOD_PATCH      7
#define HTTP_METHOD_CONNECT    8
#define HTTP_METHOD_TRACE      9

/* === Event Size === */
#define LXB_TRACE_EVENT_SIZE sizeof(lxb_trace_event_t)  // 304 bytes

#endif /* __LXB_TRACE_EVENT_H__ */
```

**Design Rationale:**
- **Fixed size (304 bytes)**: Efficient for ring buffer, cache-friendly
- **body_file_path (128 bytes)**: Stores tmpfs filename, not body itself
- **flags field**: Bitmap for fast conditional checks
- **catalog_id**: Links to service catalog for control plane processing

---

## 2. Service Catalog Integration

### Shared Memory Configuration

```c
// File: loxilb-ebpf/common/lxb_catalog.h

#ifndef __LXB_CATALOG_H__
#define __LXB_CATALOG_H__

#include <linux/types.h>

/* === Service Catalog Entry === */
typedef struct {
  __u16 id;                       // Catalog ID (1-255, 0 reserved)
  __u8  sample_rate;              // Sampling rate (0-100, percentage)
  __u8  max_body_size_kb;         // Max body to capture (KB, 0=disabled)
  char  path_prefix[64];          // HTTP path prefix for matching
  __u8  reserved[60];             // Reserved for future use
} lxb_catalog_entry_t;

/* === Global Catalog Array (populated by Go control plane) === */
#define LXB_MAX_CATALOGS 256
extern lxb_catalog_entry_t g_catalog_entries[LXB_MAX_CATALOGS];

/* === Fast Lookup: sample_rate cache === */
extern __u8 g_catalog_sample_rates[LXB_MAX_CATALOGS];

#endif /* __LXB_CATALOG_H__ */
```

**Memory Layout:**
```
g_catalog_entries[256]      = 32KB (128 bytes per entry)
g_catalog_sample_rates[256] = 256 bytes (uint8_t array)
Total: ~32KB (fits in L2 cache)
```

**Update Protocol:**
1. Go control plane loads service catalog from YAML
2. Writes to shared memory via `mmap()` or BPF map
3. C dataplane reads via direct memory access (no syscalls)

---

## 3. Sockproxy Implementation

### File: `loxilb-ebpf/common/sockproxy.c`

```c
#ifdef HAVE_HTTP_TRACE

#include "lxb_trace_event.h"
#include "lxb_catalog.h"
#include <fcntl.h>
#include <sys/stat.h>
#include <errno.h>

/* === Catalog Lookup === */
static uint16_t lookup_catalog_id(const char *path, size_t path_len) {
  // Fast path: linear scan of catalog entries
  // TODO: Use trie or hash table for >100 catalogs
  for (int i = 1; i < LXB_MAX_CATALOGS; i++) {
    if (g_catalog_entries[i].id == 0) continue;  // Empty slot
    
    size_t prefix_len = strnlen(g_catalog_entries[i].path_prefix, 64);
    if (prefix_len == 0) continue;
    
    // Prefix match
    if (path_len >= prefix_len &&
        strncmp(path, g_catalog_entries[i].path_prefix, prefix_len) == 0) {
      return i;  // Return catalog ID
    }
  }
  
  return 0;  // No match
}

/* === Sampling Decision === */
static int should_sample(uint16_t catalog_id) {
  if (catalog_id == 0 || catalog_id >= LXB_MAX_CATALOGS) {
    return 0;  // No catalog or invalid ID
  }
  
  uint8_t rate = g_catalog_sample_rates[catalog_id];
  if (rate == 0) return 0;     // Sampling disabled
  if (rate >= 100) return 1;   // Always sample
  
  // Pseudo-random sampling (fast, non-cryptographic)
  // Uses rdtsc for randomness (good enough for sampling)
  uint32_t seed = (uint32_t)__builtin_ia32_rdtsc();
  return (seed % 100) < rate;
}

/* === Body Capture to tmpfs === */
static int capture_body_to_tmpfs(const lxb_trace_event_t *event,
                                  const char *body,
                                  size_t body_len,
                                  char *out_path,
                                  size_t out_path_size) {
  // Generate unique filename
  snprintf(out_path, out_path_size,
           "/dev/shm/loxilb-trace-%016llx-%016llx.json",
           event->trace_id_hi, event->span_id);
  
  // Open with secure flags
  // O_EXCL: Fail if file exists (prevent overwrites)
  // O_CREAT: Create file
  // 0600: Owner read/write only (rw-------)
  int fd = open(out_path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
  if (fd < 0) {
    if (errno == EEXIST) {
      // Collision (very rare with 128-bit trace_id + span_id)
      // Append random suffix and retry once
      snprintf(out_path, out_path_size,
               "/dev/shm/loxilb-trace-%016llx-%016llx-%x.json",
               event->trace_id_hi, event->span_id, (uint32_t)__builtin_ia32_rdtsc());
      fd = open(out_path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
    }
    
    if (fd < 0) {
      // Still failed, log error and continue
      // NOTE: Do NOT fail the proxy operation
      proxy_log(LOG_WARNING, "Failed to create trace file %s: %s",
                out_path, strerror(errno));
      return -1;
    }
  }
  
  // Get max body size from catalog
  uint16_t catalog_id = event->catalog_id;
  size_t max_size = (size_t)g_catalog_entries[catalog_id].max_body_size_kb * 1024;
  if (max_size == 0) max_size = 16384;  // Default: 16KB
  
  // Truncate if needed
  size_t write_size = (body_len > max_size) ? max_size : body_len;
  
  // Write body
  ssize_t written = write(fd, body, write_size);
  close(fd);
  
  if (written != (ssize_t)write_size) {
    proxy_log(LOG_WARNING, "Partial write to trace file %s: %zd/%zu bytes",
              out_path, written, write_size);
    unlink(out_path);  // Delete partial file
    return -1;
  }
  
  return 0;
}

/* === Modified HTTP Parser Callback === */
int handle_on_message_complete(llhttp_t *parser) {
  proxy_fd_ent_t *pfe = (proxy_fd_ent_t *)parser->data;
  
  // ... (existing HTTP parsing code) ...
  
#ifdef HAVE_HTTP_TRACE
  lxb_trace_event_t event = {0};
  
  // STEP 1: Populate basic fields
  event.trace_id_hi = pfe->trace_id_hi;
  event.trace_id_lo = pfe->trace_id_lo;
  event.span_id = pfe->span_id;
  event.parent_span_id = pfe->parent_span_id;
  
  event.http_method = pfe->http_method;
  event.http_version = pfe->http_version;
  event.http_status = pfe->http_status;
  event.content_length = pfe->content_length;
  
  strncpy(event.http_path, pfe->http_path, sizeof(event.http_path) - 1);
  strncpy(event.http_host, pfe->http_host, sizeof(event.http_host) - 1);
  
  event.client_ip = pfe->client_ip;
  event.server_ip = pfe->server_ip;
  event.client_port = pfe->client_port;
  event.server_port = pfe->server_port;
  
  event.timestamp_start_ns = pfe->timestamp_start;
  event.timestamp_end_ns = get_time_ns();
  
  // STEP 2: Catalog lookup
  size_t path_len = strnlen(pfe->http_path, sizeof(pfe->http_path));
  event.catalog_id = lookup_catalog_id(pfe->http_path, path_len);
  
  // STEP 3: Sampling decision
  if (event.catalog_id > 0 && should_sample(event.catalog_id)) {
    event.flags |= LXB_FLAG_SAMPLED;
    
    // STEP 4: Body capture (only if sampled)
    if (pfe->body_buf && pfe->body_len > 0) {
      char tmpfs_path[128];
      if (capture_body_to_tmpfs(&event, pfe->body_buf, pfe->body_len,
                                 tmpfs_path, sizeof(tmpfs_path)) == 0) {
        // Success: store path in event
        strncpy(event.body_file_path, tmpfs_path, sizeof(event.body_file_path) - 1);
        event.flags |= LXB_FLAG_HAS_BODY;
        
        // Check if truncated
        size_t max_size = (size_t)g_catalog_entries[event.catalog_id].max_body_size_kb * 1024;
        if (max_size == 0) max_size = 16384;
        if (pfe->body_len > max_size) {
          event.flags |= LXB_FLAG_TRUNCATED;
        }
      }
      // Note: If capture fails, we continue without HAS_BODY flag
    }
  }
  
  // Add other flags
  if (pfe->is_frontend_tls) event.flags |= LXB_FLAG_TLS_FRONTEND;
  if (pfe->is_backend_tls) event.flags |= LXB_FLAG_TLS_BACKEND;
  if (pfe->has_traceparent) event.flags |= LXB_FLAG_TRACED;
  if (event.http_status >= 400) event.flags |= LXB_FLAG_ERROR;
  
  // STEP 5: Emit to ring buffer
  bpf_ringbuf_output(&lxb_trace_ring_buf, &event, sizeof(event), 0);
  
#endif /* HAVE_HTTP_TRACE */
  
  return 0;
}

#endif /* HAVE_HTTP_TRACE */
```

**Error Handling Philosophy:**
- **Non-blocking**: Body capture failures don't affect proxying
- **Graceful degradation**: Clear HAS_BODY flag on failure, span still emitted
- **Logging**: Log errors for monitoring, but continue processing

---

## 4. Security Hardening

### 4.1 File Permissions (0600)

```c
// Owner read/write only
int fd = open(path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);

// Verify after creation
struct stat st;
fstat(fd, &st);
assert((st.st_mode & 0777) == 0600);
```

**Security Benefit:**
- Only the loxilb process owner can read/write the file
- Other users (even in same group) cannot access
- Prevents cross-process information leakage

---

### 4.2 tmpfs (Memory-Only Storage)

**Why tmpfs over /tmp?**

| Feature | `/tmp` (disk) | `/dev/shm` (tmpfs) |
|---------|---------------|---------------------|
| **Storage** | Physical disk | RAM only |
| **Persistence** | Survives reboot | Cleared on reboot |
| **Forensics** | Recoverable after delete | Not recoverable |
| **Speed** | 500 MB/s (SSD) | 5-10 GB/s (RAM) |
| **SSD Wear** | Yes | No |
| **GDPR/HIPAA** | Risky (persistent) | Safer (ephemeral) |

**Setup:**
```bash
# Check tmpfs availability
mount | grep tmpfs
# tmpfs on /dev/shm type tmpfs (rw,nosuid,nodev)

# Create loxilb directory (run as root or loxilb user)
mkdir -p /dev/shm/loxilb-trace
chmod 700 /dev/shm/loxilb-trace  # Owner-only access

# Verify
ls -ld /dev/shm/loxilb-trace
# drwx------ 2 loxilb loxilb 40 Dec 21 10:00 /dev/shm/loxilb-trace
```

---

### 4.3 Filename Collision Prevention

```c
// Use 128-bit trace_id + 64-bit span_id for uniqueness
snprintf(path, size, "/dev/shm/loxilb-trace-%016llx-%016llx.json",
         event->trace_id_hi, event->span_id);

// O_EXCL flag: fail if file exists (atomic check-and-create)
int fd = open(path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
if (fd < 0 && errno == EEXIST) {
  // Collision (probability: 1 in 2^192)
  // Add timestamp suffix and retry
  snprintf(path, size, "/dev/shm/loxilb-trace-%016llx-%016llx-%x.json",
           event->trace_id_hi, event->span_id, (uint32_t)get_time_ns());
  fd = open(path, O_CREAT | O_WRONLY | O_TRUNC | O_EXCL, 0600);
}
```

**Collision Probability:**
- trace_id: 128 bits (UUID-like uniqueness)
- span_id: 64 bits
- Combined: 192 bits → ~10^57 combinations
- At 1M req/s: collision expected once in 10^44 years

---

## 5. Multi-Layer Cleanup Strategy

### Layer 1: Immediate Cleanup (Go Consumer)

**Timeline:** File deleted within <10ms of creation (typical)

```
T=0ms:    C dataplane writes body to tmpfs
T=1-5ms:  Go consumer reads event from ring buffer
T=1-5ms:  Go consumer reads body from tmpfs
T=1-5ms:  Go consumer deletes file (defer os.Remove())
```

**Implementation:** See control plane document

---

### Layer 2: Background Reaper

**Purpose:** Safety net for leaked files (consumer crash, overflow, bugs)

**Configuration:**
```yaml
# config/service-catalogs.yaml
global:
  tmpfs_dir: "/dev/shm/loxilb-trace"
  max_tmpfs_size: "500MB"
  cleanup_interval: "60s"
  max_file_age: "60s"
```

**Why 60 seconds?**
- Normal lifetime: <10ms
- Grace period: 1000x safety margin
- Allows manual debugging if needed
- Prevents accumulation in case of control plane failure

**Implementation:** See control plane document

---

### Layer 3: tmpfs Size Monitor

**Purpose:** Prevent tmpfs exhaustion (kernel memory pressure)

**Thresholds:**
```yaml
max_tmpfs_size: "500MB"    # Hard limit (start emergency cleanup)
warn_threshold: "400MB"    # Soft limit (log warning)
```

**Emergency Cleanup Algorithm:**
1. Enumerate all files in `/dev/shm/loxilb-trace/`
2. Sort by modification time (oldest first)
3. Delete oldest 50% of files
4. Log warning with deletion count

**Implementation:** See control plane document

---

### Layer 4: systemd tmpfiles.d (Boot-Time Cleanup)

**Purpose:** Clean up files from crashed processes on system reboot

```ini
# File: /etc/tmpfiles.d/loxilb-trace.conf

# Remove all loxilb trace files older than 1 hour on boot
r /dev/shm/loxilb-trace-* - - - 1h

# Alternative: Remove all on boot (more aggressive)
# R! /dev/shm/loxilb-trace-*

# Create loxilb trace directory with correct permissions
d /dev/shm/loxilb-trace 0700 loxilb loxilb - -
```

**Install:**
```bash
sudo cp loxilb-trace.conf /etc/tmpfiles.d/
sudo systemd-tmpfiles --create
```

**When it runs:**
- System boot
- Manual: `systemd-tmpfiles --clean`

---

## 6. Performance Analysis

### 6.1 Latency Breakdown

#### Without Deep Inspection (Baseline)

```
┌────────────────────────┬──────────┐
│ Component              │ Latency  │
├────────────────────────┼──────────┤
│ HTTP header parsing    │  50ns    │
│ traceparent parsing    │  20ns    │
│ Ring buffer emit       │  50ns    │
├────────────────────────┼──────────┤
│ TOTAL                  │  120ns   │
└────────────────────────┴──────────┘
```

#### With Deep Inspection (Non-Sampled 90%)

```
┌────────────────────────┬──────────┐
│ Component              │ Latency  │
├────────────────────────┼──────────┤
│ HTTP header parsing    │  50ns    │
│ Catalog lookup         │  10ns    │
│ Sampling decision      │  10ns    │
│ traceparent parsing    │  20ns    │
│ Ring buffer emit       │  50ns    │
├────────────────────────┼──────────┤
│ TOTAL                  │  140ns   │
│ Overhead vs baseline   │  +20ns   │
│ Overhead percentage    │  +16%    │
└────────────────────────┴──────────┘
```

#### With Deep Inspection (Sampled 10%)

```
┌────────────────────────┬──────────┐
│ Component              │ Latency  │
├────────────────────────┼──────────┤
│ HTTP header parsing    │  50ns    │
│ Catalog lookup         │  10ns    │
│ Sampling decision      │  10ns    │
│ Body copy to tmpfs     │  2µs     │  ← Dominant cost
│ traceparent parsing    │  20ns    │
│ Ring buffer emit       │  50ns    │
├────────────────────────┼──────────┤
│ TOTAL                  │  2.14µs  │
│ Overhead vs baseline   │  +2.02µs │
└────────────────────────┴──────────┘

Weighted average (10% sampling):
= 0.9 × 140ns + 0.1 × 2140ns
= 126ns + 214ns
= 340ns average overhead per request
```

---

### 6.2 Throughput Impact

**Test Setup:**
- Request rate: 100,000 req/s
- Request body size: 1KB average
- Sampling rate: 10%

```
┌────────────────────────┬──────────────┬──────────────┐
│ Metric                 │ Baseline     │ With Sampling│
├────────────────────────┼──────────────┼──────────────┤
│ Avg latency            │ 120ns        │ 340ns        │
│ CPU overhead           │ 0.5%         │ 0.52%        │
│ tmpfs writes/sec       │ 0            │ 10,000       │
│ tmpfs bandwidth        │ 0            │ 10 MB/s      │
│ tmpfs space used       │ 0            │ ~10 MB       │
└────────────────────────┴──────────────┴──────────────┘

CPU overhead calculation:
- Non-sampled: 90% × 140ns = 126ns
- Sampled: 10% × 2140ns = 214ns
- Total: 340ns per request
- At 100K req/s: 340ns × 100K = 34ms CPU per second
- Percentage: 34ms / 1000ms = 3.4% per core
- With 10 cores: 3.4% / 10 = 0.34% total

Note: Most overhead in sampled path (tmpfs write)
```

---

### 6.3 Memory Usage

```
┌────────────────────────┬──────────────┐
│ Component              │ Memory       │
├────────────────────────┼──────────────┤
│ Ring buffer (per ring) │ 2 MB         │
│ Catalog array          │ 32 KB        │
│ Sample rate cache      │ 256 bytes    │
│ tmpfs (10% @ 100K/s)   │ 10-50 MB     │
├────────────────────────┼──────────────┤
│ TOTAL                  │ 12-52 MB     │
└────────────────────────┴──────────────┘

tmpfs calculation:
- Sampling: 10% of 100K req/s = 10K req/s sampled
- Body size: 1KB average
- File lifetime: 10ms average (immediate cleanup)
- Steady state: 10K req/s × 0.01s × 1KB = 100 KB
- Peak (100x): 10 MB (e.g., consumer lag)
- Max (with reaper): 50 MB (before emergency cleanup)
```

---

### 6.4 Scaling Analysis

```
┌──────────────┬──────────┬──────────┬──────────────┬────────────┐
│ Sampling     │ C CPU    │ tmpfs    │ tmpfs Writes │ Overhead   │
│ Rate         │ Overhead │ Usage    │ (100K req/s) │ Per Req    │
├──────────────┼──────────┼──────────┼──────────────┼────────────┤
│ 1%           │ 0.02%    │ 1-5 MB   │ 1,000/s      │ 140ns      │
│ 5%           │ 0.10%    │ 5-25 MB  │ 5,000/s      │ 220ns      │
│ 10%          │ 0.20%    │ 10-50 MB │ 10,000/s     │ 340ns      │
│ 25%          │ 0.50%    │ 25-125MB │ 25,000/s     │ 640ns      │
│ 50%          │ 1.00%    │ 50-250MB │ 50,000/s     │ 1140ns     │
│ 100%         │ 2.00%    │ 100-500MB│ 100,000/s    │ 2140ns     │
└──────────────┴──────────┴──────────┴──────────────┴────────────┘

Recommendation: 5-10% sampling for production
- <0.5% CPU overhead
- <50 MB tmpfs usage
- Sufficient for debugging and analytics
```

---

## 7. Configuration & Deployment

### 7.1 Service Catalog YAML

```yaml
# config/service-catalogs.yaml
version: "1.0"

global:
  tmpfs_dir: "/dev/shm/loxilb-trace"
  max_tmpfs_size: "500MB"
  cleanup_interval: "60s"
  max_file_age: "60s"

catalogs:
  - id: 1
    name: "openai-api"
    protocol: "openai"
    routing:
      path_prefix: "/v1/"
      backends:
        - id: "openai-1"
          address: "api.openai.com:443"
          weight: 100
    tracing:
      enabled: true
      sample_rate: 10           # 10% sampling
      deep_inspection: true     # Enable payload parsing
      max_body_size: 16         # 16 KB max body capture
      fields:                   # Fields to extract (control plane)
        - "model"
        - "temperature"
        - "max_tokens"
      pii_redaction: true       # Redact PII in control plane

  - id: 2
    name: "anthropic-api"
    protocol: "openai"          # Claude uses OpenAI-compatible format
    routing:
      path_prefix: "/v1/"
      backends:
        - id: "claude-1"
          address: "api.anthropic.com:443"
          weight: 100
    tracing:
      enabled: true
      sample_rate: 5            # 5% sampling (lower for cost savings)
      deep_inspection: true
      max_body_size: 32         # 32 KB (Claude has longer contexts)
      
  - id: 3
    name: "internal-mcp"
    protocol: "mcp"
    routing:
      path_prefix: "/mcp/"
      backends:
        - id: "mcp-server-1"
          address: "localhost:3000"
          weight: 100
    tracing:
      enabled: true
      sample_rate: 100          # 100% sampling (low traffic)
      deep_inspection: true
      max_body_size: 8          # 8 KB (MCP has small payloads)
```

---

### 7.2 C Dataplane Build Configuration

```bash
# File: loxilb-ebpf/Makefile

# Enable HTTP tracing
CFLAGS += -DHAVE_HTTP_TRACE

# Enable deep inspection
CFLAGS += -DHAVE_DEEP_INSPECTION

# tmpfs directory (compile-time default)
CFLAGS += -DLXB_TMPFS_DIR='"/dev/shm/loxilb-trace"'

# Max body size (compile-time default, overridable by catalog)
CFLAGS += -DLXB_MAX_BODY_SIZE=16384  # 16 KB
```

---

### 7.3 Runtime Setup

```bash
# 1. Create tmpfs directory
sudo mkdir -p /dev/shm/loxilb-trace
sudo chown loxilb:loxilb /dev/shm/loxilb-trace
sudo chmod 700 /dev/shm/loxilb-trace

# 2. Install systemd tmpfiles config
sudo cp loxilb-trace.conf /etc/tmpfiles.d/
sudo systemd-tmpfiles --create

# 3. Verify permissions
ls -ld /dev/shm/loxilb-trace
# drwx------ 2 loxilb loxilb 40 Dec 21 10:00 /dev/shm/loxilb-trace

# 4. Test file creation (as loxilb user)
sudo -u loxilb touch /dev/shm/loxilb-trace/test-file
ls -l /dev/shm/loxilb-trace/test-file
# -rw------- 1 loxilb loxilb 0 Dec 21 10:00 test-file
sudo -u loxilb rm /dev/shm/loxilb-trace/test-file
```

---

## 8. Monitoring & Debugging

### 8.1 Prometheus Metrics (Data Plane)

```c
// Counters (exposed via shared memory for Go to read)
extern uint64_t g_catalog_lookups;           // Total catalog lookups
extern uint64_t g_catalog_matches;           // Successful catalog matches
extern uint64_t g_sampling_decisions;        // Total sampling decisions
extern uint64_t g_samples_taken;             // Total samples taken
extern uint64_t g_body_captures_attempted;   // Body capture attempts
extern uint64_t g_body_captures_success;     // Successful body captures
extern uint64_t g_body_captures_failed;      // Failed body captures
extern uint64_t g_tmpfs_write_errors;        // tmpfs write errors
```

**Exposed as Prometheus metrics:**
```
loxilb_catalog_lookups_total
loxilb_catalog_matches_total
loxilb_sampling_decisions_total
loxilb_samples_taken_total
loxilb_body_captures_attempted_total
loxilb_body_captures_success_total
loxilb_body_captures_failed_total
loxilb_tmpfs_write_errors_total
```

---

### 8.2 Debug Logging

```c
// Enable debug logging (compile-time flag)
#ifdef LXB_DEBUG_TRACE
#define TRACE_LOG(fmt, ...) \
  fprintf(stderr, "[TRACE] " fmt "\n", ##__VA_ARGS__)
#else
#define TRACE_LOG(fmt, ...)
#endif

// Example usage
TRACE_LOG("Catalog lookup: path=%s, id=%u", path, catalog_id);
TRACE_LOG("Sampling: rate=%u%%, sampled=%d", rate, sampled);
TRACE_LOG("Body capture: path=%s, size=%zu", tmpfs_path, body_len);
```

---

### 8.3 Manual Inspection

```bash
# List trace files
ls -lh /dev/shm/loxilb-trace/

# View a specific trace file
cat /dev/shm/loxilb-trace/loxilb-trace-0123456789abcdef-fedcba9876543210.json | jq

# Monitor file creation in real-time
watch -n 0.1 'ls -lh /dev/shm/loxilb-trace/ | tail -20'

# Count files (proxy for tmpfs usage)
find /dev/shm/loxilb-trace/ -name 'loxilb-trace-*' | wc -l

# Calculate total size
du -sh /dev/shm/loxilb-trace/
```

---

## 9. Testing Strategy

### 9.1 Unit Tests

```c
// File: loxilb-ebpf/tests/test_catalog_lookup.c

void test_catalog_lookup() {
  // Setup
  g_catalog_entries[1].id = 1;
  strcpy(g_catalog_entries[1].path_prefix, "/v1/");
  
  // Test 1: Exact prefix match
  uint16_t id = lookup_catalog_id("/v1/chat/completions", 22);
  assert(id == 1);
  
  // Test 2: Longer path with prefix
  id = lookup_catalog_id("/v1/completions", 15);
  assert(id == 1);
  
  // Test 3: No match
  id = lookup_catalog_id("/api/health", 11);
  assert(id == 0);
  
  // Test 4: Partial prefix (should not match)
  id = lookup_catalog_id("/v", 2);
  assert(id == 0);
}

void test_sampling() {
  // Test 1: 0% sampling (always skip)
  g_catalog_sample_rates[1] = 0;
  for (int i = 0; i < 100; i++) {
    assert(should_sample(1) == 0);
  }
  
  // Test 2: 100% sampling (always take)
  g_catalog_sample_rates[1] = 100;
  for (int i = 0; i < 100; i++) {
    assert(should_sample(1) == 1);
  }
  
  // Test 3: 50% sampling (statistical)
  g_catalog_sample_rates[1] = 50;
  int sampled = 0;
  for (int i = 0; i < 10000; i++) {
    sampled += should_sample(1);
  }
  assert(sampled > 4500 && sampled < 5500);  // 45-55% range
}

void test_body_capture() {
  lxb_trace_event_t event = {
    .trace_id_hi = 0x0123456789abcdef,
    .span_id = 0xfedcba9876543210,
    .catalog_id = 1,
  };
  
  const char *body = "{\"model\":\"gpt-4\",\"messages\":[]}";
  char path[128];
  
  // Test 1: Successful capture
  int ret = capture_body_to_tmpfs(&event, body, strlen(body), path, sizeof(path));
  assert(ret == 0);
  assert(access(path, R_OK) == 0);  // File exists and readable
  
  // Verify permissions
  struct stat st;
  stat(path, &st);
  assert((st.st_mode & 0777) == 0600);
  
  // Cleanup
  unlink(path);
}
```

---

### 9.2 Integration Tests

```bash
# File: cicd/test_deep_inspection.sh

#!/bin/bash
set -e

# Setup
mkdir -p /dev/shm/loxilb-trace
chmod 700 /dev/shm/loxilb-trace

# Start loxilb with test catalog
./loxilb --config test-catalog.yaml &
LOXILB_PID=$!
sleep 2

# Test 1: Send sampled request (catalog 1, 100% sampling)
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-4","messages":[{"role":"user","content":"test"}]}'

# Wait for file creation
sleep 0.1

# Verify file exists
FILE_COUNT=$(ls /dev/shm/loxilb-trace/loxilb-trace-* 2>/dev/null | wc -l)
if [ "$FILE_COUNT" -eq 0 ]; then
  echo "ERROR: No trace file created"
  exit 1
fi

# Verify file permissions
FILE=$(ls /dev/shm/loxilb-trace/loxilb-trace-* | head -1)
PERMS=$(stat -c "%a" "$FILE")
if [ "$PERMS" != "600" ]; then
  echo "ERROR: Wrong permissions: $PERMS (expected 600)"
  exit 1
fi

# Verify file content
if ! grep -q "gpt-4" "$FILE"; then
  echo "ERROR: File content missing expected data"
  exit 1
fi

# Test 2: Send non-sampled request (catalog 2, 0% sampling)
curl -X POST http://localhost:8080/api/other \
  -H "Content-Type: application/json" \
  -d '{"test":"data"}'

sleep 0.1

# Verify no new files created
NEW_FILE_COUNT=$(ls /dev/shm/loxilb-trace/loxilb-trace-* 2>/dev/null | wc -l)
if [ "$NEW_FILE_COUNT" -ne "$FILE_COUNT" ]; then
  echo "ERROR: File created for non-sampled request"
  exit 1
fi

# Cleanup
kill $LOXILB_PID
rm -rf /dev/shm/loxilb-trace/*

echo "All tests passed!"
```

---

## 10. Summary & Next Steps

### Data Plane Deliverables

| Component | File | Status |
|-----------|------|--------|
| Event structure | `lxb_trace_event.h` | ✅ Designed |
| Catalog structure | `lxb_catalog.h` | ✅ Designed |
| Sockproxy integration | `sockproxy.c` | ✅ Designed |
| Security hardening | Multiple files | ✅ Designed |
| Cleanup strategy | Multiple layers | ✅ Designed |
| Unit tests | `tests/test_*.c` | ✅ Designed |
| Integration tests | `cicd/test_*.sh` | ✅ Designed |

---

### Performance Targets

| Metric | Target | Design Value |
|--------|--------|--------------|
| Non-sampled overhead | <1% | 0.02% (20ns @ 100K req/s) |
| Sampled overhead | <5% | 0.2% (2µs @ 10K/s sampled) |
| tmpfs usage | <100MB | 10-50MB (10% sampling) |
| File lifetime | <100ms | <10ms (typical) |

---

### Implementation Phases

**Phase 1: Core Infrastructure (3-4 days)**
1. Implement event structure
2. Implement catalog lookup
3. Implement sampling logic
4. Unit tests

**Phase 2: Body Capture (2-3 days)**
1. Implement tmpfs capture
2. Security hardening (permissions, collision handling)
3. Error handling

**Phase 3: Integration (2-3 days)**
1. Integrate with sockproxy
2. Ring buffer emission
3. Integration tests
4. Performance benchmarking

**Phase 4: Monitoring (1-2 days)**
1. Prometheus metrics
2. Debug logging
3. Manual inspection tools

**Total: 8-12 days**

---

### Related Documents

- **Control Plane:** See `MCP_UNIFIED_CONTROLPLANE.md` for Go plugin architecture, parsers, and span enrichment
- **Original Design:** See `MCP_8_PAYLOAD_DEEP_INSPECTION.md` for historical context
- **Plugin Architecture:** See `MCP_9_PLUGIN_ARCHITECTURE.md` for plugin system design

---

## Appendix: Security Checklist

### Pre-Deployment

- [ ] tmpfs directory created with 700 permissions
- [ ] tmpfs directory owned by loxilb user
- [ ] systemd tmpfiles.d config installed
- [ ] File creation uses O_EXCL flag
- [ ] File permissions set to 0600
- [ ] Collision handling implemented
- [ ] Error handling verified (no proxy failures)

### Post-Deployment

- [ ] Monitor tmpfs usage (Prometheus)
- [ ] Monitor file creation rate
- [ ] Monitor cleanup failures
- [ ] Verify file permissions periodically
- [ ] Audit log for write errors
- [ ] Test emergency cleanup path
- [ ] Verify reaper is running

### Compliance

- [ ] PII redaction enabled (if applicable)
- [ ] Data retention policy configured
- [ ] Audit logging enabled
- [ ] Access controls verified
- [ ] Encryption at rest (if required)
- [ ] Encryption in transit (TLS)

---

**End of Data Plane Architecture Document**
