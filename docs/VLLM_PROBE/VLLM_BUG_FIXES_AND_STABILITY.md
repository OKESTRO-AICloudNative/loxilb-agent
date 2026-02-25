# vLLM Monitor: Bug Fixes & Stability Implementation Plan

## Document Information

| Field | Value |
|-------|-------|
| Version | 1.0.0 |
| Status | Implementation Ready |
| Audience | Backend / eBPF Engineers |
| Related | [vLLM Monitoring Deep Dive](VLLM_MONITORING_IMPLEMENTATION_DEEPDIVE.md), [Cross-Layer Correlation](VLLM_CROSS_LAYER_CORRELATION.md) |

---

## Overview

This document covers **six concrete implementation items** that must be completed before the vLLM monitor is considered production-stable. Items are ordered by severity: correctness bugs first, then structural gaps, then operational improvements.

Items covered:
1. [BPF header payload offset verification](#1-bpf-header-payload-offset-verification)
2. [Per-PID uprobe link management](#2-per-pid-uprobe-link-management)
3. [Graceful shutdown WaitGroup](#3-graceful-shutdown-waitgroup)
4. [Re-Start channel recreation](#4-re-start-after-stop-channel-recreation)
5. [EventType enum completeness](#5-eventtype-enum-completeness)
6. [CleanupStale periodic goroutine + O(log n) eviction](#6-cleanupstale-periodic-goroutine--olog-n-eviction)
7. [MonitorRegistry thread safety](#7-monitorregistry-thread-safety)

---

## 1. BPF Header Payload Offset Verification

### Problem

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go) — `parseEvent()` function  
**Severity:** Critical — potential silent data corruption on every event

The Go parser hardcodes `payloadOffset := 24` as the byte offset at which event-specific payload begins:

```go
// Current code (possibly wrong):
payloadOffset := 24
payload := data[payloadOffset:]
```

The BPF-side header struct is `struct ai_event_header` in [gpu-ebpf/headers/ai_framework_common.bpf.h](../../gpu-ebpf/headers/ai_framework_common.bpf.h):

```c
struct ai_event_header {
    __u64 timestamp_ns;    // offset 0,  size 8
    __u32 pid;             // offset 8,  size 4
    __u32 tid;             // offset 12, size 4
    __u8  framework_type;  // offset 16, size 1
    __u8  event_type;      // offset 17, size 1
    __u8  event_flags;     // offset 18, size 1
    __u8  reserved;        // offset 19, size 1
    __u32 padding;         // offset 20, size 4
} __attribute__((packed)); // total = 24 bytes with packed
```

With `__attribute__((packed))` the struct is **24 bytes** (8+4+4+1+1+1+1+4 = 24). The 32-byte figure referenced in previous analysis appears to be from a `_Static_assert` written against a different version or counting the outer `ai_framework_event` wrapper. This must be **confirmed empirically** before assuming correctness.

### Root Cause

The C and Go struct sizes were never verified by a shared test. If padding or alignment rules silently changed in the BPF header (e.g., someone added a field or removed `packed`), all payload parsing would silently misread fields.

### Implementation

**Step A — Add a BPF-side size print in a test binary**

Create `gpu-ebpf/utils/check_sizes.c`:

```c
#include <stdio.h>
#include "../headers/ai_framework_common.bpf.h"

int main(void) {
    printf("sizeof(ai_event_header)   = %zu\n", sizeof(struct ai_event_header));
    printf("sizeof(ai_framework_event)= %zu\n", sizeof(struct ai_framework_event));
    printf("offsetof(payload)         = %zu\n", offsetof(struct ai_framework_event, payload));
    return 0;
}
```

Add to `gpu-ebpf/Makefile`:
```makefile
check-sizes:
	gcc -I headers/ utils/check_sizes.c -o /tmp/check_sizes && /tmp/check_sizes
```

Run `make check-sizes` and record the output. The Go parser's `payloadOffset` **must match** `offsetof(ai_framework_event, payload)` from the C output.

**Step B — Add Go test that round-trips a known event**

Create `pkg/aimon/vllm/parse_test.go`:

```go
package vllm

import (
    "encoding/binary"
    "testing"
)

// TestParseEventRequestArrive constructs a synthetic binary event matching
// the C struct layout and verifies all fields parse correctly.
func TestParseEventRequestArrive(t *testing.T) {
    const payloadOffset = 24 // must match ai_event_header sizeof

    buf := make([]byte, payloadOffset+32)

    // Header: timestamp_ns = 1000000, pid = 42, tid = 43
    binary.LittleEndian.PutUint64(buf[0:8], 1000000)
    binary.LittleEndian.PutUint32(buf[8:12], 42)
    binary.LittleEndian.PutUint32(buf[12:16], 43)
    buf[16] = AIFrameworkVLLM    // framework_type
    buf[17] = AIEventRequestArrive // event_type
    buf[18] = 0                  // event_flags
    buf[19] = 0                  // reserved
    binary.LittleEndian.PutUint32(buf[20:24], 0) // padding

    // Payload: request_id_high=0xAABBCCDD, request_id_low=0x11223344, tokens=128
    binary.LittleEndian.PutUint64(buf[payloadOffset:payloadOffset+8],   0xAABBCCDD)
    binary.LittleEndian.PutUint64(buf[payloadOffset+8:payloadOffset+16], 0x11223344)
    binary.LittleEndian.PutUint32(buf[payloadOffset+16:payloadOffset+20], 128)

    m := &VLLMMarkerMonitor{}
    evt, err := m.parseEvent(buf)
    if err != nil {
        t.Fatalf("parseEvent failed: %v", err)
    }

    if evt.PID != 42 {
        t.Errorf("PID: got %d, want 42", evt.PID)
    }
    if evt.RequestIDHigh != 0xAABBCCDD {
        t.Errorf("RequestIDHigh: got %x, want 0xAABBCCDD", evt.RequestIDHigh)
    }
    if evt.RequestIDLow != 0x11223344 {
        t.Errorf("RequestIDLow: got %x, want 0x11223344", evt.RequestIDLow)
    }
    if evt.PromptTokens != 128 {
        t.Errorf("PromptTokens: got %d, want 128", evt.PromptTokens)
    }
}
```

If this test fails, adjust `payloadOffset` until it passes. Run this test against the actual BPF ring buffer output to be sure (use `tcpdump`-style raw dump of one ring buffer record in a dev lab).

**Step C — Replace magic number with named constant**

In `vllm_marker_monitor.go`:

```go
// headerSize is the on-wire size of ai_event_header (verified by TestParseEventRequestArrive).
// Must match sizeof(struct ai_event_header) in gpu-ebpf/headers/ai_framework_common.bpf.h.
const aiEventHeaderSize = 24

func (m *VLLMMarkerMonitor) parseEvent(data []byte) (*common.AIFrameworkEvent, error) {
    if len(data) < aiEventHeaderSize {
        return nil, fmt.Errorf("event too short: %d bytes (need %d)", len(data), aiEventHeaderSize)
    }
    // ...
    payload := data[aiEventHeaderSize:]
    // ...
}
```

### Verification

```bash
make check-sizes                         # confirms C struct size
go test ./pkg/aimon/vllm/ -run TestParseEvent -v  # confirms Go parsing
```

---

## 2. Per-PID Uprobe Link Management

### Problem

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go) — `AttachProbes()` and `DetachProbes()`  
**Severity:** High — breaks multi-process vLLM deployments and process teardown

`VLLMMarkerMonitor.links` is a flat `[]link.Link`. Every `AttachProbes(pid)` call appends to the same slice. `DetachProbes(pid)` closes **the entire slice** regardless of which PID is being detached:

```go
// Bug: closes ALL PID links when called for any one PID
func (m *VLLMMarkerMonitor) DetachProbes(ctx context.Context, pid int) error {
    for _, l := range m.links {
        l.Close()
    }
    m.links = nil
    delete(m.attachedPIDs, pid)
    return nil
}
```

**Impact:** If two vLLM worker processes (worker-0 PID 1234, worker-1 PID 5678) are attached and worker-0 exits, `DetachProbes(1234)` will also silently remove all uprobes for worker-1, causing complete monitoring blackout for it.

### Implementation

**Step A — Change `links` from slice to per-PID map**

In `VLLMMarkerMonitor` struct definition:

```go
// Before:
links []link.Link

// After:
links    map[int][]link.Link  // pid → list of uprobe links for that pid
```

Initialize in `NewVLLMMarkerMonitor`:

```go
return &VLLMMarkerMonitor{
    // ...existing fields...
    links:        make(map[int][]link.Link),
    attachedPIDs: make(map[int]struct{}),
}
```

**Step B — Update `AttachProbes` to store per-PID**

```go
func (m *VLLMMarkerMonitor) AttachProbes(ctx context.Context, pid int) error {
    m.mu.Lock()
    defer m.mu.Unlock()

    if _, exists := m.attachedPIDs[pid]; exists {
        return nil
    }

    ex, err := link.OpenExecutable(m.markerLibPath)
    if err != nil {
        return fmt.Errorf("failed to open executable %s: %w", m.markerLibPath, err)
    }

    var pidLinks []link.Link
    for _, target := range probeTargets {
        prog := m.collection.Programs[target.progName]
        if prog == nil {
            log.Printf("[vllm-marker-monitor] Warning: program %s not found", target.progName)
            continue
        }
        l, err := ex.Uprobe(target.funcName, prog, &link.UprobeOptions{PID: pid})
        if err != nil {
            log.Printf("[vllm-marker-monitor] Warning: failed to attach uprobe %s to PID %d: %v",
                target.funcName, pid, err)
            continue
        }
        pidLinks = append(pidLinks, l)
    }

    m.links[pid] = pidLinks
    m.attachedPIDs[pid] = struct{}{}
    log.Printf("[vllm-marker-monitor] Attached %d uprobes to PID %d", len(pidLinks), pid)
    return nil
}
```

**Step C — Update `DetachProbes` to only close target PID's links**

```go
func (m *VLLMMarkerMonitor) DetachProbes(ctx context.Context, pid int) error {
    m.mu.Lock()
    defer m.mu.Unlock()

    if _, exists := m.attachedPIDs[pid]; !exists {
        return nil
    }

    pidLinks := m.links[pid]
    for _, l := range pidLinks {
        l.Close()
    }
    delete(m.links, pid)
    delete(m.attachedPIDs, pid)

    log.Printf("[vllm-marker-monitor] Detached uprobes from PID %d (%d links closed)", pid, len(pidLinks))
    return nil
}
```

**Step D — Update `Stop()` to close all remaining PID links**

```go
// In Stop():
for pid, pidLinks := range m.links {
    for _, l := range pidLinks {
        l.Close()
    }
    log.Printf("[vllm-marker-monitor] Closed %d links for PID %d", len(pidLinks), pid)
}
m.links = make(map[int][]link.Link)
```

### Verification

1. Start two `sleep`-based mock processes that both load `libvllm_markers.so`
2. Verify `len(m.links) == 2` and `len(m.links[pid1]) == 21`
3. Call `DetachProbes(pid1)` — verify `len(m.links) == 1`, links for `pid2` still present
4. Use `bpftool link list` before/after to confirm kernel-level count

---

## 3. Graceful Shutdown WaitGroup

### Problem

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go) — `Start()` and `Stop()`  
**Severity:** High — goroutine leak, potential use-after-free on `m.eventCh` and `m.attachedPIDs`

`Start()` launches three goroutines. `Stop()` only waits for `readEvents` via `doneCh`:

```go
// Current Stop() — only waits for one goroutine:
close(m.stopCh)
select {
case <-m.doneCh:              // waits for readEvents only
case <-time.After(5 * time.Second):
}
m.ringBuf.Close()
// processEvents and periodicProcessDiscovery may still be running here!
```

After `Stop()` returns, `processEvents` may still read from `m.eventCh` after `m.correlator` is no longer valid. `periodicProcessDiscovery` may still write to `m.attachedPIDs` after `Stop()` has already closed the ring buffer and links.

### Implementation

**Step A — Add `wg sync.WaitGroup` to `VLLMMarkerMonitor`**

```go
type VLLMMarkerMonitor struct {
    // ... existing fields ...
    wg     sync.WaitGroup  // tracks all running goroutines
    stopCh chan struct{}
    doneCh chan struct{}    // kept for backward compat in Stop() timeout logic
}
```

**Step B — Wrap all three goroutines in the WaitGroup in `Start()`**

```go
func (m *VLLMMarkerMonitor) Start(ctx context.Context) error {
    // ... init and eBPF load ...

    m.mu.Lock()
    m.running = true
    m.mu.Unlock()

    m.wg.Add(3)

    go func() {
        defer m.wg.Done()
        m.readEvents(ctx)
    }()

    go func() {
        defer m.wg.Done()
        m.processEvents(ctx)
    }()

    go func() {
        defer m.wg.Done()
        m.periodicProcessDiscovery(ctx)
    }()

    log.Printf("[vllm-marker-monitor] Started (3 goroutines)")
    return nil
}
```

Note: Remove `defer close(m.doneCh)` from `readEvents` — `doneCh` is superseded by `wg`.

**Step C — Use `wg.Wait()` with timeout in `Stop()`**

```go
func (m *VLLMMarkerMonitor) Stop(ctx context.Context) error {
    m.mu.Lock()
    if !m.running {
        m.mu.Unlock()
        return nil
    }
    m.running = false
    m.mu.Unlock()

    // Signal all goroutines to stop
    close(m.stopCh)

    // Also close the ring buffer to unblock the blocking ringBuf.Read() call
    // readEvents will receive ringbuf.ErrClosed and return
    if m.ringBuf != nil {
        m.ringBuf.Close()
    }

    // Wait for all goroutines with timeout
    waitDone := make(chan struct{})
    go func() {
        m.wg.Wait()
        close(waitDone)
    }()

    select {
    case <-waitDone:
        log.Printf("[vllm-marker-monitor] All goroutines stopped cleanly")
    case <-time.After(10 * time.Second):
        log.Printf("[vllm-marker-monitor] WARNING: Stop timed out, some goroutines may still be running")
    }

    // Now safe to tear down — all goroutines have stopped (or timed out)
    for pid, pidLinks := range m.links {
        for _, l := range pidLinks {
            l.Close()
        }
        log.Printf("[vllm-marker-monitor] Closed links for PID %d", pid)
    }
    m.links = make(map[int][]link.Link)

    if m.collection != nil {
        m.collection.Close()
    }

    log.Printf("[vllm-marker-monitor] Stopped. Events: received=%d dropped=%d errors=%d",
        atomic.LoadUint64(&m.eventsReceived),
        atomic.LoadUint64(&m.eventsDropped),
        atomic.LoadUint64(&m.parseErrors))

    return nil
}
```

### Verification

Use `github.com/uber-go/goleak` in tests:

```go
func TestVLLMMarkerMonitorStop_NoLeaks(t *testing.T) {
    defer goleak.VerifyNone(t)

    m := NewVLLMMarkerMonitor(nil)
    // inject mock ring buffer, skip eBPF load
    ctx, cancel := context.WithCancel(context.Background())
    // start with mock...
    m.Stop(ctx)
    cancel()
}
```

---

## 4. Re-Start After Stop: Channel Recreation

### Problem

**File:** [pkg/aimon/vllm/vllm_marker_monitor.go](../../pkg/aimon/vllm/vllm_marker_monitor.go) — `Stop()` and second `Start()`  
**Severity:** Medium — panic in production restart scenarios (e.g., Kubernetes pod restarts the agent without exiting the process)

`stopCh` and `doneCh` are created once in `NewVLLMMarkerMonitor`. After `Stop()` calls `close(m.stopCh)`, the channel is closed permanently. A subsequent `Start()` call would have goroutines that immediately see `<-m.stopCh` and return, while `close(m.stopCh)` inside the next `Stop()` call would panic with "close of closed channel".

### Implementation

At the **end** of `Stop()`, after all goroutines have finished and eBPF resources are closed, recreate the channels:

```go
func (m *VLLMMarkerMonitor) Stop(ctx context.Context) error {
    // ... (existing shutdown logic) ...

    // Reset channels so Start() can be called again safely
    m.stopCh = make(chan struct{})
    m.doneCh = make(chan struct{})
    m.eventCh = make(chan *common.AIFrameworkEvent, cap(m.eventCh))

    return nil
}
```

Also reset the ring buffer and collection fields so `Start()` reloads them:

```go
    m.ringBuf = nil
    m.collection = nil
    m.initialized = false
```

### Verification

```go
func TestVLLMMarkerMonitorRestartSafe(t *testing.T) {
    m := NewVLLMMarkerMonitor(nil)
    // first lifecycle
    m.Start(mockCtx)
    m.Stop(mockCtx)
    // second lifecycle — must not panic
    require.NotPanics(t, func() {
        m.Start(mockCtx)
        m.Stop(mockCtx)
    })
}
```

---

## 5. EventType Enum Completeness

### Problem

**File:** [pkg/aimon/common/monitor_interface.go](../../pkg/aimon/common/monitor_interface.go) — `EventType` const block  
**Severity:** Low-Medium — attention and draft events are silently unhandled

The BPF header defines these event type constants (confirmed in `vllm_marker_monitor.go`):

```go
// Defined in vllm_marker_monitor.go but NOT in monitor_interface.go EventType enum:
AIEventAttentionStart = 28
AIEventAttentionEnd   = 29
AIEventDraftStart     = 45
AIEventDraftEnd       = 46
```

`EventType` values 28, 29, 45, 46 are missing from [monitor_interface.go](../../pkg/aimon/common/monitor_interface.go). This means the `ProcessEvent` switch in `vllm_marker_monitor.go` falls through to `default` for these events — they are silently ignored and no metric is observed.

### Implementation

**Step A — Add constants to `EventType` in `monitor_interface.go`**

```go
const (
    // ... existing constants ...
    EventForwardStart    EventType = 26
    EventForwardEnd      EventType = 27
    EventAttentionStart  EventType = 28  // ADD
    EventAttentionEnd    EventType = 29  // ADD
    EventCacheAlloc      EventType = 30
    EventCacheFree       EventType = 31
    EventCacheHit        EventType = 32
    EventSampleStart     EventType = 40
    EventSampleEnd       EventType = 41
    EventDraftStart      EventType = 45  // ADD (speculative decoding)
    EventDraftEnd        EventType = 46  // ADD (speculative decoding)
    EventHello           EventType = 50
)
```

**Step B — Add `AttentionDuration` and `DraftDuration` histograms to `VLLMMetrics`**

In [pkg/aimon/common/metrics_registry.go](../../pkg/aimon/common/metrics_registry.go):

```go
type VLLMMetrics struct {
    // ... existing fields ...
    AttentionDuration *prometheus.HistogramVec // NEW
    DraftDuration     *prometheus.HistogramVec // NEW (speculative decoding)
}
```

In `NewVLLMMetrics()`:

```go
AttentionDuration: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "attention_duration_seconds",
        Help:      "Attention layer duration per forward pass",
        Buckets:   prometheus.ExponentialBuckets(0.0001, 2, 16),
    },
    []string{"instance", "device_id"},
),
DraftDuration: prometheus.NewHistogramVec(
    prometheus.HistogramOpts{
        Namespace: "loxilb_agent",
        Name:      "draft_duration_seconds",
        Help:      "Speculative decoding draft model duration",
        Buckets:   prometheus.ExponentialBuckets(0.0001, 2, 16),
    },
    []string{"instance", "device_id"},
),
```

**Step C — Handle in `ProcessEvent` in `vllm_marker_monitor.go`**

```go
case common.EventType(AIEventAttentionEnd):
    durationSec := float64(event.DurationNs) / 1e9
    if durationSec > 0 && durationSec < 10 {
        m.metrics.AttentionDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)
    }

case common.EventType(AIEventDraftEnd):
    durationSec := float64(event.DurationNs) / 1e9
    if durationSec > 0 && durationSec < 10 {
        m.metrics.DraftDuration.WithLabelValues(m.instance, m.deviceID).Observe(durationSec)
    }
```

---

## 6. CleanupStale Periodic Goroutine + O(log n) Eviction

### Problem

**File:** [pkg/aimon/common/event_correlator.go](../../pkg/aimon/common/event_correlator.go)  
**Severity:** High (memory) + Medium (performance)

#### 6a — `CleanupStale()` never called

`EventCorrelator.CleanupStale()` purges request entries older than `requestTimeout` (default 5 min). It is fully implemented but **no caller exists** anywhere in the codebase. In a production deployment processing thousands of requests per second, incomplete requests (e.g., those whose `request_complete` event was dropped) accumulate permanently. The only eviction that occurs is the `evictOldest()` path triggered when `len(requests) >= maxRequests`, at which point an arbitrary (not necessarily stale) request is deleted.

#### 6b — `evictOldest()` is O(n) linear scan

```go
// Current evictOldest() — O(n) scan every time capacity is exceeded:
func (c *EventCorrelator) evictOldest() {
    var oldestKey requestKey
    var oldestTime time.Time
    first := true
    for k, v := range c.requests {   // full map scan
        if first || v.ArriveTime.Before(oldestTime) {
            oldestKey = k
            oldestTime = v.ArriveTime
            first = false
        }
    }
    if !first {
        delete(c.requests, oldestKey)
        c.timedOutRequests++
    }
}
```

With `maxRequests = 10000` this is 10,000 map iterations on every capacity overflow. At high request rates, this runs frequently under the write lock.

### Implementation

#### 6a — Add cleanup goroutine to `VLLMMarkerMonitor`

**Add `CleanupInterval` to `VLLMMarkerMonitorConfig`:**

```go
type VLLMMarkerMonitorConfig struct {
    MarkerLibPath   string
    BPFObjPath      string
    EventChanSize   int
    CleanupInterval time.Duration // default: 60s; 0 uses default
}
```

**Add fourth goroutine to `Start()`:**

```go
m.wg.Add(4)  // was 3

go func() {
    defer m.wg.Done()
    m.periodicCleanup(ctx)
}()
```

**New `periodicCleanup` method:**

```go
func (m *VLLMMarkerMonitor) periodicCleanup(ctx context.Context) {
    interval := m.cleanupInterval
    if interval == 0 {
        interval = 60 * time.Second
    }
    ticker := time.NewTicker(interval)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-m.stopCh:
            return
        case <-ticker.C:
            removed := m.correlator.CleanupStale()
            if removed > 0 {
                log.Printf("[vllm-marker-monitor] CleanupStale: removed %d stale requests", removed)
            }
            m.reapExitedPIDs(ctx)
        }
    }
}
```

**New `reapExitedPIDs` method — detach probes from processes that no longer exist:**

```go
func (m *VLLMMarkerMonitor) reapExitedPIDs(ctx context.Context) {
    m.mu.RLock()
    pids := make([]int, 0, len(m.attachedPIDs))
    for pid := range m.attachedPIDs {
        pids = append(pids, pid)
    }
    m.mu.RUnlock()

    for _, pid := range pids {
        if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); os.IsNotExist(err) {
            log.Printf("[vllm-marker-monitor] PID %d no longer exists, detaching probes", pid)
            m.DetachProbes(ctx, pid)
        }
    }
}
```

#### 6b — Replace linear scan with min-heap

Add `container/heap` import to `event_correlator.go`.

**Define heap type:**

```go
// requestHeapItem is an entry in the arrival-time min-heap
type requestHeapItem struct {
    key       requestKey
    arriveTime time.Time
    index     int // maintained by heap.Interface
}

type requestMinHeap []*requestHeapItem

func (h requestMinHeap) Len() int           { return len(h) }
func (h requestMinHeap) Less(i, j int) bool { return h[i].arriveTime.Before(h[j].arriveTime) }
func (h requestMinHeap) Swap(i, j int) {
    h[i], h[j] = h[j], h[i]
    h[i].index = i
    h[j].index = j
}
func (h *requestMinHeap) Push(x interface{}) {
    item := x.(*requestHeapItem)
    item.index = len(*h)
    *h = append(*h, item)
}
func (h *requestMinHeap) Pop() interface{} {
    old := *h
    n := len(old)
    item := old[n-1]
    old[n-1] = nil
    *h = old[:n-1]
    return item
}
```

**Update `EventCorrelator` struct:**

```go
type EventCorrelator struct {
    mu       sync.RWMutex
    requests map[requestKey]*RequestState
    heap     requestMinHeap   // ADD: min-heap by ArriveTime for O(log n) eviction

    requestTimeout time.Duration
    maxRequests    int

    totalRequests     uint64
    completedRequests uint64
    preemptedRequests uint64
    timedOutRequests  uint64
}
```

**Update `NewEventCorrelator`:**

```go
return &EventCorrelator{
    requests:       make(map[requestKey]*RequestState),
    heap:           make(requestMinHeap, 0, maxRequests),
    requestTimeout: requestTimeout,
    maxRequests:    maxRequests,
}
```

**Update `handleRequestArrive` to push to heap:**

```go
func (c *EventCorrelator) handleRequestArrive(key requestKey, event *AIFrameworkEvent) *RequestState {
    state := &RequestState{ /* ... */ }

    if len(c.requests) >= c.maxRequests {
        c.evictOldest()  // now O(log n)
    }

    c.requests[key] = state
    heap.Push(&c.heap, &requestHeapItem{key: key, arriveTime: state.ArriveTime})
    c.totalRequests++
    return state
}
```

**Replace `evictOldest()` with O(log n) heap pop:**

```go
func (c *EventCorrelator) evictOldest() {
    if len(c.heap) == 0 {
        return
    }
    item := heap.Pop(&c.heap).(*requestHeapItem)
    delete(c.requests, item.key)
    c.timedOutRequests++
}
```

**Update `handleRequestComplete` to remove from heap:**

Since `container/heap` requires knowing the index to remove an arbitrary element, the cleanest approach is to use lazy deletion: mark the `requestHeapItem` with a `deleted bool` flag and skip deleted items during `evictOldest`:

```go
type requestHeapItem struct {
    key        requestKey
    arriveTime time.Time
    index      int
    deleted    bool  // ADD
}

func (c *EventCorrelator) evictOldest() {
    for len(c.heap) > 0 {
        item := heap.Pop(&c.heap).(*requestHeapItem)
        if item.deleted {
            continue  // skip already-removed entries
        }
        delete(c.requests, item.key)
        c.timedOutRequests++
        return
    }
}
```

On `handleRequestComplete`, mark the heap item as deleted without removing it from the heap (lazy):

```go
// In RequestState, store a pointer back to the heap item so Complete can mark it:
type RequestState struct {
    // ... existing fields ...
    heapItem *requestHeapItem  // ADD: backreference for lazy heap deletion
}
```

```go
func (c *EventCorrelator) handleRequestArrive(key requestKey, event *AIFrameworkEvent) *RequestState {
    state := &RequestState{ /* ... */ }

    if len(c.requests) >= c.maxRequests {
        c.evictOldest()
    }

    item := &requestHeapItem{key: key, arriveTime: state.ArriveTime}
    heap.Push(&c.heap, item)
    state.heapItem = item

    c.requests[key] = state
    c.totalRequests++
    return state
}

func (c *EventCorrelator) handleRequestComplete(key requestKey, event *AIFrameworkEvent) *RequestState {
    state, ok := c.requests[key]
    if !ok {
        return nil
    }
    state.Completed = true
    // ... other fields ...
    if state.heapItem != nil {
        state.heapItem.deleted = true  // lazy heap deletion
    }
    delete(c.requests, key)
    c.completedRequests++
    return state
}
```

### Verification

```go
// Verify cleanup goroutine removes stale requests
func TestCleanupStaleRemovesOldRequests(t *testing.T) {
    c := NewEventCorrelator(100*time.Millisecond, 10000)
    evt := &AIFrameworkEvent{EventType: EventRequestArrive, PID: 1,
        RequestIDHigh: 1, RequestIDLow: 1, Tokens: 10}
    c.ProcessEvent(evt)

    assert.Equal(t, 1, c.GetActiveRequests())
    time.Sleep(200 * time.Millisecond)  // > 100ms timeout
    removed := c.CleanupStale()
    assert.Equal(t, 1, removed)
    assert.Equal(t, 0, c.GetActiveRequests())
}

// Verify O(log n) eviction — correctness only (no timing assertion needed)
func TestEvictOldest_RemovesOldestByArriveTime(t *testing.T) {
    c := NewEventCorrelator(5*time.Minute, 3)  // capacity = 3
    for i := uint64(1); i <= 4; i++ {
        evt := &AIFrameworkEvent{EventType: EventRequestArrive, PID: 1,
            RequestIDHigh: i, RequestIDLow: i}
        c.ProcessEvent(evt)
        time.Sleep(time.Millisecond)  // ensure distinct ArriveTime
    }
    // 4th request should have evicted the 1st (oldest)
    assert.Equal(t, 3, c.GetActiveRequests())
    assert.Nil(t, c.GetRequest(1, 1, 1))      // evicted
    assert.NotNil(t, c.GetRequest(4, 4, 1))   // newest kept
}
```

---

## 7. MonitorRegistry Thread Safety

### Problem

**File:** [pkg/aimon/common/monitor_interface.go](../../pkg/aimon/common/monitor_interface.go) — `MonitorRegistry`  
**Severity:** Low (currently single-threaded usage) but must be fixed before multi-framework support

`MonitorRegistry` uses a plain `map` with no mutex:

```go
type MonitorRegistry struct {
    monitors map[FrameworkType]FrameworkMonitor
    // no sync.RWMutex
}
```

`Register`, `Get`, `StartAll`, `StopAll` all access the map without synchronization.

### Implementation

```go
type MonitorRegistry struct {
    mu       sync.RWMutex
    monitors map[FrameworkType]FrameworkMonitor
}

func (r *MonitorRegistry) Register(ft FrameworkType, monitor FrameworkMonitor) {
    r.mu.Lock()
    defer r.mu.Unlock()
    r.monitors[ft] = monitor
}

func (r *MonitorRegistry) Get(ft FrameworkType) (FrameworkMonitor, bool) {
    r.mu.RLock()
    defer r.mu.RUnlock()
    m, ok := r.monitors[ft]
    return m, ok
}

func (r *MonitorRegistry) StartAll(ctx context.Context) error {
    r.mu.RLock()
    monitors := make([]FrameworkMonitor, 0, len(r.monitors))
    for _, m := range r.monitors {
        monitors = append(monitors, m)
    }
    r.mu.RUnlock()

    for _, m := range monitors {
        if err := m.Start(ctx); err != nil {
            return fmt.Errorf("failed to start %s monitor: %w", m.GetFrameworkName(), err)
        }
    }
    return nil
}

func (r *MonitorRegistry) StopAll(ctx context.Context) error {
    r.mu.RLock()
    monitors := make([]FrameworkMonitor, 0, len(r.monitors))
    for _, m := range r.monitors {
        monitors = append(monitors, m)
    }
    r.mu.RUnlock()

    var lastErr error
    for _, m := range monitors {
        if err := m.Stop(ctx); err != nil {
            log.Printf("[monitor-registry] Failed to stop %s: %v", m.GetFrameworkName(), err)
            lastErr = err
        }
    }
    return lastErr
}
```

---

## Implementation Order & File Checklist

| Priority | Item | Files to Modify |
|---|---|---|
| P0 | Item 1 — header offset verify | `gpu-ebpf/utils/check_sizes.c` (new), `pkg/aimon/vllm/parse_test.go` (new), `vllm_marker_monitor.go` |
| P0 | Item 2 — per-PID link map | `pkg/aimon/vllm/vllm_marker_monitor.go` |
| P0 | Item 3 — WaitGroup shutdown | `pkg/aimon/vllm/vllm_marker_monitor.go` |
| P0 | Item 4 — channel recreation | `pkg/aimon/vllm/vllm_marker_monitor.go` |
| P1 | Item 5 — EventType enum | `pkg/aimon/common/monitor_interface.go`, `metrics_registry.go`, `vllm_marker_monitor.go` |
| P1 | Item 6 — CleanupStale + heap | `pkg/aimon/common/event_correlator.go`, `pkg/aimon/vllm/vllm_marker_monitor.go` |
| P2 | Item 7 — Registry mutex | `pkg/aimon/common/monitor_interface.go` |

Items 2, 3, and 4 are tightly coupled — implement them together in a single PR to avoid partial states.
