# xSync Connection Tracking Synchronization - Technical Review

**Reviewer**: eBPF Data Plane Expert
**Date**: 2026-01-01
**Scope**: Connection tracking state synchronization between multiple loxilb load balancers

## Executive Summary

The xSync mechanism provides **distributed connection tracking synchronization** for loxilb high-availability deployments. It uses a hybrid approach combining:

- **gRPC/netRPC** for control plane communication
- **eBPF maps** for high-performance data plane state
- **Periodic batched synchronization** with smart change detection
- **Master-Backup HA model** with BFD-based failover

### Overall Assessment: **Production-Ready with Minor Optimization Opportunities**

✅ **Strengths**:
- Efficient block-based synchronization (batches up to 100 entries)
- Smart change detection using XSync flags and timestamps
- Dual RPC support (gRPC and legacy netRPC)
- Thread-safe with proper mutex protection
- Handles network failures with retry logic

⚠️ **Areas for Improvement**:
- Race conditions in state transition handling
- Limited observability and metrics
- Network partition handling could be more robust
- Some commented-out code suggests incomplete refactoring

---

## Architecture Overview

### 1. Component Stack

```
┌─────────────────────────────────────────────────────┐
│  Control Plane (Go)                                 │
│  ┌──────────────┐  ┌──────────────┐                │
│  │ xsync_server │  │ xsync_client │                │
│  │  (gRPC/RPC)  │  │  (gRPC/RPC)  │                │
│  └──────┬───────┘  └───────┬──────┘                │
│         │                   │                        │
│  ┌──────▼───────────────────▼──────┐                │
│  │     DpBroker (dpbroker.go)      │                │
│  │  - DpXsyncRPC()                 │                │
│  │  - WaitXsyncReady()             │                │
│  │  - DpXsyncRPCReset()            │                │
│  └──────┬──────────────────────────┘                │
│         │                                            │
│  ┌──────▼───────────────────────────────┐           │
│  │  eBPF Hooks (dpebpf_linux.go)        │           │
│  │  - DpCtAdd() / DpCtDel()             │           │
│  │  - DpCtGetAsync()                    │           │
│  │  - dpCTMapChkUpdates()               │           │
│  │  - dpCTMapBcast()                    │           │
│  └──────┬───────────────────────────────┘           │
└─────────┼───────────────────────────────────────────┘
          │
┌─────────▼───────────────────────────────────────────┐
│  Data Plane (eBPF)                                  │
│  ┌───────────────────────────────────────┐          │
│  │  LL_DP_CT_MAP (Connection Tracking)   │          │
│  │  - struct dp_ct_key (5-tuple + vlan)  │          │
│  │  - struct dp_ct_tact (action/state)   │          │
│  └───────────────────────────────────────┘          │
│  ┌───────────────────────────────────────┐          │
│  │  LL_DP_CT_STATS_MAP (Packet stats)    │          │
│  └───────────────────────────────────────┘          │
└─────────────────────────────────────────────────────┘
```

### 2. Data Structures

#### Connection Tracking Entry (DpCtInfo)
```go
type DpCtInfo struct {
    // 5-tuple identification
    DIP    []byte   // Destination IP
    SIP    []byte   // Source IP
    Dport  uint16   // Destination port
    Sport  uint16   // Source port
    Proto  string   // Protocol (tcp/udp/sctp)

    // State tracking
    CState  string  // Connection state (est, fin, etc.)
    CAct    string  // Connection action
    CI      string  // Cluster instance

    // Statistics
    Packets uint64
    Bytes   uint64
    Deleted int     // Delete retry counter

    // Synchronization metadata
    XSync   bool    // Needs sync flag
    NTs     time.Time  // Next sync time
    LTs     time.Time  // Last sync time

    // eBPF raw data
    PKey    []byte  // Raw BPF key
    PVal    []byte  // Raw BPF value

    // Service association
    ServiceIP      []byte
    ServProto      string
    L4ServPort     uint16
    L4ServPortMax  uint16
    BlockNum       uint32
}
```

#### RPC Protocol (xsync.proto)
```protobuf
service XSync {
    rpc DpWorkOnCtGetGRPC(ConnGet) returns (XSyncReply);
    rpc DpWorkOnCtModGRPC(CtInfoMod) returns (XSyncReply);
    rpc DpWorkOnBlockCtModGRPC(BlockCtInfoMod) returns (XSyncReply);
}
```

---

## Synchronization Flow

### 3. Initialization Sequence

```
1. Cluster Initialization (cluster.go:162-281)
   ├─ Parse cluster nodes from --cluster-nodes
   ├─ Create VXLAN overlay network (ClusterNetID=999)
   ├─ Assign cluster IP addresses (/16 subnet)
   └─ Initialize BFD for keepalive

2. xSync Server Start (xsync_server.go:196-250)
   ├─ Listen on port 11111 (XSyncPort)
   ├─ Start gRPC or netRPC server (mode configurable)
   └─ Register service handlers

3. Peer Discovery (dpbroker.go:558-570)
   ├─ WaitXsyncReady("ka") - wait up to 90s
   ├─ Check: len(Remotes) >= len(NodeMap)
   └─ RPC clients connect to all peers

4. Initial Sync (dpebpf_linux.go:444-450)
   ├─ After ~10s from start (!CtSync)
   ├─ DpXsyncRPC(DpSyncGet, nil)
   └─ Peer broadcasts all CT entries
```

### 4. Runtime Synchronization Mechanisms

#### A. Event-Driven Sync (eBPF Map Notifications)

**File**: `dpebpf_linux.go:3703-3820`

```go
// dpCTMapNotifierWorker() handles eBPF map events
// Triggered by: eBPF map add/delete notifications

Flow:
1. eBPF generates notification → perf ring buffer
2. dpCTMapNotifierWorker() receives event
3. Updates ctMap (Go shadow map)
4. Sets XSync=true for established connections
5. Marks deleted entries (Deleted=1)
```

**Key Logic**:
```go
if addOp {
    if cti.CState == "est" {
        cti.XSync = true  // Mark for sync
        cti.NTs = time.Now()
    }
} else {
    cti.Deleted = 1
    cti.XSync = true  // Immediate delete notification
}
```

#### B. Periodic Sync (Ticker-Based)

**File**: `dpebpf_linux.go:3822-3966` - `dpCTMapChkUpdates()`

**Frequency**: Called every ticker interval (~2s default)

**Logic**:
```go
for _, cti := range ctMap {
    // 1. State change detection (non-established → established)
    if cti.CState != "est" {
        // Check eBPF map for state transition
        // If state changed: mark XSync=true
    }

    // 2. Established connection sync
    else if cti.CState == "est" {
        // Sync conditions:
        a) Out-of-sync check (every 5 minutes)
        b) Packet counter changes (every 60s)
        c) XSync=true && 10s elapsed since NTs

        if (sync_needed) {
            blkCti = append(blkCti, *cti)
        }
    }

    // 3. Batch synchronization
    if len(blkCti) >= 100 {  // blkCtiMaxLen
        DpXsyncRPC(DpSyncAdd, blkCti)
        blkCti = nil
    }
}
```

**Batching Strategy**:
- **Add operations**: Batch up to 100 entries → `DpWorkOnBlockCtAdd()`
- **Delete operations**: Batch up to 100 entries → `DpWorkOnBlockCtDelete()`
- **Timeout sync**: Flush remaining entries at end of cycle

#### C. Full Broadcast Sync

**File**: `dpebpf_linux.go:3804-3820` - `dpCTMapBcast()`

**Triggered by**:
- Initial sync request (`DpSyncGet`)
- Manual trigger via `DpCtGetAsync()`

```go
func dpCTMapBcast() {
    // Mark ALL established connections for sync
    for _, cti := range ctMap {
        if cti.Deleted <= 0 && cti.CState == "est" {
            cti.XSync = true
        }
    }

    // Send special "xsync" marker to peer
    cti := DpCtInfo{Proto: "xsync", Sport: self_id}
    DpXsyncRPC(DpSyncBcast, cti)
}
```

---

## RPC Communication Layer

### 5. Dual RPC Implementation

**Files**:
- `xsync_client.go` (client side)
- `xsync_server.go` (server side)

#### gRPC (Recommended)
```go
// Client
conn, _ := grpc.Dial("peer:11111", opts...)
xclient := NewXSyncClient(conn)
xclient.DpWorkOnBlockCtModGRPC(ctx, &BlockCtInfoMod{
    Add: true,
    Ct: []*CtInfo{...},
})

// Server
grpcServer := grpc.NewServer()
RegisterXSyncServer(grpcServer, &XSync{})
```

**Advantages**:
- 10-second context timeout (configurable)
- Better error handling
- HTTP/2 multiplexing
- Protobuf efficiency

#### netRPC (Legacy)
```go
// Client
client, _ := dialHTTPPath("tcp", "peer:11111", rpc.DefaultRPCPath)
client.Go("XSync.DpWorkOnBlockCtAdd", args, &reply, ...)

// Server
rpc.Register(&XSync{})
rpc.HandleHTTP()
http.ListenAndServe(":11111", nil)
```

**Limitations**:
- 2-second timeout (hardcoded)
- Less efficient encoding
- No streaming support

### 6. Error Handling and Retries

**File**: `dpbroker.go:573-674` - `DpXsyncRPC()`

```go
func DpXsyncRPC(op DpSyncOpT, arg interface{}) int {
    SyncMtx.Lock()
    defer SyncMtx.Unlock()

    rpcRetries := 0
    for idx := range Peers {
    restartRPC:
        pe := &Peers[idx]

        // 1. Reconnect if needed
        if pe.Client == nil {
            RPCConnect(pe)
        }

        // 2. Master-only check (RACE CONDITION HERE!)
        cIState, _ := has.CIStateGetInst(cti.CI)
        if cIState != "MASTER" {
            return 0  // Don't sync if backup
        }

        // 3. Send RPC
        reply, err := RPCSend(pe, rpcCallStr, *cti)

        // 4. Retry on failure
        if err != nil {
            pe.Client = nil
            rpcRetries++
            if rpcRetries < 2 {
                goto restartRPC  // Max 2 retries
            }
        }
    }
}
```

**Retry Logic**:
- **Automatic reconnect**: On connection failure
- **Max retries**: 2 attempts per peer
- **Timeout handling**:
  - gRPC: 10s context timeout
  - netRPC: 2s timeout → closes connection

---

## HA Integration

### 7. Master-Backup Model

**File**: `cluster.go` - BFD-based HA

```
┌─────────────────────────────────────────────┐
│  HA State Machine                           │
│  ┌──────────┐   BFD UP    ┌──────────┐     │
│  │ BACKUP   ├────────────►│ MASTER   │     │
│  │          │◄────────────┤          │     │
│  └──────────┘  BFD DOWN   └──────────┘     │
│       │                         │           │
│       │                         │           │
│  Only receive            Sync to backups    │
│  CT updates              (DpXsyncRPC)       │
└─────────────────────────────────────────────┘
```

**Synchronization Rules**:
1. **MASTER role**:
   - Actively syncs CT entries to backups
   - Sends Add/Delete operations
   - Responds to Get requests with full state

2. **BACKUP role**:
   - Receives CT entries from master
   - Updates local eBPF maps
   - **Does not propagate** (prevents loops)

3. **State transition**:
   - BACKUP→MASTER: Immediately requests full sync (`DpSyncGet`)
   - MASTER→BACKUP: Stops sending updates

### 8. Synchronization Timing

**File**: `dpebpf_linux.go` - Timing parameters

```go
// Change detection intervals
const (
    StateCheckInterval     = ticker.C      // ~2s (configurable)
    OutOfSyncCheck        = 5 * 60 * time.Second  // 5 minutes
    StatsUpdateInterval   = 60 * time.Second      // 1 minute
    SyncDelayThreshold    = 10 * time.Second      // Sync delay
    InitialSyncDelay      = 10 * time.Second      // ~10s from start
)

// Retry parameters
const (
    ctiDeleteSyncRetries  = 3              // Max delete retries
    blkCtiMaxLen         = 100             // Batch size
    XSyncWaitTimeout     = 90 * time.Second // Peer discovery timeout
)
```

**Sync Decision Logic**:
```go
// Entry marked for sync (XSync=true) AND elapsed time check
if cti.XSync == true &&
   time.Since(cti.NTs) >= 10*time.Second {

    if cti.Deleted > 0 {
        blkDelCti = append(blkDelCti, *cti)
        cti.Deleted++  // Increment retry counter
    } else {
        blkCti = append(blkCti, *cti)
    }

    // Success or max retries reached
    if ret == 0 || cti.Deleted > 3 {
        cti.XSync = false
        if cti.Deleted > 0 {
            delete(ctMap, cti.Key())
        }
    }
}
```

---

## Critical Issues and Recommendations

### 9. Identified Issues

#### 🔴 CRITICAL: Race Condition in Master Check

**File**: `dpbroker.go:639-643`

```go
// FIXME - There is a race condition here
cIState, _ := mh.has.CIStateGetInst(tmpCti.CI)
if cIState != cmn.CIMasterStateString {
    return 0
}
```

**Problem**:
- HA state can change **between** checking and RPC sending
- Window for split-brain: both nodes think they're master
- Could lead to: duplicate CT entries, conflicting updates

**Solution**:
```go
// Acquire HA state lock during entire sync operation
has.StateMtx.RLock()
defer has.StateMtx.RUnlock()

cIState, _ := has.CIStateGetInst(tmpCti.CI)
if cIState != cmn.CIMasterStateString {
    return 0
}
// ... continue with RPC under lock protection
```

#### ⚠️ MEDIUM: Network Partition Handling

**Current behavior**:
- RPC timeout (2s netRPC, 10s gRPC)
- Marks peer as disconnected
- **No automatic recovery detection**

**Issues**:
1. Long partitions → CT state divergence
2. Recovery requires manual intervention
3. No conflict resolution on rejoin

**Recommendation**:
```go
// Add partition recovery mechanism
func (dp *DpH) DpXsyncRecovery() {
    // 1. Detect partition recovery (peer reconnects)
    if peerReconnected {
        // 2. Compare CT table versions/hashes
        localHash := computeCTHash()
        remoteHash := getRemotenCTHash(peer)

        // 3. Reconcile differences
        if localHash != remoteHash {
            if isMaster {
                // Full resync to backup
                DpXsyncRPC(DpSyncGet, nil)
            } else {
                // Request full state from master
                requestFullSync(peer)
            }
        }
    }
}
```

#### ⚠️ MEDIUM: Commented-Out Code

**Files**: Multiple locations with `//ret := mh.dp.DpXsyncRPC(...)`

**Examples**:
```go
// dpebpf_linux.go:3776
//ret := mh.dp.DpXsyncRPC(DpSyncDelete, cti)

// dpebpf_linux.go:3920-3925
//ret = mh.dp.DpXsyncRPC(DpSyncDelete, cti)
//ret = mh.dp.DpXsyncRPC(DpSyncAdd, cti)
```

**Comment explanation** (line 3779-3785):
```
// This is a strange fix - Sometimes loxilb runs as multiple docker
// instances in the same host. So, the map tracing infra can send
// notifications generated by other instances here...
```

**Issues**:
1. Unclear if this is intentional or WIP
2. Could indicate incomplete refactoring to batch sync
3. "Strange fix" comment suggests workaround

**Action needed**:
- Clarify if immediate sync is still needed for deletes
- Document the Docker multi-instance scenario
- Consider adding namespace isolation

#### 🟡 LOW: Limited Observability

**Current metrics**: None exposed for xSync

**Missing metrics**:
```go
// Recommended Prometheus metrics
xsync_rpc_calls_total{peer, operation, status}
xsync_rpc_duration_seconds{peer, operation}
xsync_ct_entries_synced_total{peer, operation}
xsync_batch_size{peer, operation}
xsync_peer_connection_status{peer}
xsync_sync_lag_seconds{peer}
```

**Implementation suggestion**:
```go
// pkg/loxinet/xsync_metrics.go
var (
    xsyncRPCCalls = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "loxilb_xsync_rpc_calls_total",
            Help: "Total xSync RPC calls",
        },
        []string{"peer", "operation", "status"},
    )
    // ... other metrics
)

func recordRPCCall(peer string, op string, err error) {
    status := "success"
    if err != nil {
        status = "error"
    }
    xsyncRPCCalls.WithLabelValues(peer, op, status).Inc()
}
```

---

## Performance Analysis

### 10. Scalability Characteristics

#### Connection Scale
```
Assumptions:
- 1M active connections
- 10% state changes/sec (100k updates/sec)
- Batch size: 100 entries
- RPC latency: 5ms average

Sync throughput:
- Batches/sec: 100,000 / 100 = 1,000 batches/sec
- RPC calls/sec: 1,000 (if sequential)
- Min sync time: 1,000 * 5ms = 5 seconds/batch cycle

Bottleneck: Single-threaded RPC loop
```

**Current implementation** (dpbroker.go:596-668):
```go
for idx := range Peers {  // Sequential per peer!
    RPCSend(pe, rpcCallStr, blkCti)
}
```

**Optimization**:
```go
// Parallel RPC to multiple peers
var wg sync.WaitGroup
for idx := range Peers {
    wg.Add(1)
    go func(pe *DpPeer) {
        defer wg.Done()
        RPCSend(pe, rpcCallStr, blkCti)
    }(&Peers[idx])
}
wg.Wait()
```

**Expected improvement**:
- 3 peers: 3x faster sync
- 5 peers: 5x faster sync

#### Memory Footprint

**Per CT entry** (`DpCtInfo`):
```
Estimate:
- 5-tuple: ~36 bytes (2 IPs + 2 ports + proto)
- State: ~32 bytes (strings, timestamps)
- eBPF data: ~200 bytes (PKey + PVal)
- Metadata: ~64 bytes (sync flags, stats)
Total: ~332 bytes/entry

Scale:
- 100k connections: 33 MB
- 1M connections: 332 MB
- 10M connections: 3.3 GB
```

**Concern**: Go map overhead (ctMap) adds ~50% memory
**Recommendation**: Consider compressed storage for large deployments

---

## Security Considerations

### 11. Security Analysis

#### ✅ Positive: Limited Attack Surface
- xSync only listens on cluster network (VXLAN overlay)
- Not exposed to public interfaces
- Peer authentication via network isolation

#### ⚠️ Missing: TLS/Encryption
**Current**: Plain HTTP/gRPC (no encryption)
```go
// xsync_client.go:150
opts = append(opts, grpc.WithTransportCredentials(
    insecure.NewCredentials()  // ← Unencrypted!
))
```

**Risk**:
- CT state visible on network (includes client IPs, ports)
- Potential for MITM attacks in compromised clusters

**Mitigation**:
```go
// Add TLS support
creds, _ := credentials.NewClientTLSFromFile(
    "/etc/loxilb/xsync-ca.crt",
    "loxilb-peer",
)
opts = append(opts, grpc.WithTransportCredentials(creds))
```

#### ⚠️ Missing: Authorization
**Current**: Any peer can call xSync RPCs
```go
// xsync_server.go:196-206
// No authentication check!
grpcServer := grpc.NewServer()
RegisterXSyncServer(grpcServer, &s)
```

**Recommendation**:
```go
// Add peer verification
func (xs *XSync) DpWorkOnCtAdd(cti DpCtInfo, ret *int) error {
    // Verify peer is in authorized cluster
    if !isAuthorizedPeer(ctx.Peer()) {
        return errors.New("unauthorized peer")
    }
    // ... continue
}
```

---

## Testing Recommendations

### 12. Test Scenarios

#### Functional Tests

**A. Basic Synchronization**
```bash
# Setup: 2-node cluster
# Test: Create connection on node1, verify sync to node2

# On node1 (master)
curl -X POST http://node1:11111/lb -d '{
  "serviceIP": "10.0.0.100",
  "backends": ["192.168.1.10:80"]
}'

# Generate traffic → establish CT entry
curl http://10.0.0.100

# On node2 (backup) - verify CT entry exists
loxicmd get conntrack | grep 10.0.0.100
# Expected: CT entry present within 10s
```

**B. Failover Testing**
```bash
# Setup: 2-node cluster, active traffic
# Test: Master failure → backup promotion

# 1. Establish connections through master
for i in {1..100}; do
  curl http://vip:80 &
done

# 2. Simulate master failure
docker stop loxilb-master

# 3. Verify backup has CT state
docker exec loxilb-backup loxicmd get conntrack
# Expected: All 100 connections present

# 4. Verify traffic continuity
curl http://vip:80
# Expected: Connections persist
```

#### Stress Tests

**C. High Connection Churn**
```bash
# Test: Rapid connection creation/deletion
# Tool: wrk or similar

wrk -t10 -c1000 -d60s http://vip:80
# Monitor sync lag on backup:
watch 'docker exec loxilb-backup loxicmd get conntrack | wc -l'
```

**D. Network Partition**
```bash
# Test: Split-brain scenario

# 1. Block communication between nodes
iptables -A INPUT -s node2_cluster_ip -j DROP
iptables -A OUTPUT -d node2_cluster_ip -j DROP

# 2. Both nodes become master (race condition!)
# Monitor: Both nodes should log "MASTER" state

# 3. Restore connectivity
iptables -F

# 4. Verify conflict resolution
# Expected: One node demotes to backup
```

#### Performance Tests

**E. Sync Throughput**
```bash
# Measure: Time to sync N connections

# 1. Establish 100k connections on master
# (use connection generator tool)

# 2. Trigger full sync
curl -X POST http://master:11111/xsync/trigger

# 3. Measure sync completion time
time while ! cmp <(get_ct_master) <(get_ct_backup); do
  sleep 1
done
# Expected: < 10 seconds for 100k entries
```

---

## Recommendations Summary

### 13. Priority Actions

#### 🔴 HIGH PRIORITY

1. **Fix race condition in master check** (dpbroker.go:639)
   - Add HA state lock protection
   - Prevents split-brain scenarios
   - **Effort**: 1 day | **Impact**: Critical

2. **Add observability metrics**
   - Prometheus instrumentation
   - Dashboard for sync health
   - **Effort**: 3 days | **Impact**: High

3. **Implement parallel peer sync**
   - Goroutine pool for RPC calls
   - Improves throughput 3-5x
   - **Effort**: 2 days | **Impact**: High

#### 🟡 MEDIUM PRIORITY

4. **Add TLS encryption**
   - Secure cluster communication
   - Prevent MITM attacks
   - **Effort**: 5 days | **Impact**: Medium

5. **Improve partition recovery**
   - Automatic state reconciliation
   - Version/hash-based sync
   - **Effort**: 5 days | **Impact**: Medium

6. **Clean up commented code**
   - Document "strange fix" properly
   - Remove or re-enable immediate sync
   - **Effort**: 1 day | **Impact**: Low

#### 🟢 LOW PRIORITY

7. **Add comprehensive testing**
   - Automated failover tests
   - Partition simulation
   - **Effort**: 7 days | **Impact**: Medium

8. **Memory optimization**
   - Compressed CT storage
   - LRU cache for large deployments
   - **Effort**: 7 days | **Impact**: Low

---

## Conclusion

The xSync mechanism is **fundamentally sound** and production-ready for most deployments. The architecture choices are well-suited for high-availability load balancing:

✅ **Strengths**:
- Efficient batch synchronization
- Proper separation of data/control planes
- Smart change detection
- BFD integration for fast failover

⚠️ **Critical fixes needed**:
- Race condition in HA state transitions
- Observability for production debugging
- Parallel sync for multi-peer scenarios

**Overall Grade**: **B+** (Good foundation, needs production hardening)

---

## Appendix: Code References

### Key Files
- `pkg/loxinet/xsync.proto` - RPC protocol definition
- `pkg/loxinet/xsync_server.go` - Server-side RPC handlers
- `pkg/loxinet/xsync_client.go` - Client-side RPC implementation
- `pkg/loxinet/dpbroker.go:573-674` - Core sync orchestration
- `pkg/loxinet/dpebpf_linux.go:3822-3966` - CT change detection
- `pkg/loxinet/cluster.go:94-149` - HA integration

### Entry Points
```go
// Initialization
main.go → LoxiXsyncMain() → startxSyncGRPCServer()

// Runtime sync
DpMapNotifierWorker() → dpCTMapNotifierWorker()
                     ↓
              dpCTMapChkUpdates() (periodic)
                     ↓
              DpXsyncRPC() → RPCSend()
```

### Configuration
```bash
# Enable cluster mode
--cluster-nodes=node1:node2:node3

# Select RPC mode
--xsync-mode=grpc  # or netrpc (legacy)

# BFD keepalive
--keepalive-interval=1000000  # microseconds
```

---

**End of Review**
