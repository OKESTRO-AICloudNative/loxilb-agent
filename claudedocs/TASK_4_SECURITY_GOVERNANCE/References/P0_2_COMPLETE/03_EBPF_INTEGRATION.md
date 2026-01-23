# 03: eBPF Integration Analysis - Token Counting & Rate Limiting

## Executive Summary

**TL;DR**: Phase 0-2 (Token Counting & Rate Limiting) is implemented **entirely in Go userspace**. No eBPF changes are required or recommended.

---

## Why NOT eBPF for Token Counting?

### Technical Constraints

| Requirement | eBPF Capability | Verdict |
|-------------|-----------------|---------|
| **Tokenization** | Cannot run BPE/SentencePiece algorithms (too complex) | ❌ IMPOSSIBLE |
| **String Processing** | Limited loops (max 1M instructions), no dynamic memory | ❌ TOO SLOW |
| **Map Lookups** | Can load tokenizer vocabulary (~50K entries) | ⚠️ POSSIBLE BUT SLOW |
| **Packet Modification** | Can inject headers, modify payloads | ✅ POSSIBLE |
| **HTTP Parsing** | Can parse HTTP/1.1, HTTP/2 (complex) | ⚠️ FRAGILE |

### Performance Analysis

**Userspace Token Counting (Current P0-2 Design)**:
- Algorithm: tiktoken (BPE) - optimized Rust bindings
- Latency: **0.5ms - 1ms** P99 for 100-word prompts
- Throughput: >10K prompts/sec per CPU core

**Hypothetical eBPF Token Counting**:
- Algorithm: Would need custom simplified tokenizer
- Latency: **10ms - 50ms** P99 (many map lookups)
- Throughput: ~200 prompts/sec per CPU core
- **50× SLOWER than userspace**

**Conclusion**: eBPF adds latency, not reduces it.

---

## What eBPF COULD Do (Future Optimization)

While token **counting** must stay in userspace, eBPF could assist with **rate limit enforcement**:

### Option 1: eBPF Rate Limit Enforcement (Future P2 Enhancement)

```c
// loxilb-ebpf/kernel/llb_kern_ratelimit.c (FUTURE - NOT P0-2)

struct ratelimit_key {
    __u32 tenant_id;   // Hashed tenant ID
    __u64 window_ts;   // Unix timestamp truncated to minute
};

struct ratelimit_value {
    __u64 tokens_used;
    __u64 tokens_limit;
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, struct ratelimit_key);
    __type(value, struct ratelimit_value);
    __uint(max_entries, 10000);  // 10K tenants × windows
} ratelimit_map SEC(".maps");

SEC("xdp")
int rate_limit_check(struct xdp_md *ctx) {
    // Parse HTTP request
    void *data_end = (void *)(long)ctx->data_end;
    void *data = (void *)(long)ctx->data;
    
    // Extract tenant_id from JWT (complex - parse HTTP headers)
    __u32 tenant_id = extract_tenant_from_jwt(data, data_end);
    if (tenant_id == 0) {
        return XDP_PASS;  // Cannot extract tenant - let userspace handle
    }
    
    // Get current minute window
    __u64 now = bpf_ktime_get_ns() / 1000000000;  // Seconds
    __u64 window = (now / 60) * 60;  // Truncate to minute
    
    struct ratelimit_key key = {
        .tenant_id = tenant_id,
        .window_ts = window,
    };
    
    struct ratelimit_value *rl = bpf_map_lookup_elem(&ratelimit_map, &key);
    if (!rl) {
        // First request in this window - allow
        return XDP_PASS;
    }
    
    // ❌ PROBLEM: We don't know token count yet!
    // Userspace must count tokens BEFORE eBPF can enforce
    
    return XDP_PASS;
}
```

**Problem**: eBPF runs at packet ingress, **BEFORE** we can count tokens. Chicken-and-egg problem.

---

## Correct Architecture: Userspace-First

```
Packet Ingress (XDP)
  ↓
[NO RATE LIMITING HERE - Don't know token count yet]
  ↓
HTTP Parse (Userspace)
  ↓
Extract Request Body → "Explain quantum computing"
  ↓
Token Counter (Userspace)
  ↓
Count = 3 tokens
  ↓
Rate Limiter (Userspace + Redis)
  ↓
Check: 45,000 + 3 <= 60,000 TPM? ✅ ALLOWED
  ↓
Forward to vLLM Backend
```

**eBPF's Role**: None for P0-2. Token counting and rate limiting are **application-layer logic**.

---

## Future eBPF Optimization (P2 Enhancement)

### Use Case: Pre-Filter by Tenant Quota Status

If we wanted to optimize with eBPF (Phase 2 enhancement), we could:

**Step 1**: Userspace updates eBPF map with "tenant quota exhausted" flags

```go
// pkg/ai/token/ratelimit.go (FUTURE ENHANCEMENT)

func (rl *RateLimiter) CheckAndConsume(...) {
    result := ... // Redis check
    
    if !result.Allowed {
        // Update eBPF map: mark tenant as quota-exceeded
        rl.updateEBPFQuotaStatus(tenantID, EXHAUSTED)
    }
}

func (rl *RateLimiter) updateEBPFQuotaStatus(tenantID string, status int) {
    // BPF syscall: bpf_map_update_elem
    // Set flag in eBPF map: quota_status_map[tenant_id] = EXHAUSTED
}
```

**Step 2**: eBPF checks flag at packet ingress (fast path)

```c
// loxilb-ebpf/kernel/llb_kern_quota.c

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, __u32);  // tenant_id
    __type(value, __u8); // status: OK=0, EXHAUSTED=1
} quota_status_map SEC(".maps");

SEC("xdp")
int quota_prefilter(struct xdp_md *ctx) {
    __u32 tenant_id = extract_tenant_from_packet(ctx);
    
    __u8 *status = bpf_map_lookup_elem(&quota_status_map, &tenant_id);
    if (status && *status == EXHAUSTED) {
        // Fast reject - don't even parse HTTP body
        return XDP_DROP;  // Or return TCP RST
    }
    
    return XDP_PASS;  // Let userspace handle
}
```

**Benefits**:
- Fast rejection of known-over-quota tenants (~100ns eBPF check)
- Reduces userspace load (don't parse HTTP for blocked tenants)

**Drawbacks**:
- Complex: Must sync eBPF map with Redis state
- Race conditions: Tenant might be under quota again by next minute
- **Not worth it for P0-2** - Premature optimization

**Recommendation**: Implement in Phase 2 (P2-5) if performance testing shows need.

---

## Comparison: eBPF vs Userspace Rate Limiting

| Aspect | Userspace (P0-2) | eBPF (Hypothetical) | Winner |
|--------|------------------|---------------------|--------|
| **Latency** | 1-2ms | 0.1ms (map lookup only) | eBPF |
| **Accuracy** | 100% (exact token count) | Approximation (can't count tokens) | Userspace |
| **Flexibility** | Easy to update algorithms | Kernel reload required | Userspace |
| **Debugging** | Easy (logs, debugger) | Hard (bpftool, trace) | Userspace |
| **Redis Integration** | Native | Impossible (no network in XDP) | Userspace |
| **Quota Persistence** | Redis (survives restarts) | Lost on reboot | Userspace |
| **Multi-Node Support** | Redis cluster | Separate eBPF maps per node | Userspace |

**Verdict**: Userspace is superior for token-based rate limiting.

---

## Why loxilb's Existing eBPF is Irrelevant to P0-2

### Existing eBPF Infrastructure in loxilb

loxilb uses eBPF for:

1. **L4 Load Balancing** (`llb_kern_natlbfwd.c`)
   - Packet-level operations (NAT, DNAT)
   - No HTTP parsing
   
2. **Firewall** (`llb_kern_fw.c`)
   - L3/L4 filtering (IP/port rules)
   - No payload inspection
   
3. **Connection Tracking** (`llb_kern_ct.c`)
   - TCP/UDP session state
   - No application-layer awareness

**None of these do HTTP parsing or token counting.**

### Why P0-2 is Different

| Feature | Existing eBPF | P0-2 Rate Limiting |
|---------|---------------|-------------------|
| **Layer** | L3/L4 (IP/TCP/UDP) | L7 (HTTP/JSON) |
| **Parsing** | IP header, TCP header | HTTP request body, JSON parsing |
| **State** | Packet counters, sessions | Token counts, quotas |
| **Complexity** | Simple (packet forwarding) | Complex (tokenization algorithms) |
| **eBPF Suitable?** | ✅ YES | ❌ NO |

---

## Future eBPF Enhancements (Post-P0)

If we later decide eBPF optimization is needed:

### Phase 2 Enhancement (P2-6): eBPF Quota Pre-Filter

**Goal**: Drop packets for over-quota tenants at XDP layer (before TCP stack)

**Implementation**:
1. Userspace updates eBPF map when tenant exceeds quota
2. eBPF checks map on packet ingress
3. If tenant exhausted, return XDP_DROP
4. Else, pass to userspace

**Code**: 150 lines eBPF + 50 lines Go

**Performance Gain**: 5-10% (only helps for repeat over-quota requests)

**Effort**: 1 week

**Priority**: LOW (optimize only if needed)

---

## Conclusion

**For Phase 0-2**:
- ✅ Implement token counting in Go (tiktoken library)
- ✅ Implement rate limiting in Go (Redis backend)
- ❌ Do NOT use eBPF (wrong layer, no benefit)

**For Future Phases**:
- ⏳ Consider eBPF quota pre-filter (P2-6) if performance testing shows need
- ⏳ Monitor CPU usage of userspace rate limiting
- ⏳ Revisit eBPF if hitting >50K RPS per node

**Current Recommendation**: Userspace is the correct choice. eBPF adds complexity without benefit.

---

**Next**: Read `04_IMPLEMENTATION.md` for step-by-step Go implementation guide.
