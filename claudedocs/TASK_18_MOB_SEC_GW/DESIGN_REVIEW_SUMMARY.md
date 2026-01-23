# IPsec Offload Design Review - Alignment with LoxiLB Patterns

**Review Date:** 2026-01-16  
**Reviewer:** AI Assistant (loxilb/eBPF/swagger expert)  
**Status:** ✅ Review Complete - All documents updated

---

## Executive Summary

Comprehensive review of IPsec offload design documents was performed to ensure alignment with loxilb's actual codebase patterns. **Multiple critical misalignments were identified and corrected** across API design, eBPF structures, Go code patterns, and naming conventions.

**Key Finding:** The initial design documents used generic REST API patterns and modern eBPF idioms, but loxilb has specific conventions that must be followed for consistency and maintainability.

---

## Documents Reviewed

1. ✅ **IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md** - Implementation roadmap
2. ✅ **IPSEC_OFFLOAD_API.md** - REST API specification
3. ✅ **IPSEC_OFFLOAD_ARCHITECTURE.md** - Technical architecture
4. ✅ **IPSEC_OFFLOAD_TESTING_PHASE1.md** - Phase 1 testing guide
5. 📋 **IPSEC_OFFLOAD_OVERVIEW.md** - No changes needed (high-level overview)
6. 📋 **IPSEC_OFFLOAD_PERFORMANCE.md** - No changes needed (benchmarks)

---

## Critical Issues Found and Fixed

### 1. API Path Convention Violations

**Issue:** Documents used generic REST paths like `/ipsec/config`, `/ipsec/sa`

**loxilb Convention:**
- Base path: `/netlox/v1` (not just `/`)
- Config endpoints: `/netlox/v1/config/<resource>`
- Status endpoints: `/netlox/v1/status/<resource>` (separate from config)
- List endpoints: Must use `/all` suffix (e.g., `/config/ipsec/tunnels/all`)

**Fixed Examples:**
```diff
- GET /ipsec/config
+ GET /netlox/v1/config/ipsec

- GET /ipsec/sa
+ GET /netlox/v1/config/ipsec/sa/all

- POST /ipsec/tunnel
+ POST /netlox/v1/config/ipsec/tunnels
```

**Impact:** High - Wrong paths would require complete API rewrite

---

### 2. Port Number Inconsistency

**Issue:** Documents used port `8080`

**loxilb Convention:**
- Default API port: `11111` (configurable via `--host` flag)
- Documented in swagger.yml: `host: "0.0.0.0:11111"`

**Fixed:**
```diff
- http://localhost:8080/ipsec/config
+ http://localhost:11111/netlox/v1/config/ipsec
```

**Impact:** Medium - Would cause confusion in examples

---

### 3. Error Response Pattern Mismatch

**Issue:** Handler code used `ErrorResponse` with `Payload`

**loxilb Convention:**
- Use `ResultResponse{Result: err.Error()}` for errors
- Use `ResultResponse{Result: "Success"}` for success
- Error responses return error string directly in Result field

**Fixed in handler code:**
```diff
  _, err := ApiHooks.NetIPsecTunnelAdd(&tunnel)
  if err != nil {
-     return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
+     tk.LogIt(tk.LogError, "[IPsec] Tunnel add[NOK]: %v\n", err)
+     return &ResultResponse{Result: err.Error()}
  }
```

**Impact:** High - Would cause handler compilation errors

---

### 4. Missing Trace-Level Logging

**Issue:** Handlers only logged at Info level

**loxilb Convention:**
- Always log API calls at `tk.LogTrace` level with method, IP, URL
- Log business logic at appropriate levels (Info, Error, Debug)
- Pattern from `firewall.go`:

```go
func ConfigPostFirewall(params operations.PostConfigFirewallParams, principal interface{}) middleware.Responder {
    tk.LogIt(tk.LogTrace, "api: Firewall %s API called by IP: %s. url : %s\n", 
        params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr, params.HTTPRequest.URL)
    // ... business logic
}
```

**Fixed:**
```diff
  func ConfigPostIPsecTunnel(params operations.PostConfigIpsecTunnelsParams, principal interface{}) middleware.Responder {
+     tk.LogIt(tk.LogTrace, "api: IPsec %s API called by IP: %s. url : %s\n", 
+         params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr, params.HTTPRequest.URL)
      tk.LogIt(tk.LogInfo, "[IPsec] Tunnel create: %s (%s <-> %s)\n", ...)
```

**Impact:** Medium - Missing audit trail for API calls

---

### 5. Interface Method Naming Convention

**Issue:** Used `NetIPsecTunnelDelete()`

**loxilb Convention:**
- All delete methods use `Del` suffix, not `Delete`
- Examples: `NetFwRuleDel()`, `NetLbRuleDel()`, `NetIPsecTunnelDel()`

**Fixed in NetHookInterface:**
```diff
  type NetHookInterface interface {
      // ...
-     NetIPsecTunnelDelete(name string) (int, error)
+     NetIPsecTunnelDel(name string) (int, error)
  }
```

**Impact:** High - Would break interface contract

---

### 6. Struct Receiver Naming

**Issue:** Used `LoxinetH` (capitalized) as receiver type

**loxilb Convention:**
- Internal struct is `loxiNetH` (lowercase first letter)
- Only exported types use PascalCase
- Receiver variable is always `mh`

**Fixed:**
```diff
- func (mh *LoxinetH) NetIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) (int, error) {
+ func (mh *loxiNetH) NetIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) (int, error) {
```

**Reference from loxinet.go:**
```go
type loxiNetH struct {
    dpEbpf *DpEbpfH
    dp     *DpH
    // ...
}
```

**Impact:** High - Would cause type mismatch compilation errors

---

### 7. eBPF Map Definition Pattern

**Issue:** Used modern BTF-based map definitions

**loxilb Convention:**
- Codebase uses **legacy `struct bpf_map_def`** pattern wrapped in `#ifdef HAVE_LEGACY_BPF_MAPS`
- Modern BTF syntax in `#else` block for future compatibility
- All maps in `llb_kern_cdefs.h` follow this pattern

**Fixed:**
```diff
- struct {
-     __uint(type, BPF_MAP_TYPE_HASH);
-     __type(key, struct ipsec_sa_key_st);
-     __type(value, struct ipsec_sa_val_st);
- } ipsec_sa_map SEC(".maps");

+ #ifdef HAVE_LEGACY_BPF_MAPS
+ struct bpf_map_def SEC("maps") ipsec_sa_map = {
+   .type = BPF_MAP_TYPE_HASH,
+   .key_size = sizeof(struct ipsec_sa_key_st),
+   .value_size = sizeof(struct ipsec_sa_val_st),
+   .max_entries = LLB_IPSEC_SA_MAP_ENTRIES
+ };
+ #else
+ struct {
+   __uint(type, BPF_MAP_TYPE_HASH);
+   __type(key, struct ipsec_sa_key_st);
+   __type(value, struct ipsec_sa_val_st);
+   __uint(max_entries, LLB_IPSEC_SA_MAP_ENTRIES);
+ } ipsec_sa_map SEC(".maps");
+ #endif
```

**Impact:** High - Would fail to compile with existing build system

---

### 8. Statistics Map Pattern

**Issue:** Used regular hash map for statistics

**loxilb Convention:**
- Use `BPF_MAP_TYPE_PERCPU_HASH` for statistics to avoid locking
- Pattern used by `ct_stats_map`, `nat_stats_map`, `tmac_stats_map`

**Fixed:**
```diff
  struct bpf_map_def SEC("maps") ipsec_stats_map = {
-   .type = BPF_MAP_TYPE_HASH,
+   .type = BPF_MAP_TYPE_PERCPU_HASH,
    .key_size = sizeof(struct ipsec_stats_key_st),
    .value_size = sizeof(struct ipsec_stats_val_st),
    .max_entries = LLB_IPSEC_SA_MAP_ENTRIES
  };
```

**Impact:** Medium - Would create locking contention at high packet rates

---

### 9. Authentication Requirements

**Issue:** No mention of authentication in API docs

**loxilb Convention:**
- Most endpoints require BearerAuth (JWT token)
- Only login/register endpoints have `security: []` override
- Documented in swagger.yml

**Added to API docs:**
```markdown
**Authentication:** Most endpoints require Bearer token authentication 
(BearerAuth) unless explicitly marked with `security: []`.
```

**Impact:** Medium - Security consideration missing

---

### 10. IPsecH Struct Embedding Pattern

**Issue:** Unclear how IPsecH relates to loxiNetH

**loxilb Convention:**
- Feature handlers are embedded as pointers in loxiNetH
- Examples: `dpEbpf *DpEbpfH`, `bgp *GoBgpH`, `has *CIStateH`

**Clarified in code:**
```go
// IPsecH - IPsec handler (will be embedded in loxiNetH struct)
type IPsecH struct {
    mtx      sync.RWMutex
    tunnels  map[string]*IPsecTunnel
    // ...
}

// Note: This will be added to loxiNetH struct in loxinet.go:
// type loxiNetH struct {
//     ...
//     ipsec    *IPsecH
//     ...
// }
```

**Impact:** Medium - Helps developers understand integration point

---

## Pattern Reference Guide

For future development, follow these loxilb patterns:

### API Endpoint Patterns
```
GET    /netlox/v1/config/<resource>/all          - List all
GET    /netlox/v1/config/<resource>/<id>         - Get one
POST   /netlox/v1/config/<resource>              - Create
DELETE /netlox/v1/config/<resource>/<id>         - Delete
PUT    /netlox/v1/config/<resource>/<id>         - Update (rare)

GET    /netlox/v1/status/<resource>              - Status/metrics
```

### Handler Function Pattern
```go
func ConfigPostResource(params operations.PostConfigResourceParams, principal interface{}) middleware.Responder {
    // 1. Trace log for audit
    tk.LogIt(tk.LogTrace, "api: Resource %s API called by IP: %s. url : %s\n", 
        params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr, params.HTTPRequest.URL)
    
    // 2. Build common.ResourceMod struct
    mod := cmn.ResourceMod{
        Field1: params.Attr.Field1,
        Field2: params.Attr.Field2,
    }
    
    // 3. Call NetHookInterface method
    _, err := ApiHooks.NetResourceAdd(&mod)
    if err != nil {
        tk.LogIt(tk.LogError, "[Resource] Add[NOK]: %v\n", err)
        return &ResultResponse{Result: err.Error()}
    }
    
    tk.LogIt(tk.LogInfo, "[Resource] Added successfully\n")
    return &ResultResponse{Result: "Success"}
}
```

### NetHookInterface Method Pattern
```go
type NetHookInterface interface {
    // Add methods - return (int, error)
    NetResourceAdd(mod *ResourceMod) (int, error)
    
    // Del methods - use Del not Delete
    NetResourceDel(id string) (int, error)
    
    // Get methods - return struct/slice and error
    NetResourceGet(id string) (*Resource, error)
    NetResourceGetAll() ([]*Resource, error)
}
```

### loxiNetH Implementation Pattern
```go
// In pkg/loxinet/resource.go
func (mh *loxiNetH) NetResourceAdd(mod *cmn.ResourceMod) (int, error) {
    mh.resource.mtx.Lock()
    defer mh.resource.mtx.Unlock()
    
    // Validation
    if err := validateResource(mod); err != nil {
        tk.LogIt(tk.LogError, "[Resource] Validation failed: %v\n", err)
        return ResourceErrInvalidArgs, err
    }
    
    // Business logic
    // ...
    
    tk.LogIt(tk.LogInfo, "[Resource] Added: %s\n", mod.Name)
    return 0, nil
}
```

### eBPF Map Definition Pattern
```c
// In loxilb-ebpf/kernel/llb_kern_cdefs.h

#ifdef HAVE_LEGACY_BPF_MAPS

struct bpf_map_def SEC("maps") resource_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct resource_key),
  .value_size = sizeof(struct resource_val),
  .max_entries = LLB_RESOURCE_MAP_ENTRIES
};

// Use PERCPU for statistics
struct bpf_map_def SEC("maps") resource_stats_map = {
  .type = BPF_MAP_TYPE_PERCPU_HASH,
  .key_size = sizeof(__u32),
  .value_size = sizeof(struct dp_pb_stats),
  .max_entries = LLB_RESOURCE_MAP_ENTRIES
};

#else

struct {
  __uint(type, BPF_MAP_TYPE_HASH);
  __type(key, struct resource_key);
  __type(value, struct resource_val);
  __uint(max_entries, LLB_RESOURCE_MAP_ENTRIES);
} resource_map SEC(".maps");

#endif
```

---

## Testing Alignment

Updated test documents to use:
- Correct base path `/netlox/v1`
- Correct port `11111`
- `/all` suffix for list endpoints
- Proper curl examples with authentication headers

---

## Files Modified

1. **IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md**
   - Fixed handler error response pattern
   - Added trace-level logging
   - Fixed NetIPsecTunnelDel naming
   - Fixed loxiNetH receiver naming
   - Updated eBPF map definitions

2. **IPSEC_OFFLOAD_API.md**
   - Fixed base URL and port (11111)
   - Updated all endpoint paths to use /netlox/v1
   - Added /all suffix to list endpoints
   - Added authentication note
   - Fixed status endpoint path pattern

3. **IPSEC_OFFLOAD_ARCHITECTURE.md**
   - Updated eBPF map definitions to use legacy pattern
   - Added PERCPU annotation for stats maps
   - Fixed struct naming conventions

4. **IPSEC_OFFLOAD_TESTING_PHASE1.md**
   - Fixed API endpoint paths
   - Updated curl examples with correct ports
   - Added /all suffix to list operations

---

## Validation Checklist

Before implementation, verify:

- [ ] All API paths start with `/netlox/v1`
- [ ] Port 11111 used in all examples
- [ ] List endpoints use `/all` suffix
- [ ] Delete methods named `*Del()` not `*Delete()`
- [ ] Struct receiver is `loxiNetH` not `LoxiNetH`
- [ ] Handler errors return `ResultResponse{Result: err.Error()}`
- [ ] Trace logging added for all API calls
- [ ] eBPF maps use `#ifdef HAVE_LEGACY_BPF_MAPS` pattern
- [ ] Statistics maps use `BPF_MAP_TYPE_PERCPU_HASH`
- [ ] Authentication requirements documented

---

## Next Steps

1. ✅ **Design Review Complete** - All documents aligned
2. 🔜 **Swagger.yml Update** - Add IPsec endpoint definitions
3. 🔜 **Implementation Phase 1** - Begin strongSwan integration
4. 🔜 **CICD Test Cases** - Create test scenarios in cicd/ipsec-offload/

---

## References

**loxilb Code Patterns:**
- API: `api/swagger.yml`, `api/restapi/handler/firewall.go`
- Interface: `common/common.go` (NetHookInterface)
- Implementation: `pkg/loxinet/loxinet.go`, `pkg/loxinet/rules.go`
- eBPF: `loxilb-ebpf/kernel/llb_kern_cdefs.h`
- Data plane: `pkg/loxinet/dpebpf_linux.go`

**Related Documents:**
- [AGENTS.md](../../AGENTS.md) - loxilb coding guidelines
- [CONTRIBUTING.md](../../CONTRIBUTING.md) - Contribution guidelines

---

**Review Status:** ✅ APPROVED for implementation

**Reviewed by:** AI Assistant (loxilb expert system)  
**Date:** 2026-01-16  
**Next Review:** After Phase 1 implementation completion
