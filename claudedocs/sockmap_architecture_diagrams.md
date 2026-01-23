# Sockmap Architecture: Visual Diagrams

## 1. Traditional Userspace Proxy (Current System)

```
┌──────────────────────────────────────────────────────────────────────┐
│                         CLIENT MACHINE                                │
└───────────────────────────────┬──────────────────────────────────────┘
                                │ TCP packets
                                ▼
┌─────────────────────────────────────────────────────────────────────┐
│                       PROXY MACHINE (LoxiLB)                         │
│                                                                      │
│  ┌────────────────────────────────────────────────────────────┐    │
│  │                    KERNEL SPACE                             │    │
│  │                                                             │    │
│  │  [NIC] → [TCP Stack] → [Socket Recv Buffer: 32KB]          │    │
│  │                              │                              │    │
│  │                              │ Data available               │    │
│  │                              │ (EPOLLIN event)              │    │
│  │                              ▼                              │    │
│  └──────────────────────────────┼──────────────────────────────┘    │
│                                 │                                    │
│                        ┌────────┴────────┐                          │
│                        │  Context Switch  │                          │
│                        │  (Kernel→User)   │                          │
│                        └────────┬────────┘                          │
│                                 │                                    │
│  ┌──────────────────────────────┼──────────────────────────────┐    │
│  │                    USERSPACE                                 │    │
│  │                              │                               │    │
│  │                              ▼                               │    │
│  │                    ┌─────────────────┐                       │    │
│  │                    │  epoll_wait()   │                       │    │
│  │                    │  (Event Loop)   │                       │    │
│  │                    └────────┬────────┘                       │    │
│  │                             │                                │    │
│  │                             ▼                                │    │
│  │                    ┌─────────────────┐                       │    │
│  │                    │  read(fd, buf)  │ ←─── SYSCALL         │    │
│  │                    └────────┬────────┘      (copy data)      │    │
│  │                             │                                │    │
│  │                             ▼                                │    │
│  │              ┌──────────────────────────────┐               │    │
│  │              │  USERSPACE CACHE (12MB)      │               │    │
│  │              │                               │               │    │
│  │              │  ┌─────┐  ┌─────┐  ┌─────┐  │               │    │
│  │              │  │ Pkt │→ │ Pkt │→ │ Pkt │  │ FIFO Queue    │    │
│  │              │  │  1  │  │  2  │  │  3  │  │               │    │
│  │              │  └─────┘  └─────┘  └─────┘  │               │    │
│  │              │                               │               │    │
│  │              │  cache_draining = 0/1        │               │    │
│  │              │  cache_backpressure = 0/1    │               │    │
│  │              └──────────┬───────────────────┘               │    │
│  │                         │                                   │    │
│  │                         ▼                                   │    │
│  │              ┌──────────────────────┐                       │    │
│  │              │  EPOLLOUT triggered  │                       │    │
│  │              │  proxy_xmit_cache()  │                       │    │
│  │              └──────────┬───────────┘                       │    │
│  │                         │                                   │    │
│  │                         ▼                                   │    │
│  │              ┌──────────────────────┐                       │    │
│  │              │  write(fd, pkt)      │ ←─── SYSCALL         │    │
│  │              └──────────┬───────────┘      (copy data)      │    │
│  │                         │                                   │    │
│  └─────────────────────────┼───────────────────────────────────┘    │
│                             │                                        │
│                    ┌────────┴────────┐                              │
│                    │  Context Switch  │                              │
│                    │  (User→Kernel)   │                              │
│                    └────────┬────────┘                              │
│                             │                                        │
│  ┌──────────────────────────┼──────────────────────────────────┐    │
│  │                    KERNEL SPACE                              │    │
│  │                          │                                   │    │
│  │                          ▼                                   │    │
│  │         [Socket Send Buffer: 32KB] → [TCP Stack] → [NIC]    │    │
│  │                                                              │    │
│  └──────────────────────────────────────────────────────────────┘    │
│                                                                      │
└───────────────────────────────┬──────────────────────────────────────┘
                                │ TCP packets
                                ▼
┌──────────────────────────────────────────────────────────────────────┐
│                        BACKEND MACHINE                                │
└──────────────────────────────────────────────────────────────────────┘

Latency per packet: ~1-2 µs (microseconds)
Throughput per core: ~5-10 Gbps
CPU overhead: HIGH (2 syscalls + 2 context switches + memory copies)
Memory copies: 2 (kernel→user, user→kernel)
Reliability: EXCELLENT (full buffering, backpressure, FIFO guarantees)
```

---

## 2. eBPF Sockmap Fast Path (Proposed)

```
┌──────────────────────────────────────────────────────────────────────┐
│                         CLIENT MACHINE                                │
└───────────────────────────────┬──────────────────────────────────────┘
                                │ TCP packets
                                ▼
┌─────────────────────────────────────────────────────────────────────┐
│                       PROXY MACHINE (LoxiLB)                         │
│                                                                      │
│  ┌────────────────────────────────────────────────────────────┐    │
│  │                    KERNEL SPACE                             │    │
│  │                                                             │    │
│  │  [NIC] → [TCP Stack] → [Socket Recv Buffer: 32KB]          │    │
│  │                              │                              │    │
│  │                              ▼                              │    │
│  │                    ┌──────────────────────┐                │    │
│  │                    │  sk_skb eBPF Program │                │    │
│  │                    │  (stream_parser)     │                │    │
│  │                    └──────────┬───────────┘                │    │
│  │                               │                             │    │
│  │                               ▼                             │    │
│  │                    ┌──────────────────────┐                │    │
│  │                    │  Sockmap Lookup      │                │    │
│  │                    │  {sip,dip,sport,     │                │    │
│  │                    │   dport} → peer FD   │                │    │
│  │                    └──────────┬───────────┘                │    │
│  │                               │                             │    │
│  │                               ▼                             │    │
│  │                          Found peer?                        │    │
│  │                          │       │                          │    │
│  │                    YES ──┘       └── NO                     │    │
│  │                     │                 │                     │    │
│  │                     ▼                 ▼                     │    │
│  │      ┌────────────────────┐   ┌──────────────┐            │    │
│  │      │ bpf_sk_redirect_   │   │  SK_PASS     │            │    │
│  │      │ map() ← ZERO-COPY! │   │  (userspace) │            │    │
│  │      └────────┬───────────┘   └──────┬───────┘            │    │
│  │               │                      │                     │    │
│  │               │                      │                     │    │
│  │               │   ┌──────────────────┘                     │    │
│  │               │   │                                        │    │
│  │               │   │  NO USERSPACE VISIBILITY!              │    │
│  │               │   │  NO EPOLL EVENT!                       │    │
│  │               │   │  NO SYSCALL!                           │    │
│  │               │   │                                        │    │
│  │               ▼   ▼                                        │    │
│  │   [Backend Socket Send Buffer] → [TCP Stack] → [NIC]      │    │
│  │                                                            │    │
│  └────────────────────────────────────────────────────────────┘    │
│                                                                     │
│  ┌────────────────────────────────────────────────────────────┐    │
│  │                    USERSPACE                                │    │
│  │                                                             │    │
│  │                    ┌─────────────────┐                      │    │
│  │                    │  epoll_wait()   │ ← Returns 0 events  │    │
│  │                    │  (Quiet!)       │   (kernel handled   │    │
│  │                    └─────────────────┘    everything)      │    │
│  │                                                             │    │
│  │  Connection appears "idle" but actually forwarding GBs!    │    │
│  │                                                             │    │
│  └─────────────────────────────────────────────────────────────┘    │
│                                                                     │
└───────────────────────────────┬─────────────────────────────────────┘
                                │ TCP packets (zero-copy!)
                                ▼
┌──────────────────────────────────────────────────────────────────────┐
│                        BACKEND MACHINE                                │
└──────────────────────────────────────────────────────────────────────┘

Latency per packet: ~100-200 ns (nanoseconds) ← 10x FASTER
Throughput per core: ~40-100 Gbps ← 5-10x HIGHER
CPU overhead: LOW (zero syscalls, zero context switches)
Memory copies: 0-1 (pointer manipulation or single DMA)
Reliability: FRAGILE (no buffering, no backpressure, no FIFO guarantees)
```

---

## 3. Hybrid Architecture (Proposed Solution)

```
┌──────────────────────────────────────────────────────────────────────┐
│                    CONNECTION LIFECYCLE                               │
│                                                                      │
│                                                                      │
│   ┌──────────────────┐                                              │
│   │ Connection       │                                              │
│   │ Established      │                                              │
│   └────────┬─────────┘                                              │
│            │                                                         │
│            ▼                                                         │
│   ┌──────────────────────────────────┐                              │
│   │ Try Sockmap Registration         │                              │
│   │ (HTTP→HTTP plaintext only)       │                              │
│   └────────┬─────────────────┬───────┘                              │
│            │                 │                                       │
│      Success               Fail                                     │
│            │                 │                                       │
│            ▼                 ▼                                       │
│   ┌─────────────────┐   ┌──────────────────┐                       │
│   │ SOCKMAP_ACTIVE  │   │ USERSPACE_ONLY   │                       │
│   │                 │   │                  │                       │
│   │ Fast path!      │   │ Reliable path!   │                       │
│   └────────┬────────┘   └──────────────────┘                       │
│            │                                                         │
│            │                                                         │
│      ┌─────┴─────────────────────────────────────┐                 │
│      │                                            │                 │
│      │  [Sockmap forwards packets in kernel]     │                 │
│      │                                            │                 │
│      │  Userspace: epoll_wait() returns 0        │                 │
│      │  (appears quiet, but GBs flowing!)        │                 │
│      │                                            │                 │
│      └─────┬──────────────────────────────────────┘                 │
│            │                                                         │
│            ▼                                                         │
│       Backend slows down?                                           │
│       Socket buffer full?                                           │
│            │                                                         │
│            ▼                                                         │
│   ┌─────────────────────────────┐                                  │
│   │ TRIGGER: First cache add    │                                  │
│   │                              │                                  │
│   │ Userspace detects:           │                                  │
│   │ "Need buffering!"            │                                  │
│   └────────┬────────────────────┘                                  │
│            │                                                         │
│            ▼                                                         │
│   ┌─────────────────────────────┐                                  │
│   │ ACTION: Deregister sockmap  │                                  │
│   │                              │                                  │
│   │ - Remove from kernel map     │                                  │
│   │ - Enter grace period         │                                  │
│   └────────┬────────────────────┘                                  │
│            │                                                         │
│            ▼                                                         │
│   ┌─────────────────────────────────┐                              │
│   │ SOCKMAP_TRANSITIONING           │                              │
│   │                                  │                              │
│   │ Grace period: 100-200ms          │                              │
│   │                                  │                              │
│   │ ALL packets → cache (forced)     │                              │
│   │ Prevents kernel race conditions  │                              │
│   └────────┬────────────────────────┘                              │
│            │                                                         │
│            │ (Wait for grace period...)                             │
│            │                                                         │
│            ▼                                                         │
│   ┌─────────────────────────────────┐                              │
│   │ USERSPACE_STABLE                │                              │
│   │                                  │                              │
│   │ - Sockmap disabled permanently   │                              │
│   │ - Cache + backpressure active    │                              │
│   │ - FIFO ordering guaranteed       │                              │
│   │ - Handles slow clients/backends  │                              │
│   └──────────────────────────────────┘                              │
│                                                                      │
└──────────────────────────────────────────────────────────────────────┘


FLOW DIAGRAM:

Fast Path (Sockmap Active):
═══════════════════════════════

Client → Kernel Sockmap ══════════════> Backend
         (100-200ns latency)


Transition (Buffering Needed):
═══════════════════════════════

Step 1: First buffering detected
        ↓
Step 2: Deregister from sockmap
        ↓
Step 3: Grace period (100-200ms)
        ↓
        All packets → cache (forced)
        ↓
Step 4: Grace period ends
        ↓
Step 5: Permanent userspace mode


Stable Path (Userspace Active):
═══════════════════════════════

Client → Kernel → Userspace Cache → EPOLLOUT Drain → Backend
                  (12MB buffering)   (backpressure)
```

---

## 4. Performance Comparison

```
┌────────────────────────────────────────────────────────────────────┐
│                     LATENCY COMPARISON                              │
├────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  Userspace Mode:                                                   │
│  ┌─────────────────────────────────────────────────────────┐      │
│  │████████████████████ 2 µs (2000 ns)                      │      │
│  └─────────────────────────────────────────────────────────┘      │
│                                                                     │
│  Sockmap Mode:                                                     │
│  ┌──┐ 200 ns                                                       │
│  │██│                                                               │
│  └──┘                                                               │
│                                                                     │
│  ⚡ Sockmap is 10x FASTER                                          │
│                                                                     │
└────────────────────────────────────────────────────────────────────┘

┌────────────────────────────────────────────────────────────────────┐
│                   THROUGHPUT COMPARISON                             │
├────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  Userspace Mode (per core):                                        │
│  ┌──────────────────────────────────────────┐ 10 Gbps             │
│  │████████████████████████████████████████  │                     │
│  └──────────────────────────────────────────┘                     │
│                                                                     │
│  Sockmap Mode (per core):                                          │
│  ┌──────────────────────────────────────────────────────────────  │
│  │████████████████████████████████████████████████████████████████│
│  │████████████████████████████████████████████████████████████████│
│  │████████████████████████████████████████████████████████████████│
│  │████████████████████████████████████████████████████████████████│
│  └────────────────────────────────────────────────────────────────┘
│  80 Gbps                                                            │
│                                                                     │
│  ⚡ Sockmap is 8x HIGHER                                           │
│                                                                     │
└────────────────────────────────────────────────────────────────────┘

┌────────────────────────────────────────────────────────────────────┐
│                      CPU OVERHEAD                                   │
├────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  Userspace Mode:                                                   │
│  ┌──────────────────────────────────────────────────────────┐     │
│  │ CPU Usage: █████████████████████████ 80%                 │     │
│  └──────────────────────────────────────────────────────────┘     │
│                                                                     │
│  Sockmap Mode:                                                     │
│  ┌──────────────────┐                                              │
│  │ CPU Usage: ██████ 20%                                           │
│  └──────────────────┘                                              │
│                                                                     │
│  ⚡ Sockmap uses 75% LESS CPU                                      │
│                                                                     │
└────────────────────────────────────────────────────────────────────┘
```

---

## 5. Failure Modes Comparison

```
┌────────────────────────────────────────────────────────────────────┐
│               SLOW BACKEND SCENARIO                                 │
├────────────────────────────────────────────────────────────────────┤
│                                                                     │
│  Userspace Mode:                                                   │
│  ────────────────────────────────────────────────────────────────  │
│                                                                     │
│   Client (fast) → [32KB socket buf] → [12MB userspace cache]      │
│                                        ↓                            │
│                                   Slow drain                        │
│                                        ↓                            │
│                                    Backend (slow)                   │
│                                                                     │
│   Result: ✅ All data buffered and delivered                       │
│           ✅ Backpressure pauses client when cache full            │
│           ✅ No data loss                                          │
│                                                                     │
│  ────────────────────────────────────────────────────────────────  │
│                                                                     │
│  Sockmap Mode (no fallback):                                       │
│  ────────────────────────────────────────────────────────────────  │
│                                                                     │
│   Client (fast) → [32KB socket buf] ─┐                            │
│                          ↓             │                            │
│                     Buffer full       │                            │
│                          ↓             │                            │
│                      ENOBUFS          │                            │
│                          ↓             │                            │
│                   PACKET DROPPED! ❌  │                            │
│                                        │                            │
│   Result: ❌ Data loss after 32KB                                  │
│           ❌ No buffering                                          │
│           ❌ Connection may break                                  │
│                                                                     │
│  ────────────────────────────────────────────────────────────────  │
│                                                                     │
│  Hybrid Mode (with fallback):                                      │
│  ────────────────────────────────────────────────────────────────  │
│                                                                     │
│   Client (fast) → [32KB socket buf] ─┐                            │
│                          ↓             │                            │
│                     Buffer full       │                            │
│                          ↓             │                            │
│                  FALLBACK TRIGGERED!  │                            │
│                          ↓             │                            │
│                  Deregister sockmap   │                            │
│                          ↓             │                            │
│                  Grace period (150ms) │                            │
│                          ↓             │                            │
│                  [12MB userspace cache]                            │
│                          ↓                                          │
│                     Slow drain                                      │
│                          ↓                                          │
│                    Backend (slow)                                   │
│                                                                     │
│   Result: ✅ All data delivered                                    │
│           ✅ Automatic adaptation                                  │
│           ✅ Brief latency during transition (150ms)               │
│                                                                     │
└────────────────────────────────────────────────────────────────────┘
```

---

## 6. Decision Tree

```
                         ┌─────────────────────┐
                         │ Need better proxy   │
                         │ performance?        │
                         └──────────┬──────────┘
                                    │
                                    ▼
                         ┌─────────────────────┐
                         │ Do you have >40%    │
                         │ static/small content│
                         │ (<5MB per file)?    │
                         └──────┬──────────────┘
                                │
                    ┌───────────┴───────────┐
                   NO                      YES
                    │                       │
                    ▼                       ▼
         ┌──────────────────┐   ┌──────────────────┐
         │ Sockmap won't    │   │ Is backend       │
         │ help much.       │   │ latency <10ms?   │
         │                  │   └────┬─────────────┘
         │ Stick with       │        │
         │ current system ✅│   ┌────┴────┐
         └──────────────────┘   │        │
                               NO       YES
                                │        │
                                ▼        ▼
                     ┌────────────┐  ┌─────────────────┐
                     │ Limited    │  │ Can admin       │
                     │ benefit,   │  │ configure per-  │
                     │ reconsider │  │ service modes?  │
                     └────────────┘  └────┬────────────┘
                                          │
                                     ┌────┴────┐
                                    YES       NO
                                     │         │
                                     ▼         ▼
                          ┌─────────────┐  ┌──────────────────┐
                          │ Implement   │  │ Worth 4-6 months │
                          │ Per-Service │  │ dev for auto     │
                          │ Mode        │  │ hybrid mode?     │
                          │             │  └────┬─────────────┘
                          │ ✅ Simple   │       │
                          │ ✅ 2-3 weeks│  ┌────┴────┐
                          │ ✅ Low risk │ YES       NO
                          └─────────────┘  │         │
                                           ▼         ▼
                                ┌────────────────┐  ┌──────────┐
                                │ Implement      │  │ Stick    │
                                │ Hybrid Mode    │  │ with     │
                                │                │  │ current  │
                                │ ⚠️  Complex    │  │ system ✅│
                                │ ⚠️  4-6 months │  └──────────┘
                                │ ⚠️  High risk  │
                                └────────────────┘
```

---

## Summary

**Sockmap provides incredible performance** (5-10x faster) **but ONLY for specific scenarios**:
- ✅ Static/small content (<5MB)
- ✅ Fast backends (<10ms RTT)
- ✅ High-speed clients (>5 Mbps)

**For general proxy workloads**: Userspace mode is more reliable and handles ALL cases correctly.

**If sockmap is needed**: Implement **Per-Service Mode** first (simple, low risk), then consider **Hybrid Mode** if automatic fallback is required (complex, high risk).
