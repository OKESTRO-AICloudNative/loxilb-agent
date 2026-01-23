# LoxiLB Sockproxy - Deep Dive Documentation Series

## Purpose

This documentation series provides comprehensive, production-grade technical documentation for the LoxiLB sockproxy system. The target audience is **junior developers** who need to understand, debug, and extend the codebase. Each document builds on the previous ones to provide complete knowledge of the system.

## What is Sockproxy?

Sockproxy is LoxiLB's high-performance **Layer 7 reverse proxy** that:
- Handles HTTP/1.1, HTTP/2, and HTTPS traffic
- Performs SSL/TLS termination with optional kernel offload (kTLS)
- Routes to multiple backend endpoints with intelligent load balancing
- Implements flow control (backpressure) to prevent memory exhaustion
- Supports advanced features: GPU-aware routing, circuit breakers, health checks

**Key Statistics**:
- **Throughput**: 10 Gbps (HTTP), 6 Gbps (HTTPS with kTLS)
- **Concurrency**: 100,000+ connections per instance
- **Latency**: P50: 0.5ms, P99: 3.5ms
- **CPU Efficiency**: 40% reduction with kTLS offload

## Documentation Structure

### 📘 [01 - Architecture Overview](./01_ARCHITECTURE_OVERVIEW.md)
**Read First!** Provides the foundation for understanding all other documents.

**Topics Covered**:
- High-level system architecture
- Threading model (4 worker threads, EPOLL event loop)
- Key data structures (`proxy_fd_ent_t`, `proxy_cache_t`, `proxy_map_ent_t`)
- Protocol support matrix (HTTP/1.1, HTTP/2, HTTPS)
- SSL/TLS pipeline
- File organization (sockproxy.c, sockproxy_h2.c, sockproxy_ktls.c)
- Performance characteristics

**Who Should Read**: Everyone! Start here to understand the big picture.

**Estimated Reading Time**: 30 minutes

---

### 📗 [02 - Connection Flow & State Machine](./02_CONNECTION_FLOW.md)
**Essential for debugging connection issues.**

**Topics Covered**:
- Connection lifecycle (establishment → data forwarding → teardown)
- Cache queue operations (enqueue, dequeue, FIFO ordering)
- Backpressure state machine (high water, low water, pause/resume)
- Event-driven flow (EPOLLIN, EPOLLOUT triggers)
- Critical timing considerations and race conditions
- Common flow scenarios (small requests, large responses, chunked encoding)

**Who Should Read**: Anyone debugging connection hangs, timeouts, or data corruption.

**Estimated Reading Time**: 45 minutes

---

### 📙 [03 - HTTP/2 Protocol Deep Dive](./03_HTTP2_PROTOCOL.md)
**Required for AI/LLM workloads and gRPC support.**

**Topics Covered**:
- HTTP/2 vs HTTP/1.1 differences
- Binary framing and stream multiplexing
- nghttp2 library integration (callbacks, sessions, streams)
- Transit mode (frame forwarding with minimal parsing)
- HTTP/2 backpressure (session-level, 50MB/10MB watermarks)
- gRPC support (protocol transparency, header storage)
- Stream limits and DoS protection

**Who Should Read**: Developers working with AI APIs, gRPC services, or modern web applications.

**Estimated Reading Time**: 60 minutes

---

### 📕 [04 - Kernel TLS (kTLS) Offload](./04_KTLS_OFFLOAD.md)
**Performance optimization for HTTPS.**

**Topics Covered**:
- What is kTLS and why it matters (40% CPU reduction)
- Kernel requirements (Linux >= 4.13)
- TLS handshake and key extraction (TLS 1.2/1.3)
- Kernel configuration (TCP_ULP, TLS_TX, TLS_RX)
- SSL_set_fd integration (critical ordering!)
- Sockmap compatibility (mutual exclusion)
- Debugging kTLS issues

**Who Should Read**: Performance engineers, developers optimizing HTTPS throughput.

**Estimated Reading Time**: 40 minutes

---

### 📓 [05 - Backpressure & Cache System](./05_BACKPRESSURE_CACHE.md)
**⚠️ CRITICAL - The Three Bugs That Nearly Broke Everything**

**Topics Covered**:
- Why we need a cache system (socket buffer exhaustion)
- Cache data structures and operations
- **Bug #1**: Premature backpressure release (infinite loops, hangs)
- **Bug #2**: Premature cache_draining flag clear (chunked encoding corruption)
- **Bug #3**: Missing immediate drain calls (client timeouts)
- Complete state machine diagrams
- Adaptive thresholds (768KB for chunked, 12MB for binary)
- Log analysis and debugging techniques

**Who Should Read**: **EVERYONE** - These bugs affected production systems. Understanding them prevents future issues.

**Estimated Reading Time**: 75 minutes (worth every minute!)

---

## Quick Start Guide

### For New Developers

**Step 1**: Read [01 - Architecture Overview](./01_ARCHITECTURE_OVERVIEW.md)  
Get familiar with the overall system, threading model, and key data structures.

**Step 2**: Read [02 - Connection Flow](./02_CONNECTION_FLOW.md)  
Understand how connections flow through the system and how cache/backpressure work.

**Step 3**: Read [05 - Backpressure Deep Dive](./05_BACKPRESSURE_CACHE.md)  
Learn about the three critical bugs and how to avoid similar mistakes.

**Step 4**: Explore specialized topics as needed (HTTP/2, kTLS).

### For Debugging Production Issues

**Connection Hangs / 100% CPU**:  
→ [05 - Backpressure (Bug #1)](./05_BACKPRESSURE_CACHE.md#bug-1-premature-backpressure-release)

**ERR_INVALID_CHUNKED_ENCODING**:  
→ [05 - Backpressure (Bug #2)](./05_BACKPRESSURE_CACHE.md#bug-2-premature-cache_draining-flag-clear)

**Client Timeouts / Premature Closes**:  
→ [05 - Backpressure (Bug #3)](./05_BACKPRESSURE_CACHE.md#bug-3-missing-immediate-drain-calls)

**HTTP/2 Protocol Errors**:  
→ [03 - HTTP/2 Deep Dive](./03_HTTP2_PROTOCOL.md#debugging-http2-issues)

**Performance Issues (High CPU)**:  
→ [04 - kTLS Offload](./04_KTLS_OFFLOAD.md#performance-characteristics)

### For Code Reviews

**Checklist for Cache-Related Code**:
- [ ] `cache_draining` only cleared at 4 safe points (Bug #2 check)
- [ ] `proxy_check_release_backpressure()` only called after successful drain (Bug #1 check)
- [ ] `proxy_xmit_cache()` called immediately after caching (Bug #3 check)
- [ ] FIFO ordering preserved (no out-of-order delivery)
- [ ] Lock hierarchy followed (GENERAL → CACHE, never reverse)

**Checklist for HTTP/2 Code**:
- [ ] All headers stored in `request_headers` array (not `frame->headers.nva`)
- [ ] Session-level backpressure respected (50MB/10MB watermarks)
- [ ] Stream limits enforced (max_concurrent_streams)
- [ ] Stream mappings freed on close

**Checklist for kTLS Code**:
- [ ] `SSL_set_fd()` called BEFORE `ktls_try_offload()`
- [ ] Sockmap not used if kTLS active (mutual exclusion)
- [ ] Fallback to OpenSSL handled gracefully

## Code References

### Key Files
- **sockproxy.c** (~3,900 lines): Main proxy logic, HTTP/1.1, cache system
- **sockproxy_h2.c** (~2,100 lines): HTTP/2 protocol, nghttp2 integration
- **sockproxy_ktls.c** (~600 lines): Kernel TLS offload, key extraction

### Key Functions

#### Connection Management
```c
proxy_run()                  // Main event loop (Line ~1937)
proxy_add_entry()            // Register proxy service (Line ~2661)
proxy_delete_entry()         // Remove proxy service (Line ~2871)
proxy_setup_ep__()           // Connect to backend (Line ~1724)
```

#### Cache System
```c
proxy_add_xmitcache()        // Enqueue data (Line ~289)
proxy_xmit_cache()           // Dequeue/drain data (Line ~499)
proxy_check_release_backpressure()  // Release backpressure (Line ~425)
```

#### HTTP/2
```c
proxy_setup_h2_session()     // Initialize session (Line ~1233)
proxy_h2_forward_to_backend() // Forward request (Line ~1612)
proxy_h2_on_frame_recv_callback()  // Frame received (Line ~232)
proxy_h2_backend_on_data_chunk_recv_callback()  // Data forwarding (Line ~883)
```

#### kTLS
```c
ktls_try_offload()           // Attempt offload (Line ~700)
ktls_extract_keys_tls12()    // TLS 1.2 keys (Line ~300)
ktls_extract_keys_tls13()    // TLS 1.3 keys (Line ~450)
ktls_enable_tx()             // Enable TX offload (Line ~550)
```

## Common Debugging Commands

### Check kTLS Status
```bash
# Module loaded?
lsmod | grep tls

# Active connections?
cat /proc/net/tls_stat
```

### Monitor Cache Statistics
```bash
# Real-time cache logs
tail -f /var/log/loxilb.log | grep -E "BACKPRESSURE|CACHE"

# Count backpressure events
grep "BACKPRESSURE_PAUSE" /var/log/loxilb.log | wc -l
```

### Test HTTP/2
```bash
# Simple request
curl --http2 https://loxilb-ip:443/api/test

# Load test
h2load -n 10000 -c 100 -m 10 https://loxilb-ip:443/api/test
```

### Performance Testing
```bash
# Throughput test
iperf3 -c loxilb-ip -p 443 --pacing-timer 1000

# Concurrent connections
ab -n 10000 -c 1000 https://loxilb-ip:443/api/test
```

## Performance Tuning Tips

### For Maximum Throughput
1. Enable kTLS (40% CPU reduction)
2. Increase backpressure thresholds for binary transfers
3. Use HTTP/2 for multiplexing (reduce connection overhead)
4. Disable verbose logging in production

### For Minimum Latency
1. Use lower backpressure thresholds (faster drain cycles)
2. Enable TCP_NODELAY (disable Nagle algorithm)
3. Increase EPOLL timeout frequency (more responsive)
4. Use direct send path when possible (bypass cache)

### For Maximum Concurrency
1. Increase worker thread count (PROXY_MAX_THREADS)
2. Increase RLIMIT_NOFILE (ulimit -n)
3. Tune kernel TCP parameters (net.ipv4.tcp_max_syn_backlog)
4. Monitor memory usage (cache limits per connection)

## Architectural Decisions & Rationale

### Why EPOLL Instead of io_uring?
**Decision**: Use EPOLL for event notification  
**Rationale**: Mature, stable, widely supported. io_uring requires Linux >= 5.1 and has more complex error handling.  
**Future**: Consider io_uring for next-generation implementation.

### Why nghttp2 Instead of Custom HTTP/2?
**Decision**: Use nghttp2 library for HTTP/2  
**Rationale**: Battle-tested, RFC-compliant, actively maintained. Custom implementation would take months and be error-prone.  
**Trade-off**: Library dependency, but worth it for correctness.

### Why Adaptive Thresholds for Chunked?
**Decision**: 768KB for chunked, 12MB for binary  
**Rationale**: Chunked encoding is fragile (out-of-order breaks protocol). Lower thresholds reduce risk of corruption while maintaining performance for binary transfers.  
**Data**: Bug #2 analysis showed chunked corruption at 12MB threshold.

### Why Immediate Drain After Cache?
**Decision**: Call `proxy_xmit_cache()` after `proxy_add_xmitcache()`  
**Rationale**: Reduces latency (0-5ms vs 10-50ms), prevents client timeouts. Bug #3 showed this pattern is critical for production reliability.  
**Cost**: Minimal (one extra function call, returns immediately if blocked).

### Why Mutual Exclusion (kTLS vs Sockmap)?
**Decision**: Never use kTLS and sockmap simultaneously  
**Rationale**: Sockmap requires plaintext (eBPF redirects), kTLS provides ciphertext. Incompatible at kernel level.  
**Priority**: Try kTLS first (better for HTTPS), fallback to sockmap (better for HTTP).

## Contribution Guidelines

### Adding New Features
1. Read all documentation (understand existing patterns)
2. Follow cache system patterns (immediate drain, proper flags)
3. Respect lock hierarchy (GENERAL → CACHE)
4. Add comprehensive logging (debug levels)
5. Update documentation (add new section to relevant doc)

### Fixing Bugs
1. Understand root cause (read Bug #1-3 analysis)
2. Check for similar patterns in other code
3. Add comments explaining why fix is needed
4. Add test case to prevent regression
5. Update COMPLETE_FIX_SUMMARY.md

### Code Review Focus Areas
1. **Cache Safety**: Proper flag management, FIFO ordering
2. **Lock Safety**: Correct lock hierarchy, no deadlocks
3. **Memory Safety**: All allocations freed, no leaks
4. **Error Handling**: Graceful degradation, no crashes
5. **Performance**: Avoid unnecessary copies, optimize hot paths

## Historical Context

### Why These Documents Were Created
In **December 2025**, three critical bugs (premature backpressure release, premature flag clear, missing drain calls) were discovered and fixed in sockproxy. These bugs caused:
- Connection hangs (5-10% failure rate)
- Chunked encoding corruption (ERR_INVALID_CHUNKED_ENCODING)
- Client timeouts (premature connection closes)

**The Need**: Junior developers joining the project couldn't understand the complex cache/backpressure system, leading to repeat bugs and extended debugging sessions.

**The Solution**: Create comprehensive documentation series explaining:
- How the system works (architecture, flow, protocols)
- Why it's designed this way (rationale, trade-offs)
- What went wrong (the three bugs, root causes)
- How to avoid similar issues (patterns, checklists)

**The Result**: This documentation series. Read it carefully, learn from past mistakes, and build better code!

## Acknowledgments

This documentation references:
- **TASK_7_SOCKPROXY_PKT_LOSS/COMPLETE_FIX_SUMMARY.md** - Bug analysis
- **TASK_7_SOCKPROXY_PKT_LOSS/COMPREHENSIVE_BACKPRESSURE_ANALYSIS.md** - State machine analysis
- **TASK_7_SOCKPROXY_PKT_LOSS/FINAL_BUG_ANALYSIS_MISSING_DRAIN_CALLS.md** - Bug #3 discovery
- Production logs and debugging sessions from December 2025

Special thanks to the LoxiLB team for their patience during the debugging marathon!

## Document Version History

- **v1.0** (2025-12-13): Initial release
  - 01: Architecture Overview
  - 02: Connection Flow & State Machine
  - 03: HTTP/2 Protocol Deep Dive
  - 04: Kernel TLS Offload
  - 05: Backpressure & Cache System (The Three Bugs)

## License

Documentation: BSD-3-Clause (same as LoxiLB project)

---

**Happy Learning! May your buffers never overflow and your locks never deadlock! 🚀**

For questions or clarifications, refer to:
- Code comments in sockproxy.c, sockproxy_h2.c, sockproxy_ktls.c
- Existing TASK_7 documentation in claudedocs/
- LoxiLB team (maintainers list in MAINTAINERS.md)
