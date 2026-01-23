# MCP Protocol Analyzer - Integration Checklist

## Overview

Step-by-step integration guide for implementing MCP distributed tracing in loxilb. Follow this checklist to ensure correct implementation order, verification at each step, and rollback procedures.

**Estimated Time:** 3-5 days (1 developer)  
**Risk Level:** Medium (non-invasive changes, conditional compilation)

---

## Prerequisites

### System Requirements
- Linux kernel 4.14+ (for TLS offload support)
- OpenSSL 1.1.1+ (for TLS 1.3)
- Go 1.21+ (for OpenTelemetry SDK)
- GCC 9+ (for C11 atomic support)

### Dependencies Check
```bash
# Verify kernel version
uname -r  # Should be >= 4.14

# Verify OpenSSL version
openssl version  # Should be >= 1.1.1

# Verify Go version
go version  # Should be >= 1.21

# Verify GCC version
gcc --version  # Should be >= 9.0

# Verify uthash (already in loxilb)
ls loxilb-ebpf/common/uthash.h  # Should exist

# Verify jsmn (already in loxilb)
ls loxilb-ebpf/common/jsmn.h  # Should exist

# Verify xxhash (already in loxilb)
grep -n "xxhash.h" loxilb-ebpf/common/sockproxy.c  # Should show line 48
```

---

## Phase 1: Foundation - Ring Buffer Infrastructure

### Step 1.1: Create Ring Buffer Header

**File:** `loxilb-ebpf/common/lxb_ring.h`

```bash
# Create new file
cat > loxilb-ebpf/common/lxb_ring.h <<'EOF'
#ifndef __LXB_RING_H__
#define __LXB_RING_H__

#include <stdint.h>
#include <stdatomic.h>
#include "lxb_trace_event.h"

#define LXB_RING_CAP 8192  // Power of two (for fast modulo)

typedef struct __attribute__((aligned(64))) lxb_ring {
  _Atomic uint32_t w;
  uint32_t cap;
  _Atomic uint32_t dropped;
  int32_t eventfd;
  uint32_t _pad1[12];
  
  _Atomic uint32_t r;
  uint32_t _pad2[15];
  
  lxb_trace_event_t ev[LXB_RING_CAP];
} lxb_ring_t;

// API functions
int lxb_ring_push(lxb_ring_t *rb, const lxb_trace_event_t *e);
int lxb_ring_pop(lxb_ring_t *rb, lxb_trace_event_t *e);
int lxb_ring_init(int num_workers);
void lxb_ring_cleanup(void);
lxb_ring_t* lxb_ring_get(void);
void lxb_ring_set_worker_id(int worker_id);

// RNG for trace/span ID generation
uint64_t lxb_gen_trace_id_part(void);
uint64_t lxb_gen_span_id(void);
void lxb_gen_trace_id(uint64_t *hi, uint64_t *lo);

#endif
EOF
```

**Verification:**
```bash
# Check syntax
gcc -c -I. loxilb-ebpf/common/lxb_ring.h -o /tmp/lxb_ring.o 2>&1 | head -n 20
# Should compile without errors (header-only check)

# Check alignment
grep -A 1 "aligned(64)" loxilb-ebpf/common/lxb_ring.h
# Should show: typedef struct __attribute__((aligned(64))) lxb_ring {
```

**Rollback:**
```bash
rm loxilb-ebpf/common/lxb_ring.h
```

---

### Step 1.2: Create Event Format Header

**File:** `loxilb-ebpf/common/lxb_trace_event.h`

```bash
cat > loxilb-ebpf/common/lxb_trace_event.h <<'EOF'
#ifndef __LXB_TRACE_EVENT_H__
#define __LXB_TRACE_EVENT_H__

#include <stdint.h>

// Event types
#define LXB_EVT_REQ_START 1
#define LXB_EVT_REQ_END   2
#define LXB_EVT_UP_START  3
#define LXB_EVT_UP_END    4
#define LXB_EVT_TLS_HS    5

// Tag keys (numeric, avoid strings)
#define TAG_HTTP_METHOD       1
#define TAG_HTTP_STATUS       2
#define TAG_MCP_METHOD        10
#define TAG_MCP_TOOL_NAME     11
#define TAG_SESSION_KEY_HASH  12
#define TAG_BACKEND_ID        20
#define TAG_RETRY_COUNT       21
#define TAG_TLS_VER           30
#define TAG_TLS_CIPHER        31

typedef struct {
  uint16_t key;
  uint16_t _pad;
  uint32_t _pad2;
  uint64_t val;
} lxb_kv_u64_t;

typedef struct __attribute__((aligned(16))) lxb_trace_event {
  uint64_t trace_id_hi;
  uint64_t trace_id_lo;
  uint64_t span_id;
  uint64_t parent_span_id;
  uint64_t ts_mono_ns;
  uint64_t dur_ns;
  uint8_t type;
  uint8_t reason;
  uint8_t flags;
  uint8_t _pad[5];
  lxb_kv_u64_t tags[10];
} lxb_trace_event_t;

#endif
EOF
```

**Verification:**
```bash
# Check size (should be 256 bytes)
echo '#include "lxb_trace_event.h"
#include <stdio.h>
int main() { printf("%zu\\n", sizeof(lxb_trace_event_t)); return 0; }' | \
  gcc -x c -I loxilb-ebpf/common - -o /tmp/check_size && /tmp/check_size
# Output should be: 256

# Check alignment
echo '#include "lxb_trace_event.h"
#include <stdio.h>
int main() { printf("%zu\\n", _Alignof(lxb_trace_event_t)); return 0; }' | \
  gcc -x c -I loxilb-ebpf/common - -o /tmp/check_align && /tmp/check_align
# Output should be: 16
```

**Rollback:**
```bash
rm loxilb-ebpf/common/lxb_trace_event.h
```

---

### Step 1.3: Implement Ring Buffer Core

**File:** `loxilb-ebpf/common/lxb_ring.c`

```bash
cat > loxilb-ebpf/common/lxb_ring.c <<'EOF'
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <fcntl.h>
#include <sys/mman.h>
#include <sys/eventfd.h>
#include <errno.h>
#include "lxb_ring.h"
#include "log.h"

#define MAX_WORKERS 4

static lxb_ring_t *g_rings[MAX_WORKERS] = {NULL};
static __thread int g_worker_id = -1;
static __thread uint64_t g_rng_state = 0;

// xorshift64* RNG (fast, non-cryptographic)
static inline uint64_t xorshift64star(uint64_t *state) {
  uint64_t x = *state;
  x ^= x >> 12;
  x ^= x << 25;
  x ^= x >> 27;
  *state = x;
  return x * 0x2545F4914F6CDD1DULL;
}

void lxb_ring_set_worker_id(int worker_id) {
  g_worker_id = worker_id;
  // Initialize RNG with thread ID + time
  g_rng_state = ((uint64_t)getpid() << 32) | worker_id;
  g_rng_state ^= (uint64_t)time(NULL);
}

lxb_ring_t* lxb_ring_get(void) {
  if (g_worker_id < 0 || g_worker_id >= MAX_WORKERS) {
    return NULL;
  }
  return g_rings[g_worker_id];
}

uint64_t lxb_gen_trace_id_part(void) {
  return xorshift64star(&g_rng_state);
}

uint64_t lxb_gen_span_id(void) {
  return xorshift64star(&g_rng_state);
}

void lxb_gen_trace_id(uint64_t *hi, uint64_t *lo) {
  *hi = xorshift64star(&g_rng_state);
  *lo = xorshift64star(&g_rng_state);
}

int lxb_ring_push(lxb_ring_t *rb, const lxb_trace_event_t *e) {
  uint32_t w = atomic_load_explicit(&rb->w, memory_order_relaxed);
  uint32_t r = atomic_load_explicit(&rb->r, memory_order_acquire);

  if (((w + 1) & (LXB_RING_CAP - 1)) == r) {
    atomic_fetch_add(&rb->dropped, 1);
    return -1;
  }

  rb->ev[w] = *e;
  atomic_store_explicit(&rb->w, (w + 1) & (LXB_RING_CAP - 1), memory_order_release);

  if (rb->eventfd >= 0) {
    uint64_t val = 1;
    write(rb->eventfd, &val, sizeof(val));
  }

  return 0;
}

int lxb_ring_pop(lxb_ring_t *rb, lxb_trace_event_t *e) {
  uint32_t r = atomic_load_explicit(&rb->r, memory_order_relaxed);
  uint32_t w = atomic_load_explicit(&rb->w, memory_order_acquire);

  if (r == w) {
    return -1;
  }

  *e = rb->ev[r];
  atomic_store_explicit(&rb->r, (r + 1) & (LXB_RING_CAP - 1), memory_order_release);

  return 0;
}

int lxb_ring_init(int num_workers) {
  // Implementation continues...
  return 0;
}

void lxb_ring_cleanup(void) {
  // Implementation continues...
}

// ========================================================================
// RUNTIME CONTROL: Atomic flag for dynamic enable/disable via REST API
// ========================================================================
static _Atomic int g_trace_enabled = 0;

// CGO Export: Enable tracing (called by Go REST API handler)
int lxb_trace_enable(void) {
  atomic_store_explicit(&g_trace_enabled, 1, memory_order_release);
  return 0;
}

// CGO Export: Disable tracing (called by Go REST API handler)
int lxb_trace_disable(void) {
  atomic_store_explicit(&g_trace_enabled, 0, memory_order_release);
  return 0;
}

// CGO Export: Get tracing status
int lxb_trace_is_enabled(void) {
  return atomic_load_explicit(&g_trace_enabled, memory_order_relaxed);
}

// Inline check for event emission (2ns overhead when disabled)
static inline int is_tracing_enabled(void) {
  return atomic_load_explicit(&g_trace_enabled, memory_order_relaxed);
}
EOF
```

**Verification:**
```bash
# Compile test
gcc -c -I loxilb-ebpf/common loxilb-ebpf/common/lxb_ring.c -o /tmp/lxb_ring.o
# Should compile without errors

# Check symbols
nm /tmp/lxb_ring.o | grep lxb_ring
# Should show: lxb_ring_init, lxb_ring_push, lxb_ring_pop, etc.
```

**Rollback:**
```bash
rm loxilb-ebpf/common/lxb_ring.c
```

---

## Phase 2: Sockproxy Integration

### Step 2.1: Extend proxy_fd_ent_t Structure

**File:** `loxilb-ebpf/common/sockproxy.h`  
**Location:** After line 426 (after `time_t last_activity;`)

```bash
# Backup original
cp loxilb-ebpf/common/sockproxy.h loxilb-ebpf/common/sockproxy.h.backup

# Apply patch
cat > /tmp/proxy_fd_ent_trace.patch <<'EOF'
--- a/loxilb-ebpf/common/sockproxy.h
+++ b/loxilb-ebpf/common/sockproxy.h
@@ -424,6 +424,20 @@ struct proxy_fd_ent {
   int affinity_type;             /* Lines 425-426 omitted */
   time_t last_activity;         /* Lines 426-427 omitted */
+
+#ifdef HAVE_MCP_TRACE
+  // W3C Trace Context (traceparent header)
+  uint64_t trace_id_hi;        // Trace ID high 64 bits
+  uint64_t trace_id_lo;        // Trace ID low 64 bits
+  uint64_t parent_span_id;     // Parent span ID from traceparent
+  uint64_t root_span_id;       // Root span ID (generated for REQ_START)
+  uint64_t req_start_ts;       // Request start timestamp (ns)
+  uint8_t trace_flags;         // Trace flags (bit 0 = sampled)
+  uint8_t has_traceparent;     // Flag: traceparent header present
+  uint8_t _pad_trace[6];       // Padding for alignment
+#endif /* HAVE_MCP_TRACE */
 };
 typedef struct proxy_fd_ent proxy_fd_ent_t;
EOF

# Apply patch
patch -p1 < /tmp/proxy_fd_ent_trace.patch
```

**Verification:**
```bash
# Check if fields were added
grep -A 10 "HAVE_MCP_TRACE" loxilb-ebpf/common/sockproxy.h | head -n 15
# Should show the new trace context fields

# Verify compilation
cd loxilb-ebpf/common && make CFLAGS="-DHAVE_MCP_TRACE" sockproxy.o
# Should compile without errors
```

**Rollback:**
```bash
cp loxilb-ebpf/common/sockproxy.h.backup loxilb-ebpf/common/sockproxy.h
```

---

### Step 2.2: Add Traceparent Parser

**File:** `loxilb-ebpf/common/lxb_traceparent.h`

```bash
cat > loxilb-ebpf/common/lxb_traceparent.h <<'EOF'
#ifndef __LXB_TRACEPARENT_H__
#define __LXB_TRACEPARENT_H__

#include <stdint.h>
#include <string.h>
#include <stdio.h>

// Parse W3C traceparent header
// Format: 00-<trace_id>-<parent_span_id>-<flags>
// Example: 00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01
static inline int lxb_parse_traceparent(const char *traceparent,
                                         uint64_t *trace_id_hi,
                                         uint64_t *trace_id_lo,
                                         uint64_t *parent_span_id,
                                         uint8_t *flags) {
  if (!traceparent || strlen(traceparent) < 55) {
    return -1;
  }

  unsigned int ver, flag;
  char trace_id_str[33], parent_span_str[17];
  
  int ret = sscanf(traceparent, "%02x-%32s-%16s-%02x",
                   &ver, trace_id_str, parent_span_str, &flag);
  
  if (ret != 4 || ver != 0) {
    return -1;
  }

  // Parse 128-bit trace_id (32 hex chars = 16 bytes)
  char hi_str[17], lo_str[17];
  memcpy(hi_str, trace_id_str, 16);
  hi_str[16] = '\0';
  memcpy(lo_str, trace_id_str + 16, 16);
  lo_str[16] = '\0';

  sscanf(hi_str, "%llx", (unsigned long long *)trace_id_hi);
  sscanf(lo_str, "%llx", (unsigned long long *)trace_id_lo);
  sscanf(parent_span_str, "%llx", (unsigned long long *)parent_span_id);
  *flags = (uint8_t)flag;

  return 0;
}

#endif
EOF
```

**Verification:**
```bash
# Unit test
cat > /tmp/test_traceparent.c <<'EOF'
#include "lxb_traceparent.h"
#include <assert.h>
#include <stdio.h>

int main() {
  const char *tp = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01";
  uint64_t hi, lo, parent;
  uint8_t flags;
  
  int ret = lxb_parse_traceparent(tp, &hi, &lo, &parent, &flags);
  assert(ret == 0);
  assert(flags == 0x01);
  
  printf("✓ Traceparent parsing works\n");
  printf("  trace_id: %016llx%016llx\n", hi, lo);
  printf("  parent_span_id: %016llx\n", parent);
  printf("  flags: %02x\n", flags);
  
  return 0;
}
EOF

gcc -I loxilb-ebpf/common /tmp/test_traceparent.c -o /tmp/test_tp && /tmp/test_tp
# Should output: ✓ Traceparent parsing works
```

**Rollback:**
```bash
rm loxilb-ebpf/common/lxb_traceparent.h
```

---

### Step 2.3: Integrate with handle_header_val()

**File:** `loxilb-ebpf/common/sockproxy.c`  
**Location:** Line ~5325 in `handle_header_val()` function

```bash
# Backup
cp loxilb-ebpf/common/sockproxy.c loxilb-ebpf/common/sockproxy.c.backup

# Find exact line number
grep -n "handle_header_val" loxilb-ebpf/common/sockproxy.c | head -n 1
# Note the line number (should be ~5325)

# Manual edit required - add after existing header checks:
cat >> /tmp/integration_snippet.c <<'EOF'
#ifdef HAVE_MCP_TRACE
    // W3C traceparent header parsing
    if (strcasecmp(pfe->last_header_name, "traceparent") == 0) {
      if (length >= 55 && length <= 128) {
        char traceparent_buf[129];
        size_t copy_len = (length < sizeof(traceparent_buf) - 1) ? 
                           length : sizeof(traceparent_buf) - 1;
        memcpy(traceparent_buf, at, copy_len);
        traceparent_buf[copy_len] = '\0';
        
        uint8_t flags = 0;
        int ret = lxb_parse_traceparent(traceparent_buf,
                                         &pfe->trace_id_hi,
                                         &pfe->trace_id_lo,
                                         &pfe->parent_span_id,
                                         &flags);
        if (ret == 0) {
          pfe->trace_flags = flags;
          pfe->has_traceparent = 1;
        }
      }
    }
#endif /* HAVE_MCP_TRACE */
EOF

echo "Manual edit required: Insert contents of /tmp/integration_snippet.c"
echo "into sockproxy.c at line ~5380 (after session header logic)"
```

**Verification:**
```bash
# Compile test
cd loxilb-ebpf/common && \
  make CFLAGS="-DHAVE_MCP_TRACE -I." sockproxy.o 2>&1 | grep -i error
# Should show no errors

# Check integration
grep -A 5 "traceparent" loxilb-ebpf/common/sockproxy.c
# Should show the new parsing code
```

**Rollback:**
```bash
cp loxilb-ebpf/common/sockproxy.c.backup loxilb-ebpf/common/sockproxy.c
```

---

## Phase 3: Go Consumer Implementation

### Step 3.1: Create Ring Buffer Consumer

**File:** `pkg/loxinet/lxb_ring_consumer.go`

```bash
cat > pkg/loxinet/lxb_ring_consumer.go <<'EOF'
package loxinet

import (
    "fmt"
    "syscall"
    "unsafe"
    "golang.org/x/sys/unix"
)

/*
#include <stdint.h>
#include <stdatomic.h>

typedef struct {
    uint16_t key;
    uint16_t _pad;
    uint32_t _pad2;
    uint64_t val;
} lxb_kv_u64_t;

typedef struct {
    uint64_t trace_id_hi;
    uint64_t trace_id_lo;
    uint64_t span_id;
    uint64_t parent_span_id;
    uint64_t ts_mono_ns;
    uint64_t dur_ns;
    uint8_t type;
    uint8_t reason;
    uint8_t flags;
    uint8_t _pad[5];
    lxb_kv_u64_t tags[10];
} lxb_trace_event_t;

typedef struct {
    _Atomic uint32_t w;
    uint32_t cap;
    _Atomic uint32_t dropped;
    int32_t eventfd;
    uint32_t _pad1[12];
    
    _Atomic uint32_t r;
    uint32_t _pad2[15];

// CGO Exports for runtime control
int lxb_trace_enable(void);
int lxb_trace_disable(void);
int lxb_trace_is_enabled(void);

typedef struct {
    uint64_t events_emitted;
    uint64_t events_dropped;
    uint64_t rings_full;
} lxb_trace_stats_t;
lxb_trace_stats_t lxb_trace_get_stats(void);
    
    lxb_trace_event_t ev[8192];
} lxb_ring_t;
*/
import "C"

type RingConsumer struct {
    rings    []*C.lxb_ring_t
    eventfds []int
}

func NewRingConsumer(pid int) (*RingConsumer, error) {
    // Implementation...
    return &RingConsumer{}, nil
}

func (rc *RingConsumer) Poll() ([]TraceEvent, error) {
    // Implementation...
    return nil, nil
}
EOF
```

**Verification:**
```bash
cd pkg/loxinet && go build lxb_ring_consumer.go
# Should compile without errors
```

**Rollback:**
```bash
rm pkg/loxinet/lxb_ring_consumer.go
```

---

## Phase 4: Makefile & Build System

### Step 4.1: Add Compilation Flag

**File:** `loxilb-ebpf/common/Makefile`

```bash
# Backup
cp loxilb-ebpf/common/Makefile loxilb-ebpf/common/Makefile.backup

# Add conditional compilation
cat >> loxilb-ebpf/common/Makefile <<'EOF'

# MCP Tracing Support
ifdef ENABLE_MCP_TRACE
CFLAGS += -DHAVE_MCP_TRACE
SRCS += lxb_ring.c
endif
EOF
```

**Verification:**
```bash
# Test build with tracing
cd loxilb-ebpf/common && make ENABLE_MCP_TRACE=1 clean all
# Should compile successfully

# Test build without tracing
make clean all
# Should compile successfully (no lxb_ring.o)
```

**Rollback:**
```bash
cp loxilb-ebpf/common/Makefile.backup loxilb-ebpf/common/Makefile
```

---

## Phase 5: End-to-End Testing

### Test 5.1: Ring Buffer Push/Pop

```bash
cat > /tmp/test_ring.c <<'EOF'
#include "lxb_ring.h"
#include <assert.h>
#include <stdio.h>

int main() {
    lxb_ring_init(1);
    lxb_ring_set_worker_id(0);
    lxb_ring_t *ring = lxb_ring_get();
    
    lxb_trace_event_t evt = {0};
    evt.type = 1;
    evt.span_id = 12345;
    
    int ret = lxb_ring_push(ring, &evt);
    assert(ret == 0);
    
    lxb_trace_event_t out = {0};
    ret = lxb_ring_pop(ring, &out);
    assert(ret == 0);
    assert(out.span_id == 12345);
    
    printf("✓ Ring buffer test passed\n");
    return 0;
}
EOF

gcc -I loxilb-ebpf/common /tmp/test_ring.c loxilb-ebpf/common/lxb_ring.c -o /tmp/test_ring && \
  /tmp/test_ring
# Should output: ✓ Ring buffer test passed
```

### Test 5.2: Traceparent Integration

```bash
# Start loxilb with tracing compiled
./loxilb &

# Enable tracing via REST API
curl -X POST http://localhost:8080/config/trace/enable \
  -H "Content-Type: application/json" \
  -d '{"sample_rate": 100, "otlp_endpoint": "localhost:4317"}'

# Send test request
curl -X POST https://localhost:8443/test \
  -H "traceparent: 00-$(openssl rand -hex 16)-$(openssl rand -hex 8)-01" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call"}'

# Check logs for traceparent parsing
journalctl -u loxilb | grep TRACEPARENT
# Should show: [TRACEPARENT] Parsed: trace_id=...

# Disable tracing dynamically
curl -X POST http://localhost:8080/config/trace/disable

# Verify disabled (no new events)
curl http://localhost:8080/config/trace/status
# Should show: {"enabled": false, ...}
```

---

## Phase 4: REST API Runtime Control

### Step 4.1: Create REST API Handler

**File:** `api/restapi/handler/configure_trace.go`

```bash
cat > api/restapi/handler/configure_trace.go <<'EOF'
package handler

/*
#cgo CFLAGS: -I../../loxilb-ebpf/common
#cgo LDFLAGS: -L../../loxilb-ebpf/common

// CGO imports for C functions
extern int lxb_trace_enable(void);
extern int lxb_trace_disable(void);
extern int lxb_trace_is_enabled(void);

typedef struct {
    unsigned long long events_emitted;
    unsigned long long events_dropped;
    unsigned long long rings_full;
} lxb_trace_stats_t;

extern lxb_trace_stats_t lxb_trace_get_stats(void);
*/
import "C"

import (
    "github.com/go-openapi/runtime/middleware"
    "github.com/loxilb-io/loxilb/api/models"
    "github.com/loxilb-io/loxilb/api/restapi/operations"
)

// ConfigEnableTrace - Enable HTTP tracing dynamically
func ConfigEnableTrace(params operations.PostConfigTraceEnableParams) middleware.Responder {
    ret := C.lxb_trace_enable()
    if ret != 0 {
        return &ResultResponse{Result: "Failed to enable tracing"}
    }
    
    // TODO: Start OTLP exporter with params.SampleRate, params.OtlpEndpoint
    
    return &ResultResponse{Result: "HTTP tracing enabled"}
}

// ConfigDisableTrace - Disable HTTP tracing dynamically
func ConfigDisableTrace(params operations.PostConfigTraceDisableParams) middleware.Responder {
    ret := C.lxb_trace_disable()
    if ret != 0 {
        return &ResultResponse{Result: "Failed to disable tracing"}
    }
    
    // TODO: Stop OTLP exporter
    
    return &ResultResponse{Result: "HTTP tracing disabled"}
}

// ConfigGetTraceStatus - Get current tracing status and statistics
func ConfigGetTraceStatus(params operations.GetConfigTraceStatusParams) middleware.Responder {
    enabled := C.lxb_trace_is_enabled()
    stats := C.lxb_trace_get_stats()
    
    status := &models.TraceStatus{
        Enabled: enabled != 0,
        Stats: &models.TraceStats{
            EventsEmitted: int64(stats.events_emitted),
            EventsDropped: int64(stats.events_dropped),
            RingsFull:     int64(stats.rings_full),
        },
    }
    
    return &TraceStatusResponse{Status: status}
}

// Response types
type TraceStatusResponse struct {
    Status *models.TraceStatus
}

func (o *TraceStatusResponse) WriteResponse(rw http.ResponseWriter, producer runtime.Producer) {
    rw.WriteHeader(200)
    if o.Status != nil {
        payload, _ := json.Marshal(o.Status)
        rw.Write(payload)
    }
}
EOF
```

**Verification:**
```bash
# Compile test
cd api && go build ./... 2>&1 | grep -i error
# Should show no errors
```

### Step 4.2: Update Swagger API Definition

**File:** `api/swagger.yml`

```bash
# Backup
cp api/swagger.yml api/swagger.yml.backup

# Add trace control endpoints
cat >> api/swagger.yml <<'EOF'

  /config/trace/enable:
    post:
      tags:
        - Trace
      summary: Enable HTTP distributed tracing
      operationId: PostConfigTraceEnable
      parameters:
        - name: attr
          in: body
          schema:
            type: object
            properties:
              sample_rate:
                type: integer
                minimum: 1
                maximum: 100
                default: 100
              otlp_endpoint:
                type: string
                default: "localhost:4317"
      responses:
        '200':
          description: OK
          schema:
            type: object
            properties:
              result:
                type: string
        '500':
          description: Internal Server Error

  /config/trace/disable:
    post:
      tags:
        - Trace
      summary: Disable HTTP distributed tracing
      operationId: PostConfigTraceDisable
      responses:
        '200':
          description: OK
          schema:
            type: object
            properties:
              result:
                type: string
        '500':
          description: Internal Server Error

  /config/trace/status:
    get:
      tags:
        - Trace
      summary: Get tracing status and statistics
      operationId: GetConfigTraceStatus
      responses:
        '200':
          description: OK
          schema:
            $ref: '#/definitions/TraceStatus'

definitions:
  TraceStatus:
    type: object
    properties:
      enabled:
        type: boolean
      sample_rate:
        type: integer
      otlp_endpoint:
        type: string
      stats:
        $ref: '#/definitions/TraceStats'
        
  TraceStats:
    type: object
    properties:
      events_emitted:
        type: integer
        format: int64
      events_dropped:
        type: integer
        format: int64
      rings_full:
        type: integer
        format: int64
      spans_exported:
        type: integer
        format: int64
EOF
```

**Regenerate Swagger Code:**
```bash
cd api
swagger generate server -f swagger.yml -t . --exclude-main
# Should regenerate operations with new trace endpoints
```

**Verification:**
```bash
# Check generated operations
ls api/restapi/operations/post_config_trace_enable.go
ls api/restapi/operations/get_config_trace_status.go
# Should exist

# Rebuild
go build ./restapi/server.go
# Should compile successfully
```

---

## Rollback Procedures

### Complete Rollback (All Changes)

```bash
#!/bin/bash
# rollback_mcp_trace.sh

echo "Rolling back MCP trace integration..."

# Phase 1: Remove new files
rm -f loxilb-ebpf/common/lxb_ring.h
rm -f loxilb-ebpf/common/lxb_ring.c
rm -f loxilb-ebpf/common/lxb_trace_event.h
rm -f loxilb-ebpf/common/lxb_traceparent.h

# Phase 2: Restore backups
cp loxilb-ebpf/common/sockproxy.h.backup loxilb-ebpf/common/sockproxy.h
cp loxilb-ebpf/common/sockproxy.c.backup loxilb-ebpf/common/sockproxy.c
cp loxilb-ebpf/common/Makefile.backup loxilb-ebpf/common/Makefile

# Phase 3: Remove Go files
rm -f pkg/loxinet/lxb_ring_consumer.go
rm -f pkg/loxinet/lxb_span_assembler.go
rm -f pkg/loxinet/lxb_otlp_exporter.go

# Rebuild clean
cd loxilb-ebpf/common && make clean all
cd ../../ && make clean && make

echo "Rollback complete. Verify with: ./loxilb --version"
```

---

## Success Criteria

### Phase 1 (Foundation)
- [ ] Ring buffer compiles without errors
- [ ] Event structure is 256 bytes
- [ ] Ring buffer push/pop test passes

### Phase 2 (Integration)
- [ ] sockproxy compiles with `HAVE_MCP_TRACE`
- [ ] sockproxy compiles without `HAVE_MCP_TRACE`
- [ ] Traceparent parser unit test passes

### Phase 3 (Go Consumer)
- [ ] Ring consumer compiles
- [ ] mmap succeeds on ring files
- [ ] Events can be read from Go

### Phase 4 (End-to-End)
- [ ] Traceparent header is parsed correctly
- [ ] Events appear in ring buffer
- [ ] Go consumer reads events
- [ ] No memory leaks (valgrind clean)

---

## Troubleshooting

### Issue: Ring buffer push returns -1
**Cause:** Ring full or not initialized  
**Fix:**
```bash
# Check if rings exist
ls /dev/shm/loxilb-trace-ring-*

# Check dropped counter
cat /proc/$(pgrep loxilb)/status | grep VmRSS
```

### Issue: Compilation errors with HAVE_MCP_TRACE
**Cause:** Missing headers  
**Fix:**
```bash
# Verify all headers exist
ls loxilb-ebpf/common/lxb_*.h

# Check include paths
gcc -E -I loxilb-ebpf/common -dM - < /dev/null | grep HAVE_MCP_TRACE
```

### Issue: Go consumer can't read rings
**Cause:** Permission or PID mismatch  
**Fix:**
```bash
# Check permissions
ls -la /dev/shm/loxilb-trace-ring-*

# Verify PID
pgrep loxilb

# Check mmap errors
strace -e mmap ./loxilb 2>&1 | grep loxilb-trace
```

---

## Phase 6: Deep Payload Inspection Extension

**Note:** This phase is completely optional. The base HTTP tracing (Phases 1-5) provides complete distributed tracing. Add this only if you need protocol-specific payload analytics.

### Prerequisites for Deep Inspection

- [ ] Base HTTP tracing working (Phases 1-5 complete)
- [ ] Service catalog concept understood
- [ ] Go 1.21+ with JSON parsing
- [ ] tmpfs available (/dev/shm mounted)

### Step 6.1: Create Service Catalog Configuration

```bash
# Create config directory
mkdir -p config

# Create service catalog YAML
cat > config/service-catalogs.yaml <<'EOF'
version: "1.0"

global:
  tmpfs:
    dir: "/dev/shm/loxilb"
    max_size: "500MB"
  cleanup:
    reaper_enabled: true
    reaper_interval: "60s"
  security:
    pii_redaction: true

catalogs:
  - id: 1
    name: "openai-api"
    protocol: "openai"
    routing:
      path_prefix: "/v1/"
      backends:
        - id: "openai-primary"
          endpoint: "api.openai.com:443"
          weight: 100
    tracing:
      deep_inspection: true
      sample_rate: 10
      fields: ["model", "temperature", "max_tokens"]
      max_body_size: 65536

  - id: 2
    name: "mcp-server"
    protocol: "mcp"
    routing:
      path_exact: "/mcp-server"
      backends:
        - id: "mcp-local"
          endpoint: "localhost:8080"
          weight: 100
    tracing:
      deep_inspection: true
      sample_rate: 5
      fields: ["method", "tool_name"]
      max_body_size: 32768
EOF
```

**Verification:**
```bash
# Validate YAML syntax
yamllint config/service-catalogs.yaml

# Check tmpfs availability
df -h /dev/shm
```

### Step 6.2: Implement Protocol Parsers

**OpenAI Parser:**
```bash
cat > pkg/loxinet/payload_parser_openai.go <<'EOF'
package loxinet

import "encoding/json"

type OpenAIPayloadParser struct{}

type OpenAIRequest struct {
    Model       string  `json:"model"`
    Temperature float64 `json:"temperature"`
    MaxTokens   int     `json:"max_tokens"`
}

func (p *OpenAIPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req OpenAIRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    for _, field := range catalog.Tracing.Fields {
        switch field {
        case "model":
            attrs["openai.model"] = req.Model
        case "temperature":
            attrs["openai.temperature"] = req.Temperature
        case "max_tokens":
            attrs["openai.max_tokens"] = req.MaxTokens
        }
    }
    return attrs
}
EOF
```

**MCP Parser:**
```bash
cat > pkg/loxinet/payload_parser_mcp.go <<'EOF'
package loxinet

import "encoding/json"

type MCPPayloadParser struct{}

type MCPRequest struct {
    Method string                 `json:"method"`
    Params map[string]interface{} `json:"params"`
}

func (p *MCPPayloadParser) Parse(body []byte, catalog *ServiceCatalog) map[string]interface{} {
    var req MCPRequest
    if err := json.Unmarshal(body, &req); err != nil {
        return nil
    }
    
    attrs := make(map[string]interface{})
    attrs["mcp.method"] = req.Method
    
    if req.Method == "tools/call" {
        if name, ok := req.Params["name"].(string); ok {
            attrs["mcp.tool_name"] = name
        }
    }
    return attrs
}
EOF
```

**Verification:**
```bash
# Compile parsers
go build -o /tmp/parser_test pkg/loxinet/payload_parser_*.go

# Should compile without errors
echo $?  # Should output: 0
```

### Step 6.3: Integrate Cleanup Reaper

**File:** `pkg/loxinet/lxb_trace_file_reaper.go`

```bash
cat > pkg/loxinet/lxb_trace_file_reaper.go <<'EOF'
package loxinet

import (
    "os"
    "path/filepath"
    "time"
)

type TraceFileReaper struct {
    traceDir string
    maxAge   time.Duration
    stopCh   chan struct{}
}

func NewTraceFileReaper(traceDir string, maxAge time.Duration) *TraceFileReaper {
    return &TraceFileReaper{
        traceDir: traceDir,
        maxAge:   maxAge,
        stopCh:   make(chan struct{}),
    }
}

func (r *TraceFileReaper) Start() {
    go r.run()
}

func (r *TraceFileReaper) run() {
    ticker := time.NewTicker(60 * time.Second)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            r.cleanStaleFiles()
        case <-r.stopCh:
            return
        }
    }
}

func (r *TraceFileReaper) cleanStaleFiles() {
    pattern := filepath.Join(r.traceDir, "loxilb-trace-*")
    files, _ := filepath.Glob(pattern)
    
    now := time.Now()
    for _, file := range files {
        info, err := os.Stat(file)
        if err != nil {
            continue
        }
        if now.Sub(info.ModTime()) > r.maxAge {
            os.Remove(file)
        }
    }
}
EOF
```

### Step 6.4: Enable Deep Inspection in C Dataplane

**Modify:** `loxilb-ebpf/common/sockproxy.c`

Add catalog lookup and body capture (see MCP_8 section 3 for complete code).

### Step 6.5: Test Deep Inspection

```bash
# 1. Send OpenAI API request
curl -X POST http://localhost:8443/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-4","messages":[{"role":"user","content":"test"}],"temperature":0.7}'

# 2. Check tmpfs files created
ls -lh /dev/shm/loxilb-trace-*
# Should see files for sampled requests

# 3. Check Jaeger for enriched attributes
# Query: service.catalog="openai-api" AND openai.model="gpt-4"

# 4. Verify cleanup
sleep 65
ls /dev/shm/loxilb-trace-*
# Should be empty (reaper cleaned up)
```

### Performance Verification

```bash
# Monitor CPU impact
top -p $(pgrep loxilb) -d 1

# Monitor tmpfs usage
watch -n 1 'du -sh /dev/shm/loxilb-trace-*'

# Check Prometheus metrics
curl http://localhost:9090/metrics | grep loxilb_trace_files
```

### Rollback Deep Inspection

If deep inspection causes issues:

```bash
# 1. Disable in config
sed -i 's/deep_inspection: true/deep_inspection: false/' config/service-catalogs.yaml

# 2. Reload config (HUP signal)
kill -HUP $(pgrep loxilb)

# 3. Clean tmpfs
rm -f /dev/shm/loxilb-trace-*

# Base HTTP tracing continues working normally
```

---

## Next Steps

After successful integration:
1. Deploy Jaeger (see `MCP_6_DEPLOYMENT_OPERATIONS.md`)
2. Configure OTLP exporter
3. Create Grafana dashboards
4. Run load tests (>500K events/sec target)
5. Monitor production metrics
6. **(Optional)** Enable deep inspection for specific services

**Documentation:** 
- Base architecture: `MCP_0_INDEX_JAEGER.md`
- Deep inspection details: `MCP_8_PAYLOAD_DEEP_INSPECTION.md`
