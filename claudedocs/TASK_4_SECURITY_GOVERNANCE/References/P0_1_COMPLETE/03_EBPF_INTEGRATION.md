# 03: eBPF Integration - Zone Enforcement Mechanics

## Overview

This document explains how loxilb's existing eBPF infrastructure enforces zone-based isolation at the packet level. **No eBPF code changes are required** for Phase 0-1.

---

## PDI Matching System

### PDI Tuple Structure

File: `loxilb-ebpf/common/common_pdi.h`

```c
// PDI (Packet Data Interface) tuple for 16-bit fields (like zone)
typedef struct pdi_tup16_ {
    __u16 val;    // Zone number to match
    __u16 valid;  // Matching mask (0=wildcard, 0xFFFF=exact)
} pdi_tup16_t;

// Matching macro
#define PDI_MATCH(v1, v2) \
    (((v2)->valid == 0) ||  /* Wildcard: match any zone */ \
     ((v2)->valid && (((v1)->val & (v2)->valid) == (v2)->val)))
```

### Zone Matching Examples

**Example 1: Exact Zone Match**
```c
// Rule configured for zone 5 only
rule.zone.val = 5;
rule.zone.valid = 0xffff;  // Exact match

// Packet from zone 5
packet.zone = 5;
PDI_MATCH(&packet.zone, &rule.zone)  // TRUE - matches

// Packet from zone 7
packet.zone = 7;
PDI_MATCH(&packet.zone, &rule.zone)  // FALSE - no match
```

**Example 2: Wildcard (Global Rule)**
```c
// Rule for all zones (admin/global rule)
rule.zone.val = 0;
rule.zone.valid = 0;  // Wildcard

// Packet from any zone
packet.zone = 5;
PDI_MATCH(&packet.zone, &rule.zone)  // TRUE - wildcard matches all
```

---

## eBPF Zone Enforcement Points

### 1. Ingress Zone Tagging

**File**: `loxilb-ebpf/kernel/llb_kern_devif.c`

```c
// Line 55: Every packet gets zone from ingress port
static int __dp_intf_processing(void *ctx, struct xfi *xf) {
    struct intf_key key;
    struct intf_dat *l2a;
    
    // Build lookup key from ingress interface
    key.ifindex = ctx->ingress_ifindex;
    key.ing_vid = xf->l2m.vlan[0];
    
    // Get interface metadata (includes zone assignment)
    l2a = bpf_map_lookup_elem(&intf_map, &key);
    if (!l2a) {
        return -1;  // Unknown interface
    }
    
    // ↓↓↓ CRITICAL: Packet tagged with zone ↓↓↓
    xf->pm.zone = l2a->set_ifi.zone;
    // Once set, zone is immutable for this packet
    // All subsequent processing uses xf->pm.zone
    
    return 0;
}
```

**Key Properties**:
- Zone set at **first eBPF program** in processing chain
- Zone is **immutable** after ingress tagging
- No user-space code can spoof zone (eBPF-only)

### 2. NAT/LB Zone Lookup

**File**: `loxilb-ebpf/kernel/llb_kern_natlbfwd.c`

```c
// Line 289: LB rule lookup uses packet's zone
static int __dp_do_lb_processing(void *ctx, struct xfi *xf) {
    struct dp_nat_key key;
    struct dp_nat_tacts *nat;
    
    // Build lookup key with zone from packet metadata
    key.zone = xf->pm.zone;      // ← Zone from ingress tagging
    key.daddr = xf->l34m.daddr;  // Destination IP
    key.dport = xf->l34m.dport;  // Destination port
    key.l4proto = xf->l34m.nw_proto;
    
    // ↓↓↓ Zone-scoped lookup ↓↓↓
    nat = bpf_map_lookup_elem(&nat_lb_map, &key);
    
    // Lookup succeeds ONLY if:
    // 1. Service IP matches
    // 2. Service port matches
    // 3. Zone matches (key.zone == rule.zone)
    
    if (!nat) {
        return -1;  // No matching LB rule in this zone
    }
    
    // Apply NAT action (only if zone matches)
    return apply_nat_action(ctx, xf, nat);
}
```

**Isolation Mechanism**:
```
Tenant A (zone=5) creates LB rule: 192.168.100.10:8000
  → eBPF map: {zone=5, svcIP=192.168.100.10, port=8000} → action

Tenant B packet (zone=7) to 192.168.100.10:8000:
  → Lookup: {zone=7, svcIP=192.168.100.10, port=8000}
  → NO MATCH (zone mismatch)
  → Packet dropped or default action
```

### 3. Firewall Zone Matching

**File**: `loxilb-ebpf/kernel/llb_kern_fw.c`

```c
// Line 44: Firewall rule lookup with PDI zone matching
static int __dp_fw_process(void *ctx, struct xfi *xf) {
    struct dp_fwv4_key key;
    struct dp_fwv4_acts *fw;
    
    // Initialize zone from packet metadata using PDI macro
    PDI_VAL_INIT(&key.zone, xf->pm.zone);
    // Expands to:
    //   key.zone.val = xf->pm.zone;
    //   key.zone.valid = 0xffff;  // Exact match
    
    // Other key fields (src/dst IP, ports, proto)
    key.saddr = xf->l34m.saddr;
    key.daddr = xf->l34m.daddr;
    PDI_VAL_INIT(&key.sport, xf->l34m.source);
    PDI_VAL_INIT(&key.dport, xf->l34m.dest);
    
    // Firewall rule lookup
    fw = bpf_map_lookup_elem(&fw_map, &key);
    
    // Match succeeds if:
    // 1. rule.zone.valid == 0 (wildcard, matches any zone)
    //    OR
    // 2. rule.zone.val == packet.zone.val (exact zone match)
    
    if (!fw) {
        return -1;  // No matching FW rule
    }
    
    return apply_fw_action(ctx, xf, fw);
}
```

**Zone Matching Logic**:
```c
// From common_pdi.h
#define PDI_MATCH(v1, v2) \
    (((v2)->valid == 0) || \
     ((v2)->valid && (((v1)->val & (v2)->valid) == (v2)->val)))

// Example 1: Tenant-specific rule
rule.zone = {val: 5, valid: 0xffff};
packet.zone = {val: 5, valid: 0xffff};
PDI_MATCH(&packet.zone, &rule.zone)
// → (0xffff != 0) && ((5 & 0xffff) == 5) → TRUE

// Example 2: Global admin rule
rule.zone = {val: 0, valid: 0};
packet.zone = {val: 5, valid: 0xffff};
PDI_MATCH(&packet.zone, &rule.zone)
// → (0 == 0) → TRUE (wildcard matches all)
```

### 4. Conntrack Zone Scoping

**File**: `loxilb-ebpf/kernel/llb_kern_ct.c`

```c
// Line 41: Connection tracking key includes zone
static inline void ct_key_init(struct dp_ct_key *k, 
                                struct xfi *xf, 
                                __u16 v4) {
    // Zone from packet metadata
    (k)->zone = xf->pm.zone;
    
    // Other CT key fields
    (k)->daddr = v4 ? xf->l34m.daddr4 : xf->l34m.daddr;
    (k)->saddr = v4 ? xf->l34m.saddr4 : xf->l34m.saddr;
    (k)->sport = xf->l34m.source;
    (k)->dport = xf->l34m.dest;
    (k)->l4proto = xf->l34m.nw_proto;
}

// Connection tracking lookup
static int dp_ct_lookup(void *ctx, struct xfi *xf) {
    struct dp_ct_key key;
    struct dp_ct_tact *ct;
    
    ct_key_init(&key, xf, 1);  // key.zone = xf->pm.zone
    
    // ↓↓↓ Zone-scoped CT lookup ↓↓↓
    ct = bpf_map_lookup_elem(&ct_map, &key);
    
    // CT entries are per-zone
    // Same 5-tuple in different zones = different CT entries
}
```

**Session Isolation**:
```
Tenant A (zone=5): Client 10.0.1.100:12345 → VIP 192.168.100.10:8000
  → CT entry: {zone=5, src=10.0.1.100:12345, dst=192.168.100.10:8000}

Tenant B (zone=7): Client 10.0.1.100:12345 → VIP 192.168.100.10:8000
  → CT entry: {zone=7, src=10.0.1.100:12345, dst=192.168.100.10:8000}

  → Two separate CT entries (isolated by zone)
  → Same client IP, same VIP, different zones = different sessions
```

---

## Port-to-Zone Assignment Flow

### Go Userspace Code

**File**: `pkg/loxinet/zones.go`

```go
// Line 189: Assign port to zone
func (z *ZoneH) ZonePortAdd(name string, zns string) (int, error) {
    zone := z.ZonePorts[name]
    if zone != nil {
        if zone.Name == zns {
            return 0, nil
        }
        return ZoneExistsErr, errors.New("zone exists")
    }
    
    zone, _ = z.Zonefind(zns)
    if zone == nil {
        return ZoneNotExistErr, errors.New("zone is not set")
    }
    
    z.ZonePorts[name] = zone
    return 0, nil
}
```

**File**: `pkg/loxinet/dpebpf_linux.go`

```go
// Line 620-650: eBPF interface map update
func DpIntfPropAdd(w *PortPropWorkQ) int {
    key := new(intfMapEntry)
    key.ifindex = C.uint(w.OsPortNum)
    key.ing_vid = C.ushort(w.IngVlan)
    
    data := new(intfMapDat)
    data.ca.act_type = C.DP_SET_IFI
    setIfi := (*intfSetIfi)(getPtrOffset(unsafe.Pointer(data), C.sizeof_struct_dp_cmn_act))
    
    setIfi.xdp_ifidx = C.ushort(w.PortNum)
    setIfi.zone = C.ushort(w.SetZoneNum)  // ← Line 632: Zone to eBPF
    setIfi.bd = C.ushort(uint16(w.SetBD))
    
    // ↓↓↓ Write to eBPF map ↓↓↓
    ret := C.llb_add_map_elem(C.LL_DP_INTF_MAP, 
                               unsafe.Pointer(key), 
                               unsafe.Pointer(data))
    
    // eBPF intf_map now has: {ifindex=eth1, vlan=0} → {zone=5, ...}
    return int(ret)
}
```

### Complete Flow

```
1. Admin: "Assign port eth1 to tenant acme-corp"
   ↓
2. API: POST /config/tenant/acme-corp/port {"port": "eth1"}
   ↓
3. TenantManager.TenantPortAdd("acme-corp", "eth1")
   ↓
4. zone = GetTenantZone("acme-corp")  // zone.ZoneNum = 5
   ↓
5. mh.zn.ZonePortAdd("eth1", "tenant-acme-corp")
   ↓
6. DpIntfPropAdd({port: "eth1", SetZoneNum: 5})
   ↓
7. setIfi.zone = C.ushort(5)  // dpebpf_linux.go:632
   ↓
8. llb_add_map_elem(LL_DP_INTF_MAP, ...)
   ↓
9. eBPF map: {ifindex=eth1} → {zone=5}
   ↓
10. Packet arrives on eth1
   ↓
11. xf->pm.zone = l2a->set_ifi.zone  // xf->pm.zone = 5
   ↓
12. All lookups use zone=5 (tenant isolation enforced)
```

---

## eBPF Map Structures

### Interface Map (LL_DP_INTF_MAP)

```c
// Key
struct intf_key {
    __u32 ifindex;    // OS interface index
    __u16 ing_vid;    // Ingress VLAN ID
};

// Value
struct intf_dat {
    struct dp_cmn_act ca;
    struct {
        __u16 xdp_ifidx;  // XDP interface index
        __u16 zone;       // ← Zone number for this port
        __u16 bd;         // Bridge domain
        __u16 mirr;       // Mirror ID
        __u16 polid;      // Policy ID
        __u16 pprop;      // Port properties
    } set_ifi;
};
```

### NAT/LB Map (LL_DP_CT_MAP)

```c
// Key (includes zone)
struct dp_nat_key {
    __u16 zone;       // ← Zone number (tenant isolation)
    __u16 dport;      // Destination port
    __u16 l4proto;    // Protocol (TCP/UDP/SCTP)
    __u16 v6;         // IPv6 flag
    __u32 mark;       // Block number
    __u32 daddr[4];   // Destination IP
};

// Value
struct dp_nat_tacts {
    struct dp_cmn_act ca;
    __u64 ito;        // Inactive timeout
    __u64 pto;        // Persist timeout
    // ... NAT actions
};
```

### Firewall Map (LL_DP_FW_MAP)

```c
// Key (with PDI zone matching)
struct dp_fwv4_key {
    pdi_tup16_t zone;     // ← Zone (val + valid for matching)
    pdi_tup32_t saddr;    // Source IP
    pdi_tup32_t daddr;    // Destination IP
    pdi_tup16_t sport;    // Source port
    pdi_tup16_t dport;    // Destination port
    pdi_tup8_t protocol;  // Protocol
};

// Value
struct dp_fwv4_acts {
    struct dp_cmn_act ca;
    // ... FW actions
};
```

---

## Performance Analysis

### Zone Check Overhead

**eBPF Zone Comparison**:
```c
// In NAT/LB lookup
key.zone = xf->pm.zone;  // 1 register move (1 cycle)
nat = bpf_map_lookup_elem(&nat_lb_map, &key);  // Hash lookup (~20-50 cycles)

// Zone comparison is part of hash key
// No additional comparison needed after lookup
// If lookup succeeds, zone matched automatically
```

**Instruction Count**:
```
Without zone: 
  - Build key (5 instructions)
  - Hash lookup (20-50 cycles)
  
With zone:
  - Build key + zone (6 instructions) ← +1 instruction
  - Hash lookup (20-50 cycles)        ← Same

Overhead: <1% (1 extra MOV instruction)
```

### Memory Impact

**Map Key Size**:
```c
// Without zone
struct old_key {
    __u32 daddr;   // 4 bytes
    __u16 dport;   // 2 bytes
    __u16 proto;   // 2 bytes
};  // Total: 8 bytes

// With zone
struct new_key {
    __u16 zone;    // 2 bytes ← Added
    __u32 daddr;   // 4 bytes
    __u16 dport;   // 2 bytes
    __u16 proto;   // 2 bytes
};  // Total: 10 bytes

Memory overhead: +25% per map entry
For 10K rules: +20KB (negligible)
```

---

## Security Properties

### Isolation Guarantees

| Property | Mechanism | Enforcement |
|----------|-----------|-------------|
| **Packet-level isolation** | `xf->pm.zone` from ingress | eBPF (tamper-proof) |
| **Rule isolation** | Zone in map key | eBPF hash lookup |
| **Session isolation** | Zone in CT key | eBPF CT lookup |
| **Port binding** | Zone in intf_map | eBPF ingress processing |
| **No zone spoofing** | Zone set at eBPF ingress, immutable | eBPF execution model |

### Attack Resistance

**Attack 1: Packet Crafting**
- Attacker sends packet with spoofed source IP
- Zone still set from ingress port (can't be spoofed)
- Lookup uses ingress zone, not packet headers

**Attack 2: Port Spoofing**
- Attacker tries to send packet claiming to be from different port
- eBPF gets actual ingress ifindex from kernel context
- Zone assignment based on real ifindex, not packet data

**Attack 3: eBPF Map Manipulation**
- Only privileged processes can update eBPF maps
- loxilb runs as root, updates maps via dpebpf_linux.go
- API authentication required before map updates

---

## Debugging & Observability

### eBPF Tracing

```bash
# Trace zone assignments at ingress
bpftrace -e 'kprobe:dp_intf_processing { 
  printf("Port %d → Zone %d\n", 
    ((struct xfi *)arg1)->pm.port, 
    ((struct xfi *)arg1)->pm.zone); 
}'

# Trace NAT/LB lookups with zone
bpftrace -e 'kprobe:dp_do_lb_processing { 
  printf("Lookup: zone=%d svcIP=%d port=%d\n",
    ((struct xfi *)arg1)->pm.zone,
    ((struct xfi *)arg1)->l34m.daddr,
    ((struct xfi *)arg1)->l34m.dport);
}'
```

### Map Inspection

```bash
# List all NAT/LB rules with zones
bpftool map dump name nat_lb_map | grep zone

# Check port-to-zone assignments
bpftool map dump name intf_map | grep -A5 "zone"
```

---

**Next**: Read `04_IMPLEMENTATION.md` for step-by-step code implementation guide.
