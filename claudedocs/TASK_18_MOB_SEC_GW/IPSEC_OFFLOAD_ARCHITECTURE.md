# N2 Interface IPsec Offload - Technical Architecture

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Related:** [Overview](IPSEC_OFFLOAD_OVERVIEW.md) | [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) | [API Spec](IPSEC_OFFLOAD_API.md)

---

## System Architecture

### High-Level Components

```
┌─────────────────────────────────────────────────────────────────┐
│                        Control Plane (Go)                       │
│  ┌──────────────────┐  ┌──────────────────┐  ┌──────────────┐   │
│  │  strongSwan      │  │  SA Manager      │  │  API Server  │   │
│  │  (IKEv2/ESP)     │  │  (pkg/loxinet)   │  │  (REST API)  │   │
│  │                  │  │                  │  │              │   │
│  │  - IKE negotiat. │  │  - SA sync       │  │  - Config    │   │
│  │  - Key exchange  │  │  - Policy mgmt   │  │  - Status    │   │
│  │  - SA setup      │  │  - eBPF map sync │  │  - Metrics   │   │
│  └────────┬─────────┘  └────────┬─────────┘  └──────┬───────┘   │
│           │                     │                     │         │
│           └─────────────────────┼─────────────────────┘         │
│                                 │                               │
│                        NETLINK / XFRM API                       │
└─────────────────────────────────┼───────────────────────────────┘
                                  │
                          eBPF Map Updates
                                  │
┌─────────────────────────────────┼───────────────────────────────┐
│                      Data Plane (eBPF/XDP)                      │
│  ┌───────────────────────────────────────────────────────────┐  │
│  │           XDP Entry Point (llb_kern_entry.c)              │  │
│  │  1. Packet arrives → XDP program invoked                  │  │
│  │  2. Check IP protocol (50 = ESP)                          │  │
│  │  3. ESP detected → call dp_ipsec_decrypt_xdp()            │  │
│  └────────────────────────┬──────────────────────────────────┘  │
│                           │                                     │
│  ┌────────────────────────▼──────────────────────────────────┐  │
│  │      ESP Fast-Path (llb_kern_ipsec.c - NEW FILE)          │  │
│  │                                                           │  │
│  │  ┌──────────────────────────────────────────────────┐     │  │
│  │  │ Step 1: SA Lookup                                │     │  │
│  │  │  - Extract SPI from ESP header                   │     │  │
│  │  │  - Lookup in sa_map (BPF_MAP_TYPE_HASH)          │     │  │
│  │  │  - Check SA state (active/expired)               │     │  │
│  │  └──────────────────────────────────────────────────┘     │  │
│  │                           │                               │  │
│  │  ┌────────────────────────▼──────────────────────────┐    │  │
│  │  │ Step 2: Decryption Decision                       │    │  │
│  │  │  - If SA not found → pass to kernel XFRM          │    │  │
│  │  │  - If SA rekeying → pass to kernel XFRM           │    │  │
│  │  │  - If SA established → fast-path decrypt          │    │  │
│  │  └───────────────────────────────────────────────────┘    │  │
│  │                           │                               │  │
│  │  ┌────────────────────────▼──────────────────────────┐    │  │
│  │  │ Step 3: ESP Processing (Fast-Path)                │    │  │
│  │  │  - Verify ESP sequence number (anti-replay)       │    │  │
│  │  │  - Option A: Inline decrypt (AES-GCM)             │    │  │
│  │  │  - Option B: Hardware offload (QAT/DPAA2)         │    │  │
│  │  │  - Option C: Kernel bypass (bpf_redirect)         │    │  │
│  │  └───────────────────────────────────────────────────┘    │  │
│  │                           │                               │  │
│  │  ┌────────────────────────▼──────────────────────────┐    │  │
│  │  │ Step 4: Inner Packet Extraction                   │    │  │
│  │  │  - Remove ESP header/trailer                      │    │  │
│  │  │  - Extract inner IP packet                        │    │  │
│  │  │  - Parse SCTP (existing code path)                │    │  │
│  │  └───────────────────────────────────────────────────┘    │  │
│  └───────────────────────────────────────────────────────────┘  │
│                           │                                     │
│  ┌────────────────────────▼──────────────────────────────┐      │
│  │      Existing LoxiLB Pipeline                         │      │
│  │  - SCTP load balancing                                │      │
│  │  - Connection tracking                                │      │
│  │  - NAT processing                                     │      │
│  │  - Forwarding to AMF pool                             │      │
│  └───────────────────────────────────────────────────────┘      │
└─────────────────────────────────────────────────────────────────┘
```

---

## Data Structures

### 1. Security Association (SA) Map

```c
// Location: loxilb-ebpf/common/llb_dpapi.h

#define LLB_IPSEC_SA_MAP_ENTRIES 102400  // 100K SAs

/**
 * IPsec Security Association (SA) - eBPF data structure
 * 
 * This structure stores the essential information for fast-path
 * IPsec processing. It is synchronized from kernel XFRM by the
 * control plane (Go) via NETLINK.
 */
struct dp_ipsec_sa {
  // Key material
  __u8  key[32];              // Encryption key (AES-256)
  __u8  auth_key[32];         // Authentication key (HMAC-SHA256)
  __u16 key_len;              // Key length in bytes
  __u16 auth_key_len;         // Auth key length
  
  // SA identifiers
  __u32 spi;                  // Security Parameter Index
  __u32 dst_addr[4];          // Destination IP (IPv4/IPv6)
  __u8  dst_family;           // AF_INET or AF_INET6
  __u8  mode;                 // Tunnel or Transport
  __u16 pad1;
  
  // Crypto parameters
  __u8  enc_alg;              // Encryption algorithm (AES-GCM, AES-CBC)
  __u8  auth_alg;             // Authentication algorithm (SHA256)
  __u16 icv_len;              // Integrity Check Value length
  
  // State tracking
  __u64 seq_num;              // Last seen sequence number (anti-replay)
  __u64 replay_window;        // Anti-replay window bitmap (64 packets)
  __u64 packets;              // Packet counter (statistics)
  __u64 bytes;                // Byte counter (statistics)
  __u64 install_time_ns;      // When SA was installed (for expiry)
  __u64 lifetime_seconds;     // SA lifetime (soft limit)
  
  // Hardware offload
  __u8  hw_offload;           // 0=CPU, 1=QAT, 2=DPAA2, 3=SmartNIC
  __u8  fast_path;            // 0=kernel XFRM, 1=eBPF fast-path
  __u16 hw_ctx_id;            // Hardware context ID (if offloaded)
  
  // Flags
  __u8  state;                // SA_STATE_ACTIVE, SA_STATE_REKEYING, SA_STATE_EXPIRED
  __u8  direction;            // SA_DIR_INBOUND or SA_DIR_OUTBOUND
  __u16 flags;                // Reserved for future use
} __attribute__((packed));

// SA states
#define SA_STATE_ACTIVE     1
#define SA_STATE_REKEYING   2
#define SA_STATE_EXPIRED    3

// SA directions
#define SA_DIR_INBOUND      1
#define SA_DIR_OUTBOUND     2

// Encryption algorithms
#define IPSEC_ENC_AES_GCM_128  1
#define IPSEC_ENC_AES_GCM_256  2
#define IPSEC_ENC_AES_CBC      3

// Authentication algorithms
#define IPSEC_AUTH_HMAC_SHA256 1
#define IPSEC_AUTH_AES_GMAC    2

/**
 * eBPF map: SPI -> SA mapping
 * Type: Hash map (for O(1) lookup)
 * Key: SPI (Security Parameter Index)
 * Value: SA structure
 * 
 * Note: loxilb uses legacy struct bpf_map_def pattern in llb_kern_cdefs.h
 * wrapped in #ifdef HAVE_LEGACY_BPF_MAPS for backward compatibility.
 */
#ifdef HAVE_LEGACY_BPF_MAPS
struct bpf_map_def SEC("maps") ipsec_sa_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(__u32),   // SPI
  .value_size = sizeof(struct dp_ipsec_sa),
  .max_entries = LLB_IPSEC_SA_MAP_ENTRIES,
  .map_flags = BPF_F_NO_PREALLOC,  // Dynamic allocation for large map
};
#else
struct {
  __uint(type, BPF_MAP_TYPE_HASH);
  __type(key, __u32);
  __type(value, struct dp_ipsec_sa);
  __uint(max_entries, LLB_IPSEC_SA_MAP_ENTRIES);
  __uint(map_flags, BPF_F_NO_PREALLOC);
} ipsec_sa_map SEC(".maps");
#endif
```

### 2. IPsec Statistics Map

```c
/**
 * Per-SA statistics (per-CPU for lockless updates)
 * 
 * Note: Uses BPF_MAP_TYPE_PERCPU_HASH to avoid locking, following
 * the pattern used by ct_stats_map and nat_stats_map in loxilb.
 */
struct dp_ipsec_stats {
  __u64 rx_packets;
  __u64 rx_bytes;
  __u64 tx_packets;
  __u64 tx_bytes;
  __u64 rx_errors;
  __u64 tx_errors;
  __u64 rx_dropped;
  __u64 tx_dropped;
  __u64 replay_errors;      // Anti-replay check failures
  __u64 auth_errors;        // Authentication failures
  __u64 decrypt_errors;     // Decryption failures
  __u64 fast_path_hits;     // Fast-path usage
  __u64 slow_path_hits;     // Kernel XFRM usage
  __u64 hw_offload_hits;    // Hardware offload usage
};

#ifdef HAVE_LEGACY_BPF_MAPS
struct bpf_map_def SEC("maps") ipsec_stats_map = {
  .type = BPF_MAP_TYPE_PERCPU_HASH,
  .key_size = sizeof(__u32),   // SPI
  .value_size = sizeof(struct dp_ipsec_stats),
  .max_entries = LLB_IPSEC_SA_MAP_ENTRIES,
};
#else
struct {
  __uint(type, BPF_MAP_TYPE_PERCPU_HASH);
  __type(key, __u32);
  __type(value, struct dp_ipsec_stats);
  __uint(max_entries, LLB_IPSEC_SA_MAP_ENTRIES);
} ipsec_stats_map SEC(".maps");
#endif
```

### 3. IPsec Configuration Map

```c
/**
 * Global IPsec configuration
 */
struct dp_ipsec_config {
  __u8  fast_path_enabled;    // Enable/disable fast-path globally
  __u8  hw_offload_enabled;   // Enable/disable hardware offload
  __u8  hw_offload_type;      // 0=none, 1=QAT, 2=DPAA2
  __u8  anti_replay_enabled;  // Enable anti-replay protection
  __u32 sa_lifetime_warn;     // Warn when SA has X seconds left
  __u32 seq_overflow_action;  // 0=drop, 1=rekey, 2=allow
  __u16 mtu;                  // IPsec MTU (for fragmentation)
  __u16 pad;
};

struct {
  __uint(type, BPF_MAP_TYPE_ARRAY);
  __type(key, __u32);
  __type(value, struct dp_ipsec_config);
  __uint(max_entries, 1);
} ipsec_config_map SEC(".maps");
```

---

## ESP Packet Processing Flow

### Inbound ESP Packet Processing

```c
// Location: loxilb-ebpf/kernel/llb_kern_ipsec.c (NEW FILE)

/**
 * XDP fast-path ESP decryption
 * 
 * This function is called from llb_kern_entry.c when an ESP packet
 * is detected (IP protocol == 50).
 * 
 * Returns:
 *   XDP_PASS:     Packet processed, continue to kernel/SCTP
 *   XDP_DROP:     Packet dropped (error or security violation)
 *   XDP_REDIRECT: Packet redirected to another interface
 *   XDP_TX:       Packet transmitted back (not used for inbound)
 */
static int __always_inline
dp_ipsec_decrypt_xdp(struct xdp_md *ctx, struct xfi *xf)
{
  void *data_end = (void *)(long)ctx->data_end;
  void *data = (void *)(long)ctx->data;
  
  struct ethhdr *eth = data;
  struct iphdr *iph;
  struct ipv6hdr *ip6h;
  struct ip_esp_hdr *esph;
  __u32 spi;
  struct dp_ipsec_sa *sa;
  struct dp_ipsec_config *cfg;
  __u32 cfg_key = 0;
  int ret;
  
  // Step 1: Parse outer IP header
  if (xf->l2m.dl_type == bpf_ntohs(ETH_P_IP)) {
    iph = (struct iphdr *)(eth + 1);
    if ((void *)(iph + 1) > data_end)
      return XDP_DROP;
    
    // ESP header follows IP header
    esph = (struct ip_esp_hdr *)((void *)iph + (iph->ihl * 4));
    if ((void *)(esph + 1) > data_end)
      return XDP_DROP;
      
  } else if (xf->l2m.dl_type == bpf_ntohs(ETH_P_IPV6)) {
    ip6h = (struct ipv6hdr *)(eth + 1);
    if ((void *)(ip6h + 1) > data_end)
      return XDP_DROP;
    
    // ESP header follows IPv6 header
    esph = (struct ip_esp_hdr *)(ip6h + 1);
    if ((void *)(esph + 1) > data_end)
      return XDP_DROP;
  } else {
    return XDP_PASS;  // Not IP packet
  }
  
  // Step 2: Extract SPI and lookup SA
  spi = bpf_ntohl(esph->spi);
  sa = bpf_map_lookup_elem(&ipsec_sa_map, &spi);
  
  if (!sa) {
    // SA not found - pass to kernel XFRM for handling
    LL_DBG_PRINTK("[IPsec] SPI %u not found, passing to kernel\n", spi);
    return XDP_PASS;
  }
  
  // Step 3: Check SA state
  if (sa->state != SA_STATE_ACTIVE) {
    if (sa->state == SA_STATE_REKEYING) {
      // SA is being rekeyed - pass to kernel for now
      // TODO: Handle graceful rekey in fast-path
      return XDP_PASS;
    } else {
      // SA expired - drop packet
      LL_DBG_PRINTK("[IPsec] SA expired, dropping\n");
      dp_ipsec_update_stats(spi, 0, 1, 0, 0);  // rx_dropped++
      return XDP_DROP;
    }
  }
  
  // Step 4: Check fast-path eligibility
  cfg = bpf_map_lookup_elem(&ipsec_config_map, &cfg_key);
  if (!cfg || !cfg->fast_path_enabled || !sa->fast_path) {
    // Fast-path disabled - pass to kernel
    return XDP_PASS;
  }
  
  // Step 5: Anti-replay check
  if (cfg->anti_replay_enabled) {
    ret = dp_ipsec_check_replay(sa, esph);
    if (ret < 0) {
      LL_DBG_PRINTK("[IPsec] Replay check failed\n");
      dp_ipsec_update_stats(spi, 0, 0, 1, 0);  // replay_errors++
      return XDP_DROP;
    }
  }
  
  // Step 6: Decryption decision
  if (sa->hw_offload == 1) {
    // Intel QAT offload
    return dp_ipsec_decrypt_qat(ctx, xf, sa, esph);
    
  } else if (sa->hw_offload == 2) {
    // NXP DPAA2 offload
    return dp_ipsec_decrypt_dpaa2(ctx, xf, sa, esph);
    
  } else {
    // CPU-based decryption (Phase 1: bypass to kernel)
    // Phase 2 will implement inline crypto here
    
    // For now: Mark packet for kernel processing but record stats
    dp_ipsec_update_stats(spi, 1, 0, 0, 0);  // slow_path_hits++
    xf->pm.ipsec_spi = spi;  // Store SPI for logging
    
    return XDP_PASS;  // Let kernel XFRM decrypt
  }
}

/**
 * Anti-replay protection
 * Checks if sequence number is within acceptable window
 */
static __always_inline int
dp_ipsec_check_replay(struct dp_ipsec_sa *sa, struct ip_esp_hdr *esph)
{
  __u32 seq = bpf_ntohl(esph->seq_no);
  __u64 diff;
  
  // Check if sequence number is greater than last seen
  if (seq > sa->seq_num) {
    // Update replay window (shift left)
    diff = seq - sa->seq_num;
    if (diff < 64) {
      sa->replay_window = (sa->replay_window << diff) | 1;
    } else {
      sa->replay_window = 1;  // Reset window
    }
    sa->seq_num = seq;
    return 0;  // Accept
    
  } else {
    // Check if already seen (within window)
    diff = sa->seq_num - seq;
    if (diff >= 64) {
      return -1;  // Too old, reject
    }
    
    __u64 mask = ((__u64)1) << diff;
    if (sa->replay_window & mask) {
      return -1;  // Duplicate, reject
    }
    
    // Mark as seen
    sa->replay_window |= mask;
    return 0;  // Accept
  }
}

/**
 * Update per-SA statistics
 */
static __always_inline void
dp_ipsec_update_stats(__u32 spi, __u64 slow_path, __u64 dropped, 
                      __u64 replay_err, __u64 decrypt_err)
{
  struct dp_ipsec_stats *stats;
  
  stats = bpf_map_lookup_elem(&ipsec_stats_map, &spi);
  if (!stats) {
    return;
  }
  
  if (slow_path)
    __sync_fetch_and_add(&stats->slow_path_hits, 1);
  if (dropped)
    __sync_fetch_and_add(&stats->rx_dropped, 1);
  if (replay_err)
    __sync_fetch_and_add(&stats->replay_errors, 1);
  if (decrypt_err)
    __sync_fetch_and_add(&stats->decrypt_errors, 1);
}
```

---

## Control Plane Integration

### Go Side: SA Synchronization

```go
// Location: pkg/loxinet/ipsec.go (NEW FILE)

package loxinet

import (
    "fmt"
    "net"
    "unsafe"
    
    "github.com/vishvananda/netlink"
    "github.com/vishvananda/netlink/nl"
    tk "github.com/loxilb-io/loxilib"
)

// IPsecManager handles IPsec SA synchronization between
// kernel XFRM and eBPF maps
type IPsecManager struct {
    saMap     map[uint32]*IPsecSA  // SPI -> SA
    nlHandle  *netlink.Handle
    dpEbpf    *DpEbpfH
    syncTicker *time.Ticker
    stopCh    chan struct{}
}

// IPsecSA represents a Security Association
type IPsecSA struct {
    SPI          uint32
    DstAddr      net.IP
    SrcAddr      net.IP
    Mode         uint8  // Tunnel or Transport
    EncAlg       uint8  // AES-GCM, etc.
    AuthAlg      uint8
    Key          []byte
    AuthKey      []byte
    SeqNum       uint64
    InstallTime  time.Time
    LifetimeS    uint64
    State        uint8  // Active, Rekeying, Expired
    Direction    uint8  // Inbound or Outbound
    FastPath     bool   // Enable eBPF fast-path
    HwOffload    uint8  // 0=CPU, 1=QAT, 2=DPAA2
}

// NewIPsecManager creates a new IPsec manager
func NewIPsecManager(dp *DpEbpfH) (*IPsecManager, error) {
    handle, err := netlink.NewHandle()
    if err != nil {
        return nil, fmt.Errorf("failed to create netlink handle: %v", err)
    }
    
    im := &IPsecManager{
        saMap:     make(map[uint32]*IPsecSA),
        nlHandle:  handle,
        dpEbpf:    dp,
        stopCh:    make(chan struct{}),
    }
    
    return im, nil
}

// Start begins SA synchronization
func (im *IPsecManager) Start() error {
    // Initial sync: Read all SAs from kernel
    if err := im.syncFromKernel(); err != nil {
        return fmt.Errorf("initial sync failed: %v", err)
    }
    
    // Subscribe to XFRM updates
    if err := im.subscribeXfrmUpdates(); err != nil {
        return fmt.Errorf("subscription failed: %v", err)
    }
    
    // Periodic sync (every 10 seconds)
    im.syncTicker = time.NewTicker(10 * time.Second)
    go im.syncLoop()
    
    tk.LogIt(tk.LogInfo, "[IPsec] Manager started\n")
    return nil
}

// syncFromKernel reads all SAs from kernel XFRM
func (im *IPsecManager) syncFromKernel() error {
    states, err := im.nlHandle.XfrmStateList(netlink.FAMILY_ALL)
    if err != nil {
        return err
    }
    
    for _, state := range states {
        sa := im.convertXfrmState(&state)
        if sa == nil {
            continue  // Unsupported SA
        }
        
        // Store in memory
        im.saMap[sa.SPI] = sa
        
        // Sync to eBPF map
        if err := im.syncSAToEbpf(sa); err != nil {
            tk.LogIt(tk.LogWarning, "[IPsec] Failed to sync SPI %d: %v\n", 
                     sa.SPI, err)
        }
    }
    
    tk.LogIt(tk.LogInfo, "[IPsec] Synced %d SAs from kernel\n", len(im.saMap))
    return nil
}

// syncSAToEbpf writes SA to eBPF map
func (im *IPsecManager) syncSAToEbpf(sa *IPsecSA) error {
    // Convert Go struct to C struct
    var cSa C.struct_dp_ipsec_sa
    
    cSa.spi = C.__u32(sa.SPI)
    
    // Copy encryption key
    if len(sa.Key) > 32 {
        return fmt.Errorf("key too long: %d bytes", len(sa.Key))
    }
    for i, b := range sa.Key {
        cSa.key[i] = C.__u8(b)
    }
    cSa.key_len = C.__u16(len(sa.Key))
    
    // Copy auth key
    if len(sa.AuthKey) > 32 {
        return fmt.Errorf("auth key too long: %d bytes", len(sa.AuthKey))
    }
    for i, b := range sa.AuthKey {
        cSa.auth_key[i] = C.__u8(b)
    }
    cSa.auth_key_len = C.__u16(len(sa.AuthKey))
    
    // Set destination address
    if sa.DstAddr.To4() != nil {
        // IPv4
        ip4 := sa.DstAddr.To4()
        cSa.dst_addr[0] = C.__u32(uint32(ip4[0]) | uint32(ip4[1])<<8 | 
                                   uint32(ip4[2])<<16 | uint32(ip4[3])<<24)
        cSa.dst_family = C.__u8(2)  // AF_INET
    } else {
        // IPv6
        ip6 := sa.DstAddr.To16()
        for i := 0; i < 4; i++ {
            cSa.dst_addr[i] = C.__u32(uint32(ip6[i*4]) | uint32(ip6[i*4+1])<<8 |
                                       uint32(ip6[i*4+2])<<16 | uint32(ip6[i*4+3])<<24)
        }
        cSa.dst_family = C.__u8(10)  // AF_INET6
    }
    
    // Set crypto parameters
    cSa.enc_alg = C.__u8(sa.EncAlg)
    cSa.auth_alg = C.__u8(sa.AuthAlg)
    cSa.mode = C.__u8(sa.Mode)
    
    // Set state
    cSa.state = C.__u8(sa.State)
    cSa.direction = C.__u8(sa.Direction)
    cSa.fast_path = C.__u8(0)
    if sa.FastPath {
        cSa.fast_path = 1
    }
    cSa.hw_offload = C.__u8(sa.HwOffload)
    
    // Set lifetime
    cSa.install_time_ns = C.__u64(sa.InstallTime.UnixNano())
    cSa.lifetime_seconds = C.__u64(sa.LifetimeS)
    
    // Write to eBPF map
    ret := C.llb_add_map_elem(C.LL_DP_IPSEC_SA_MAP, 
                               unsafe.Pointer(&cSa.spi), 
                               unsafe.Pointer(&cSa))
    if ret != 0 {
        return fmt.Errorf("eBPF map update failed: %d", ret)
    }
    
    tk.LogIt(tk.LogDebug, "[IPsec] Synced SA: SPI=%d dst=%s enc=%d\n",
             sa.SPI, sa.DstAddr, sa.EncAlg)
    
    return nil
}
```

---

*Next: [Implementation Plan →](IPSEC_OFFLOAD_IMPLEMENTATION.md)*
