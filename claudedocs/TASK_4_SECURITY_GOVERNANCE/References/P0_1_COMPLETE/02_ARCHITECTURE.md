# 02: Architecture - Multi-Tenant Zone Isolation

## System Architecture Overview

This document provides detailed architecture diagrams and explanations of how multi-tenant zone isolation works in loxilb.

---

## Three-Layer Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│ Layer 1: Go Userspace Zone Management (EXISTING)                    │
│ File: pkg/loxinet/zones.go                                          │
├─────────────────────────────────────────────────────────────────────┤
│ • ZoneH (Zone Handler): Manages up to 256 zones                     │
│ • Each Zone contains isolated:                                      │
│   - Ports/VLANs (network interfaces)                                │
│   - Rules (LB/Firewall rules via RuleH)                             │
│   - Routes (L3 routing tables via RtH)                              │
│   - Neighbors (ARP/ND via NeighH)                                   │
│   - Sessions (connection tracking via SessH)                        │
│ • Zone assigned to ruleEnt: r.zone = R.zone (rules.go:1937)        │
└─────────────────────────────────────────────────────────────────────┘
                             │
                             │ eBPF Map Updates
                             ▼
┌─────────────────────────────────────────────────────────────────────┐
│ Layer 2: Go→eBPF Synchronization (EXISTING)                        │
│ File: pkg/loxinet/dpebpf_linux.go                                   │
├─────────────────────────────────────────────────────────────────────┤
│ DpIntfPropAdd(w *PortPropWorkQ):                                   │
│   → setIfi.zone = C.ushort(w.SetZoneNum)  // Line 632              │
│   → llb_add_map_elem(LL_DP_INTF_MAP, &key, &data)                 │
│   → eBPF ingress ports get zone assignment                         │
│                                                                      │
│ DpEbpfNatLbRuleAdd(w *LBDpWorkQ):                                  │
│   → key.zone = C.ushort(w.ZoneNum)        // Line 1059             │
│   → llb_add_map_elem(LL_DP_CT_MAP, &key, &data)                   │
│   → LB rules stored with zone key field                            │
│                                                                      │
│ DpFwRuleAddOp(w *FwDpWorkQ):                                       │
│   → fwe.k.zone.val = C.ushort(w.ZoneNum)  // Line 2267            │
│   → fwe.k.zone.valid = C.ushort(0xffff)   // Exact match          │
│   → llb_add_map_elem(LL_DP_FW_MAP, &fwe.k, &fwe.fwa)              │
│   → Firewall rules with zone matching                              │
└─────────────────────────────────────────────────────────────────────┘
                             │
                             │ bpf_map_update_elem()
                             ▼
┌─────────────────────────────────────────────────────────────────────┐
│ Layer 3: eBPF Dataplane Zone Enforcement (EXISTING)                │
│ Files: loxilb-ebpf/kernel/*.c                                       │
├─────────────────────────────────────────────────────────────────────┤
│ llb_kern_devif.c:55 - Ingress Zone Assignment:                     │
│   xf->pm.zone = l2a->set_ifi.zone;                                 │
│   → Every packet tagged with zone from ingress port                │
│                                                                      │
│ llb_kern_fw.c:44 - Firewall Zone Matching:                         │
│   PDI_VAL_INIT(&key.zone, xf->pm.zone);                            │
│   fw_rule = bpf_map_lookup_elem(&fw_map, &key);                    │
│   → Only matches firewall rules with same zone                     │
│                                                                      │
│ llb_kern_ct.c:41 - Conntrack Zone Scoping:                         │
│   (k)->zone = xf->pm.zone;                                         │
│   ct_entry = bpf_map_lookup_elem(&ct_map, k);                      │
│   → Connection tracking per zone (isolated sessions)               │
│                                                                      │
│ llb_kern_natlbfwd.c:289 - NAT/LB Zone Lookup:                      │
│   key.zone = xf->pm.zone;                                          │
│   lb_rule = bpf_map_lookup_elem(&nat_lb_map, &key);                │
│   → Load balancer rules matched only within packet's zone          │
└─────────────────────────────────────────────────────────────────────┘
```

---

## Component Diagram

```
┌──────────────────────────────────────────────────────────────┐
│                  Multi-Tenant Architecture                    │
└──────────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────────┐
│ Control Plane (NEW: TenantManager)                           │
├──────────────────────────────────────────────────────────────┤
│  TenantManager (pkg/loxinet/tenant.go)                       │
│  ├─ TenantAdd(tenantID) → Zone                               │
│  ├─ TenantDelete(tenantID) → error                           │
│  ├─ GetTenantZone(tenantID) → *Zone                          │
│  ├─ TenantPortAdd(tenantID, port) → error                    │
│  └─ ListTenants() → []Tenant                                 │
│                                                               │
│  Storage: map[string]*Zone (tenantID → zone reference)       │
└──────────────────────────────────────────────────────────────┘
                          ↓
┌──────────────────────────────────────────────────────────────┐
│ Zone Management (EXISTING: ZoneH)                            │
├──────────────────────────────────────────────────────────────┤
│  ZoneH (pkg/loxinet/zones.go)                                │
│  ├─ ZoneAdd(name) → (int, error)                             │
│  ├─ Zonefind(name) → (*Zone, int)                            │
│  ├─ ZonePortAdd(port, zoneName) → (int, error)               │
│  ├─ ZoneDelete(name) → (int, error)                          │
│  └─ ZoneTicker() → periodic maintenance                      │
│                                                               │
│  Zone struct:                                                 │
│  ├─ ZoneNum int (1-256)                                      │
│  ├─ Ports *PortsH                                            │
│  ├─ Rules *RuleH (LB/FW rules)                               │
│  ├─ Rt *RtH (routing table)                                  │
│  ├─ L3 *L3H (L3 interfaces)                                  │
│  └─ Sess *SessH (sessions)                                   │
└──────────────────────────────────────────────────────────────┘
                          ↓
┌──────────────────────────────────────────────────────────────┐
│ Rule Management (EXISTING: RuleH per Zone)                   │
├──────────────────────────────────────────────────────────────┤
│  RuleH (pkg/loxinet/rules.go)                                │
│  ├─ zone *Zone (bound to specific zone)                      │
│  ├─ AddLbRule(...) → (int, error)                            │
│  ├─ DeleteLbRule(...) → (int, error)                         │
│  ├─ AddFwRule(...) → (int, error)                            │
│  └─ tables [RtMax]ruleTable                                  │
│                                                               │
│  ruleEnt struct:                                              │
│  ├─ zone *Zone (inherited from RuleH.zone)                   │
│  ├─ ruleNum uint64                                           │
│  └─ DP(work) → triggers eBPF sync                            │
└──────────────────────────────────────────────────────────────┘
                          ↓
┌──────────────────────────────────────────────────────────────┐
│ eBPF Synchronization (EXISTING: dpebpf_linux.go)             │
├──────────────────────────────────────────────────────────────┤
│  DpEbpfNatLbRuleAdd(w *LBDpWorkQ)                            │
│  ├─ key.zone = C.ushort(w.ZoneNum)                           │
│  ├─ key.daddr = w.ServiceIP                                  │
│  ├─ key.dport = w.L4Port                                     │
│  └─ llb_add_map_elem(LL_DP_CT_MAP, &key, &data)             │
│                                                               │
│  DpIntfPropAdd(w *PortPropWorkQ)                             │
│  ├─ setIfi.zone = C.ushort(w.SetZoneNum)                     │
│  └─ llb_add_map_elem(LL_DP_INTF_MAP, &key, &data)           │
└──────────────────────────────────────────────────────────────┘
                          ↓
┌──────────────────────────────────────────────────────────────┐
│ eBPF Dataplane (EXISTING: loxilb-ebpf/kernel/*.c)           │
├──────────────────────────────────────────────────────────────┤
│  llb_kern_devif.c: xf->pm.zone = l2a->set_ifi.zone          │
│  llb_kern_natlbfwd.c: key.zone = xf->pm.zone                │
│  llb_kern_fw.c: PDI_MATCH(&key.zone, xf->pm.zone)           │
│  llb_kern_ct.c: ct_key.zone = xf->pm.zone                   │
└──────────────────────────────────────────────────────────────┘
```

---

## Data Flow: Tenant Creation to Packet Processing

### Flow 1: Tenant Provisioning

```
┌─────────────────────────────────────────────────────────────┐
│ Step 1: Admin Creates Tenant                                │
└─────────────────────────────────────────────────────────────┘
POST /config/tenant
{
  "tenant_id": "acme-corp",
  "allowed_vips": ["192.168.100.0/24"],
  "rate_limit": 10000
}
  ↓
TenantManager.TenantAdd("acme-corp")
  ↓
zoneName = "tenant-acme-corp"
mh.zn.ZoneAdd(zoneName)  // zones.go:83
  ↓
Zone created: {
  Name: "tenant-acme-corp",
  ZoneNum: 5,  // Auto-allocated from ZoneMark counter
  Ports: PortInit(),
  Rules: RulesInit(zone),  // RuleH bound to this zone
  ...
}
  ↓
tm.tenantMap["acme-corp"] = zone
```

### Flow 2: Port Assignment to Tenant

```
┌─────────────────────────────────────────────────────────────┐
│ Step 2: Assign Ingress Port to Tenant                       │
└─────────────────────────────────────────────────────────────┘
POST /config/tenant/acme-corp/port
{
  "port": "eth1"
}
  ↓
TenantManager.TenantPortAdd("acme-corp", "eth1")
  ↓
zone = tm.GetTenantZone("acme-corp")  // zone.ZoneNum = 5
  ↓
mh.zn.ZonePortAdd("eth1", "tenant-acme-corp")  // zones.go:189
  ↓
DpIntfPropAdd({
  port: "eth1",
  SetZoneNum: 5  // From zone.ZoneNum
})
  ↓
setIfi.zone = C.ushort(5)  // dpebpf_linux.go:632
  ↓
llb_add_map_elem(LL_DP_INTF_MAP, &key, &data)
  ↓
eBPF intf_map: {ifindex=eth1, vlan=0} → {zone=5, ...}
```

### Flow 3: LB Rule Creation (Tenant-Scoped)

```
┌─────────────────────────────────────────────────────────────┐
│ Step 3: Tenant Creates LB Rule                              │
└─────────────────────────────────────────────────────────────┘
POST /config/loadbalancer
Authorization: Bearer <JWT with tenant_id="acme-corp">
{
  "service": "192.168.100.10:8000",
  "endpoints": [{"ip": "10.0.1.1", "port": 8080}]
}
  ↓
API Handler extracts tenant_id from JWT
tenantID = "acme-corp"
  ↓
zone = mh.tm.GetTenantZone("acme-corp")  // zone.ZoneNum = 5
  ↓
zone.Rules.AddLbRule(...)  // rules.go:1571
  ↓
r = new(ruleEnt)
r.zone = R.zone  // rules.go:1937, r.zone.ZoneNum = 5
r.tuples = {svcIP: "192.168.100.10", port: 8000, ...}
  ↓
r.DP(DpCreate)  // rules.go:3190
  ↓
nWork.ZoneNum = r.zone.ZoneNum  // rules.go:3200, ZoneNum = 5
nWork.ServiceIP = "192.168.100.10"
nWork.L4Port = 8000
  ↓
DpEbpfNatLbRuleAdd(nWork)  // dpebpf_linux.go:1050
  ↓
key.zone = C.ushort(5)  // dpebpf_linux.go:1059
key.daddr = "192.168.100.10"
key.dport = 8000
  ↓
llb_add_map_elem(LL_DP_CT_MAP, &key, &dat)
  ↓
eBPF nat_lb_map: {zone=5, svcIP=192.168.100.10, port=8000} → action
```

### Flow 4: Packet Processing (Runtime)

```
┌─────────────────────────────────────────────────────────────┐
│ Step 4: Client Sends Packet (Tenant A Traffic)              │
└─────────────────────────────────────────────────────────────┘
Client → 192.168.100.10:8000 on port eth1
  ↓
eBPF Ingress (llb_kern_devif.c:55):
key = {ifindex=eth1, vlan=0}
l2a = bpf_map_lookup_elem(&intf_map, &key)
xf->pm.zone = l2a->set_ifi.zone  // xf->pm.zone = 5
  ↓
NAT/LB Lookup (llb_kern_natlbfwd.c:289):
key.zone = xf->pm.zone  // key.zone = 5
key.daddr = "192.168.100.10"
key.dport = 8000
nat = bpf_map_lookup_elem(&nat_lb_map, &key)
  ↓
MATCH FOUND (zone=5 matches rule zone=5)
  ↓
Apply NAT action → Forward to backend 10.0.1.1:8080
```

### Flow 5: Cross-Tenant Isolation (Security)

```
┌─────────────────────────────────────────────────────────────┐
│ Step 5: Tenant B Tries to Access Tenant A's VIP             │
└─────────────────────────────────────────────────────────────┘
Client → 192.168.100.10:8000 on port eth2 (Tenant B's port)
  ↓
eBPF Ingress:
key = {ifindex=eth2, vlan=0}
l2a = bpf_map_lookup_elem(&intf_map, &key)
xf->pm.zone = l2a->set_ifi.zone  // xf->pm.zone = 7 (Tenant B)
  ↓
NAT/LB Lookup:
key.zone = xf->pm.zone  // key.zone = 7
key.daddr = "192.168.100.10"
key.dport = 8000
nat = bpf_map_lookup_elem(&nat_lb_map, &key)
  ↓
NO MATCH (key.zone=7 != rule.zone=5)
  ↓
Packet dropped / default action → Cross-tenant access BLOCKED
```

---

## Sequence Diagrams

### Tenant Creation Sequence

```
Admin    API       TenantMgr    ZoneH       eBPF
  |       |           |           |           |
  |--POST /tenant--->|           |           |
  |       |           |           |           |
  |       |---TenantAdd()------->|           |
  |       |           |           |           |
  |       |           |--ZoneAdd()---------->|
  |       |           |           |           |
  |       |           |<--Zone{ZoneNum:5}----|
  |       |           |           |           |
  |       |<--Tenant{zone:5}-----|           |
  |       |           |           |           |
  |<--200 OK----------|           |           |
```

### LB Rule Creation with Zone Isolation

```
Client   API       TenantMgr    Zone.Rules   dpebpf    eBPF
  |       |           |             |          |        |
  |--POST /lb------->|             |          |        |
  |  JWT: tenant=A   |             |          |        |
  |       |           |             |          |        |
  |       |--GetTenantZone("A")--->|          |        |
  |       |<--Zone{ZoneNum:5}------|          |        |
  |       |           |             |          |        |
  |       |--zone.Rules.AddLbRule()---------->|        |
  |       |           |             |          |        |
  |       |           |      r.zone = Zone{5} |        |
  |       |           |      r.DP(DpCreate)   |        |
  |       |           |             |          |        |
  |       |           |             |--ZoneNum=5------->|
  |       |           |             |          |        |
  |       |           |             |    key.zone = 5   |
  |       |           |             |    llb_add_map    |
  |       |           |             |          |------->|
  |       |           |             |          |        |
  |<--200 OK-----------------------------------|        |
```

---

**Next**: Read `03_EBPF_INTEGRATION.md` for detailed eBPF zone enforcement mechanics.
