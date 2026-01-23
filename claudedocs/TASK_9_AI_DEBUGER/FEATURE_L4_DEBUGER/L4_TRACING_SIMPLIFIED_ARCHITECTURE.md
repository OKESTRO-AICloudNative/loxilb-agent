# LoxiLB L4 Connection Tracking - Simplified Architecture

**Date**: 2025-12-24
**Version**: 3.0 (Final)
**Status**: Production-Ready Design - eBPF-Only Approach
**Review Status**: Approved with Revisions Incorporated

---

## Key Insight: L4 ≠ L7

### L7 HTTP/HTTPS Tracing
```
Problem: Need to inspect HTTP request/response BODY content
Solution: Two-tier architecture
  - Tier 1: Ring buffer for metadata (headers, status, timing)
  - Tier 2: Shared memory files (/dev/shm) for body content (10KB-1MB)
```

### L4 TCP/SCTP Connection Tracking
```
Problem: Need to track connection STATE TRANSITIONS and PERFORMANCE
Solution: eBPF-only single-tier architecture
  - NO body content to capture
  - NO shared memory files needed
  - ONLY ring buffer for state events
  - ALL data available in eBPF (CT map already has it!)
```

## Span ID Generation Strategy (No CT Map Modification)

### Challenge
We need a stable `span_id` for each connection to correlate L4 events across its lifetime, but **cannot modify existing CT map structures** (`struct dp_ct_tact`).

### Solution: Deterministic Hash-Based Span ID

**Generate span_id from CT key (5-tuple + zone)**:

```c
// lxb_l4_trace_event.h
static __always_inline uint64_t
lxb_generate_span_id(struct dp_ct_key *key) {
  // Use XXH64 hash of CT key as span_id
  // Deterministic: same connection always gets same span_id
  uint64_t hash = 0;
  
  // Hash source IP (handle both IPv4 and IPv6)
  hash ^= key->saddr[0];
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->saddr[1];
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->saddr[2];
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->saddr[3];
  
  // Mix in destination IP
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->daddr[0];
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->daddr[1];
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->daddr[2];
  hash = (hash << 13) | (hash >> 51);
  hash ^= key->daddr[3];
  
  // Mix in ports and protocol
  hash = (hash << 13) | (hash >> 51);
  hash ^= ((uint64_t)key->sport << 32) | key->dport;
  hash = (hash << 13) | (hash >> 51);
  hash ^= ((uint64_t)key->l4proto << 16) | key->zone;
  
  // Ensure non-zero (0 reserved for invalid span)
  return hash ? hash : 1;
}
```

**Benefits**:
- ✅ No CT map modification needed
- ✅ Deterministic: same 5-tuple → same span_id
- ✅ Fast: ~20ns (pure arithmetic, no map lookup)
- ✅ Collision-free for same connection
- ⚠️ Hash collisions across different connections (acceptable for tracing)

**Usage in eBPF**:
```c
// When emitting L4 event
struct dp_ct_key ct_key;
CT_KEY_GEN(&ct_key, xf);

lxb_l4_trace_event_t evt = {0};
evt.span_id = lxb_generate_span_id(&ct_key);
```

### W3C Trace Context for L4

**Problem**: L4 has no HTTP headers to carry `traceparent`. How to link L4 and L7 traces?

**Solution: Two-Mode Operation**

**Mode 1: L7-Linked L4 Spans (HTTP/HTTPS services)**
```
1. HTTP Request arrives at sockproxy.c
   ↓
2. Extract traceparent header → trace_id, parent_span_id
   ↓
3. Store in thread-local map: conn_fd → (trace_id, l7_span_id)
   ↓
4. eBPF L4 events query this map via bpf_get_current_pid_tgid()
   ↓
5. L4 span inherits trace_id, sets parent_span_id = l7_span_id
```

**Mode 2: Standalone L4 Spans (pure TCP/SCTP, no HTTP)**
```c
if (catalog_cfg->l4_standalone_traces) {
  // Generate new trace_id from span_id
  evt.trace_id[0] = evt.span_id;
  evt.trace_id[1] = evt.span_id ^ 0xDEADBEEFCAFEBABE;
  evt.parent_span_id = 0;  // Root span
} else {
  // No L7 context available, skip tracing
  return;
}
```

**Configuration**:
```yaml
l4_tracing:
  enabled: true
  standalone_traces: false  # Only trace if L7 context exists
  trace_id_generation: "inherit_l7"  # or "generate_new"
```

---

## Simplified Architecture

### What L4 Tracing Actually Needs

**Connection Lifecycle Events**:
1. **Connection Created** (`CONN_NEW`): SYN packet arrives → CT entry created
2. **State Transitions** (`STATE_CHANGE`): REQ → REP → EST → FIN → CLOSE
3. **Connection Closed** (`CONN_CLOSE`): Graceful shutdown or timeout
4. **Connection Reset** (`CONN_RESET`): RST/ABORT received

**Performance Metrics** (already in CT map!):
- RTT (from TCP timestamp options)
- Retransmissions (from sequence number tracking)
- Window sizes (from TCP header)
- Throughput (bytes/packets counters in CT entry)

### No Shared Memory Needed!

**Why L7 needs /dev/shm**:
```
❌ HTTP body is NOT in eBPF maps (too large: 10KB-1MB)
✅ Must capture from userspace sockproxy.c
✅ Write to /dev/shm for Go consumer to read
```

**Why L4 doesn't need /dev/shm**:
```
✅ Connection state is ALREADY in eBPF CT map
✅ Performance metrics ALREADY in CT entry
✅ All data fits in 512-byte event structure
✅ eBPF can populate event directly from CT map
```

---

## Revised L4 Tracing Flow

### Data Flow (eBPF → Go)

```
┌─────────────────────────────────────────────────────────────┐
│                    eBPF Dataplane (Kernel)                  │
├─────────────────────────────────────────────────────────────┤
│  1. Packet arrives → CT lookup                              │
│     struct dp_ct_tact *act = bpf_map_lookup_elem(&ct_map, &key);
│                                                             │
│  2. State machine update                                    │
│     ct_state_t old_state = act->ctd.pi.l3i.state;           │
│     dp_ct_tcp_sm(ctx, xf, act, xact, dir);                  │
│     ct_state_t new_state = act->ctd.pi.l3i.state;           │
│                                                             │
│  3. State changed? → Emit L4 event                          │
│     if (old_state != new_state) {                           │
│       lxb_l4_trace_event_t evt = {0};  // Stack allocation  │
│       
│       // Generate span_id from CT key (deterministic)       │
│       evt.span_id = lxb_generate_span_id(&key);             │
│       
│       // Populate from CT map data (already in cache)       │
│       evt.old_state = old_state;                            │
│       evt.new_state = new_state;                            │
│       evt.bytes_in = act->ctd.pb.bytes;  // FROM CT MAP!    │
│       evt.bytes_out = xact->ctd.pb.bytes;  // FROM CT MAP!  │
│       evt.retrans_in = act->ctd.pb.retrans_in;              │
│       evt.retrans_out = xact->ctd.pb.retrans_out;           │
│       
│       // RTT calculation (3-way handshake timing)           │
│       if (new_state == CT_STATE_EST && old_state == CT_TCP_SA) {
│         evt.rtt_us = (bpf_ktime_get_ns() - act->ctd.pi.t.syn_time) / 1000;
│       } else {                                              │
│         evt.rtt_us = act->ctd.pi.t.rtt;  // Cached RTT      │
│       }                                                     │
│       
│       lxb_l4_ring_push(ring, &evt);  // ~50ns lock-free write
│     }                                                       │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│              Ring Buffer (Shared Memory - mmap)             │
│                                                             │
│  /dev/shm/loxilb-l4-trace-ring-<pid>-<worker>               │
│  - 8192 × 256-byte events = 2MB (optimized!)                │
│  - Lock-free SPSC (single producer, single consumer)        │
│  - 2× more events fit vs 512B design                        │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│                  Go Consumer (Userspace)                    │
├─────────────────────────────────────────────────────────────┤
│  1. Poll ring buffer via mmap                               │
│     evt := lxb_l4_ring_pop(ring)                            │
│                                                             │
│  2. Assemble connection spans                               │
│     - CONN_NEW → Start span                                 │
│     - STATE_CHANGE → Add span events                        │
│     - CONN_CLOSE → End span                                 │
│                                                             │
│  3. Export to OpenTelemetry                                 │
│     - Span name: "tcp.connection" or "sctp.connection"      │
│     - Attributes: state, rtt, retrans, bytes, etc.          │
│     - Events: state transitions as span events              │
└─────────────────────────────────────────────────────────────┘
```

### No Data Extraction from Userspace!

**L7 Flow** (complex - needs userspace):
```
HTTP Request → sockproxy.c → Parse headers → Find body → Write /dev/shm → Ring event → Go reads /dev/shm
```

**L4 Flow** (simple - eBPF only):
```
Packet → eBPF CT → State change → Populate event from CT map → Ring buffer → Go reads event
```

---

## Span Tracking & Protocol Status

### OpenTelemetry Span Model

**One Span Per Connection**:

```
Span: tcp.connection (duration: 120.5s)
├─ trace_id: 1234567890abcdef1234567890abcdef
├─ span_id: abcdef1234567890
├─ parent_span_id: (null or L7 span if exists)
├─ Attributes:
│  ├─ net.peer.ip: 192.168.1.100
│  ├─ net.peer.port: 54321
│  ├─ net.host.ip: 10.0.0.50
│  ├─ net.host.port: 80
│  ├─ net.protocol.name: tcp
│  ├─ net.conn.state: ESTABLISHED → CLOSED
│  ├─ net.conn.bytes_in: 1048576 (1MB)
│  ├─ net.conn.bytes_out: 524288 (512KB)
│  ├─ net.conn.rtt_us: 2500 (2.5ms)
│  ├─ net.conn.retrans: 3
│  └─ net.backend.ip: 10.0.1.20 (load balanced endpoint)
└─ Events (state transitions):
   ├─ [T+0ms] CONN_NEW (SYN received)
   ├─ [T+1ms] STATE_CHANGE (REQ → REP, SYN-ACK sent)
   ├─ [T+2ms] STATE_CHANGE (REP → EST, ACK received)
   ├─ [T+120500ms] STATE_CHANGE (EST → FIN, FIN received)
   └─ [T+120502ms] CONN_CLOSE (FIN-ACK complete)
```

### Connection State Tracking in Go

**Span Assembler Pattern** (similar to L7):

```go
// pkg/loxinet/lxb_l4_span_assembler.go

type L4ConnectionSpan struct {
  TraceID      [16]byte
  SpanID       uint64
  ParentSpanID uint64

  // Connection identity
  ClientIP   net.IP
  ClientPort uint16
  ServerIP   net.IP
  ServerPort uint16
  Protocol   string // "tcp" or "sctp"

  // Connection lifecycle
  State         string // "NONE", "REQ", "REP", "EST", "FIN", "CLOSED"
  StartTime     time.Time
  EndTime       time.Time
  StateChanges  []StateTransition

  // Performance metrics (updated incrementally)
  BytesIn       uint64
  BytesOut      uint64
  PacketsIn     uint64
  PacketsOut    uint64
  RTT           time.Duration
  Retrans       uint32

  // Backend info (from first event)
  BackendIP   net.IP
  BackendPort uint16
  BackendID   uint16
}

type StateTransition struct {
  Timestamp time.Time
  OldState  string
  NewState  string
  Direction string // "IN" or "OUT"
}

type L4SpanAssembler struct {
  activeConnections map[uint64]*L4ConnectionSpan  // span_id → span
  spanExporter      *OTLPExporter
  mu                sync.RWMutex
}

func (sa *L4SpanAssembler) ProcessEvent(evt *C.lxb_l4_trace_event_t) {
  spanID := uint64(evt.span_id)

  sa.mu.Lock()
  defer sa.mu.Unlock()

  switch evt.event_type {
  case C.LXB_L4_EVENT_CONN_NEW:
    // Create new span
    span := &L4ConnectionSpan{
      TraceID:     extractTraceID(evt),
      SpanID:      spanID,
      ClientIP:    extractIP(evt.client_ip),
      ClientPort:  uint16(evt.client_port),
      ServerIP:    extractIP(evt.server_ip),
      ServerPort:  uint16(evt.server_port),
      Protocol:    protocolName(evt.protocol),
      State:       stateName(evt.new_state),
      StartTime:   time.Unix(0, int64(evt.timestamp_ns)),
      BackendIP:   extractIP(evt.backend_ip),
      BackendPort: uint16(evt.backend_port),
    }
    sa.activeConnections[spanID] = span

  case C.LXB_L4_EVENT_STATE_CHANGE:
    // Update existing span
    span := sa.activeConnections[spanID]
    if span == nil {
      // Late arrival - create span retroactively
      span = sa.createSpanFromEvent(evt)
      sa.activeConnections[spanID] = span
    }

    // Record state transition
    span.StateChanges = append(span.StateChanges, StateTransition{
      Timestamp: time.Unix(0, int64(evt.timestamp_ns)),
      OldState:  stateName(evt.old_state),
      NewState:  stateName(evt.new_state),
      Direction: directionName(evt.direction),
    })
    span.State = stateName(evt.new_state)

    // Update performance metrics
    span.BytesIn = uint64(evt.bytes_in)
    span.BytesOut = uint64(evt.bytes_out)
    span.PacketsIn = uint64(evt.packets_in)
    span.PacketsOut = uint64(evt.packets_out)
    span.RTT = time.Duration(evt.rtt_us) * time.Microsecond
    span.Retrans = uint32(evt.retrans_in + evt.retrans_out)

  case C.LXB_L4_EVENT_CONN_CLOSE, C.LXB_L4_EVENT_CONN_RESET, C.LXB_L4_EVENT_CONN_TIMEOUT:
    // Finalize and export span
    span := sa.activeConnections[spanID]
    if span != nil {
      span.EndTime = time.Unix(0, int64(evt.timestamp_ns))
      span.State = "CLOSED"

      // Export to OpenTelemetry
      sa.exportSpan(span)

      // Remove from active connections
      delete(sa.activeConnections, spanID)
    }
  }
}

func (sa *L4SpanAssembler) exportSpan(span *L4ConnectionSpan) {
  // Convert to OpenTelemetry span
  otlpSpan := &otlp.Span{
    TraceId:      span.TraceID[:],
    SpanId:       uint64ToBytes(span.SpanID),
    ParentSpanId: uint64ToBytes(span.ParentSpanID),
    Name:         fmt.Sprintf("%s.connection", span.Protocol),
    Kind:         otlp.SpanKind_CLIENT,
    StartTimeUnixNano: uint64(span.StartTime.UnixNano()),
    EndTimeUnixNano:   uint64(span.EndTime.UnixNano()),

    Attributes: []*otlp.KeyValue{
      {Key: "net.peer.ip", Value: &otlp.AnyValue{StringValue: span.ClientIP.String()}},
      {Key: "net.peer.port", Value: &otlp.AnyValue{IntValue: int64(span.ClientPort)}},
      {Key: "net.host.ip", Value: &otlp.AnyValue{StringValue: span.ServerIP.String()}},
      {Key: "net.host.port", Value: &otlp.AnyValue{IntValue: int64(span.ServerPort)}},
      {Key: "net.protocol.name", Value: &otlp.AnyValue{StringValue: span.Protocol}},
      {Key: "net.conn.state", Value: &otlp.AnyValue{StringValue: span.State}},
      {Key: "net.conn.bytes_in", Value: &otlp.AnyValue{IntValue: int64(span.BytesIn)}},
      {Key: "net.conn.bytes_out", Value: &otlp.AnyValue{IntValue: int64(span.BytesOut)}},
      {Key: "net.conn.rtt_us", Value: &otlp.AnyValue{IntValue: int64(span.RTT.Microseconds())}},
      {Key: "net.conn.retrans", Value: &otlp.AnyValue{IntValue: int64(span.Retrans)}},
      {Key: "net.backend.ip", Value: &otlp.AnyValue{StringValue: span.BackendIP.String()}},
    },

    Events: buildStateChangeEvents(span.StateChanges),
  }

  sa.spanExporter.Export(otlpSpan)
}

func buildStateChangeEvents(transitions []StateTransition) []*otlp.Event {
  events := make([]*otlp.Event, len(transitions))
  for i, t := range transitions {
    events[i] = &otlp.Event{
      TimeUnixNano: uint64(t.Timestamp.UnixNano()),
      Name:         fmt.Sprintf("state.change.%s.to.%s", t.OldState, t.NewState),
      Attributes: []*otlp.KeyValue{
        {Key: "old_state", Value: &otlp.AnyValue{StringValue: t.OldState}},
        {Key: "new_state", Value: &otlp.AnyValue{StringValue: t.NewState}},
        {Key: "direction", Value: &otlp.AnyValue{StringValue: t.Direction}},
      },
    }
  }
  return events
}
```

### Protocol Status Tracking

**TCP State Machine** (from `ct_state_t`):

```
State Flow:
  NONE (0x0) → Initial state
    ↓ SYN received (CT_DIR_IN)
  REQ (0x1) → Request sent
    ↓ SYN-ACK received (CT_DIR_OUT)
  REP (0x2) → Reply received
    ↓ ACK received (CT_DIR_IN)
  EST (0x4) → Established
    ↓ FIN received (either direction)
  FIN (0x8) → Closing
    ↓ FIN-ACK complete
  DOR (0x10) → Dead or Reset
```

**SCTP State Machine**:

```
State Flow:
  NONE (0x0) → Initial state
    ↓ INIT chunk received (CT_DIR_IN)
  REQ (0x1) → Init sent
    ↓ INIT-ACK chunk received (CT_DIR_OUT)
  REP (0x2) → Init-ACK received
    ↓ COOKIE-ECHO received (CT_DIR_IN)
  EST (0x4) → Established
    ↓ SHUTDOWN chunk received
  FIN (0x8) → Shutting down
    ↓ SHUTDOWN-ACK complete
  DOR (0x10) → Dead or Aborted
```

### Span Visualization in Jaeger

**Example: TCP Connection Trace**

```
Service: loxilb
Operation: tcp.connection
Duration: 120.5s

Timeline:
[0ms]────[1ms]────[2ms]────────────────[120500ms]────[120502ms]
  │        │        │                      │             │
  │        │        │                      │             └─ CONN_CLOSE
  │        │        │                      └─ STATE_CHANGE (EST → FIN)
  │        │        └─ STATE_CHANGE (REP → EST)
  │        └─ STATE_CHANGE (REQ → REP)
  └─ CONN_NEW (NONE → REQ)

Attributes:
- net.peer.ip: 192.168.1.100
- net.peer.port: 54321
- net.host.ip: 10.0.0.50
- net.host.port: 80
- net.protocol.name: tcp
- net.conn.bytes_in: 1,048,576 bytes
- net.conn.bytes_out: 524,288 bytes
- net.conn.rtt_us: 2500
- net.conn.retrans: 3
- net.backend.ip: 10.0.1.20

Events:
[T+0ms] state.change.NONE.to.REQ (direction: IN)
[T+1ms] state.change.REQ.to.REP (direction: OUT)
[T+2ms] state.change.REP.to.EST (direction: IN)
[T+120500ms] state.change.EST.to.FIN (direction: IN)
[T+120502ms] CONN_CLOSE
```

---

## Performance Characteristics

### eBPF-Only Architecture Benefits

**Fast Path** (tracing disabled):
```c
if (catalog_id == 0 || !g_catalog_configs[catalog_id].l4_tracing_enabled) {
  return;  // <10ns overhead (single branch)
}
```

**Slow Path** (tracing enabled):
```c
// State machine update (EXISTING code)
ct_state_t old_state = act->ctd.pi.l3i.state;
dp_ct_tcp_sm(ctx, xf, act, xact, dir);  // ~200ns (EXISTING, unchanged)
ct_state_t new_state = act->ctd.pi.l3i.state;

// L4 tracing overhead - ONLY if state changed (rare)
if (old_state != new_state && is_l4_tracing_enabled(xf->catalog_id)) {
  lxb_l4_trace_event_t evt = {0};  // Stack allocation: ~5ns

  // Span ID generation (deterministic hash)
  evt.span_id = lxb_generate_span_id(&key);      // ~20ns

  // Populate event from CT map data (ALREADY loaded in cache!)
  evt.timestamp_ns = bpf_ktime_get_ns();         // ~30ns (vDSO)
  evt.old_state = old_state;                     // ~1ns (register)
  evt.new_state = new_state;                     // ~1ns
  memcpy(&evt.client_ip, &key.saddr, 16);        // ~8ns (4 words)
  memcpy(&evt.server_ip, &key.daddr, 16);        // ~8ns
  evt.bytes_in = act->ctd.pb.bytes;              // ~2ns (CT map load)
  evt.bytes_out = xact->ctd.pb.bytes;            // ~2ns
  evt.retrans_in = act->ctd.pb.retrans_in;       // ~2ns
  evt.retrans_out = xact->ctd.pb.retrans_out;    // ~2ns
  evt.rtt_us = act->ctd.pi.t.rtt;                // ~2ns

  lxb_l4_ring_push(ring, &evt);                  // ~50ns (atomic + barrier)
}
// Total added latency:
// - No state change (99% of packets): ~5ns (2 loads + 1 compare + 1 branch)
// - State change (1% of packets): ~133ns (only ~5 times per connection!)
// - Tracing disabled: <10ns (catalog check + branch predict)
```

**Reality Check - Per-Packet Overhead**:
```
Typical connection: 1000 packets, 5 state transitions

Without L4 tracing:
  1000 packets × 200ns (CT state machine) = 200,000ns total

With L4 tracing enabled:
  995 packets × 205ns (CT + state check) = 203,975ns
  5 packets × 333ns (CT + state check + emit) = 1,665ns
  Total: 205,640ns
  
  Overhead: 5,640ns / 1000 packets = 5.6ns per packet average
  Percentage: 2.8% overhead (acceptable!)
```

### Event Frequency

**Per Connection**:
```
TCP Short-lived (HTTP request):
  - CONN_NEW (NONE → REQ)     [1 event]
  - STATE_CHANGE (REQ → REP)  [1 event]
  - STATE_CHANGE (REP → EST)  [1 event]
  - STATE_CHANGE (EST → FIN)  [1 event]
  - CONN_CLOSE (FIN → DOR)    [1 event]
  Total: 5 events per connection

TCP Long-lived (WebSocket, 10 minutes):
  - CONN_NEW                  [1 event]
  - STATE_CHANGE (3 events)   [3 events]
  - CONN_CLOSE                [1 event]
  Total: 5 events per connection (same as short-lived!)
```

**At Scale**:
```
Traffic: 1000 new connections/sec
Events: 1000 × 5 = 5000 events/sec
Ring buffer: 8192 capacity → 1.6 seconds of buffering
Memory: 5000 × 512 bytes = 2.5 MB/sec (trivial)
```

### Comparison: L4 vs L7

| Aspect | L4 Connection Tracking | L7 HTTP Tracing |
|--------|------------------------|------------------|
| **Architecture** | eBPF-only (single tier) | Two-tier (eBPF + userspace) |
| **Data Source** | eBPF CT map (kernel) | sockproxy.c (userspace) |
| **Event Size** | 256 bytes (optimized) | 256 bytes |
| **Body Capture** | ❌ No (not applicable) | ✅ Yes (/dev/shm) |
| **Events/Connection** | 5-6 (state changes only) | 4+ (REQ_START, UP_START, UP_END, REQ_END) |
| **Shared Memory Files** | ❌ No | ✅ Yes (for body content) |
| **eBPF Overhead** | ~5ns avg, ~133ns peak | ~50ns (emit event) |
| **Per-Packet Impact** | 2.8% (5.6ns/packet) | N/A (L7 only) |
| **Userspace Overhead** | ❌ None | ✅ Body write (~50µs) |
| **Ring Buffer** | Separate (2MB, optimized) | Separate (2MB) |
| **Sampling** | By connection count | By request count + body sampling |

---

## Revised Implementation Plan

### Phase 1: eBPF-Only L4 Events (Week 1-2)

**No shared memory, no userspace data extraction!**

1. **Define L4 event structure** (`lxb_l4_trace_event.h`)
   - 256 bytes (optimized, matches L7 event size)
   - All data from eBPF CT map
   - No body_file_path (not needed!)
   - Deterministic span_id generation from CT key (no CT map modification)

2. **Create L4 ring buffer** (`lxb_ring.c`)
   - Separate from L7 ring (cleaner, simpler)
   - Same SPSC lock-free design

3. **Add eBPF hooks** (`llb_kern_ct.c`)
   ```c
   // TCP state machine with tracing
   ct_state_t old_state = act->ctd.pi.l3i.state;
   dp_ct_tcp_sm(ctx, xf, act, xact, dir);
   ct_state_t new_state = act->ctd.pi.l3i.state;

   if (old_state != new_state && is_l4_tracing_enabled_for_service(catalog_id)) {
     emit_l4_trace_event_from_ct(ctx, xf, &key, act, old_state, new_state, dir);
   }
   ```

### Phase 2: Go Span Assembler (Week 3-4)

**Connection lifecycle tracking**

1. **L4 ring consumer** (`lxb_l4_ring_consumer.go`)
   - Poll ring buffer via mmap
   - CGo bindings for L4 event struct

2. **L4 span assembler** (`lxb_l4_span_assembler.go`)
   - Track active connections by span_id
   - Build state transition history
   - Export completed spans to OTLP

3. **OpenTelemetry export**
   - Span name: `tcp.connection` or `sctp.connection`
   - Attributes: all connection metadata + performance
   - Events: state transitions as span events

### Phase 3: Testing & Validation (Week 5-6)

**Validate correctness and performance**

1. **Unit tests**: State machine hooks, event population
2. **Integration tests**: Full connection lifecycle tracing
3. **Performance tests**: <10ns overhead when enabled (no state change)
4. **Load tests**: 100K conn/sec with <3% CPU overhead
5. **Edge case tests**: Half-open, RST storms, connection reuse

---

## Error Handling & Edge Cases

### Connection Reuse (HTTP Keep-Alive)
**Problem**: Multiple HTTP requests on same TCP connection

**Solution**: L4 span covers entire TCP lifetime, L7 spans are children
```
L4 Span: tcp.connection (duration: 60s)
├─ L7 Span: http.request /api/users (2s)
├─ L7 Span: http.request /api/posts (3s)
└─ L7 Span: http.request /api/comments (1s)
```

### Half-Open Connections
**Problem**: SYN received but no SYN-ACK sent (server overload)

**Solution**: Emit `CONN_TIMEOUT` after CT timeout (default 30s)
```c
// In CT timeout handler
if (act->ctd.pi.l3i.state < CT_STATE_EST) {
  emit_l4_trace_event(ctx, xf, act, LXB_L4_EVENT_CONN_TIMEOUT);
}
```

### RST Storms (Malicious Traffic)
**Problem**: Continuous RST packets causing event flood

**Solution**: Rate-limit L4 events per source IP
```c
// Per-source-IP rate limiter (eBPF map)
struct {
  __uint(type, BPF_MAP_TYPE_LRU_HASH);
  __type(key, __u32);  // source IP
  __type(value, struct rate_limit_state);
  __uint(max_entries, 10000);
} l4_rate_limit_map SEC(".maps");

struct rate_limit_state {
  __u64 last_event_ns;
  __u32 event_count;
};

#define L4_EVENT_RATE_LIMIT 1000  // Max 1000 events/sec per IP

static __always_inline int should_emit_l4_event(__u32 src_ip) {
  struct rate_limit_state *state = bpf_map_lookup_elem(&l4_rate_limit_map, &src_ip);
  __u64 now = bpf_ktime_get_ns();
  
  if (!state) {
    struct rate_limit_state new_state = { .last_event_ns = now, .event_count = 1 };
    bpf_map_update_elem(&l4_rate_limit_map, &src_ip, &new_state, BPF_ANY);
    return 1;
  }
  
  // Reset counter every second
  if (now - state->last_event_ns > 1000000000ULL) {
    state->event_count = 1;
    state->last_event_ns = now;
    return 1;
  }
  
  if (state->event_count >= L4_EVENT_RATE_LIMIT) {
    return 0;  // Drop event
  }
  
  state->event_count++;
  return 1;
}
```

### Connection Termination Variants

| Scenario | Event Type | State Transition | Notes |
|----------|------------|------------------|-------|
| Graceful close (FIN-ACK) | `CONN_CLOSE` | EST → FIN → DOR | Normal |
| RST from client | `CONN_RESET` | * → DOR | `reset_reason = RST_CLIENT` |
| RST from server | `CONN_RESET` | * → DOR | `reset_reason = RST_SERVER` |
| SCTP ABORT | `CONN_RESET` | * → DOR | `reset_reason = SCTP_ABORT` |
| CT timeout | `CONN_TIMEOUT` | * → DOR | `duration_us = timeout_value` |
| eBPF eviction (map full) | `CONN_ERROR` | * → DOR | `error_code = MAP_FULL` |

### Ring Buffer Cleanup on Crash

**Problem**: Go consumer crashes, ring buffer fills up, eBPF starts dropping events

**Solution 1: Automatic Recovery (Systemd)**
```ini
# /etc/systemd/system/loxilb-trace-cleanup.service
[Unit]
Description=LoxiLB Trace Ring Buffer Cleanup
After=loxilb.service

[Service]
Type=oneshot
ExecStart=/usr/bin/find /dev/shm -name "loxilb-l4-trace-ring-*" -mmin +5 -delete
RemainAfterExit=no

[Install]
WantedBy=multi-user.target
```

**Solution 2: Graceful Shutdown (Go)**
```go
// pkg/loxinet/lxb_l4_ring_consumer.go
func (c *L4RingConsumer) Shutdown(ctx context.Context) error {
  c.stopChan <- struct{}{}
  
  // Drain remaining events (5-second timeout)
  deadline := time.Now().Add(5 * time.Second)
  for time.Now().Before(deadline) {
    if c.ring.Size() == 0 {
      break
    }
    time.Sleep(100 * time.Millisecond)
  }
  
  log.Printf("L4 ring drained: %d events processed, %d dropped",
    c.stats.EventsProcessed, c.ring.Dropped())
  return nil
}
```

---

## Summary: Key Differences from L7

### L7 HTTP Tracing Architecture
```
✅ Ring buffer for metadata
✅ Shared memory (/dev/shm) for body content
✅ Two-tier architecture (metadata + body)
✅ Plugin parsers (OpenAI, MCP, etc.)
✅ Userspace data extraction (sockproxy.c)
```

### L4 Connection Tracking Architecture
```
✅ Ring buffer for state events
❌ NO shared memory files (no body to capture)
❌ NO two-tier architecture (single tier)
❌ NO plugin parsers (state is standard CT data)
❌ NO userspace data extraction (eBPF has all data)
```

### Answer to Your Questions

**Q1: "L4 tracing case, don't need deep informations as like L7 body, so don't need shared memory based data extraction and emit right?"**

**A1**: ✅ **Absolutely Correct!** L4 tracing does NOT need:
- ❌ Shared memory files (`/dev/shm/lxb-body-*.json`) - No body content to capture
- ❌ Userspace data extraction (sockproxy.c body capture) - All data in eBPF
- ❌ Two-tier architecture - Single tier (eBPF → ring buffer → Go)
- ❌ Plugin parsers - Connection state is standardized
- ✅ ONLY needs: Ring buffer for state transition events (256 bytes each)

**Key Difference**: L7 captures **content** (request/response bodies up to 1MB), L4 captures **state** (connection lifecycle, ~256 bytes total per connection).

**Q2: "And I want to know how will span and track protocol status in current design"**

**A2**: 📊 **Span Tracking Model**:
- **One span per connection** (identified by `span_id` from CT entry)
- **State tracking**: Record each transition (NONE→REQ→REP→EST→FIN→DOR)
- **Performance metrics**: Update incrementally on each STATE_CHANGE event
- **Span lifecycle**:
  1. `CONN_NEW` event → Create span in Go
  2. `STATE_CHANGE` events → Add span events + update metrics
  3. `CONN_CLOSE` event → Finalize span + export to OTLP

The span represents the **entire connection lifetime**, and state transitions become **span events** within that span. This gives you full visibility into connection behavior in Jaeger/Tempo.

---

**Key Takeaway**: L4 tracing is **much simpler** than L7 because all data is already in eBPF. No userspace extraction, no shared memory files, just eBPF → ring buffer → Go → OpenTelemetry. 🚀
