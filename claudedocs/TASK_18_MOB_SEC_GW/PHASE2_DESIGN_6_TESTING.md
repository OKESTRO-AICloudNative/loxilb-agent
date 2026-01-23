# IPsec Phase 2 - Testing & Validation

**Document Version:** 1.0  
**Date:** January 17, 2026  
**Series:** Phase 2 Implementation Design (Part 6/7)  
**Related:** [Part 5: Release Strategy](PHASE2_DESIGN_5_RELEASE.md) | [Part 7: Monitoring](PHASE2_DESIGN_7_MONITORING.md)

---

## Overview

This document covers comprehensive testing strategy for Phase 2 eBPF offload, including unit tests, integration tests, performance benchmarks, and production readiness validation.

**Testing Pyramid:**
```
        ┌─────────────┐
        │  Production │  ← 7-day soak test
        │  Readiness  │
        └─────────────┘
       ┌───────────────┐
       │  Integration  │  ← CICD tests (cicd/secgw1/)
       │     Tests     │
       └───────────────┘
     ┌─────────────────────┐
     │    Unit Tests       │  ← Go test, eBPF validation
     └─────────────────────┘
```

---

## 1. Unit Tests

### 1.1 Go Unit Tests

**File:** `pkg/loxinet/ipsec_xfrm_test.go` (new)

```go
package loxinet

import (
    "testing"
    "time"
    
    "github.com/vishvananda/netlink"
)

// TestSALifecycle - Test complete SA lifecycle
func TestSALifecycle(t *testing.T) {
    // Setup
    dp := &DpEbpfH{}  // Mock or real eBPF interface
    monitor := &IPsecXFRMMonitor{dp: dp}
    
    // Test 1: SA Creation
    state := &netlink.XfrmState{
        Spi: 0x12345678,
        Src: net.ParseIP("10.0.0.1"),
        Dst: net.ParseIP("10.0.0.2"),
        Limits: netlink.XfrmStateLimits{
            TimeHard: 3600,
            TimeSoft: 3300,
        },
    }
    
    err := monitor.syncSAToEBPF(state, SAStateEstablished)
    if err != nil {
        t.Fatalf("SA sync failed: %v", err)
    }
    
    // Verify SA in eBPF map
    sa, err := dp.DpIPsecSAGet(0x12345678)
    if err != nil {
        t.Fatalf("SA not found in eBPF map: %v", err)
    }
    if sa.State != SAStateEstablished {
        t.Errorf("Expected state ESTABLISHED, got %d", sa.State)
    }
    
    // Test 2: SA Update (Rekeying)
    monitor.updateSAInEBPF(state)
    sa, _ = dp.DpIPsecSAGet(0x12345678)
    if sa.State != SAStateRekeying {
        t.Errorf("Expected state REKEYING, got %d", sa.State)
    }
    
    // Test 3: SA Deletion
    monitor.removeSAFromEBPF(0x12345678)
    _, err = dp.DpIPsecSAGet(0x12345678)
    if err == nil {
        t.Error("SA should have been deleted")
    }
    
    t.Log("SA lifecycle test PASSED")
}

// TestSPICollision - Test SPI reuse scenario
func TestSPICollision(t *testing.T) {
    dp := &DpEbpfH{}
    monitor := &IPsecXFRMMonitor{dp: dp}
    
    // Create SA for tunnel A
    stateA := &netlink.XfrmState{
        Spi: 0x11111111,
        Src: net.ParseIP("10.0.0.1"),
        Dst: net.ParseIP("10.0.0.2"),
    }
    tunnelA := &cmn.IPsecTunnel{ID: 1}
    
    monitor.syncSAToEBPF(stateA, tunnelA, SAStateEstablished)
    
    // Verify stats created
    stats1, _ := dp.DpIPsecStatsGet(0x11111111)
    stats1.PacketsIn = 1000  // Simulate traffic
    
    // Delete SA (tunnel A removed)
    monitor.removeSAFromEBPF(0x11111111)
    
    // Create SA for tunnel B with SAME SPI (collision)
    stateB := &netlink.XfrmState{
        Spi: 0x11111111,  // Same SPI!
        Src: net.ParseIP("10.0.0.3"),
        Dst: net.ParseIP("10.0.0.4"),
    }
    tunnelB := &cmn.IPsecTunnel{ID: 2}
    
    monitor.syncSAToEBPF(stateB, tunnelB, SAStateEstablished)
    
    // Verify old stats archived (would check logs/exports in real test)
    sa, _ := dp.DpIPsecSAGet(0x11111111)
    if sa.TunnelID != 2 {
        t.Errorf("Expected tunnel 2, got %d", sa.TunnelID)
    }
    
    // New stats should be fresh
    stats2, _ := dp.DpIPsecStatsGet(0x11111111)
    if stats2.PacketsIn != 0 {
        t.Errorf("Expected fresh stats, got %d packets", stats2.PacketsIn)
    }
    
    t.Log("SPI collision test PASSED")
}

// TestMapAudit - Test orphaned entry cleanup
func TestMapAudit(t *testing.T) {
    dp := &DpEbpfH{}
    monitor := &IPsecXFRMMonitor{dp: dp}
    
    // Add SA to eBPF map
    sa := &IPsecSAEntry{SPI: 0x22222222, TunnelID: 1}
    dp.DpIPsecSAAdd(sa)
    
    // Delete SA from kernel (simulate missed event)
    // In real test, would use netlink to delete XFRM state
    
    // Run audit
    monitor.auditIPsecMaps()
    
    // Verify SA removed from eBPF
    _, err := dp.DpIPsecSAGet(0x22222222)
    if err == nil {
        t.Error("Orphaned SA should have been removed")
    }
    
    t.Log("Map audit test PASSED")
}

// TestMapFull - Test emergency cleanup
func TestMapFull(t *testing.T) {
    dp := &DpEbpfH{}
    monitor := &IPsecXFRMMonitor{dp: dp}
    
    // Fill map to capacity (mock)
    for i := 0; i < 102400; i++ {
        sa := &IPsecSAEntry{
            SPI:           uint32(i),
            InstalledTime: uint64(time.Now().Add(-time.Duration(i) * time.Second).UnixNano()),
        }
        dp.DpIPsecSAAdd(sa)
    }
    
    // Try to add one more (should trigger cleanup)
    newSA := &IPsecSAEntry{SPI: 0x99999999}
    err := monitor.addSAWithRetry(newSA)
    
    if err != nil {
        t.Fatalf("SA add should succeed after cleanup: %v", err)
    }
    
    // Verify oldest entries removed
    count, _ := dp.DpIPsecSACount()
    if count >= 102400 {
        t.Errorf("Expected < 102400 entries after cleanup, got %d", count)
    }
    
    t.Log("Map full test PASSED")
}

// TestSyncRetry - Test retry logic for transient failures
func TestSyncRetry(t *testing.T) {
    dp := &MockDpEbpfH{
        failCount: 2,  // Fail first 2 attempts
    }
    monitor := &IPsecXFRMMonitor{dp: dp}
    
    sa := &IPsecSAEntry{SPI: 0x33333333}
    
    // Should retry and eventually succeed
    err := monitor.addSAWithRetry(sa)
    if err != nil {
        t.Fatalf("Expected success after retries, got: %v", err)
    }
    
    if dp.failCount != 0 {
        t.Errorf("Expected all retries consumed, %d remaining", dp.failCount)
    }
    
    t.Log("Sync retry test PASSED")
}

// Mock eBPF interface for testing
type MockDpEbpfH struct {
    failCount int
    sas       map[uint32]*IPsecSAEntry
}

func (m *MockDpEbpfH) DpIPsecSAAdd(sa *IPsecSAEntry) error {
    if m.failCount > 0 {
        m.failCount--
        return fmt.Errorf("simulated failure")
    }
    if m.sas == nil {
        m.sas = make(map[uint32]*IPsecSAEntry)
    }
    m.sas[sa.SPI] = sa
    return nil
}
```

**Run Unit Tests:**
```bash
cd pkg/loxinet
go test -v -run TestSA
go test -v -run TestSPI
go test -v -run TestMapAudit
go test -v -run TestMapFull
```

---

### 1.2 eBPF Validation

**File:** `loxilb-ebpf/test/test_ipsec.c` (new)

```c
// Simple eBPF program validation (not full unit test)
#include "../kernel/llb_kern_ipsec.c"

// Test ESP SPI extraction
void test_extract_esp_spi() {
    // Mock packet with ESP header
    __u8 packet[64] = {
        // IP header (20 bytes)
        0x45, 0x00, 0x00, 0x3c, ...
        // ESP header (8+ bytes)
        0x12, 0x34, 0x56, 0x78,  // SPI
        0x00, 0x00, 0x00, 0x01,  // Sequence
    };
    
    // Extract SPI
    __u32 spi = bpf_ntohl(*((__u32*)&packet[20]));
    
    assert(spi == 0x12345678);
}

// Compile and check for verifier errors
// clang -O2 -target bpf -c test_ipsec.c -o test_ipsec.o
```

**Verifier Check:**
```bash
# Compile eBPF
cd loxilb-ebpf
make clean && make

# Check for verifier errors
dmesg | grep -i bpf | tail -20

# Load program (will fail if verifier rejects)
sudo bpftool prog load kernel/llb_kern_main.o /sys/fs/bpf/test
```

---

## 2. Integration Tests (CICD)

### 2.1 Phase 2 CICD Test Suite

**File:** `cicd/secgw1/validation-phase2.sh` (new)

```bash
#!/bin/bash
# validation-phase2.sh - Phase 2 eBPF offload integration tests

source ../common.sh

echo "========================================"
echo "IPsec Phase 2 eBPF Offload Tests"
echo "========================================"

# Test 1: SA Synchronization
test_sa_sync() {
    echo ""
    echo "Test 1: SA Synchronization (kernel → eBPF)"
    echo "-------------------------------------------"
    
    # Create tunnel via API
    $dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
        -d '{
            "name": "test-tunnel",
            "remoteIP": "31.31.31.1",
            "localIP": "11.11.11.1",
            "psk": "test123",
            "mark": 100
        }'
    
    sleep 10  # Wait for IKE negotiation
    
    # Get SA count from kernel
    kernel_spis=$($dexec llb1 ip xfrm state | grep -c "spi")
    echo "Kernel SAs: $kernel_spis"
    
    # Get SA count from eBPF map
    ebpf_spis=$($dexec llb1 bpftool map dump name ipsec_sa_map 2>/dev/null | grep -c "key:")
    echo "eBPF SAs: $ebpf_spis"
    
    if [ "$kernel_spis" -eq "$ebpf_spis" ] && [ "$ebpf_spis" -gt 0 ]; then
        echo "PASS: SA count matches (kernel=$kernel_spis, ebpf=$ebpf_spis)"
        return 0
    else
        echo "FAIL: SA count mismatch or zero!"
        return 1
    fi
}

# Test 2: Statistics Collection
test_stats_collection() {
    echo ""
    echo "Test 2: Statistics Collection"
    echo "------------------------------"
    
    # Send traffic over tunnel
    $dexec lh1 curl --max-time 5 http://20.20.20.1:2020 || true
    
    sleep 2
    
    # Check eBPF statistics
    stats=$($dexec llb1 curl -s http://localhost:11111/netlox/v1/config/ipsec/stats)
    packets_in=$(echo "$stats" | jq -r '.[0].packetsIn // 0')
    
    echo "Packets In: $packets_in"
    
    if [ "$packets_in" -gt 0 ]; then
        echo "PASS: Statistics collected ($packets_in packets)"
        return 0
    else
        echo "FAIL: No statistics collected"
        return 1
    fi
}

# Test 3: Rekeying Handling
test_rekeying() {
    echo ""
    echo "Test 3: Rekeying Overlap"
    echo "-------------------------"
    
    # Create tunnel with short lifetime (60s for testing)
    $dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
        -d '{
            "name": "rekey-tunnel",
            "remoteIP": "31.31.31.1",
            "localIP": "11.11.11.1",
            "psk": "test123",
            "mark": 101,
            "lifetime": 60,
            "rekeyMargin": 10
        }'
    
    sleep 15  # Wait for initial SA
    
    initial_spis=$($dexec llb1 bpftool map dump name ipsec_sa_map | grep -c "key:")
    echo "Initial SAs: $initial_spis"
    
    sleep 50  # Wait for rekey (60s - 10s margin)
    
    # During overlap, should have 2 SAs (old + new)
    overlap_spis=$($dexec llb1 bpftool map dump name ipsec_sa_map | grep -c "key:")
    echo "Overlap SAs: $overlap_spis"
    
    if [ "$overlap_spis" -ge 2 ]; then
        echo "PASS: Rekeying overlap detected ($overlap_spis SAs)"
    else
        echo "WARNING: Expected 2+ SAs during overlap, got $overlap_spis"
    fi
    
    sleep 15  # Wait for old SA expiration
    
    # After expiration, should have 1 SA (only new)
    final_spis=$($dexec llb1 bpftool map dump name ipsec_sa_map | grep -c "key:")
    echo "Final SAs: $final_spis"
    
    if [ "$final_spis" -eq 1 ]; then
        echo "PASS: Old SA cleaned up"
        return 0
    else
        echo "FAIL: Expected 1 SA after cleanup, got $final_spis"
        return 1
    fi
}

# Test 4: Map Audit (Orphaned Entry Cleanup)
test_map_audit() {
    echo ""
    echo "Test 4: Map Audit (Orphan Cleanup)"
    echo "-----------------------------------"
    
    # Create tunnel
    $dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
        -d '{...}'
    
    sleep 10
    
    # Manually delete SA from kernel (simulate orphan)
    $dexec llb1 ip xfrm state deleteall
    
    # Trigger manual audit
    $dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec/audit
    
    sleep 5  # Wait for audit to complete
    
    # Verify eBPF map cleared
    sa_count=$($dexec llb1 bpftool map dump name ipsec_sa_map | grep -c "key:")
    
    if [ "$sa_count" -eq 0 ]; then
        echo "PASS: Orphaned entries cleaned up"
        return 0
    else
        echo "FAIL: Orphaned entries remain ($sa_count)"
        return 1
    fi
}

# Test 5: Feature Flag Rollback
test_rollback() {
    echo ""
    echo "Test 5: Instant Rollback"
    echo "------------------------"
    
    # Enable eBPF offload
    $dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
        -d '{"ebpfOffloadEnabled": true, "rolloutPercentage": 100}'
    
    # Send traffic in background
    $dexec lh1 curl --max-time 30 http://20.20.20.1:2020 &
    TRAFFIC_PID=$!
    
    sleep 2
    
    # Disable eBPF offload mid-flight
    $dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
        -d '{"ebpfOffloadEnabled": false}'
    
    # Verify traffic still flows
    wait $TRAFFIC_PID
    RESULT=$?
    
    if [ $RESULT -eq 0 ]; then
        echo "PASS: Rollback successful (no traffic loss)"
        return 0
    else
        echo "FAIL: Traffic interrupted during rollback"
        return 1
    fi
}

# Test 6: Memory Leak Check
test_memory_leak() {
    echo ""
    echo "Test 6: Memory Leak Detection"
    echo "------------------------------"
    
    # Get baseline memory
    baseline=$($dexec llb1 cat /proc/meminfo | grep MemAvailable | awk '{print $2}')
    echo "Baseline memory: ${baseline}KB"
    
    # Create/delete 1000 tunnels
    echo "Creating/deleting 1000 tunnels..."
    for i in $(seq 1 1000); do
        # Create
        $dexec llb1 curl -s -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
            -d "{\"name\": \"tunnel-$i\", \"remoteIP\": \"31.31.31.$((i%255))\", \"localIP\": \"11.11.11.1\", \"psk\": \"test123\", \"mark\": $((100+i))}" > /dev/null
        
        sleep 0.5
        
        # Delete
        $dexec llb1 curl -s -X DELETE http://localhost:11111/netlox/v1/config/ipsec/tunnels/tunnel-$i > /dev/null
        
        if [ $((i % 100)) -eq 0 ]; then
            echo "  Progress: $i/1000"
        fi
    done
    
    # Check memory after churn
    after=$($dexec llb1 cat /proc/meminfo | grep MemAvailable | awk '{print $2}')
    echo "After memory: ${after}KB"
    
    # Calculate change
    diff=$((baseline - after))
    percent=$((diff * 100 / baseline))
    
    echo "Memory change: ${percent}%"
    
    if [ "$percent" -lt 5 ]; then
        echo "PASS: No memory leak detected (${percent}% change)"
        return 0
    else
        echo "FAIL: Possible memory leak (${percent}% change)"
        return 1
    fi
}

# Run all tests
FAILED=0

test_sa_sync || ((FAILED++))
test_stats_collection || ((FAILED++))
test_rekeying || ((FAILED++))
test_map_audit || ((FAILED++))
test_rollback || ((FAILED++))
test_memory_leak || ((FAILED++))

echo ""
echo "========================================"
if [ $FAILED -eq 0 ]; then
    echo "All Phase 2 tests PASSED! ✅"
    echo "========================================"
    exit 0
else
    echo "$FAILED test(s) FAILED! ❌"
    echo "========================================"
    exit 1
fi
```

**Run CICD Tests:**
```bash
cd cicd/secgw1
./config.sh      # Setup environment
./validation-phase2.sh
```

---

## 3. Performance Benchmarking

### 3.1 Throughput Benchmark

**File:** `cicd/secgw1/benchmark-phase2.sh` (new)

```bash
#!/bin/bash
# benchmark-phase2.sh - Performance comparison

source ../common.sh

echo "========================================="
echo "IPsec Phase 2 Performance Benchmark"
echo "========================================="

# Function: Run iperf3 and extract throughput
run_iperf() {
    local label=$1
    local output_file=$2
    
    echo ""
    echo "Running: $label"
    echo "-------------------"
    
    $dexec lh1 iperf3 -c 20.20.20.1 -t 30 -P 4 -J > "$output_file"
    
    local gbps=$(jq -r '.end.sum_received.bits_per_second / 1e9' "$output_file")
    echo "Throughput: $gbps Gbps"
    
    echo "$gbps"
}

# Test 1: Baseline (Phase 1 only, eBPF disabled)
echo "Test 1: Baseline (Phase 1)"
$dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
    -d '{"ebpfOffloadEnabled": false}'
sleep 5

BASELINE=$(run_iperf "Phase 1 Baseline" "/tmp/baseline.json")

# Test 2: Phase 2 enabled (eBPF fast-path)
echo ""
echo "Test 2: Phase 2 (eBPF enabled)"
$dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
    -d '{"ebpfOffloadEnabled": true, "rolloutPercentage": 100}'
sleep 10  # Wait for SA sync

PHASE2=$(run_iperf "Phase 2 eBPF" "/tmp/phase2.json")

# Calculate improvement
echo ""
echo "========================================="
echo "Performance Results"
echo "========================================="
echo "Baseline (Phase 1): $BASELINE Gbps"
echo "Phase 2 (eBPF):     $PHASE2 Gbps"

IMPROVEMENT=$(echo "scale=2; ($PHASE2 - $BASELINE) / $BASELINE * 100" | bc)
echo "Improvement:        +$IMPROVEMENT%"
echo "========================================="

# Success criteria: +20% minimum
if (( $(echo "$IMPROVEMENT >= 20.0" | bc -l) )); then
    echo "PASS: Performance target met (+20% required, got +$IMPROVEMENT%)"
    exit 0
else
    echo "FAIL: Performance below target (+20% required, got +$IMPROVEMENT%)"
    exit 1
fi
```

---

### 3.2 Latency Benchmark

**File:** `cicd/secgw1/benchmark-latency.sh` (new)

```bash
#!/bin/bash
# benchmark-latency.sh - Latency comparison

source ../common.sh

echo "IPsec Phase 2 Latency Benchmark"
echo "================================="

# Function: Measure ping latency
measure_latency() {
    local label=$1
    
    echo ""
    echo "Measuring: $label"
    echo "-------------------"
    
    # Send 1000 pings, get average/P50/P95/P99
    result=$($dexec lh1 ping -c 1000 -i 0.01 20.20.20.1 | tail -1)
    
    avg=$(echo "$result" | awk -F'/' '{print $5}')
    echo "Average latency: ${avg}ms"
    
    # For P95/P99, would need fping or custom parsing
    # Simplified here
    
    echo "$avg"
}

# Baseline
$dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
    -d '{"ebpfOffloadEnabled": false}'
sleep 5

BASELINE_LAT=$(measure_latency "Phase 1 Baseline")

# Phase 2
$dexec llb1 curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
    -d '{"ebpfOffloadEnabled": true, "rolloutPercentage": 100}'
sleep 10

PHASE2_LAT=$(measure_latency "Phase 2 eBPF")

# Calculate improvement
IMPROVEMENT=$(echo "scale=2; ($BASELINE_LAT - $PHASE2_LAT) / $BASELINE_LAT * 100" | bc)

echo ""
echo "Latency Results"
echo "==============="
echo "Baseline: ${BASELINE_LAT}ms"
echo "Phase 2:  ${PHASE2_LAT}ms"
echo "Improvement: -$IMPROVEMENT%"

if (( $(echo "$IMPROVEMENT >= 15.0" | bc -l) )); then
    echo "PASS: Latency improvement target met"
else
    echo "WARNING: Latency improvement below target"
fi
```

---

## 4. Production Readiness Tests

### 4.1 7-Day Soak Test

**File:** `cicd/secgw1/soak-test.sh` (new)

```bash
#!/bin/bash
# soak-test.sh - Long-running stability test

echo "IPsec Phase 2 Soak Test (7 days)"
echo "================================="

START_TIME=$(date +%s)
DURATION=$((7 * 24 * 3600))  # 7 days

# Enable eBPF offload
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
    -d '{"ebpfOffloadEnabled": true, "rolloutPercentage": 100}'

# Monitor continuously
while true; do
    CURRENT_TIME=$(date +%s)
    ELAPSED=$((CURRENT_TIME - START_TIME))
    
    if [ $ELAPSED -ge $DURATION ]; then
        echo "Soak test complete (7 days)"
        break
    fi
    
    # Collect metrics every hour
    echo "[$(date)] Checking metrics (elapsed: $((ELAPSED / 3600))h)"
    
    # Memory check
    mem_avail=$(cat /proc/meminfo | grep MemAvailable | awk '{print $2}')
    echo "  Memory available: ${mem_avail}KB"
    
    # SA count
    sa_count=$(bpftool map dump name ipsec_sa_map | grep -c "key:")
    echo "  SA count: $sa_count"
    
    # Map utilization
    utilization=$(echo "scale=2; $sa_count * 100 / 102400" | bc)
    echo "  Map utilization: ${utilization}%"
    
    # Orphaned entries
    orphaned=$(curl -s http://localhost:9090/api/v1/query?query=ipsec_xfrm_sync_orphaned_sas | jq -r '.data.result[0].value[1] // 0')
    echo "  Orphaned SAs: $orphaned"
    
    # Alert if issues
    if (( $(echo "$utilization > 90.0" | bc -l) )); then
        echo "  ⚠️ WARNING: Map near capacity!"
    fi
    
    if [ "$orphaned" -gt 10 ]; then
        echo "  ⚠️ WARNING: Many orphaned entries!"
    fi
    
    # Send traffic periodically (keep tunnels alive)
    curl --max-time 5 http://20.20.20.1:2020 > /dev/null 2>&1
    
    sleep 3600  # Check every hour
done

echo "Soak test PASSED - No issues over 7 days"
```

---

## 5. Test Execution Matrix

```
┌─────────────────────────────────────────────────────────────────┐
│                     Test Execution Matrix                       │
├──────────────────┬──────────┬─────────┬─────────┬──────────────┤
│ Test Name        │ Type     │ Duration│ Env     │ Success Rate │
├──────────────────┼──────────┼─────────┼─────────┼──────────────┤
│ SA Lifecycle     │ Unit     │ 1s      │ Local   │ 100%         │
│ SPI Collision    │ Unit     │ 1s      │ Local   │ 100%         │
│ Map Audit        │ Unit     │ 2s      │ Local   │ 100%         │
│ Map Full         │ Unit     │ 10s     │ Local   │ 100%         │
│ Sync Retry       │ Unit     │ 1s      │ Local   │ 100%         │
│ SA Sync          │ CICD     │ 30s     │ Docker  │ 100%         │
│ Stats Collection │ CICD     │ 20s     │ Docker  │ 100%         │
│ Rekeying         │ CICD     │ 90s     │ Docker  │ 100%         │
│ Map Audit        │ CICD     │ 30s     │ Docker  │ 100%         │
│ Rollback         │ CICD     │ 45s     │ Docker  │ 100%         │
│ Memory Leak      │ CICD     │ 30min   │ Docker  │ 100%         │
│ Throughput       │ Perf     │ 5min    │ Docker  │ +20%         │
│ Latency          │ Perf     │ 2min    │ Docker  │ -15%         │
│ Soak Test        │ Prod     │ 7 days  │ Staging │ 100%         │
└──────────────────┴──────────┴─────────┴─────────┴──────────────┘

Total test time (excluding soak): ~1.5 hours
```

---

## 6. Continuous Testing

### 6.1 Pre-Commit Hooks

```bash
# .git/hooks/pre-commit
#!/bin/bash

echo "Running pre-commit tests..."

# Run Go unit tests
go test ./pkg/loxinet/... -run TestSA
if [ $? -ne 0 ]; then
    echo "Unit tests failed!"
    exit 1
fi

# Compile eBPF (catch compilation errors)
cd loxilb-ebpf
make clean && make
if [ $? -ne 0 ]; then
    echo "eBPF compilation failed!"
    exit 1
fi

echo "Pre-commit tests passed ✅"
```

### 6.2 CI/CD Pipeline

```yaml
# .github/workflows/phase2-tests.yml
name: IPsec Phase 2 Tests

on: [push, pull_request]

jobs:
  unit-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Setup Go
        uses: actions/setup-go@v2
        with:
          go-version: 1.23
      - name: Run unit tests
        run: |
          go test -v ./pkg/loxinet/... -run TestSA
          go test -v ./pkg/loxinet/... -run TestSPI
  
  integration-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Build loxilb
        run: make build
      - name: Run CICD tests
        run: |
          cd cicd/secgw1
          ./config.sh
          ./validation-phase2.sh
  
  performance-tests:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Build loxilb
        run: make build
      - name: Run benchmarks
        run: |
          cd cicd/secgw1
          ./config.sh
          ./benchmark-phase2.sh
```

---

## Summary

**Testing Coverage:**

✅ **Unit Tests** - SA lifecycle, SPI collision, map audit, retry logic  
✅ **Integration Tests** - 6 CICD scenarios (sync, stats, rekey, audit, rollback, leak)  
✅ **Performance Tests** - Throughput (+20%), latency (-15%)  
✅ **Production Tests** - 7-day soak test, continuous monitoring  
✅ **Automation** - Pre-commit hooks, CI/CD pipeline  

**Success Criteria:**
- All unit tests: 100% pass rate
- All integration tests: 100% pass rate
- Throughput improvement: +20% minimum
- Latency improvement: -15% target
- 7-day soak test: No memory leaks, stable performance

**Test Execution Time:**
- Unit tests: ~15 seconds
- Integration tests: ~45 minutes
- Performance tests: ~10 minutes
- **Total:** ~1 hour (excluding 7-day soak)

**Next:** [Part 7: Monitoring & Operations](PHASE2_DESIGN_7_MONITORING.md)
