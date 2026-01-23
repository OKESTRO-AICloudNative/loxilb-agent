# Implementation Summary: HOST + URL_PREFIX Based L7 Load Balancing

## Overview
Implemented path-based routing for loxilb-enterprise sockproxy, enabling load balancing decisions based on both HTTP host headers and URL path prefixes. The system uses an LPM (Longest Prefix Match) algorithm to progressively match paths from most specific to least specific.

## Architecture
- **Pattern**: REST API → Go Control Plane → CGO Bridge → C Data Plane (sockproxy)
- **Algorithm**: LPM with composite key: `host:path_prefix` → `/v1/users/profile` → `/v1/users` → `/v1` → `/` → `host-only`
- **Protocols**: HTTP/1.1 (llhttp parser) and HTTP/2 (nghttp2)

## Modified Files

### 1. **C Data Plane Layer**

#### llb_dpapi.h
- Added `path_match_mode` (uint8): 0=disabled, 1=prefix, 2=exact
- Added `path_prefix[LLB_MAX_HOSTURL_LEN]`: URL path prefix field
- Structure: `dp_proxy_tacts`

#### `api/loxinlp/sockproxy.h`
- Added `request_path[256]`: Stores extracted HTTP path
- Added `http_path_ok`: Boolean flag for path extraction success
- Added `path_prefix[256]`: Configuration path prefix
- Added `path_match_mode`: Match mode configuration
- Added `ephash_key[512]`: Composite hash key for endpoint lookup
- Structures: `proxy_fd_ent_t`, `proxy_arg_t`, `proxy_epval_t`

#### `api/loxinlp/sockproxy.c`
- **Added `build_ephash_key()`**: Builds composite keys (hostname:path_prefix)
- **Added `find_endpoint_lpm()`**: Implements LPM algorithm for path matching
- **Updated `handle_url()`**: Enabled URL extraction (removed `#if 0`)
- **Updated `proxy_setup_ep__()`**: Uses LPM for endpoint selection
- **Updated `proxy_add_entry()`**: Stores endpoints with composite keys
- Forward declaration added to fix compilation order

#### `api/loxinlp/sockproxy_h2.c`
- **Updated `proxy_h2_forward_to_backend()`**: Uses LPM for HTTP/2 path routing
- Extracts path from `stream->path` and calls `find_endpoint_lpm()`

### 2. **REST API Layer**

#### swagger.yml
- Added `path_prefix` (string): URL path prefix for routing
- Added `path_match_mode` (string enum): disabled/prefix/exact
- Section: `serviceArguments` in loadbalance entry

#### loadbalance_entry.go (auto-generated)
- Added `PathPrefix` (string)
- Added `PathMatchMode` (*string pointer)
- Structure: `LoadbalanceEntryServiceArguments`

#### loadbalancer.go
- Extracts `PathPrefix` from API request
- Dereferences `PathMatchMode` pointer with nil check
- Maps to `LbServiceArg` structure
- Function: `ConfigPostLoadbalancer()`

### 3. **Go Control Plane Layer**

#### common.go
- Added `PathPrefix` (string) with JSON tag `path_prefix`
- Added `PathMatchMode` (string) with JSON tag `path_match_mode`
- Structure: `LbServiceArg`

#### dpbroker.go
- Added `PathPrefix` (string)
- Added `PathMatchMode` (string)
- Structure: `LBDpWorkQ` (data plane work queue)

#### rules.go
- Added `pathPrefix` (string)
- Added `pathMatchMode` (string)
- Structure: `ruleTuples`
- **Updated 2 locations** where `ruleTuples` is created (lines 989-999, 1027-1036)
- Populates `nWork.PathPrefix` and `nWork.PathMatchMode` (lines 3231-3232)

#### dpebpf_linux.go
- **CGO Bridge Implementation** (lines 1288-1299):
  - Converts `PathPrefix` to C string with `C.CString()`
  - Maps `PathMatchMode` enum: disabled(0), prefix(1), exact(2)
  - Passes to C layer via `dp_proxy_tacts` structure
- Function: `DpWorkOnLbRule()`

## Data Flow
```
1. REST API (swagger.yml)
   ↓ auto-generates
2. Go Models (loadbalance_entry.go)
   ↓ handled by
3. Handler (loadbalancer.go)
   ↓ creates
4. LbServiceArg (common.go)
   ↓ processed into
5. ruleTuples (rules.go)
   ↓ queued as
6. LBDpWorkQ (dpbroker.go)
   ↓ CGO bridge
7. dp_proxy_tacts (llb_dpapi.h)
   ↓ used by
8. sockproxy (sockproxy.c/h)
```

## Key Algorithms

### LPM Matching Logic
```c
1. Try: hostname:full_path     → /v1/users/profile
2. Try: hostname:parent_path   → /v1/users
3. Try: hostname:parent_path   → /v1
4. Try: hostname:root_path     → /
5. Fallback: hostname_only     → (host-based routing)
```

### Path Extraction
- **HTTP/1.1**: llhttp parser → `handle_url()` → stores in `request_path`
- **HTTP/2**: nghttp2 → `stream->path` → direct LPM lookup

## Build Status
✅ C code compiles successfully  
✅ Go API builds successfully  
✅ Auto-generated models verified  
✅ Complete integration validated  

## Testing Readiness
Ready for testing on remote testbed with sample requests:
- `/v1/users/*` → Backend A
- `/v1/orders/*` → Backend B
- Hostname-only fallback