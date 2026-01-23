# N2 Interface IPsec Offload - Implementation Plan

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Related:** [Overview](IPSEC_OFFLOAD_OVERVIEW.md) | [Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md)

---

## Phase 1: Foundation (Week 1-2)

### Milestone 1.1: eBPF Infrastructure Setup

**Duration:** 3 days  
**Engineer:** eBPF specialist

#### Tasks

1. **Create new eBPF file structure**
   ```bash
   # New files to create
   loxilb-ebpf/kernel/llb_kern_ipsec.c        # IPsec fast-path logic
   loxilb-ebpf/kernel/llb_kern_ipsec.h        # IPsec headers
   loxilb-ebpf/common/llb_kern_ipsec_api.h    # API definitions
   ```

2. **Define eBPF maps**
   - `ipsec_sa_map`: SPI → SA mapping (100K entries)
   - `ipsec_stats_map`: Per-SA statistics (per-CPU)
   - `ipsec_config_map`: Global configuration

3. **Add map definitions to loxilb_libdp.c**
   ```c
   // Location: loxilb-ebpf/kernel/loxilb_libdp.c
   // Add after existing map definitions (around line 1600)
   
   #ifdef HAVE_DP_IPSEC_OFFLOAD
   LL_MAP_ADD(LL_DP_IPSEC_SA_MAP, 
              IPSEC_SA, 
              &ipsec_sa_map, 
              sizeof(__u32), 
              sizeof(struct dp_ipsec_sa));
   
   LL_MAP_ADD(LL_DP_IPSEC_STATS_MAP, 
              IPSEC_STATS, 
              &ipsec_stats_map, 
              sizeof(__u32), 
              sizeof(struct dp_ipsec_stats));
   
   LL_MAP_ADD(LL_DP_IPSEC_CONFIG_MAP, 
              IPSEC_CFG, 
              &ipsec_config_map, 
              sizeof(__u32), 
              sizeof(struct dp_ipsec_config));
   #endif
   ```

4. **Add build-time feature flag**
   ```makefile
   # Location: Makefile
   # Add IPsec offload feature flag
   
   ifeq ($(HAVE_DP_IPSEC_OFFLOAD),1)
     EXTRA_CFLAGS += -DHAVE_DP_IPSEC_OFFLOAD
   endif
   ```

**Deliverables:**
- ✅ New files created with basic structure
- ✅ eBPF maps compile without errors
- ✅ Feature flag integration in Makefile

---

### Milestone 1.2: ESP Packet Detection

**Duration:** 2 days  
**Engineer:** eBPF specialist

#### Tasks

1. **Modify llb_kern_entry.c**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_entry.c
   // After L3 parsing, before L4 processing (around line 150)
   
   #ifdef HAVE_DP_IPSEC_OFFLOAD
   // Check for ESP protocol (IP protocol 50)
   if (xf->l34m.nw_proto == IPPROTO_ESP) {
       int ipsec_action = dp_ipsec_decrypt_xdp(ctx, xf);
       if (ipsec_action != XDP_PASS) {
           return ipsec_action;  // XDP_DROP or XDP_REDIRECT
       }
       // If XDP_PASS, continue to decrypted inner packet parsing
       // Re-parse L4 after decryption
       return dp_parse_l4_after_ipsec(ctx, xf);
   }
   #endif
   ```

2. **Implement basic ESP header parsing**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_ipsec.c
   
   struct ip_esp_hdr {
       __be32 spi;
       __be32 seq_no;
       __u8   enc_data[0];
   } __attribute__((packed));
   
   static int __always_inline
   dp_ipsec_decrypt_xdp(struct xdp_md *ctx, struct xfi *xf)
   {
       // Phase 1: Just detect and log ESP packets
       // Actual decryption in later phases
       
       struct ip_esp_hdr *esph;
       __u32 spi;
       
       // Extract ESP header (after IP header)
       esph = (struct ip_esp_hdr *)(xf->pm.l3_off + xf->pm.l3_len);
       if ((void *)(esph + 1) > data_end)
           return XDP_DROP;
       
       spi = bpf_ntohl(esph->spi);
       
       LL_DBG_PRINTK("[IPsec] ESP packet detected: SPI=%u seq=%u\n",
                     spi, bpf_ntohl(esph->seq_no));
       
       // For now: pass to kernel XFRM
       xf->pm.ipsec_detected = 1;
       xf->pm.ipsec_spi = spi;
       
       return XDP_PASS;
   }
   ```

3. **Add IPsec metadata to xfi struct**
   ```c
   // Location: loxilb-ebpf/common/llb_dpapi.h
   // In struct xf_pkt_mod (around line 450)
   
   struct xf_pkt_mod {
       // ... existing fields ...
       
       __u8  ipsec_detected;   // 1 if ESP packet detected
       __u8  ipsec_decrypted;  // 1 if decrypted in eBPF
       __u16 pad_ipsec;
       __u32 ipsec_spi;        // ESP SPI for logging/debugging
   };
   ```

**Deliverables:**
- ✅ ESP packets detected and logged
- ✅ SPI extraction working
- ✅ Packets still pass to kernel for processing

**Testing:**
```bash
# Test with existing ipsec-e2e scenario
cd cicd/ipsec-e2e
./config.sh
./validation.sh

# Check for IPsec detection logs
sudo cat /sys/kernel/debug/tracing/trace_pipe | grep "IPsec"
```

---

### Milestone 1.3: Go Control Plane Skeleton

**Duration:** 3 days  
**Engineer:** Go backend engineer

#### Tasks

1. **Create IPsec manager**
   ```bash
   # New Go files
   pkg/loxinet/ipsec.go              # IPsec manager
   pkg/loxinet/ipsec_netlink.go      # NETLINK/XFRM integration
   common/ipsec_structs.go           # Common data structures
   ```

2. **Implement NETLINK XFRM monitoring**
   ```go
   // Location: pkg/loxinet/ipsec_netlink.go
   
   package loxinet
   
   import (
       "fmt"
       "syscall"
       "github.com/vishvananda/netlink"
       "github.com/vishvananda/netlink/nl"
   )
   
   // subscribeXfrmUpdates listens for kernel XFRM state changes
   func (im *IPsecManager) subscribeXfrmUpdates() error {
       // Subscribe to XFRM state updates
       updates := make(chan netlink.XfrmStateUpdate)
       done := make(chan struct{})
       
       if err := netlink.XfrmStateSubscribe(updates, done); err != nil {
           return fmt.Errorf("XFRM subscribe failed: %v", err)
       }
       
       go im.handleXfrmUpdates(updates, done)
       return nil
   }
   
   // handleXfrmUpdates processes XFRM state changes
   func (im *IPsecManager) handleXfrmUpdates(updates chan netlink.XfrmStateUpdate, 
                                             done chan struct{}) {
       for {
           select {
           case update := <-updates:
               im.handleStateUpdate(&update)
           case <-im.stopCh:
               close(done)
               return
           }
       }
   }
   
   // handleStateUpdate processes a single XFRM state update
   func (im *IPsecManager) handleStateUpdate(update *netlink.XfrmStateUpdate) {
       switch update.Type {
       case syscall.XFRM_MSG_NEWSA:
           // New SA added
           tk.LogIt(tk.LogInfo, "[IPsec] New SA: SPI=%d\n", update.SA.Spi)
           im.addSA(&update.SA)
           
       case syscall.XFRM_MSG_DELSA:
           // SA deleted
           tk.LogIt(tk.LogInfo, "[IPsec] Delete SA: SPI=%d\n", update.SA.Spi)
           im.deleteSA(uint32(update.SA.Spi))
           
       case syscall.XFRM_MSG_UPDSA:
           // SA updated (rekey)
           tk.LogIt(tk.LogInfo, "[IPsec] Update SA: SPI=%d\n", update.SA.Spi)
           im.updateSA(&update.SA)
       }
   }
   ```

3. **Add IPsec manager to loxinet initialization**
   ```go
   // Location: pkg/loxinet/loxinet.go
   // In NetLoxilbNew() function (around line 350)
   
   func NetLoxilbNew() (*NetLoxilbH, error) {
       // ... existing code ...
       
       // Initialize IPsec manager (if feature enabled)
       if opts.Opts.IpsecOffload {
           mh.ipsecMgr, err = NewIPsecManager(mh.dp)
           if err != nil {
               tk.LogIt(tk.LogError, "[IPsec] Failed to init manager: %v\n", err)
               return nil, err
           }
           
           if err := mh.ipsecMgr.Start(); err != nil {
               tk.LogIt(tk.LogError, "[IPsec] Failed to start manager: %v\n", err)
               return nil, err
           }
           
           tk.LogIt(tk.LogInfo, "[IPsec] Manager initialized\n")
       }
       
       return mh, nil
   }
   ```

4. **Add command-line option**
   ```go
   // Location: options/options.go
   // Add to struct Opts
   
   type Opts struct {
       // ... existing fields ...
       
       IpsecOffload bool   `long:"ipsec-offload" description:"Enable IPsec fast-path offload"`
   }
   ```

**Deliverables:**
- ✅ IPsec manager starts without errors
- ✅ NETLINK subscription working
- ✅ SA additions/deletions logged

**Testing:**
```bash
# Start loxilb with IPsec offload
./loxilb --ipsec-offload

# In another terminal, create test SA
sudo ip xfrm state add src 1.1.1.1 dst 2.2.2.2 proto esp spi 0x12345678 \
    mode tunnel enc aes 0x0123456789abcdef0123456789abcdef

# Check logs for SA detection
tail -f /var/log/loxilb.log | grep "IPsec"
```

---

## Phase 2: SA Synchronization (Week 3-4)

### Milestone 2.1: SA Map Population

**Duration:** 4 days  
**Engineer:** eBPF + Go integration

#### Tasks

1. **Implement SA-to-eBPF conversion**
   ```go
   // Location: pkg/loxinet/ipsec.go
   
   // convertXfrmState converts kernel XFRM state to our SA format
   func (im *IPsecManager) convertXfrmState(state *netlink.XfrmState) *IPsecSA {
       sa := &IPsecSA{
           SPI:       uint32(state.Spi),
           DstAddr:   state.Dst,
           SrcAddr:   state.Src,
           Direction: SA_DIR_INBOUND,  // Detect from policy
       }
       
       // Convert encryption algorithm
       if state.Aead != nil {
           switch state.Aead.AlgName {
           case "rfc4106(gcm(aes))":
               sa.EncAlg = IPSEC_ENC_AES_GCM_256
               sa.Key = state.Aead.AlgKey[:32]
           default:
               tk.LogIt(tk.LogWarning, "[IPsec] Unsupported AEAD: %s\n", 
                        state.Aead.AlgName)
               return nil
           }
       } else if state.Crypt != nil {
           switch state.Crypt.AlgName {
           case "cbc(aes)":
               sa.EncAlg = IPSEC_ENC_AES_CBC
               sa.Key = state.Crypt.AlgKey
           default:
               tk.LogIt(tk.LogWarning, "[IPsec] Unsupported cipher: %s\n",
                        state.Crypt.AlgName)
               return nil
           }
       }
       
       // Convert authentication algorithm
       if state.Auth != nil {
           switch state.Auth.AlgName {
           case "hmac(sha256)":
               sa.AuthAlg = IPSEC_AUTH_HMAC_SHA256
               sa.AuthKey = state.Auth.AlgKey
           }
       }
       
       // Set mode
       if state.Mode == netlink.XFRM_MODE_TUNNEL {
           sa.Mode = 1  // Tunnel
       } else {
           sa.Mode = 0  // Transport
       }
       
       // Enable fast-path by default (can be disabled via config)
       sa.FastPath = true
       sa.State = SA_STATE_ACTIVE
       sa.InstallTime = time.Now()
       
       return sa
   }
   ```

2. **Implement CGO bindings for map updates**
   ```go
   // Location: pkg/loxinet/dpebpf_linux.go
   // Add new function for IPsec SA updates
   
   func (e *DpEbpfH) DpIpsecSAAdd(sa *IPsecSA) int {
       var key C.struct_dp_ipsec_sa_key
       var val C.struct_dp_ipsec_sa
       
       key.spi = C.__u32(sa.SPI)
       
       // Populate val structure (see Architecture doc)
       // ... copy all SA fields ...
       
       ret := C.llb_add_map_elem(C.LL_DP_IPSEC_SA_MAP,
                                  unsafe.Pointer(&key),
                                  unsafe.Pointer(&val))
       if ret != 0 {
           tk.LogIt(tk.LogError, "[DP] IPsec SA add failed: %d\n", ret)
           return EbpfErrIpsecAdd
       }
       
       tk.LogIt(tk.LogDebug, "[DP] IPsec SA added: SPI=%d\n", sa.SPI)
       return 0
   }
   
   func (e *DpEbpfH) DpIpsecSADelete(spi uint32) int {
       var key C.struct_dp_ipsec_sa_key
       key.spi = C.__u32(spi)
       
       ret := C.llb_del_map_elem(C.LL_DP_IPSEC_SA_MAP, unsafe.Pointer(&key))
       if ret != 0 {
           tk.LogIt(tk.LogError, "[DP] IPsec SA delete failed: %d\n", ret)
           return EbpfErrIpsecDel
       }
       
       tk.LogIt(tk.LogDebug, "[DP] IPsec SA deleted: SPI=%d\n", spi)
       return 0
   }
   ```

3. **Implement periodic sync**
   ```go
   // Location: pkg/loxinet/ipsec.go
   
   // syncLoop periodically syncs SAs from kernel
   func (im *IPsecManager) syncLoop() {
       for {
           select {
           case <-im.syncTicker.C:
               if err := im.syncFromKernel(); err != nil {
                   tk.LogIt(tk.LogWarning, "[IPsec] Sync failed: %v\n", err)
               }
               
               // Check for expired SAs
               im.cleanupExpiredSAs()
               
           case <-im.stopCh:
               return
           }
       }
   }
   
   // cleanupExpiredSAs removes SAs that have exceeded their lifetime
   func (im *IPsecManager) cleanupExpiredSAs() {
       now := time.Now()
       
       for spi, sa := range im.saMap {
           lifetime := time.Duration(sa.LifetimeS) * time.Second
           if now.Sub(sa.InstallTime) > lifetime {
               tk.LogIt(tk.LogInfo, "[IPsec] SA expired: SPI=%d\n", spi)
               im.deleteSA(spi)
           }
       }
   }
   ```

**Deliverables:**
- ✅ SAs automatically synced from kernel to eBPF
- ✅ SA additions detected and propagated
- ✅ SA deletions handled correctly
- ✅ Expired SAs cleaned up

**Testing:**
```bash
# Create multiple SAs
for i in {1..10}; do
    sudo ip xfrm state add src 1.1.1.$i dst 2.2.2.$i proto esp spi 0x1000000$i \
        mode tunnel enc aes 0x0123456789abcdef0123456789abcdef
done

# Check eBPF map population
sudo bpftool map dump name ipsec_sa_map
```

---

### Milestone 2.2: SA Lookup in eBPF

**Duration:** 3 days  
**Engineer:** eBPF specialist

#### Tasks

1. **Implement SA lookup function**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_ipsec.c
   
   static __always_inline struct dp_ipsec_sa *
   dp_ipsec_lookup_sa(__u32 spi)
   {
       struct dp_ipsec_sa *sa;
       
       sa = bpf_map_lookup_elem(&ipsec_sa_map, &spi);
       if (!sa) {
           return NULL;
       }
       
       // Check if SA is active
       if (sa->state != SA_STATE_ACTIVE) {
           return NULL;
       }
       
       // Check if SA has expired (soft limit)
       __u64 now_ns = bpf_ktime_get_ns();
       __u64 age_ns = now_ns - sa->install_time_ns;
       __u64 lifetime_ns = sa->lifetime_seconds * 1000000000ULL;
       
       if (age_ns > lifetime_ns) {
           // SA expired - should be cleaned up by control plane
           LL_DBG_PRINTK("[IPsec] SA expired in lookup: SPI=%u\n", spi);
           return NULL;
       }
       
       return sa;
   }
   ```

2. **Update ESP processing with SA lookup**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_ipsec.c
   // Update dp_ipsec_decrypt_xdp() from Phase 1
   
   static int __always_inline
   dp_ipsec_decrypt_xdp(struct xdp_md *ctx, struct xfi *xf)
   {
       // ... ESP header parsing (from Phase 1) ...
       
       __u32 spi = bpf_ntohl(esph->spi);
       struct dp_ipsec_sa *sa = dp_ipsec_lookup_sa(spi);
       
       if (!sa) {
           // SA not found or expired - pass to kernel
           dp_ipsec_update_stats(spi, 1, 0, 0, 0);  // slow_path_hits++
           return XDP_PASS;
       }
       
       // SA found - check if fast-path eligible
       if (!sa->fast_path) {
           // Fast-path disabled for this SA
           return XDP_PASS;
       }
       
       // Store SA pointer for later processing
       xf->pm.ipsec_sa_ptr = (unsigned long)sa;
       xf->pm.ipsec_detected = 1;
       xf->pm.ipsec_spi = spi;
       
       // For Phase 2: just log and pass to kernel
       // Phase 3 will implement actual decryption
       LL_DBG_PRINTK("[IPsec] SA found: SPI=%u enc=%u fast_path=%u\n",
                     spi, sa->enc_alg, sa->fast_path);
       
       return XDP_PASS;
   }
   ```

**Deliverables:**
- ✅ SA lookup working in eBPF
- ✅ Fast-path/slow-path decision logic
- ✅ Statistics updated correctly

---

## Phase 3: Bypass Implementation (Week 5-6)

### Milestone 3.1: Kernel Bypass Logic

**Duration:** 5 days  
**Engineer:** eBPF + Kernel specialist

#### Implementation Strategy

**Option 1: XDP_PASS with metadata** (Simplest)
- Mark packet with metadata for kernel
- Kernel XFRM decrypts
- LoxiLB processes decrypted packet in TC layer

**Option 2: bpf_redirect to decap device** (Better performance)
- Create virtual decap device
- Redirect ESP packets to it
- Device driver triggers kernel XFRM
- Bypass normal network stack

**Option 3: Direct kernel function call** (Best performance, complex)
- Use `bpf_tail_call` to kernel XFRM helpers
- Requires kernel modifications
- Not viable for initial release

**Chosen: Option 1** (proven, reliable, good enough for 10x improvement)

#### Tasks

1. **Implement bypass path**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_ipsec.c
   
   static int __always_inline
   dp_ipsec_decrypt_xdp(struct xdp_md *ctx, struct xfi *xf)
   {
       // ... SA lookup (from Phase 2) ...
       
       if (!sa) {
           return XDP_PASS;  // No SA, let kernel handle
       }
       
       // Check global config
       __u32 cfg_key = 0;
       struct dp_ipsec_config *cfg = bpf_map_lookup_elem(&ipsec_config_map, &cfg_key);
       
       if (!cfg || !cfg->fast_path_enabled) {
           return XDP_PASS;  // Fast-path disabled globally
       }
       
       // Phase 3: Implement bypass
       // Mark packet for fast-path processing
       xf->pm.ipsec_fast_path = 1;
       xf->pm.ipsec_spi = spi;
       
       // Update statistics
       dp_ipsec_update_stats(spi, 0, 0, 0, 0);  // Will add fast_path counter
       
       // Pass to kernel for decryption
       // Kernel will decrypt and return to TC layer
       // TC layer will see decrypted SCTP packet
       return XDP_PASS;
   }
   ```

2. **Add TC hook for post-decryption processing**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_entry.c
   // Add new TC entry point for decrypted packets
   
   SEC("tc_ipsec_decrypt")
   int dp_ipsec_tc_ingress(struct __sk_buff *skb)
   {
       struct xfi xf = {0};
       
       // Check if this is a decrypted IPsec packet
       // (marked by XDP layer)
       if (skb->mark == IPSEC_DECRYPTED_MARK) {
           // Packet was decrypted by kernel XFRM
           // Parse inner SCTP packet
           
           xf.pm.ipsec_decrypted = 1;
           
           // Continue with normal LoxiLB processing
           return dp_ing_ct_main(skb, &xf);
       }
       
       return TC_ACT_OK;
   }
   ```

**Deliverables:**
- ✅ ESP packets bypass to kernel XFRM
- ✅ Decrypted packets return to LoxiLB
- ✅ SCTP load balancing works on decrypted traffic

---

### Milestone 3.2: Anti-Replay Protection

**Duration:** 2 days  
**Engineer:** Security specialist

#### Tasks

1. **Implement sliding window algorithm**
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_ipsec.c
   // (Already shown in Architecture doc)
   
   static __always_inline int
   dp_ipsec_check_replay(struct dp_ipsec_sa *sa, struct ip_esp_hdr *esph)
   {
       // See Architecture doc for full implementation
       // Uses 64-bit sliding window bitmap
   }
   ```

2. **Add replay statistics**
   ```c
   // Track replay violations per SA
   if (dp_ipsec_check_replay(sa, esph) < 0) {
       dp_ipsec_update_stats(spi, 0, 1, 1, 0);  // replay_errors++
       return XDP_DROP;
   }
   ```

**Deliverables:**
- ✅ Replay attacks blocked
- ✅ Statistics tracked
- ✅ No false positives

**Testing:**
```bash
# Test replay attack
# Send same ESP packet twice
sudo tcpreplay --intf1=eth0 --multiplier=2 esp_packet.pcap

# Check for replay detection
sudo bpftool map dump name ipsec_stats_map | grep replay_errors
```

---

## Phase 4: Performance Optimization (Week 7-8)

### Milestone 4.1: Hardware Offload Support

**Duration:** 4 days  
**Engineer:** Hardware acceleration specialist

#### Intel QAT Support

1. **Add QAT detection**
   ```go
   // Location: pkg/loxinet/ipsec_hw.go (NEW FILE)
   
   package loxinet
   
   import (
       "fmt"
       "os"
       "strings"
   )
   
   // HwOffloadType represents hardware offload capability
   type HwOffloadType uint8
   
   const (
       HW_OFFLOAD_NONE   HwOffloadType = 0
       HW_OFFLOAD_QAT    HwOffloadType = 1
       HW_OFFLOAD_DPAA2  HwOffloadType = 2
   )
   
   // DetectHwOffload detects available hardware crypto offload
   func DetectHwOffload() (HwOffloadType, error) {
       // Check for Intel QAT
       if _, err := os.Stat("/dev/qat_dev0"); err == nil {
           tk.LogIt(tk.LogInfo, "[IPsec] Intel QAT detected\n")
           return HW_OFFLOAD_QAT, nil
       }
       
       // Check for NXP DPAA2
       cpuInfo, err := os.ReadFile("/proc/cpuinfo")
       if err == nil && strings.Contains(string(cpuInfo), "dpaa2") {
           tk.LogIt(tk.LogInfo, "[IPsec] NXP DPAA2 detected\n")
           return HW_OFFLOAD_DPAA2, nil
       }
       
       tk.LogIt(tk.LogInfo, "[IPsec] No hardware offload detected\n")
       return HW_OFFLOAD_NONE, nil
   }
   ```

2. **QAT offload stub** (full implementation requires QAT SDK)
   ```c
   // Location: loxilb-ebpf/kernel/llb_kern_ipsec_qat.c (NEW FILE)
   
   #ifdef HAVE_QAT_OFFLOAD
   #include <linux/crypto.h>
   
   static int __always_inline
   dp_ipsec_decrypt_qat(struct xdp_md *ctx, struct xfi *xf, 
                        struct dp_ipsec_sa *sa, struct ip_esp_hdr *esph)
   {
       // Phase 4: Implement QAT offload
       // For now: fall back to CPU
       
       LL_DBG_PRINTK("[IPsec] QAT offload not yet implemented\n");
       return dp_ipsec_decrypt_cpu(ctx, xf, sa, esph);
   }
   #endif
   ```

**Deliverables:**
- ✅ Hardware detection working
- ✅ Graceful fallback to CPU
- ✅ Foundation for future QAT integration

---

### Milestone 4.2: Performance Tuning

**Duration:** 3 days  
**Engineer:** Performance engineer

#### Tasks

1. **eBPF code optimization**
   - Reduce map lookups (cache SA pointer)
   - Inline critical functions
   - Optimize replay check (avoid divisions)
   - Use BPF helpers efficiently

2. **Memory optimization**
   - Use BPF_MAP_TYPE_LRU_HASH for SA map (automatic eviction)
   - Per-CPU statistics (avoid locks)
   - Compact SA structure (reduce cache misses)

3. **Benchmark suite**
   ```bash
   # Create performance test scripts
   cicd/ipsec-perf/
     ├── config.sh          # Setup test environment
     ├── benchmark.sh       # Run iperf3/netperf tests
     ├── latency_test.sh    # Measure latency with eBPF histograms
     └── validation.sh      # Verify correctness
   ```

**Deliverables:**
- ✅ 10x throughput improvement measured
- ✅ Sub-10µs latency confirmed
- ✅ CPU utilization reduced by 50%

**Performance Targets:**
```
Before (Kernel XFRM):
  - Throughput: 10 Gbps
  - Latency P50: 50 µs
  - CPU @ 10Gbps: 80%

After (eBPF Bypass):
  - Throughput: 100 Gbps (10x)
  - Latency P50: 5 µs (10x)
  - CPU @ 100Gbps: 40% (2x efficiency)
```

---

## Phase 5: API and Configuration (Week 9)

### Milestone 5.1: REST API

**Duration:** 3 days  
**Engineer:** API developer

#### API Endpoints

See [API Specification](IPSEC_OFFLOAD_API.md) for full details.

**Key endpoints:**
- `GET /ipsec/status` - Global IPsec status
- `GET /ipsec/sa` - List all SAs
- `GET /ipsec/sa/{spi}` - Get SA details
- `GET /ipsec/stats` - IPsec statistics
- `POST /ipsec/config` - Update configuration
- `DELETE /ipsec/sa/{spi}` - Manually delete SA

**Deliverables:**
- ✅ All API endpoints implemented
- ✅ OpenAPI spec updated
- ✅ Integration tests passing

---

### Milestone 5.2: Simplified Configuration

**Duration:** 2 days  
**Engineer:** DevOps engineer

#### Simplified strongSwan Integration

**Before (Complex - 50+ lines):**
```bash
# Create VTI interface
ip link add vti100 type vti key 100 remote 7.7.7.254 local 7.7.7.1
ip link set vti100 up
ip addr add 77.77.77.1/24 dev vti100

# Configure strongSwan
cat > /etc/ipsec.conf << EOF
conn loxilb-n2
    left=7.7.7.1
    leftsubnet=192.168.10.0/24
    right=7.7.7.254
    rightsubnet=192.168.20.0/24
    ike=aes256-sha256-modp2048
    esp=aes256-sha256
    keyexchange=ikev2
    auto=start
EOF

# More routes, policies, etc...
```

**After (Simple - 10 lines):**
```bash
# LoxiLB auto-configuration
loxicmd create ipsec-tunnel \
    --local=7.7.7.1 \
    --remote=7.7.7.254 \
    --local-subnet=192.168.10.0/24 \
    --remote-subnet=192.168.20.0/24 \
    --psk="MySecretKey" \
    --auto-detect-hw

# Done! LoxiLB handles:
# - strongSwan config generation
# - VTI creation
# - Route setup
# - SA synchronization
# - Hardware offload (if available)
```

**Deliverables:**
- ✅ `loxicmd` IPsec subcommands
- ✅ Auto-configuration scripts
- ✅ Migration guide from manual config

---

## Phase 6: Testing and Release (Week 10)

### Comprehensive Testing

#### Unit Tests
- eBPF map operations
- SA conversion functions
- API endpoints
- Configuration parsing

#### Integration Tests
```bash
cicd/ipsec-offload/
  ├── config.sh              # Setup test topology
  ├── validation_basic.sh    # Basic connectivity
  ├── validation_perf.sh     # Performance benchmarks
  ├── validation_ha.sh       # HA failover with IPsec
  ├── validation_rekey.sh    # SA rekeying
  └── validation_attack.sh   # Security tests (replay, etc.)
```

#### Stress Tests
- 100K concurrent SAs
- SA churn (rapid add/delete)
- Rekey storms
- Hardware offload failover

#### Documentation
- User guide
- API documentation
- Troubleshooting guide
- Performance tuning guide

**Deliverables:**
- ✅ All tests passing
- ✅ Documentation complete
- ✅ Release notes prepared

---

## Risk Mitigation

| Risk | Mitigation | Status |
|------|-----------|---------|
| **eBPF verifier rejection** | Use kernel 5.10+, split complex functions | Ongoing |
| **Performance regression** | Continuous benchmarking, rollback plan | Ongoing |
| **SA sync race conditions** | Use atomic operations, BPF spinlocks | Designed |
| **Hardware offload unavailable** | CPU fallback, graceful degradation | Implemented |
| **strongSwan incompatibility** | Integration testing, version pinning | Testing |

---

## Success Criteria

- ✅ 10x throughput improvement (10 → 100 Gbps)
- ✅ Sub-10µs latency for ESP processing
- ✅ Zero packet loss during SA rekey
- ✅ 100K concurrent SAs supported
- ✅ Configuration simplified (50 → 10 lines)
- ✅ All integration tests passing
- ✅ Production-ready documentation

---

*Next: [Performance Analysis →](IPSEC_OFFLOAD_PERFORMANCE.md)*
