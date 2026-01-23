# 05: Code Reference - Key Locations & Line Numbers

## Quick Reference

This document provides exact file paths and line numbers for key code in loxilb's zone infrastructure.

---

## Existing Code (NO CHANGES)

### Zone Management

**File**: `pkg/loxinet/zones.go`

| Line | Code | Description |
|------|------|-------------|
| 43 | `type Zone struct` | Zone structure definition |
| 48 | `ZoneNum int` | Zone number (1-256) |
| 51 | `Rules *RuleH` | Zone-scoped LB/FW rules |
| 63 | `type ZoneH struct` | Zone handler |
| 65 | `ZoneMap map[string]*Zone` | zone_name → Zone |
| 67 | `ZonePorts map[string]*Zone` | port_name → Zone |
| 83 | `func (z *ZoneH) ZoneAdd(name string)` | Create zone |
| 112 | `func (z *ZoneH) Zonefind(name string)` | Find zone |
| 130 | `func (z *ZoneH) ZoneDelete(name string)` | Delete zone |
| 189 | `func (z *ZoneH) ZonePortAdd(name, zns string)` | Assign port to zone |
| 207 | `func (z *ZoneH) ZonePortDelete(name string)` | Remove port from zone |

### Rule Management

**File**: `pkg/loxinet/rules.go`

| Line | Code | Description |
|------|------|-------------|
| 287 | `type ruleEnt struct` | Rule entry structure |
| 289 | `zone *Zone` | Rule's zone reference |
| 364 | `type RuleH struct` | Rule handler (per zone) |
| 366 | `zone *Zone` | RuleH bound to zone |
| 382 | `func RulesInit(zone *Zone)` | Initialize RuleH for zone |
| 383 | `nRh.zone = zone` | Bind RuleH to zone |
| 1571 | `func (R *RuleH) AddLbRule(...)` | Create LB rule |
| 1937 | `r.zone = R.zone` | Rule inherits zone |
| 3190 | `func (r *ruleEnt) DP(work DpWorkT)` | Trigger eBPF sync |
| 3200 | `nWork.ZoneNum = r.zone.ZoneNum` | Extract zone for eBPF |

### eBPF Synchronization

**File**: `pkg/loxinet/dpebpf_linux.go`

| Line | Code | Description |
|------|------|-------------|
| 620-650 | `func DpIntfPropAdd(w *PortPropWorkQ)` | Port zone assignment |
| 632 | `setIfi.zone = C.ushort(w.SetZoneNum)` | Zone to eBPF |
| 1050-1080 | `func DpEbpfNatLbRuleAdd(w *LBDpWorkQ)` | LB rule to eBPF |
| 1059 | `key.zone = C.ushort(w.ZoneNum)` | Zone in NAT/LB key |
| 2260-2290 | `func DpFwRuleAddOp(w *FwDpWorkQ)` | Firewall rule to eBPF |
| 2267 | `fwe.k.zone.val = C.ushort(w.ZoneNum)` | Zone in FW key |
| 2268 | `fwe.k.zone.valid = C.ushort(0xffff)` | Exact zone match |

### eBPF Dataplane

**File**: `loxilb-ebpf/kernel/llb_kern_devif.c`

| Line | Code | Description |
|------|------|-------------|
| 55 | `xf->pm.zone = l2a->set_ifi.zone;` | Packet zone tagging |

**File**: `loxilb-ebpf/kernel/llb_kern_natlbfwd.c`

| Line | Code | Description |
|------|------|-------------|
| 289 | `key.zone = xf->pm.zone;` | NAT/LB zone lookup |

**File**: `loxilb-ebpf/kernel/llb_kern_fw.c`

| Line | Code | Description |
|------|------|-------------|
| 44 | `PDI_VAL_INIT(&key.zone, xf->pm.zone);` | Firewall zone match |

**File**: `loxilb-ebpf/kernel/llb_kern_ct.c`

| Line | Code | Description |
|------|------|-------------|
| 41 | `(k)->zone = xf->pm.zone;` | Conntrack zone key |

**File**: `loxilb-ebpf/common/common_pdi.h`

| Line | Code | Description |
|------|------|-------------|
| 10-13 | `typedef struct pdi_tup16_` | PDI 16-bit tuple (zone) |
| 15-17 | `#define PDI_MATCH(v1, v2)` | Zone matching macro |

---

## New Code (TO BE CREATED)

### Tenant Manager

**File**: `pkg/loxinet/tenant.go` (NEW - ~400 lines)

| Function | Lines | Description |
|----------|-------|-------------|
| `type TenantManager struct` | 15-20 | Tenant manager structure |
| `type Tenant struct` | 23-29 | Tenant metadata |
| `type TenantConfig struct` | 32-38 | Tenant configuration |
| `TenantManagerInit()` | 41-46 | Initialize manager |
| `TenantAdd()` | 49-95 | Create tenant + zone |
| `TenantDelete()` | 98-125 | Delete tenant + zone |
| `GetTenantZone()` | 128-137 | Get zone for tenant |
| `GetTenant()` | 140-149 | Get tenant metadata |
| `ValidateVIPOwnership()` | 152-172 | Check VIP allowed |
| `TenantPortAdd()` | 175-200 | Assign port to tenant |
| `TenantPortDelete()` | 203-218 | Remove port from tenant |
| `ListTenants()` | 221-231 | List all tenants |
| `validateTenantConfig()` | 234-265 | Validate config |
| `hasActiveResources()` | 268-280 | Check active rules |

### Main Handler Update

**File**: `pkg/loxinet/loxinet.go` (MODIFY - ~10 lines)

| Line | Change | Description |
|------|--------|-------------|
| ~70 | Add `tm *TenantManager` | Add to loxiNetH struct |
| ~325 | Add `mh.tm = TenantManagerInit(mh.zn)` | Initialize TenantManager |

### API Handler Updates

**File**: `api/restapi/handler/loadbalancer.go` (MODIFY - ~50 lines)

| Function | Changes | Description |
|----------|---------|-------------|
| `ConfigPostLoadBalancer` | +20 lines | Extract tenant, validate VIP, call zone.Rules |
| `ConfigGetLoadBalancer` | +10 lines | Filter by tenant zone |
| `ConfigDeleteLoadBalancer` | +10 lines | Delete from tenant zone |
| `getTenantIDFromJWT` | NEW | Helper to extract tenant |

**File**: `api/restapi/handler/firewall.go` (MODIFY - ~40 lines)

| Function | Changes | Description |
|----------|---------|-------------|
| `ConfigPostFirewall` | +15 lines | Tenant-scoped FW rules |
| `ConfigGetFirewall` | +10 lines | Filter by tenant zone |
| `ConfigDeleteFirewall` | +10 lines | Delete from tenant zone |

### Tenant API

**File**: `api/restapi/handler/tenant.go` (NEW - ~200 lines)

| Function | Lines | Description |
|----------|-------|-------------|
| `ConfigPostTenant` | 10-45 | Create tenant (admin) |
| `ConfigDeleteTenant` | 48-70 | Delete tenant (admin) |
| `ConfigGetTenants` | 73-100 | List tenants (admin) |
| `ConfigPostTenantPort` | 103-125 | Assign port to tenant |
| `ConfigDeleteTenantPort` | 128-145 | Remove port from tenant |
| `isAdmin` | 148-157 | Check admin role |

---

## Code Flow Tracing

### Tenant Creation Flow

```
API: POST /config/tenant
  ↓
handler/tenant.go:ConfigPostTenant() [NEW]
  ↓
pkg/loxinet/tenant.go:TenantAdd() [NEW]
  ↓
pkg/loxinet/zones.go:ZoneAdd() [EXISTING - line 83]
  ↓
pkg/loxinet/zones.go:Zonefind() [EXISTING - line 112]
  ↓
Store in TenantManager.tenantMap [NEW]
```

### Port Assignment Flow

```
API: POST /config/tenant/{id}/port
  ↓
handler/tenant.go:ConfigPostTenantPort() [NEW]
  ↓
pkg/loxinet/tenant.go:TenantPortAdd() [NEW]
  ↓
pkg/loxinet/zones.go:ZonePortAdd() [EXISTING - line 189]
  ↓
pkg/loxinet/dpebpf_linux.go:DpIntfPropAdd() [EXISTING - line 620]
  ↓
setIfi.zone = C.ushort(w.SetZoneNum) [EXISTING - line 632]
  ↓
eBPF intf_map updated
```

### LB Rule Creation Flow

```
API: POST /config/loadbalancer (JWT with tenant_id)
  ↓
handler/loadbalancer.go:ConfigPostLoadBalancer() [MODIFIED]
  getTenantIDFromJWT() [NEW helper]
  ↓
pkg/loxinet/tenant.go:GetTenantZone() [NEW]
  ↓
pkg/loxinet/tenant.go:ValidateVIPOwnership() [NEW]
  ↓
pkg/loxinet/rules.go:AddLbRule() [EXISTING - line 1571]
  r.zone = R.zone [EXISTING - line 1937]
  ↓
pkg/loxinet/rules.go:DP(DpCreate) [EXISTING - line 3190]
  nWork.ZoneNum = r.zone.ZoneNum [EXISTING - line 3200]
  ↓
pkg/loxinet/dpebpf_linux.go:DpEbpfNatLbRuleAdd() [EXISTING - line 1050]
  key.zone = C.ushort(w.ZoneNum) [EXISTING - line 1059]
  ↓
eBPF nat_lb_map updated
```

### Packet Processing Flow

```
Packet arrives on port eth1
  ↓
loxilb-ebpf/kernel/llb_kern_devif.c:__dp_intf_processing()
  xf->pm.zone = l2a->set_ifi.zone [line 55]
  ↓
loxilb-ebpf/kernel/llb_kern_natlbfwd.c:__dp_do_lb_processing()
  key.zone = xf->pm.zone [line 289]
  nat = bpf_map_lookup_elem(&nat_lb_map, &key)
  ↓
Match succeeds if zone matches, otherwise dropped
```

---

## Verification Commands

### Check Zone Assignments

```bash
# List all zones
curl -X GET http://localhost:11111/netlox/v1/config/zones

# Check port-to-zone mapping
bpftool map dump name intf_map | grep -A3 "zone"
```

### Check Tenant Mappings

```go
// In Go debugger or test code
mh.tm.ListTenants()  // Returns all tenants
mh.tm.GetTenantZone("acme-corp")  // Get zone for tenant
```

### Trace Zone in eBPF

```bash
# Trace ingress zone tagging
bpftrace -e 'kprobe:dp_intf_processing { 
  printf("Port %d → Zone %d\n", arg1, arg2); 
}'

# Trace NAT/LB lookups
bpftrace -e 'kprobe:dp_do_lb_processing { 
  printf("Zone %d, VIP %d\n", arg1, arg2); 
}'
```

---

## Common Code Patterns

### Pattern 1: Get Tenant Zone

```go
zone, err := mh.tm.GetTenantZone(tenantID)
if err != nil {
    return fmt.Errorf("tenant not found: %v", err)
}
// Use zone.Rules, zone.ZoneNum, etc.
```

### Pattern 2: Validate VIP

```go
if err := mh.tm.ValidateVIPOwnership(tenantID, vip); err != nil {
    return fmt.Errorf("VIP not allowed: %v", err)
}
```

### Pattern 3: Zone-Scoped Rule Creation

```go
// WRONG (global):
ret, err := mh.zr.Rules.AddLbRule(...)  // Uses root zone

// CORRECT (tenant-scoped):
zone, _ := mh.tm.GetTenantZone(tenantID)
ret, err := zone.Rules.AddLbRule(...)  // Uses tenant zone
```

---

**Next**: Read `06_TESTING.md` for comprehensive test strategy and test cases.
