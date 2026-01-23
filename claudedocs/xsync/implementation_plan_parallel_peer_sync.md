# Implementation Plan: Parallel Peer Synchronization

**Issue ID**: XSYNC-003
**Priority**: 🔴 HIGH
**Estimated Effort**: 3 days
**Risk Level**: Medium (performance optimization)

---

## Problem Statement

### Current Sequential Implementation

**Location**: `pkg/loxinet/dpbroker.go:596-668`

```go
func (dp *DpH) DpXsyncRPC(op DpSyncOpT, arg interface{}) int {
    // ... setup code ...

    // ❌ SEQUENTIAL: One peer at a time
    for idx := range mh.dp.Peers {
    restartRPC:
        pe := &mh.dp.Peers[idx]

        // Connect if needed
        if pe.Client == nil {
            ret = dp.RPC.RPCHooks.RPCConnect(pe)
        }

        // Send RPC - BLOCKS until response
        reply, err = dp.RPC.RPCHooks.RPCSend(pe, rpcCallStr, *cti)

        // Retry logic
        if err != nil {
            rpcRetries++
            if rpcRetries < 2 {
                goto restartRPC
            }
        }
    }
}
```

**Performance Bottleneck**:
```
Cluster: 5 peers
RPC latency: 10ms average per peer
Batch size: 100 CT entries

Sequential Time Calculation:
─────────────────────────────────
Peer 1: 10ms ────────►
Peer 2:        10ms ────────►
Peer 3:               10ms ────────►
Peer 4:                      10ms ────────►
Peer 5:                             10ms ────────►
Total:  50ms for single batch

With 1000 batches/sec → 50 seconds of sync time (UNACCEPTABLE!)
```

**Real-World Impact**:

**Scenario 1**: 1M connections, 10% churn rate
```
Updates/sec: 100,000
Batch size: 100
Batches/sec: 1,000

Current (sequential):
- 3 peers: 1,000 × 3 × 10ms = 30 sec/cycle
- 5 peers: 1,000 × 5 × 10ms = 50 sec/cycle
- 10 peers: 1,000 × 10 × 10ms = 100 sec/cycle

Result: ❌ Sync lag increases with peer count
        ❌ New connections not synced for minutes
        ❌ Failover loses recent state
```

**Scenario 2**: High network latency (WAN deployment)
```
Typical RTT: 50ms (cross-datacenter)

Current (sequential):
- 3 peers: 3 × 50ms = 150ms/batch
- 100 batches → 15 seconds

Parallel (goal):
- 3 peers: max(50ms) = 50ms/batch
- 100 batches → 5 seconds

Improvement: 3x faster
```

---

## Solution Architecture

### Design Goals

1. **Parallel RPC execution**: Send to all peers simultaneously
2. **Error resilience**: One peer failure doesn't block others
3. **Resource control**: Limit concurrent goroutines (prevent resource exhaustion)
4. **Backward compatible**: No protocol changes, only internal optimization
5. **Observable**: Metrics for per-peer latency and success rates

### Architectural Approach

```
┌─────────────────────────────────────────────────────────┐
│  Current: Sequential Sync                               │
│                                                          │
│  DpXsyncRPC()                                           │
│      │                                                   │
│      ├──► Peer1.Send() ──► Wait ──► Continue           │
│      ├──► Peer2.Send() ──► Wait ──► Continue           │
│      └──► Peer3.Send() ──► Wait ──► Done               │
│                                                          │
│  Total Time: Sum of all peer latencies                  │
└─────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────┐
│  New: Parallel Sync with Worker Pool                    │
│                                                          │
│  DpXsyncRPC()                                           │
│      │                                                   │
│      ├──► Worker Pool (size=5)                          │
│      │        │                                          │
│      │        ├──► Goroutine1 → Peer1.Send()           │
│      │        ├──► Goroutine2 → Peer2.Send()           │
│      │        └──► Goroutine3 → Peer3.Send()           │
│      │                                                   │
│      └──► Wait for all (sync.WaitGroup)                 │
│                                                          │
│  Total Time: Max of all peer latencies                  │
└─────────────────────────────────────────────────────────┘
```

### Worker Pool Design

```go
┌──────────────────────────────────────────────────────┐
│  Sync Worker Pool Architecture                       │
│                                                       │
│  ┌────────────────────────────────────────┐          │
│  │  Job Queue (buffered channel)          │          │
│  │  ┌──────┬──────┬──────┬──────┐         │          │
│  │  │ Job1 │ Job2 │ Job3 │ ...  │         │          │
│  │  └──────┴──────┴──────┴──────┘         │          │
│  └───────────┬───────────────────┬────────┘          │
│              │                   │                    │
│     ┌────────▼──────┐   ┌───────▼────────┐          │
│     │ Worker 1      │   │ Worker 2       │          │
│     │ - Peer RPC    │   │ - Peer RPC     │   ...    │
│     │ - Retry logic │   │ - Retry logic  │          │
│     └────────┬──────┘   └───────┬────────┘          │
│              │                   │                    │
│     ┌────────▼───────────────────▼────────┐          │
│     │  Result Collector (channel)         │          │
│     │  - Success count                    │          │
│     │  - Error aggregation                │          │
│     └──────────────────────────────────────┘          │
└──────────────────────────────────────────────────────┘

Benefits:
- Controlled concurrency (no goroutine explosion)
- Graceful degradation (partial failures tolerated)
- Resource predictability (bounded memory/CPU)
```

---

## Implementation Plan

### Phase 1: Add Parallel Sync Infrastructure (Day 1)

#### Step 1.1: Create Sync Job Structures

**File**: `pkg/loxinet/dpbroker.go` (add new types)

```go
// syncJob - Single peer sync operation
type syncJob struct {
	peer      *DpPeer        // Target peer
	rpcCall   string         // RPC method name
	args      interface{}    // RPC arguments
	retry     int            // Current retry count
}

// syncResult - Result of peer sync operation
type syncResult struct {
	peer      *DpPeer
	success   bool
	reply     int
	err       error
	duration  time.Duration
	retries   int
}

// syncWorkerPool - Manages parallel peer synchronization
type syncWorkerPool struct {
	workerCount int
	jobQueue    chan syncJob
	resultQueue chan syncResult
	wg          sync.WaitGroup
	rpcHooks    RPCClientHooks
}
```

#### Step 1.2: Implement Worker Pool

**File**: `pkg/loxinet/dpbroker.go` (add new functions)

```go
// newSyncWorkerPool - Create a new worker pool for peer sync
func newSyncWorkerPool(workerCount int, hooks RPCClientHooks) *syncWorkerPool {
	pool := &syncWorkerPool{
		workerCount: workerCount,
		jobQueue:    make(chan syncJob, workerCount*2),  // Buffered for efficiency
		resultQueue: make(chan syncResult, workerCount*2),
		rpcHooks:    hooks,
	}
	return pool
}

// start - Start worker goroutines
func (pool *syncWorkerPool) start() {
	for i := 0; i < pool.workerCount; i++ {
		pool.wg.Add(1)
		go pool.worker(i)
	}
}

// worker - Individual worker goroutine
func (pool *syncWorkerPool) worker(id int) {
	defer pool.wg.Done()

	tk.LogIt(tk.LogDebug, "Sync worker %d started\n", id)

	for job := range pool.jobQueue {
		startTime := time.Now()
		result := syncResult{
			peer:    job.peer,
			retries: job.retry,
		}

		// Ensure connection
		if job.peer.Client == nil {
			ret := pool.rpcHooks.RPCConnect(job.peer)
			if ret != 0 {
				result.success = false
				result.err = errors.New("connection failed")
				result.duration = time.Since(startTime)
				pool.resultQueue <- result
				continue
			}
		}

		// Execute RPC
		reply, err := pool.rpcHooks.RPCSend(job.peer, job.rpcCall, job.args)
		result.reply = reply
		result.err = err
		result.duration = time.Since(startTime)

		if err != nil {
			result.success = false
			job.peer.Client = nil  // Reset connection on error

			// Retry if under limit
			if job.retry < 1 {  // Max 2 attempts (0 and 1)
				job.retry++
				pool.jobQueue <- job  // Re-queue for retry
				continue
			}
		} else if reply != 0 {
			result.success = false
			result.err = fmt.Errorf("server error: %d", reply)
		} else {
			result.success = true
		}

		pool.resultQueue <- result
	}

	tk.LogIt(tk.LogDebug, "Sync worker %d stopped\n", id)
}

// stop - Stop worker pool and wait for completion
func (pool *syncWorkerPool) stop() {
	close(pool.jobQueue)
	pool.wg.Wait()
	close(pool.resultQueue)
}

// submitJob - Submit a sync job to the pool
func (pool *syncWorkerPool) submitJob(job syncJob) {
	pool.jobQueue <- job
}

// collectResults - Collect all results (blocking)
func (pool *syncWorkerPool) collectResults(expectedCount int) []syncResult {
	results := make([]syncResult, 0, expectedCount)
	for i := 0; i < expectedCount; i++ {
		result := <-pool.resultQueue
		results = append(results, result)
	}
	return results
}
```

---

### Phase 2: Refactor DpXsyncRPC for Parallel Execution (Day 2)

#### Step 2.1: Modify Main Sync Function

**File**: `pkg/loxinet/dpbroker.go:573-674`

**Current sequential version**:
```go
func (dp *DpH) DpXsyncRPC(op DpSyncOpT, arg interface{}) int {
	dp.SyncMtx.Lock()
	defer dp.SyncMtx.Unlock()

	// ... validation and state checks ...

	// Sequential peer iteration
	for idx := range mh.dp.Peers {
		pe := &mh.dp.Peers[idx]
		// ... connect and send ...
	}

	return 0
}
```

**New parallel version**:
```go
func (dp *DpH) DpXsyncRPC(op DpSyncOpT, arg interface{}) int {
	dp.SyncMtx.Lock()
	defer dp.SyncMtx.Unlock()

	// Validate peer count
	if len(mh.has.NodeMap) != len(mh.dp.Peers) {
		return -1
	}

	var cti *DpCtInfo
	var blkCti []DpCtInfo

	// Extract CT info from args
	switch na := arg.(type) {
	case *DpCtInfo:
		cti = na
	case []DpCtInfo:
		blkCti = na
	}

	// Master-only check (with race condition fix from Issue #1)
	var ciInstance string
	if op == DpSyncAdd || op == DpSyncDelete {
		if op != DpSyncBcast {
			var tmpCti *DpCtInfo
			if cti == nil && len(blkCti) > 0 {
				tmpCti = &blkCti[0]
			} else if cti != nil {
				tmpCti = cti
			} else {
				return -1
			}
			ciInstance = tmpCti.CI

			// Atomic state check with lock
			mh.has.StateMtx.RLock()
			cIState, err := mh.has.CIStateGetInst(ciInstance)
			mh.has.StateMtx.RUnlock()

			if err != nil || cIState != cmn.CIMasterStateString {
				tk.LogIt(tk.LogDebug, "Skipping sync: not master (state=%s)\n", cIState)
				return 0
			}
		}
	}

	// Determine RPC method
	rpcCallStr := ""
	if op == DpSyncAdd || op == DpSyncBcast {
		if len(blkCti) > 0 {
			rpcCallStr = "XSync.DpWorkOnBlockCtAdd"
		} else {
			rpcCallStr = "XSync.DpWorkOnCtAdd"
		}
	} else if op == DpSyncDelete {
		if len(blkCti) > 0 {
			rpcCallStr = "XSync.DpWorkOnBlockCtDelete"
		} else {
			rpcCallStr = "XSync.DpWorkOnCtDelete"
		}
	} else if op == DpSyncGet {
		rpcCallStr = "XSync.DpWorkOnCtGet"
	} else {
		return -1
	}

	// ✅ NEW: Parallel sync using worker pool
	return dp.parallelPeerSync(rpcCallStr, cti, blkCti, op)
}

// parallelPeerSync - Execute RPC to all peers in parallel
func (dp *DpH) parallelPeerSync(rpcCall string, cti *DpCtInfo, blkCti []DpCtInfo, op DpSyncOpT) int {
	peerCount := len(mh.dp.Peers)
	if peerCount == 0 {
		return 0
	}

	// Create worker pool (1 worker per peer for simplicity)
	// For production, consider using a shared pool to avoid goroutine churn
	pool := newSyncWorkerPool(peerCount, dp.RPC.RPCHooks)
	pool.start()
	defer pool.stop()

	// Submit jobs for all peers
	for idx := range mh.dp.Peers {
		pe := &mh.dp.Peers[idx]

		var args interface{}
		if op == DpSyncAdd || op == DpSyncDelete || op == DpSyncBcast {
			if cti != nil {
				args = *cti
			} else {
				args = blkCti
			}
		} else {
			args = int32(1)  // async=1 for DpSyncGet
		}

		job := syncJob{
			peer:    pe,
			rpcCall: rpcCall,
			args:    args,
			retry:   0,
		}
		pool.submitJob(job)
	}

	// Collect results from all peers
	results := pool.collectResults(peerCount)

	// Analyze results
	successCount := 0
	errorCount := 0
	var errors []string

	for _, result := range results {
		if result.success {
			successCount++
			tk.LogIt(tk.LogDebug, "Sync to %s: ✓ (%v, %d retries)\n",
				result.peer.Peer.String(), result.duration, result.retries)
		} else {
			errorCount++
			errMsg := fmt.Sprintf("%s: %v", result.peer.Peer.String(), result.err)
			errors = append(errors, errMsg)
			tk.LogIt(tk.LogError, "Sync to %s: ✗ %v (%v, %d retries)\n",
				result.peer.Peer.String(), result.err, result.duration, result.retries)
		}
	}

	// Log summary
	tk.LogIt(tk.LogInfo, "Parallel sync complete: %d/%d peers (%.1f%% success)\n",
		successCount, peerCount, float64(successCount)/float64(peerCount)*100)

	// Return error if majority failed (>50%)
	if errorCount > peerCount/2 {
		tk.LogIt(tk.LogError, "Sync failed: majority of peers unreachable (%d/%d)\n",
			errorCount, peerCount)
		return -1
	}

	return 0
}
```

**Key improvements**:
1. ✅ **Parallel execution**: All peers contacted simultaneously
2. ✅ **Per-peer retry**: Individual retry logic per peer
3. ✅ **Graceful degradation**: Partial success tolerated
4. ✅ **Detailed logging**: Per-peer status and duration
5. ✅ **Majority voting**: Only fail if >50% peers unreachable

---

### Phase 3: Optimize Worker Pool (Day 2-3)

#### Step 3.1: Shared Pool for Efficiency

**Problem**: Creating new pool per sync operation causes goroutine churn

**File**: `pkg/loxinet/dpbroker.go` (modify DpH struct)

```go
// DpH - Holds data-path state
type DpH struct {
	ToDpCh   chan interface{}
	FromDpCh chan interface{}
	ToFinCh  chan int
	DpHooks  DpHookInterface
	RPC      *XSync
	Peers    []DpPeer
	SyncMtx  sync.Mutex
	Remotes  []XSync

	// ✅ NEW: Shared worker pool for all sync operations
	syncPool     *syncWorkerPool
	syncPoolOnce sync.Once
}

// getSyncPool - Lazy initialization of shared worker pool
func (dp *DpH) getSyncPool() *syncWorkerPool {
	dp.syncPoolOnce.Do(func() {
		// Pool size = max(peer_count, 5) for efficiency
		poolSize := len(dp.Peers)
		if poolSize < 5 {
			poolSize = 5
		}
		dp.syncPool = newSyncWorkerPool(poolSize, dp.RPC.RPCHooks)
		dp.syncPool.start()

		tk.LogIt(tk.LogInfo, "Initialized sync worker pool (size=%d)\n", poolSize)
	})
	return dp.syncPool
}

// parallelPeerSync - Use shared worker pool
func (dp *DpH) parallelPeerSync(rpcCall string, cti *DpCtInfo, blkCti []DpCtInfo, op DpSyncOpT) int {
	peerCount := len(dp.Peers)
	if peerCount == 0 {
		return 0
	}

	// ✅ Use shared pool instead of creating new one
	pool := dp.getSyncPool()

	// Submit jobs for all peers
	for idx := range dp.Peers {
		pe := &dp.Peers[idx]
		// ... same job submission logic ...
		pool.submitJob(job)
	}

	// Collect results
	results := pool.collectResults(peerCount)

	// ... same result processing ...
}
```

**Benefits**:
- ✅ **Reduced GC pressure**: No goroutine allocation per sync
- ✅ **Faster startup**: Workers already running
- ✅ **Predictable resources**: Fixed goroutine count

#### Step 3.2: Add Timeout Protection

**File**: `pkg/loxinet/dpbroker.go`

```go
// syncJobWithTimeout - Execute job with timeout protection
func (pool *syncWorkerPool) workerWithTimeout(id int) {
	defer pool.wg.Done()

	for job := range pool.jobQueue {
		startTime := time.Now()
		result := syncResult{
			peer:    job.peer,
			retries: job.retry,
		}

		// ✅ NEW: Timeout channel for stuck RPCs
		timeout := time.After(15 * time.Second)  // Global timeout
		done := make(chan struct{})

		go func() {
			defer close(done)

			// Ensure connection
			if job.peer.Client == nil {
				ret := pool.rpcHooks.RPCConnect(job.peer)
				if ret != 0 {
					result.success = false
					result.err = errors.New("connection failed")
					return
				}
			}

			// Execute RPC (already has internal timeout)
			reply, err := pool.rpcHooks.RPCSend(job.peer, job.rpcCall, job.args)
			result.reply = reply
			result.err = err

			if err != nil {
				result.success = false
				job.peer.Client = nil
				if job.retry < 1 {
					job.retry++
					pool.jobQueue <- job
					return
				}
			} else if reply != 0 {
				result.success = false
				result.err = fmt.Errorf("server error: %d", reply)
			} else {
				result.success = true
			}
		}()

		// Wait for completion or timeout
		select {
		case <-done:
			result.duration = time.Since(startTime)
			pool.resultQueue <- result
		case <-timeout:
			result.success = false
			result.err = errors.New("sync operation timeout")
			result.duration = time.Since(startTime)
			pool.resultQueue <- result
			tk.LogIt(tk.LogError, "Worker %d: sync to %s timed out\n", id, job.peer.Peer.String())
		}
	}
}
```

---

### Phase 4: Add Observability (Day 3)

#### Step 4.1: Prometheus Metrics

**File**: `pkg/loxinet/xsync_metrics.go` (new file)

```go
package loxinet

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// xsyncRPCDuration - Histogram of RPC call durations per peer
	xsyncRPCDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "loxilb_xsync_rpc_duration_seconds",
			Help:    "Duration of xSync RPC calls",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 10), // 1ms to 512ms
		},
		[]string{"peer", "operation", "status"},
	)

	// xsyncRPCTotal - Counter of RPC calls per peer
	xsyncRPCTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "loxilb_xsync_rpc_total",
			Help: "Total xSync RPC calls",
		},
		[]string{"peer", "operation", "status"},
	)

	// xsyncEntriesSynced - Counter of CT entries synced
	xsyncEntriesSynced = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "loxilb_xsync_entries_synced_total",
			Help: "Total CT entries synchronized",
		},
		[]string{"peer", "operation"},
	)

	// xsyncBatchSize - Histogram of batch sizes
	xsyncBatchSize = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "loxilb_xsync_batch_size",
			Help:    "Size of xSync batches",
			Buckets: prometheus.LinearBuckets(1, 10, 10), // 1 to 100
		},
	)

	// xsyncPeerStatus - Gauge for peer connection status
	xsyncPeerStatus = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "loxilb_xsync_peer_status",
			Help: "xSync peer connection status (1=connected, 0=disconnected)",
		},
		[]string{"peer"},
	)

	// xsyncSyncLag - Gauge for sync lag in seconds
	xsyncSyncLag = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "loxilb_xsync_sync_lag_seconds",
			Help: "Time since last successful sync per peer",
		},
		[]string{"peer"},
	)
)

// recordSyncMetrics - Record metrics for a sync operation
func recordSyncMetrics(result syncResult, operation string, entryCount int) {
	peerAddr := result.peer.Peer.String()
	status := "success"
	if !result.success {
		status = "error"
	}

	// Duration histogram
	xsyncRPCDuration.WithLabelValues(peerAddr, operation, status).
		Observe(result.duration.Seconds())

	// RPC counter
	xsyncRPCTotal.WithLabelValues(peerAddr, operation, status).Inc()

	// Entries synced (only on success)
	if result.success {
		xsyncEntriesSynced.WithLabelValues(peerAddr, operation).Add(float64(entryCount))
		xsyncPeerStatus.WithLabelValues(peerAddr).Set(1)
		xsyncSyncLag.WithLabelValues(peerAddr).Set(0)
	} else {
		xsyncPeerStatus.WithLabelValues(peerAddr).Set(0)
	}
}
```

#### Step 4.2: Integrate Metrics into Sync

**File**: `pkg/loxinet/dpbroker.go`

```go
func (dp *DpH) parallelPeerSync(rpcCall string, cti *DpCtInfo, blkCti []DpCtInfo, op DpSyncOpT) int {
	// ... existing code ...

	// Determine entry count for metrics
	entryCount := 1
	if len(blkCti) > 0 {
		entryCount = len(blkCti)
		xsyncBatchSize.Observe(float64(entryCount))
	}

	// Determine operation name for metrics
	opName := "unknown"
	switch op {
	case DpSyncAdd:
		opName = "add"
	case DpSyncDelete:
		opName = "delete"
	case DpSyncGet:
		opName = "get"
	case DpSyncBcast:
		opName = "broadcast"
	}

	// Collect results with metrics
	results := pool.collectResults(peerCount)
	for _, result := range results {
		// ✅ Record metrics for each peer
		recordSyncMetrics(result, opName, entryCount)

		// ... existing result processing ...
	}

	return 0
}
```

---

## Performance Benchmarking

### Benchmark Suite

**File**: `pkg/loxinet/dpbroker_bench_test.go` (new file)

```go
package loxinet

import (
	"testing"
	"time"
)

// BenchmarkSequentialSync - Current implementation
func BenchmarkSequentialSync(b *testing.B) {
	setupMockCluster(5) // 5 peers

	cti := &DpCtInfo{
		CI:     "default",
		CState: "est",
		// ... fields ...
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mh.dp.sequentialPeerSync("XSync.DpWorkOnCtAdd", cti, nil, DpSyncAdd)
	}
}

// BenchmarkParallelSync - New implementation
func BenchmarkParallelSync(b *testing.B) {
	setupMockCluster(5) // 5 peers

	cti := &DpCtInfo{
		CI:     "default",
		CState: "est",
		// ... fields ...
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mh.dp.parallelPeerSync("XSync.DpWorkOnCtAdd", cti, nil, DpSyncAdd)
	}
}

// BenchmarkBatchSync - Block synchronization
func BenchmarkBatchSync(b *testing.B) {
	setupMockCluster(5)

	blkCti := make([]DpCtInfo, 100)
	for i := 0; i < 100; i++ {
		blkCti[i] = DpCtInfo{CI: "default", CState: "est"}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mh.dp.parallelPeerSync("XSync.DpWorkOnBlockCtAdd", nil, blkCti, DpSyncAdd)
	}
}

// Expected results (with 10ms mock RPC latency):
// BenchmarkSequentialSync-8    200    50000000 ns/op   (50ms = 5 peers × 10ms)
// BenchmarkParallelSync-8     1000    10000000 ns/op   (10ms = max(5 peers))
// Speedup: 5x
```

---

## Testing Strategy

### Unit Tests

**File**: `pkg/loxinet/dpbroker_test.go`

```go
// TestParallelSyncAllSuccess - All peers respond successfully
func TestParallelSyncAllSuccess(t *testing.T) {
	cluster := setupMockCluster(5)
	defer cluster.teardown()

	// Configure all peers to respond successfully
	for _, peer := range cluster.peers {
		peer.setResponse(0, nil) // success
	}

	cti := &DpCtInfo{CI: "default", CState: "est"}
	ret := mh.dp.parallelPeerSync("XSync.DpWorkOnCtAdd", cti, nil, DpSyncAdd)

	if ret != 0 {
		t.Errorf("Expected success (0), got %d", ret)
	}

	// Verify all peers received the request
	for i, peer := range cluster.peers {
		if peer.callCount != 1 {
			t.Errorf("Peer %d: expected 1 call, got %d", i, peer.callCount)
		}
	}
}

// TestParallelSyncPartialFailure - Some peers fail
func TestParallelSyncPartialFailure(t *testing.T) {
	cluster := setupMockCluster(5)
	defer cluster.teardown()

	// 3 succeed, 2 fail
	cluster.peers[0].setResponse(0, nil)
	cluster.peers[1].setResponse(0, nil)
	cluster.peers[2].setResponse(0, nil)
	cluster.peers[3].setResponse(-1, errors.New("timeout"))
	cluster.peers[4].setResponse(-1, errors.New("timeout"))

	cti := &DpCtInfo{CI: "default", CState: "est"}
	ret := mh.dp.parallelPeerSync("XSync.DpWorkOnCtAdd", cti, nil, DpSyncAdd)

	// Should succeed (60% success rate > 50% threshold)
	if ret != 0 {
		t.Errorf("Expected success with partial failure, got %d", ret)
	}
}

// TestParallelSyncMajorityFailure - Most peers fail
func TestParallelSyncMajorityFailure(t *testing.T) {
	cluster := setupMockCluster(5)
	defer cluster.teardown()

	// 1 succeeds, 4 fail
	cluster.peers[0].setResponse(0, nil)
	cluster.peers[1].setResponse(-1, errors.New("timeout"))
	cluster.peers[2].setResponse(-1, errors.New("timeout"))
	cluster.peers[3].setResponse(-1, errors.New("timeout"))
	cluster.peers[4].setResponse(-1, errors.New("timeout"))

	cti := &DpCtInfo{CI: "default", CState: "est"}
	ret := mh.dp.parallelPeerSync("XSync.DpWorkOnCtAdd", cti, nil, DpSyncAdd)

	// Should fail (20% success rate < 50% threshold)
	if ret == 0 {
		t.Error("Expected failure with majority failing")
	}
}

// TestParallelSyncRetry - Verify retry logic
func TestParallelSyncRetry(t *testing.T) {
	cluster := setupMockCluster(1)
	defer cluster.teardown()

	// First call fails, second succeeds (simulates transient error)
	callCount := 0
	cluster.peers[0].setDynamicResponse(func() (int, error) {
		callCount++
		if callCount == 1 {
			return -1, errors.New("transient error")
		}
		return 0, nil
	})

	cti := &DpCtInfo{CI: "default", CState: "est"}
	ret := mh.dp.parallelPeerSync("XSync.DpWorkOnCtAdd", cti, nil, DpSyncAdd)

	if ret != 0 {
		t.Error("Expected success after retry")
	}
	if callCount != 2 {
		t.Errorf("Expected 2 calls (1 failure + 1 retry), got %d", callCount)
	}
}
```

### Integration Tests

**File**: `cicd/xsync-parallel-test/test.sh`

```bash
#!/bin/bash
# Integration test for parallel peer sync

set -e

echo "=== Parallel Sync Integration Test ==="

# Setup 5-node cluster
docker-compose up -d node1 node2 node3 node4 node5
sleep 15

# Measure sync throughput
echo "1. Measuring sync throughput..."

# Generate 1000 connections on master
START=$(date +%s)
for i in {1..1000}; do
    curl -s http://node1:11111/lb-traffic &
done
wait
END=$(date +%s)
DURATION=$((END - START))

echo "Connection establishment: ${DURATION}s for 1000 connections"

# Check CT sync on all nodes
sleep 5
echo "2. Verifying CT consistency..."
CT_NODE1=$(docker exec node1 loxicmd get conntrack | wc -l)
CT_NODE2=$(docker exec node2 loxicmd get conntrack | wc -l)
CT_NODE3=$(docker exec node3 loxicmd get conntrack | wc -l)
CT_NODE4=$(docker exec node4 loxicmd get conntrack | wc -l)
CT_NODE5=$(docker exec node5 loxicmd get conntrack | wc -l)

echo "CT counts: N1=$CT_NODE1 N2=$CT_NODE2 N3=$CT_NODE3 N4=$CT_NODE4 N5=$CT_NODE5"

# Verify all nodes have similar counts (±5%)
AVG=$(( (CT_NODE1 + CT_NODE2 + CT_NODE3 + CT_NODE4 + CT_NODE5) / 5 ))
THRESHOLD=$(( AVG / 20 ))  # 5%

for COUNT in $CT_NODE1 $CT_NODE2 $CT_NODE3 $CT_NODE4 $CT_NODE5; do
    DIFF=$(( COUNT - AVG ))
    DIFF=${DIFF#-}  # Absolute value
    if [ $DIFF -gt $THRESHOLD ]; then
        echo "❌ FAIL: CT divergence detected (avg=$AVG, diff=$DIFF)"
        exit 1
    fi
done

echo "✅ PASS: CT consistency verified (avg=$AVG, max_diff=$THRESHOLD)"

# Measure parallel sync performance
echo "3. Performance metrics..."
docker exec node1 curl -s http://localhost:8080/metrics | grep loxilb_xsync_rpc_duration

docker-compose down
echo "=== Test Complete ==="
```

---

## Migration Plan

### Gradual Rollout

#### Phase 1: Canary (Week 1)
```yaml
Deployment:
  - 10% of clusters
  - Monitor metrics closely
  - Feature flag: ENABLE_PARALLEL_SYNC=true

Success Criteria:
  - No increase in errors
  - 3-5x improvement in sync latency
  - No deadlocks or resource exhaustion
```

#### Phase 2: Expand (Week 2-3)
```yaml
Deployment:
  - 50% of clusters
  - Continue monitoring

Success Criteria:
  - Stable error rates
  - Consistent performance improvement
  - Positive feedback from operations
```

#### Phase 3: Full Rollout (Week 4)
```yaml
Deployment:
  - 100% of clusters
  - Remove sequential code path
  - Remove feature flag

Cleanup:
  - Delete old sequential sync function
  - Update documentation
```

---

## Success Metrics

### Performance Targets

```yaml
Latency Improvement:
  3-peer cluster: ≥ 2.5x faster
  5-peer cluster: ≥ 4x faster
  10-peer cluster: ≥ 8x faster

Resource Usage:
  CPU: < 10% increase (acceptable for parallelization)
  Memory: < 5% increase (worker pool overhead)
  Goroutines: Bounded at peer_count (no leaks)

Reliability:
  Error rate: No increase
  Sync success rate: ≥ 95% (same as current)
  Failover time: < 5s (improved from current)
```

### Monitoring Dashboard

**Grafana queries**:
```promql
# Sync latency per peer
histogram_quantile(0.95,
  sum(rate(loxilb_xsync_rpc_duration_seconds_bucket[5m]))
  by (peer, le)
)

# Success rate per peer
sum(rate(loxilb_xsync_rpc_total{status="success"}[5m]))
  by (peer)
/
sum(rate(loxilb_xsync_rpc_total[5m]))
  by (peer)

# Sync lag
loxilb_xsync_sync_lag_seconds

# Batch size distribution
histogram_quantile(0.95,
  sum(rate(loxilb_xsync_batch_size_bucket[5m]))
  by (le)
)
```

---

## Risk Mitigation

### Potential Issues

1. **Goroutine explosion**
   - **Mitigation**: Bounded worker pool
   - **Detection**: Monitor goroutine count

2. **Network congestion**
   - **Mitigation**: Parallel requests may saturate NIC
   - **Detection**: Monitor network utilization

3. **Peer overload**
   - **Mitigation**: Peers receive simultaneous requests
   - **Detection**: Monitor peer CPU/memory

### Rollback Plan

```bash
# Immediate rollback via feature flag
kubectl set env deployment/loxilb ENABLE_PARALLEL_SYNC=false

# Or full rollback
git revert <commit>
docker build -t loxilb:rollback .
kubectl rollout undo deployment/loxilb
```

---

## Code Review Checklist

### Reviewer Focus

1. **Concurrency Safety**
   - [ ] Worker pool properly started/stopped
   - [ ] No race conditions in job queue
   - [ ] Channel operations non-blocking

2. **Resource Management**
   - [ ] Goroutines properly cleaned up
   - [ ] No channel leaks
   - [ ] Worker pool size bounded

3. **Error Handling**
   - [ ] Partial failures tolerated
   - [ ] Retry logic correct
   - [ ] Timeout protection in place

4. **Performance**
   - [ ] No unnecessary allocations
   - [ ] Efficient result collection
   - [ ] Metrics low overhead

---

## References

### Related Files
- `pkg/loxinet/dpbroker.go:596-668` - Sequential sync (to be replaced)
- `pkg/loxinet/xsync_client.go` - RPC client implementation
- `pkg/loxinet/dpebpf_linux.go:3822-3966` - CT update detection

### Design Patterns
- Worker pool pattern
- Fan-out/fan-in concurrency
- Graceful degradation

### External Resources
- [Go Concurrency Patterns](https://go.dev/blog/pipelines)
- [Worker Pool Implementation](https://gobyexample.com/worker-pools)
- [Prometheus Client Go](https://github.com/prometheus/client_golang)

---

**Implementation Status**: ⏳ Ready for Development
**Dependencies**: Race condition fix (Issue #1)
**Estimated Completion**: 3 days after start
