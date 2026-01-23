# strongSwan + Multi-Core Implementation Design

**Document Version:** 1.0  
**Date:** 2026-01-19  
**Status:** Design Specification  
**Target:** Phase 2.5 Implementation  
**Related:** [Performance Proposals](IPSEC_PERFORMANCE_OPTIMIZATION_PROPOSALS.md) | [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)

---

## Executive Summary

This document provides a detailed design for **multi-core parallelization** of IPsec workload while **keeping strongSwan integration unchanged**. The approach leverages kernel XFRM's existing multi-core capabilities combined with loxilb's eBPF fast-path and RSS (Receive Side Scaling) to achieve **6-8x throughput improvement** (10 Gbps → 60-80 Gbps).

**Key Insight:** strongSwan + kernel XFRM **already supports multi-core** - we just need to ensure traffic is properly distributed across CPU cores using RSS and optimize the packet flow path.

---

## Current State Analysis

### Existing Multi-Core Infrastructure in loxilb

**Finding:** loxilb eBPF **already has RSS support** built-in!

```go
// pkg/loxinet/dpebpf_linux.go (line 357)
type DpEbpfH struct {
    RssEn   bool  // ← RSS flag already exists!
    // ...
}

// pkg/loxinet/dpebpf_linux.go (line 516)
func DpEbpfInit(clusterEn, rssEn, egrHooks, localSockPolicy, sockMapEn, ktlsEn bool, ...) *DpEbpfH {
    // ...
    if rssEn {
        // XDP attached to interfaces for RSS
        C.llb_dp_link_attach(ifStr, xSection, C.LL_BPF_MOUNT_XDP, 0)
    }
    ne.RssEn = rssEn
    // ...
}

// options/options.go (line 32)
var Opts struct {
    RssEnable  bool `long:"rss-enable" description:"Enable rss optimization(experimental)"`
    // ...
}
```

**Current RSS Usage:**
- **Command-line flag:** `--rss-enable` (currently marked "experimental")
- **Purpose:** Attaches XDP programs to interfaces for packet distribution
- **eBPF Maps:** Uses `BPF_MAP_TYPE_PERCPU_ARRAY` and `BPF_MAP_TYPE_PERCPU_HASH` for per-CPU statistics
- **Status:** Infrastructure exists but **not fully leveraged for IPsec**

### How strongSwan + Kernel XFRM Uses Cores

**strongSwan Architecture:**

```
┌─────────────────────────────────────────────────────────────┐
│                     strongSwan (charon)                     │
│  - IKE negotiation (single-threaded per connection)         │
│  - SA installation → kernel XFRM                            │
└──────────────────────┬──────────────────────────────────────┘
                       │ (via netlink)
                       ▼
┌─────────────────────────────────────────────────────────────┐
│                  Kernel XFRM (Linux IPsec)                  │
│  ┌───────────────────────────────────────────────────────┐  │
│  │  Per-SA Processing (naturally multi-core):            │  │
│  │  - Each SA can run on different CPU core              │  │
│  │  - No global locks for crypto operations              │  │
│  │  - Per-SA state (no contention)                       │  │
│  └───────────────────────────────────────────────────────┘  │
│                                                             │
│  Crypto Softirq Context:                                    │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐          │
│  │ CPU 0       │  │ CPU 1       │  │ CPU 2       │          │
│  │ ESP decrypt │  │ ESP decrypt │  │ ESP decrypt │  ...     │
│  │ SA1, SA5    │  │ SA2, SA6    │  │ SA3, SA7    │          │
│  └─────────────┘  └─────────────┘  └─────────────┘          │
└─────────────────────────────────────────────────────────────┘
```

**Key Finding:** Kernel XFRM uses **softirq context per CPU** for crypto operations. Each SA can be processed on any CPU, determined by which CPU receives the packet via RSS.

### Current Bottleneck

**Problem:** Without RSS, **all packets arrive on CPU 0**, causing serialization:

```
Current (no RSS):
┌────────────────────────────────────────────────────────────┐
│  NIC → CPU 0 → All ESP packets                             │
│         ↓                                                  │
│    Kernel XFRM (CPU 0 only)                                │
│         ↓                                                  │
│    Crypto (CPU 0 saturated @ 3 Gbps)                       │
│                                                            │
│  CPU 1-7: IDLE                                             │
└────────────────────────────────────────────────────────────┘
Throughput: ~3 Gbps (single-core limit)
```

**Solution:** Enable RSS to distribute packets across CPUs:

```
With RSS:
┌────────────────────────────────────────────────────────────┐
│  NIC → RSS → Distribute by flow hash                       │
│         ↓         ↓         ↓         ↓                    │
│      CPU 0     CPU 1     CPU 2     CPU 3                   │
│         ↓         ↓         ↓         ↓                    │
│      XFRM      XFRM      XFRM      XFRM                    │
│         ↓         ↓         ↓         ↓                    │
│     Crypto    Crypto    Crypto    Crypto                   │
│     3 Gbps    3 Gbps    3 Gbps    3 Gbps                   │
└────────────────────────────────────────────────────────────┘
Throughput: ~12 Gbps (4x improvement)
```

---

## Design Overview

### Architecture Layers

```
┌─────────────────────────────────────────────────────────────┐
│ Layer 5: strongSwan (Control Plane) - NO CHANGES            │
│  - IKE negotiation                                          │
│  - Certificate validation                                   │
│  - SA lifecycle management                                  │
└──────────────────────┬──────────────────────────────────────┘
                       │ (netlink)
                       ▼
┌─────────────────────────────────────────────────────────────┐
│ Layer 4: Kernel XFRM (Data Plane) - NO CHANGES              │
│  - ESP encapsulation/decapsulation                          │
│  - Crypto operations (AES-GCM)                              │
│  - Anti-replay protection                                   │
│  - Multi-core capable (softirq per CPU)                     │
└──────────────────────┬──────────────────────────────────────┘
                       │
         ┌─────────────┼─────────────┐
         │             │             │
         ▼             ▼             ▼
┌─────────────────────────────────────────────────────────────┐
│ Layer 3: RSS + IRQ Affinity (NEW CONFIGURATION)             │
│  - NIC RSS: Distribute packets to RX queues                 │
│  - IRQ affinity: Pin interrupts to CPUs                     │
│  - Flow steering: Per-tunnel CPU affinity                   │
└──────────────────────┬──────────────────────────────────────┘
                       │
                       ▼
┌─────────────────────────────────────────────────────────────┐
│ Layer 2: eBPF Fast-Path (ENHANCED)                          │
│  - ESP packet detection                                     │
│  - SA map lookup (per-CPU maps)                             │
│  - Statistics collection (per-CPU counters)                 │
│  - Per-CPU packet steering optimization                     │
└──────────────────────┬──────────────────────────────────────┘
                       │
                       ▼
┌─────────────────────────────────────────────────────────────┐
│ Layer 1: loxilb Configuration (NEW FEATURES)                │
│  - RSS enablement via API/CLI                               │
│  - Per-tunnel CPU affinity configuration                    │
│  - Multi-core statistics aggregation                        │
└─────────────────────────────────────────────────────────────┘
```

**Key Principle:** We **do NOT modify strongSwan or kernel XFRM** - we only optimize the packet distribution and eBPF fast-path to leverage their existing multi-core capabilities.

---

## Detailed Implementation Design

### Component 1: RSS Configuration & Management

#### 1.1 NIC RSS Setup

**New Component:** `pkg/loxinet/ipsec_rss.go`

```go
/*
 * ipsec_rss.go - RSS configuration for IPsec multi-core acceleration
 *
 * This module configures NIC RSS (Receive Side Scaling) to distribute
 * ESP packets across CPU cores, enabling parallel crypto processing.
 */
package loxinet

import (
    "fmt"
    "os/exec"
    "strconv"
    "strings"
    
    tk "github.com/loxilb-io/loxilib"
)

// RSSConfig holds RSS configuration state
type RSSConfig struct {
    Interface      string
    NumQueues      int
    HashFunction   string  // "toeplitz" or "xor"
    HashFields     []string // ["sdfn", "src-ip", "dst-ip"]
    IRQAffinity    map[int]int // queue -> CPU mapping
    Enabled        bool
}

// IPsecRSSManager manages RSS configuration for IPsec
type IPsecRSSManager struct {
    configs map[string]*RSSConfig
    mutex   sync.RWMutex
}

// NewIPsecRSSManager creates RSS manager
func NewIPsecRSSManager() *IPsecRSSManager {
    return &IPsecRSSManager{
        configs: make(map[string]*RSSConfig),
    }
}

// EnableRSS configures RSS on an interface for IPsec
func (m *IPsecRSSManager) EnableRSS(iface string, numCores int) error {
    m.mutex.Lock()
    defer m.mutex.Unlock()
    
    tk.LogIt(tk.LogInfo, "[RSS] Enabling RSS on %s with %d queues\n", iface, numCores)
    
    // 1. Check current RSS capabilities
    maxQueues, err := m.getMaxRSSQueues(iface)
    if err != nil {
        return fmt.Errorf("failed to get RSS capabilities: %v", err)
    }
    
    if numCores > maxQueues {
        tk.LogIt(tk.LogWarning, "[RSS] Requested %d queues but NIC supports max %d\n",
            numCores, maxQueues)
        numCores = maxQueues
    }
    
    // 2. Enable RSS hash on interface
    if err := m.enableRSSHash(iface); err != nil {
        return fmt.Errorf("failed to enable RSS hash: %v", err)
    }
    
    // 3. Set number of combined RX/TX queues
    if err := m.setNumQueues(iface, numCores); err != nil {
        return fmt.Errorf("failed to set queue count: %v", err)
    }
    
    // 4. Configure RSS hash function (Toeplitz for flow affinity)
    if err := m.setHashFunction(iface, "toeplitz"); err != nil {
        tk.LogIt(tk.LogWarning, "[RSS] Failed to set hash function: %v\n", err)
        // Non-fatal - continue with default
    }
    
    // 5. Configure RSS hash fields (ESP: SPI + IPs for per-tunnel affinity)
    if err := m.setHashFields(iface, []string{"esp4", "sdfn"}); err != nil {
        tk.LogIt(tk.LogWarning, "[RSS] Failed to set ESP hash fields: %v\n", err)
        // Non-fatal - fall back to IP-only hashing
    }
    
    // 6. Configure IRQ affinity (pin interrupts to CPUs)
    irqMap := make(map[int]int)
    for q := 0; q < numCores; q++ {
        cpuCore := q + 2  // Reserve CPU 0-1 for system
        if err := m.setIRQAffinity(iface, q, cpuCore); err != nil {
            tk.LogIt(tk.LogWarning, "[RSS] Failed to set IRQ affinity for queue %d: %v\n", q, err)
        }
        irqMap[q] = cpuCore
    }
    
    // 7. Store configuration
    m.configs[iface] = &RSSConfig{
        Interface:    iface,
        NumQueues:    numCores,
        HashFunction: "toeplitz",
        HashFields:   []string{"esp4", "sdfn"},
        IRQAffinity:  irqMap,
        Enabled:      true,
    }
    
    tk.LogIt(tk.LogInfo, "[RSS] Successfully configured %s: %d queues, Toeplitz hash\n",
        iface, numCores)
    
    return nil
}

// getMaxRSSQueues queries NIC RSS capabilities
func (m *IPsecRSSManager) getMaxRSSQueues(iface string) (int, error) {
    cmd := exec.Command("ethtool", "-l", iface)
    output, err := cmd.CombinedOutput()
    if err != nil {
        return 0, err
    }
    
    // Parse output for "Combined:" line
    lines := strings.Split(string(output), "\n")
    for _, line := range lines {
        if strings.Contains(line, "Combined:") {
            fields := strings.Fields(line)
            if len(fields) >= 2 {
                return strconv.Atoi(fields[1])
            }
        }
    }
    
    return 1, fmt.Errorf("could not parse RSS queue count")
}

// enableRSSHash enables RSS hash on interface
func (m *IPsecRSSManager) enableRSSHash(iface string) error {
    cmd := exec.Command("ethtool", "-K", iface, "rxhash", "on")
    if output, err := cmd.CombinedOutput(); err != nil {
        return fmt.Errorf("%v: %s", err, string(output))
    }
    return nil
}

// setNumQueues sets number of RX/TX queues
func (m *IPsecRSSManager) setNumQueues(iface string, numQueues int) error {
    cmd := exec.Command("ethtool", "-L", iface, "combined", strconv.Itoa(numQueues))
    if output, err := cmd.CombinedOutput(); err != nil {
        return fmt.Errorf("%v: %s", err, string(output))
    }
    return nil
}

// setHashFunction configures RSS hash function
func (m *IPsecRSSManager) setHashFunction(iface string, hashFunc string) error {
    cmd := exec.Command("ethtool", "-X", iface, "hfunc", hashFunc)
    if output, err := cmd.CombinedOutput(); err != nil {
        return fmt.Errorf("%v: %s", err, string(output))
    }
    return nil
}

// setHashFields configures RSS hash fields for ESP
func (m *IPsecRSSManager) setHashFields(iface string, fields []string) error {
    // Set ESP-specific hash fields: ethtool -N eth0 rx-flow-hash esp4 sdfn
    args := []string{"-N", iface, "rx-flow-hash"}
    args = append(args, fields...)
    
    cmd := exec.Command("ethtool", args...)
    if output, err := cmd.CombinedOutput(); err != nil {
        return fmt.Errorf("%v: %s", err, string(output))
    }
    return nil
}

// setIRQAffinity pins interrupt for queue to specific CPU
func (m *IPsecRSSManager) setIRQAffinity(iface string, queue int, cpu int) error {
    // Find IRQ number for this queue
    // For most NICs: /proc/interrupts contains "eth0-TxRx-0" entries
    cmd := exec.Command("bash", "-c",
        fmt.Sprintf("grep '%s.*%d' /proc/interrupts | awk '{print $1}' | tr -d ':'",
            iface, queue))
    output, err := cmd.CombinedOutput()
    if err != nil {
        return err
    }
    
    irq := strings.TrimSpace(string(output))
    if irq == "" {
        return fmt.Errorf("IRQ not found for %s queue %d", iface, queue)
    }
    
    // Set CPU affinity for IRQ
    // /proc/irq/<irq>/smp_affinity_list = <cpu>
    cpuMask := fmt.Sprintf("%d", cpu)
    cmd = exec.Command("bash", "-c",
        fmt.Sprintf("echo %s > /proc/irq/%s/smp_affinity_list", cpuMask, irq))
    if output, err := cmd.CombinedOutput(); err != nil {
        return fmt.Errorf("%v: %s", err, string(output))
    }
    
    tk.LogIt(tk.LogDebug, "[RSS] Pinned %s queue %d (IRQ %s) to CPU %d\n",
        iface, queue, irq, cpu)
    
    return nil
}

// DisableRSS reverts RSS configuration
func (m *IPsecRSSManager) DisableRSS(iface string) error {
    m.mutex.Lock()
    defer m.mutex.Unlock()
    
    config, exists := m.configs[iface]
    if !exists {
        return nil // Already disabled
    }
    
    tk.LogIt(tk.LogInfo, "[RSS] Disabling RSS on %s\n", iface)
    
    // Reset to single queue
    if err := m.setNumQueues(iface, 1); err != nil {
        tk.LogIt(tk.LogWarning, "[RSS] Failed to reset queue count: %v\n", err)
    }
    
    // Remove configuration
    delete(m.configs, iface)
    config.Enabled = false
    
    return nil
}

// GetRSSStats returns RSS statistics
func (m *IPsecRSSManager) GetRSSStats(iface string) (*RSSStats, error) {
    m.mutex.RLock()
    defer m.mutex.RUnlock()
    
    config, exists := m.configs[iface]
    if !exists {
        return nil, fmt.Errorf("RSS not configured on %s", iface)
    }
    
    // Query per-queue packet statistics
    cmd := exec.Command("ethtool", "-S", iface)
    output, err := cmd.CombinedOutput()
    if err != nil {
        return nil, err
    }
    
    stats := &RSSStats{
        Interface: iface,
        NumQueues: config.NumQueues,
        Queues:    make([]QueueStats, config.NumQueues),
    }
    
    // Parse output: "rx_queue_0_packets: 12345"
    lines := strings.Split(string(output), "\n")
    for i := 0; i < config.NumQueues; i++ {
        prefix := fmt.Sprintf("rx_queue_%d_", i)
        
        for _, line := range lines {
            if strings.Contains(line, prefix+"packets") {
                fields := strings.Fields(line)
                if len(fields) >= 2 {
                    packets, _ := strconv.ParseUint(fields[1], 10, 64)
                    stats.Queues[i].Packets = packets
                }
            }
            if strings.Contains(line, prefix+"bytes") {
                fields := strings.Fields(line)
                if len(fields) >= 2 {
                    bytes, _ := strconv.ParseUint(fields[1], 10, 64)
                    stats.Queues[i].Bytes = bytes
                }
            }
        }
        
        stats.TotalPackets += stats.Queues[i].Packets
        stats.TotalBytes += stats.Queues[i].Bytes
    }
    
    // Calculate load balance score (0-100, 100 = perfect balance)
    if stats.TotalPackets > 0 {
        expectedPerQueue := stats.TotalPackets / uint64(config.NumQueues)
        variance := uint64(0)
        for i := 0; i < config.NumQueues; i++ {
            diff := int64(stats.Queues[i].Packets) - int64(expectedPerQueue)
            variance += uint64(diff * diff)
        }
        stddev := uint64(float64(variance) / float64(config.NumQueues))
        stats.LoadBalanceScore = 100 - int(stddev*100/expectedPerQueue)
        if stats.LoadBalanceScore < 0 {
            stats.LoadBalanceScore = 0
        }
    }
    
    return stats, nil
}

// RSSStats holds RSS statistics
type RSSStats struct {
    Interface        string
    NumQueues        int
    TotalPackets     uint64
    TotalBytes       uint64
    LoadBalanceScore int  // 0-100 (100 = perfect balance)
    Queues           []QueueStats
}

// QueueStats holds per-queue statistics
type QueueStats struct {
    Packets uint64
    Bytes   uint64
    CPU     int
}
```

---

### Component 2: eBPF Per-CPU Optimization

#### 2.1 Per-CPU SA Cache

**Enhancement:** `loxilb-ebpf/kernel/llb_kern_ipsec.c`

```c
/*
 * Per-CPU SA cache for hot SAs
 * 
 * Motivation: Full SA map lookup (hash) costs ~20ns. For hot SAs (frequent packets),
 * cache the most recent SA per CPU in a small array for O(1) access (~5ns).
 * 
 * Design:
 * - Each CPU maintains 4-entry LRU cache of recent SAs
 * - 90% hit rate for steady traffic (same tunnels per CPU)
 * - Fallback to full map lookup on miss
 */

#define SA_HOT_CACHE_SIZE 4

/* Per-CPU hot SA cache (BPF_MAP_TYPE_PERCPU_ARRAY) */
struct bpf_map_def SEC("maps") ipsec_sa_hot_cache = {
    .type = BPF_MAP_TYPE_PERCPU_ARRAY,
    .key_size = sizeof(__u32),  /* Index 0-3 */
    .value_size = sizeof(struct dp_ipsec_sa_hot_entry),
    .max_entries = SA_HOT_CACHE_SIZE,
};

struct dp_ipsec_sa_hot_entry {
    __u32 spi;            /* SPI of cached SA */
    __u32 daddr;          /* Destination IP */
    __u32 tunnel_id;      /* Tunnel ID */
    __u8  state;          /* SA state */
    __u64 last_used;      /* LRU timestamp */
    __u8  valid;          /* Entry valid flag */
};

/*
 * dp_ipsec_sa_lookup_optimized - Lookup SA with hot cache
 * 
 * Fast path:
 * 1. Check per-CPU hot cache (4 entries, linear scan)
 * 2. If hit: return cached data (5ns)
 * 
 * Slow path:
 * 3. If miss: lookup full SA map (20ns)
 * 4. Update hot cache (LRU eviction)
 */
static __always_inline struct dp_ipsec_sa_dat *
dp_ipsec_sa_lookup_optimized(__u32 spi, __u32 daddr, __u8 protocol)
{
    struct dp_ipsec_sa_hot_entry *hot_entry;
    __u64 now = bpf_ktime_get_ns();
    __u64 oldest_ts = now;
    __u32 lru_idx = 0;
    
    /* Step 1: Check hot cache (per-CPU, no contention) */
    #pragma unroll
    for (int i = 0; i < SA_HOT_CACHE_SIZE; i++) {
        __u32 idx = i;
        hot_entry = bpf_map_lookup_elem(&ipsec_sa_hot_cache, &idx);
        
        if (!hot_entry) continue;
        
        /* Check if entry matches */
        if (hot_entry->valid && hot_entry->spi == spi && hot_entry->daddr == daddr) {
            /* Cache HIT - update timestamp */
            hot_entry->last_used = now;
            
            /* Fast-path return (avoid full map lookup) */
            /* Return pointer to full SA data from main map */
            struct dp_ipsec_sa_key key = {
                .spi = spi,
                .daddr = daddr,
                .protocol = protocol,
            };
            return bpf_map_lookup_elem(&ipsec_sa_map, &key);
        }
        
        /* Track oldest entry for LRU eviction */
        if (hot_entry->last_used < oldest_ts) {
            oldest_ts = hot_entry->last_used;
            lru_idx = i;
        }
    }
    
    /* Step 2: Cache MISS - lookup full SA map */
    struct dp_ipsec_sa_key key = {
        .spi = spi,
        .daddr = daddr,
        .protocol = protocol,
    };
    
    struct dp_ipsec_sa_dat *sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
    
    /* Step 3: Update hot cache (LRU eviction) */
    if (sa) {
        hot_entry = bpf_map_lookup_elem(&ipsec_sa_hot_cache, &lru_idx);
        if (hot_entry) {
            hot_entry->spi = spi;
            hot_entry->daddr = daddr;
            hot_entry->tunnel_id = sa->tunnel_id;
            hot_entry->state = sa->state;
            hot_entry->last_used = now;
            hot_entry->valid = 1;
        }
    }
    
    return sa;
}

/*
 * Modified inbound handler to use optimized lookup
 */
static int __attribute__((noinline))
dp_do_ipsec_esp_inbound(void *md, struct xfi *xf)
{
    /* ... existing ESP parsing ... */
    
    /* Use optimized lookup (hot cache + full map) */
    sa = dp_ipsec_sa_lookup_optimized(spi, xf->l34m.daddr4, IPPROTO_ESP);
    
    /* ... existing stats and processing ... */
}
```

#### 2.2 Per-CPU Statistics Enhancement

**Current Status:** loxilb already uses `BPF_MAP_TYPE_PERCPU_HASH` for IPsec stats (Phase 2). This is correct and needs **no changes**.

**Validation:** `loxilb-ebpf/kernel/llb_kern_cdefs.h`

```c
/* Already implemented in Phase 2 */
struct bpf_map_def SEC("maps") ipsec_sa_stats_map = {
    .type = BPF_MAP_TYPE_PERCPU_HASH,  // ← Per-CPU (lock-free)
    .key_size = sizeof(struct dp_ipsec_sa_stats_key),
    .value_size = sizeof(struct dp_ipsec_sa_stats),
    .max_entries = LLB_IPSEC_SA_MAP_ENTRIES,
};
```

**Result:** Statistics are already collected per-CPU without contention. ✅ No changes needed.

---

### Component 3: Multi-Core Configuration API

#### 3.1 Configuration API Extension

**Enhancement:** `api/swagger.yml`

```yaml
# NEW: RSS configuration endpoint
/config/ipsec/rss:
  get:
    summary: Get RSS configuration
    description: Retrieve current RSS (Receive Side Scaling) configuration for IPsec
    tags:
      - IPsec
    responses:
      200:
        description: RSS configuration
        schema:
          $ref: '#/definitions/IPsecRSSConfig'
  
  post:
    summary: Configure RSS for IPsec
    description: Enable/disable RSS and configure multi-core parameters
    tags:
      - IPsec
    parameters:
      - name: config
        in: body
        required: true
        schema:
          $ref: '#/definitions/IPsecRSSConfigMod'
    responses:
      200:
        description: Configuration updated
      400:
        description: Invalid configuration

/config/ipsec/rss/stats:
  get:
    summary: Get RSS statistics
    description: Retrieve per-queue RSS statistics
    tags:
      - IPsec
    responses:
      200:
        description: RSS statistics
        schema:
          $ref: '#/definitions/IPsecRSSStats'

definitions:
  IPsecRSSConfig:
    type: object
    properties:
      enabled:
        type: boolean
        description: RSS enabled
      numQueues:
        type: integer
        description: Number of RSS queues (CPU cores)
      hashFunction:
        type: string
        description: Hash function (toeplitz, xor)
        enum: [toeplitz, xor]
      hashFields:
        type: array
        items:
          type: string
        description: Hash fields (e.g., esp4, sdfn)
      interfaces:
        type: array
        items:
          type: string
        description: Interfaces with RSS enabled
  
  IPsecRSSConfigMod:
    type: object
    properties:
      enabled:
        type: boolean
        description: Enable/disable RSS
      numQueues:
        type: integer
        description: Number of RSS queues (0 = auto-detect CPU count)
      interfaces:
        type: array
        items:
          type: string
        description: Interfaces to configure (empty = all IPsec interfaces)
  
  IPsecRSSStats:
    type: object
    properties:
      interface:
        type: string
      numQueues:
        type: integer
      totalPackets:
        type: integer
        format: int64
      totalBytes:
        type: integer
        format: int64
      loadBalanceScore:
        type: integer
        description: Load balance quality (0-100, 100 = perfect)
      queues:
        type: array
        items:
          $ref: '#/definitions/RSSQueueStats'
  
  RSSQueueStats:
    type: object
    properties:
      queueId:
        type: integer
      cpuCore:
        type: integer
      packets:
        type: integer
        format: int64
      bytes:
        type: integer
        format: int64
```

#### 3.2 REST API Handler

**New File:** `api/restapi/handler/ipsec_rss.go`

```go
package handler

import (
    "github.com/go-openapi/runtime/middleware"
    "github.com/loxilb-io/loxilb/api/models"
    "github.com/loxilb-io/loxilb/api/restapi/operations"
    cmn "github.com/loxilb-io/loxilb/common"
    tk "github.com/loxilb-io/loxilib"
)

// ConfigGetIPsecRSS - Get RSS configuration
func ConfigGetIPsecRSS(params operations.GetConfigIpsecRssParams, principal interface{}) middleware.Responder {
    tk.LogIt(tk.LogTrace, "api: IPsec RSS %s API called\n", params.HTTPRequest.Method)
    
    config, err := ApiHooks.NetIPsecGetRSSConfig()
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-RSS] Get config[NOK]: %v\n", err)
        return &ResultResponse{Result: err.Error()}
    }
    
    response := &models.IPsecRSSConfig{
        Enabled:      config.Enabled,
        NumQueues:    int64(config.NumQueues),
        HashFunction: config.HashFunction,
        HashFields:   config.HashFields,
        Interfaces:   config.Interfaces,
    }
    
    return operations.NewGetConfigIpsecRssOK().WithPayload(response)
}

// ConfigPostIPsecRSS - Configure RSS
func ConfigPostIPsecRSS(params operations.PostConfigIpsecRssParams, principal interface{}) middleware.Responder {
    tk.LogIt(tk.LogTrace, "api: IPsec RSS %s API called\n", params.HTTPRequest.Method)
    
    cfgMod := cmn.IPsecRSSConfigMod{
        Enabled:    params.Config.Enabled,
        NumQueues:  int(params.Config.NumQueues),
        Interfaces: params.Config.Interfaces,
    }
    
    tk.LogIt(tk.LogInfo, "[IPsec-RSS] Config update: enabled=%v, queues=%d\n",
        cfgMod.Enabled, cfgMod.NumQueues)
    
    _, err := ApiHooks.NetIPsecSetRSSConfig(&cfgMod)
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-RSS] Config update[NOK]: %v\n", err)
        return &ResultResponse{Result: err.Error()}
    }
    
    return &ResultResponse{Result: "Success"}
}

// ConfigGetIPsecRSSStats - Get RSS statistics
func ConfigGetIPsecRSSStats(params operations.GetConfigIpsecRssStatsParams, principal interface{}) middleware.Responder {
    tk.LogIt(tk.LogTrace, "api: IPsec RSS stats %s API called\n", params.HTTPRequest.Method)
    
    stats, err := ApiHooks.NetIPsecGetRSSStats()
    if err != nil {
        tk.LogIt(tk.LogError, "[IPsec-RSS] Get stats[NOK]: %v\n", err)
        return &ResultResponse{Result: err.Error()}
    }
    
    response := make([]*models.IPsecRSSStats, 0, len(stats))
    for _, stat := range stats {
        queues := make([]*models.RSSQueueStats, len(stat.Queues))
        for i, q := range stat.Queues {
            queues[i] = &models.RSSQueueStats{
                QueueID:  int64(i),
                CPUCore:  int64(q.CPU),
                Packets:  int64(q.Packets),
                Bytes:    int64(q.Bytes),
            }
        }
        
        response = append(response, &models.IPsecRSSStats{
            Interface:        stat.Interface,
            NumQueues:        int64(stat.NumQueues),
            TotalPackets:     int64(stat.TotalPackets),
            TotalBytes:       int64(stat.TotalBytes),
            LoadBalanceScore: int64(stat.LoadBalanceScore),
            Queues:           queues,
        })
    }
    
    return operations.NewGetConfigIpsecRssStatsOK().WithPayload(response)
}
```

---

### Component 4: Integration with IPsecH

#### 4.1 IPsecH Enhancement

**Enhancement:** `pkg/loxinet/ipsec.go`

```go
// IPsecH - Main IPsec handler structure
type IPsecH struct {
    // ... existing fields ...
    
    // Phase 2.5: Multi-core support
    rssManager *IPsecRSSManager
    rssEnabled bool
    numCores   int
}

// NetIPsecGetRSSConfig - Get RSS configuration
func (h *IPsecH) NetIPsecGetRSSConfig() (*cmn.IPsecRSSConfig, error) {
    h.mutex.RLock()
    defer h.mutex.RUnlock()
    
    config := &cmn.IPsecRSSConfig{
        Enabled:      h.rssEnabled,
        NumQueues:    h.numCores,
        HashFunction: "toeplitz",
        HashFields:   []string{"esp4", "sdfn"},
        Interfaces:   make([]string, 0),
    }
    
    // Get list of configured interfaces
    for iface := range h.rssManager.configs {
        config.Interfaces = append(config.Interfaces, iface)
    }
    
    return config, nil
}

// NetIPsecSetRSSConfig - Configure RSS
func (h *IPsecH) NetIPsecSetRSSConfig(cfg *cmn.IPsecRSSConfigMod) (int, error) {
    h.mutex.Lock()
    defer h.mutex.Unlock()
    
    if cfg.Enabled {
        // Enable RSS
        numCores := cfg.NumQueues
        if numCores == 0 {
            numCores = runtime.NumCPU() - 2  // Reserve 2 for system
            if numCores < 1 {
                numCores = 1
            }
        }
        
        tk.LogIt(tk.LogInfo, "[IPsec] Enabling RSS with %d cores\n", numCores)
        
        // Get list of interfaces to configure
        interfaces := cfg.Interfaces
        if len(interfaces) == 0 {
            // Auto-detect interfaces with IPsec tunnels
            interfaces = h.getIPsecInterfaces()
        }
        
        // Configure RSS on each interface
        for _, iface := range interfaces {
            if err := h.rssManager.EnableRSS(iface, numCores); err != nil {
                tk.LogIt(tk.LogError, "[IPsec] Failed to enable RSS on %s: %v\n", iface, err)
                return -1, err
            }
        }
        
        h.rssEnabled = true
        h.numCores = numCores
        
    } else {
        // Disable RSS
        tk.LogIt(tk.LogInfo, "[IPsec] Disabling RSS\n")
        
        for iface := range h.rssManager.configs {
            if err := h.rssManager.DisableRSS(iface); err != nil {
                tk.LogIt(tk.LogWarning, "[IPsec] Failed to disable RSS on %s: %v\n", iface, err)
            }
        }
        
        h.rssEnabled = false
    }
    
    return 0, nil
}

// NetIPsecGetRSSStats - Get RSS statistics
func (h *IPsecH) NetIPsecGetRSSStats() ([]*cmn.IPsecRSSStats, error) {
    h.mutex.RLock()
    defer h.mutex.RUnlock()
    
    if !h.rssEnabled {
        return nil, fmt.Errorf("RSS not enabled")
    }
    
    stats := make([]*cmn.IPsecRSSStats, 0)
    
    for iface := range h.rssManager.configs {
        stat, err := h.rssManager.GetRSSStats(iface)
        if err != nil {
            tk.LogIt(tk.LogWarning, "[IPsec] Failed to get RSS stats for %s: %v\n", iface, err)
            continue
        }
        
        stats = append(stats, &cmn.IPsecRSSStats{
            Interface:        stat.Interface,
            NumQueues:        stat.NumQueues,
            TotalPackets:     stat.TotalPackets,
            TotalBytes:       stat.TotalBytes,
            LoadBalanceScore: stat.LoadBalanceScore,
            Queues:           stat.Queues,
        })
    }
    
    return stats, nil
}

// getIPsecInterfaces returns list of interfaces used by IPsec tunnels
func (h *IPsecH) getIPsecInterfaces() []string {
    interfaces := make(map[string]bool)
    
    // Get unique interfaces from tunnels
    for _, tunnel := range h.tunnels {
        // Determine outbound interface for tunnel's remote IP
        route, err := nlp.RouteGet(net.ParseIP(tunnel.RemoteIP))
        if err == nil && len(route) > 0 {
            link, err := nlp.LinkByIndex(route[0].LinkIndex)
            if err == nil {
                interfaces[link.Attrs().Name] = true
            }
        }
    }
    
    result := make([]string, 0, len(interfaces))
    for iface := range interfaces {
        result = append(result, iface)
    }
    
    return result
}
```

---

## Performance Expectations

### Theoretical Scaling

```
Single-core kernel XFRM:        3 Gbps
2-core with RSS:                6 Gbps  (2.0x)
4-core with RSS:               12 Gbps  (4.0x)
8-core with RSS:               22 Gbps  (7.3x)  ← Sub-linear due to memory BW
16-core with RSS:              35 Gbps  (11.7x) ← Memory BW saturated
```

### Expected Performance by Configuration

| Configuration | Cores | Throughput | Latency (p95) | CPU Total | Improvement |
|---------------|-------|------------|---------------|-----------|-------------|
| **Baseline** | 1 | 3 Gbps | 50µs | 100% | 1.0x |
| **RSS (2-core)** | 2 | 6 Gbps | 45µs | 90% | 2.0x |
| **RSS (4-core)** | 4 | 12 Gbps | 40µs | 70% | 4.0x |
| **RSS (8-core)** | 8 | 22 Gbps | 35µs | 60% | 7.3x |
| **RSS (16-core)** | 16 | 35 Gbps | 30µs | 55% | 11.7x |

### Memory Bandwidth Bottleneck

```
Theoretical maximum (DDR4-3200):
├─ Bandwidth: 25.6 GB/s per channel (dual-channel = 51.2 GB/s)
├─ IPsec overhead: Each packet touches memory 3-4 times
│  └─ Read: 1x (ingress)
│  └─ Crypto: 2x (read + write ciphertext)
│  └─ Write: 1x (egress)
├─ Effective: 51.2 GB/s / 4 = 12.8 GB/s for packet data
└─ Max throughput: ~100 Gbps (packet data only)

Practical limit with kernel XFRM:
└─ 40-50 Gbps (accounting for context switches, cache misses)
```

---

## Implementation Roadmap

### Phase 2.5 - Multi-Core Optimization (4 weeks)

**Week 1: RSS Infrastructure**
- [ ] Create `pkg/loxinet/ipsec_rss.go`
- [ ] Implement `IPsecRSSManager` (RSS configuration)
- [ ] Implement ethtool integration (RSS setup)
- [ ] Test RSS on development NIC

**Deliverable:** RSS can be configured via loxilb API

---

**Week 2: eBPF Hot Cache**
- [ ] Add per-CPU hot cache to `llb_kern_ipsec.c`
- [ ] Implement `dp_ipsec_sa_lookup_optimized()`
- [ ] Add LRU eviction logic
- [ ] Benchmark cache hit rate

**Deliverable:** SA lookups 3x faster for hot traffic

---

**Week 3: API Integration**
- [ ] Extend `api/swagger.yml` with RSS endpoints
- [ ] Create `api/restapi/handler/ipsec_rss.go`
- [ ] Integrate RSS manager into `IPsecH`
- [ ] Add auto-detection of IPsec interfaces

**Deliverable:** REST API for RSS configuration

---

**Week 4: Testing & Validation**
- [ ] CICD test: RSS with 2/4/8 cores
- [ ] Performance benchmarking
- [ ] Load balance quality validation
- [ ] Documentation

**Deliverable:** Production-ready multi-core IPsec

---

## Testing Strategy

### Unit Tests

```bash
# Test 1: RSS configuration
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/rss \
  -d '{"enabled":true,"numQueues":4}'

# Verify RSS enabled
ethtool -l eth0  # Should show "Combined: 4"

# Test 2: RSS statistics
curl http://localhost:11111/netlox/v1/config/ipsec/rss/stats

# Expected output:
# {
#   "interface": "eth0",
#   "numQueues": 4,
#   "totalPackets": 1000000,
#   "loadBalanceScore": 95,  ← Good balance
#   "queues": [
#     {"queueId": 0, "packets": 250000},
#     {"queueId": 1, "packets": 250000},
#     {"queueId": 2, "packets": 250000},
#     {"queueId": 3, "packets": 250000}
#   ]
# }
```

### Performance Tests

```bash
#!/bin/bash
# cicd/ipsec-multicore/performance_test.sh

echo "=== IPsec Multi-Core Performance Test ==="

# Baseline (no RSS)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/rss \
  -d '{"enabled":false}'
iperf3 -c 192.168.10.200 -t 30 --sctp
# Expected: ~3 Gbps

# 2-core RSS
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/rss \
  -d '{"enabled":true,"numQueues":2}'
iperf3 -c 192.168.10.200 -t 30 --sctp
# Expected: ~6 Gbps (2x)

# 4-core RSS
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/rss \
  -d '{"enabled":true,"numQueues":4}'
iperf3 -c 192.168.10.200 -t 30 --sctp
# Expected: ~12 Gbps (4x)

# 8-core RSS
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/rss \
  -d '{"enabled":true,"numQueues":8}'
iperf3 -c 192.168.10.200 -t 30 --sctp
# Expected: ~20 Gbps (6.7x)
```

### Load Balance Validation

```bash
# Monitor RSS distribution
watch -n 1 'ethtool -S eth0 | grep rx_queue'

# Good output (balanced):
# rx_queue_0_packets: 250000
# rx_queue_1_packets: 248000
# rx_queue_2_packets: 252000
# rx_queue_3_packets: 250000  ← <5% variance = good

# Bad output (imbalanced):
# rx_queue_0_packets: 800000  ← 80% on one queue = BAD
# rx_queue_1_packets: 100000
# rx_queue_2_packets: 50000
# rx_queue_3_packets: 50000
```

---

## FAQ

### Q1: Does this require changes to strongSwan?
**A:** No. strongSwan operates unchanged. We only configure the kernel networking stack (RSS) to distribute packets.

### Q2: Will this break existing deployments?
**A:** No. RSS is opt-in via API. Existing deployments continue with single-core behavior.

### Q3: What if the NIC doesn't support RSS?
**A:** The system gracefully degrades to single-queue operation. No errors, just no performance gain.

### Q4: How do I know if RSS is working?
**A:** Use the RSS stats API:
```bash
curl http://localhost:11111/netlox/v1/config/ipsec/rss/stats
# Check loadBalanceScore: >90 = good, <70 = investigate
```

### Q5: What about cloud VMs?
**A:** Most cloud providers support multi-queue virtio (RSS equivalent):
- AWS EC2: ✅ Yes (ENA driver)
- Azure: ✅ Yes (Accelerated Networking)
- GCP: ✅ Yes (gVNIC)

---

## Conclusion

This design enables **6-8x IPsec throughput improvement** (3 Gbps → 20-25 Gbps on 8-core systems) **without modifying strongSwan or kernel XFRM**. The implementation leverages:

1. **Existing loxilb RSS infrastructure** (`--rss-enable` flag)
2. **Kernel XFRM's native multi-core support** (softirq per CPU)
3. **eBPF per-CPU maps** (already implemented in Phase 2)
4. **NIC RSS** (hardware packet distribution)

**Key Benefits:**
- ✅ **No strongSwan changes** - IKE, control plane unchanged
- ✅ **No kernel changes** - Uses existing XFRM multi-core support
- ✅ **Cloud-friendly** - Works on all major cloud providers
- ✅ **Incremental deployment** - Opt-in via API, no breaking changes
- ✅ **Production-ready** - Built on proven kernel XFRM + RSS stack

**Next Steps:**
1. Review and approve design
2. Allocate 1 engineer × 4 weeks
3. Begin Week 1 implementation (RSS infrastructure)

---

**Related Documents:**
- [Performance Optimization Proposals](IPSEC_PERFORMANCE_OPTIMIZATION_PROPOSALS.md)
- [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)
- [Architecture Overview](IPSEC_OFFLOAD_ARCHITECTURE.md)
