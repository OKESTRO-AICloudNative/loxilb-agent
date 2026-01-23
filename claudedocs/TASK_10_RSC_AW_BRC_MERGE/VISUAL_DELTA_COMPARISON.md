# Visual Delta Comparison: resource-aware Branch

## Architecture Comparison

### Current State (main / feature/chwbl-gpu-integration)
```
┌─────────────────────────────────────────────────────────────┐
│                      External Client                         │
└───────────────────────┬─────────────────────────────────────┘
                        │ HTTP Request
                        ↓
┌─────────────────────────────────────────────────────────────┐
│                    loxilb Load Balancer                      │
│                                                               │
│  Selection Algorithms:                                       │
│  ├─ Round Robin (RR)          ✅ Working                    │
│  ├─ Hash-based                ✅ Working                    │
│  ├─ N-to-2                    ✅ Working                    │
│  ├─ CHWBL                     ⚠️  Partial (data structures) │
│  └─ GPU-Aware                 ❌ Missing                    │
│                                                               │
│  Endpoint State:                                             │
│  └─ GREEN/YELLOW/RED          ✅ Working                    │
│                                                               │
│  Health Monitoring:                                          │
│  └─ Built-in probes           ✅ Working                    │
│                                                               │
│  Advanced Features:                                          │
│  ├─ Catalogs                  ❌ Missing                    │
│  ├─ GPU Metrics               ❌ Missing                    │
│  └─ Dynamic Scoring           ❌ Missing                    │
└───────────┬─────────────────────────────────────────────────┘
            │
            ↓
    ┌───────────────┐
    │   Backend 1   │  No GPU awareness
    │   Backend 2   │  Equal distribution
    │   Backend 3   │  Manual weights only
    └───────────────┘
```

### Target State (resource-aware branch)
```
┌─────────────────────────────────────────────────────────────┐
│                      External Client                         │
└───────────────────────┬─────────────────────────────────────┘
                        │ HTTP Request (with conversation_id)
                        ↓
┌─────────────────────────────────────────────────────────────┐
│                    loxilb Load Balancer                      │
│                                                               │
│  Selection Algorithms:                                       │
│  ├─ Round Robin (RR)          ✅ Working                    │
│  ├─ Hash-based                ✅ Working                    │
│  ├─ N-to-2                    ✅ Working                    │
│  ├─ CHWBL                     ✅ Complete (hash ring + load)│
│  └─ GPU-Aware                 ✅ Complete (catalog-based)   │
│                                                               │
│  Endpoint State:                                             │
│  └─ GREEN/YELLOW/RED          ✅ Working                    │
│                                                               │
│  Health Monitoring:                                          │
│  ├─ Built-in probes           ✅ Working                    │
│  └─ GPU Metrics (external)    ✅ Metrics Agent              │
│                                                               │
│  Advanced Features:                                          │
│  ├─ Catalogs                  ✅ 5 workload types           │
│  ├─ GPU Metrics               ✅ Real-time                  │
│  ├─ Dynamic Scoring           ✅ Queue/Swap/KV-cache        │
│  ├─ Conversation Tracking     ✅ Multi-turn sessions        │
│  └─ JSON Prefix Extraction    ✅ Model/task routing         │
└───────────┬─────────────────────────────────────────────────┘
            │
            ↓                    ┌──────────────────────────┐
    ┌───────────────┐            │  Metrics Agent (NEW)     │
    │ vLLM Worker 1 │◄───────────│  ├─ Scrapes every 1s     │
    │  GPU: A100    │  Metrics   │  ├─ vLLM plugin          │
    │  Queue: 2     │            │  ├─ TGI plugin           │
    │  KV: 45%      │            │  └─ Pushes to loxilb     │
    ├───────────────┤            └──────────────────────────┘
    │ vLLM Worker 2 │                       ▲
    │  GPU: A100    │                       │ Scrape
    │  Queue: 8     │◄──────────────────────┘
    │  KV: 82%      │
    ├───────────────┤
    │ vLLM Worker 3 │  GPU-aware routing:
    │  GPU: A100    │  • Worker 1: Score = 2*50 + 0.45*20 = 109 (BEST)
    │  Queue: 1     │  • Worker 2: Score = 8*50 + 0.82*20 = 416 (AVOID)
    │  KV: 38%      │  • Worker 3: Score = 1*50 + 0.38*20 = 58 (OK)
    └───────────────┘
```

---

## Request Flow Comparison

### Current Flow (Simple Round Robin)
```
Client Request
    │
    ↓
┌─────────────────┐
│  loxilb         │
│  Selection: RR  │  Next endpoint = (last + 1) % n
└────────┬────────┘
         │
         ↓
    Backend 1 (selected)
    Backend 2
    Backend 3
```

### resource-aware Flow (GPU-Aware with CHWBL)
```
Client Request
(conversation_id: "conv-123", model: "llama-8b")
    │
    ↓
┌──────────────────────────────────────────────────────┐
│  Step 1: Conversation Check                          │
│  • Hash conv_id → Check if pinned to endpoint        │
│  • If found & healthy → Use pinned endpoint          │
│  • If not found → Continue to Step 2                 │
└────────────────┬─────────────────────────────────────┘
                 │ Not pinned
                 ↓
┌──────────────────────────────────────────────────────┐
│  Step 2: Catalog Selection                           │
│  • API specifies catalog: "chat-interactive"         │
│  • Load weights: Q=60, Swap=25, KV=15                │
│  • Load thresholds: Q_overload=8, KV_overload=90    │
└────────────────┬─────────────────────────────────────┘
                 │
                 ↓
┌──────────────────────────────────────────────────────┐
│  Step 3: Metrics-Based Scoring                       │
│                                                       │
│  Worker 1:  Score = 2*60 + 0*25 + 45*15 = 795       │
│  Worker 2:  Score = 8*60 + 0*25 + 82*15 = 1710 ❌   │
│  Worker 3:  Score = 1*60 + 0*25 + 38*15 = 630  ✅   │
│                                                       │
│  Status Check:                                        │
│  • Worker 1: GREEN  (Q=2 < 8, KV=45 < 90)           │
│  • Worker 2: YELLOW (Q=8 >= 8, near overload) ❌    │
│  • Worker 3: GREEN  (Q=1 < 8, KV=38 < 90)     ✅   │
└────────────────┬─────────────────────────────────────┘
                 │
                 ↓
┌──────────────────────────────────────────────────────┐
│  Step 4: CHWBL Selection (if enabled)                │
│  • Hash(conv_id + model) → 0x7A3F2B1C              │
│  • Lookup in hash ring → Virtual node 127           │
│  • Map to Worker 3                                   │
│  • Check load bound: current_load < capacity * 1.25 │
│  • If bounded → Select Worker 3 ✅                  │
└────────────────┬─────────────────────────────────────┘
                 │
                 ↓
┌──────────────────────────────────────────────────────┐
│  Step 5: Conversation Pinning                        │
│  • Store mapping: "conv-123" → Worker 3             │
│  • Future requests with same conv_id → Worker 3      │
│  • Timeout: 5 minutes of inactivity                  │
└────────────────┬─────────────────────────────────────┘
                 │
                 ↓
            Worker 3 (selected)
```

---

## Catalog System Comparison

### Without Catalogs (Current)
```
All workloads use same logic:
┌────────────────────────────────┐
│  Generic Load Balancing        │
│  • Round Robin or Hash         │
│  • No GPU awareness            │
│  • Manual endpoint weights     │
│  • Same for all use cases      │
└────────────────────────────────┘
         │
         ↓
    Works but not optimal for:
    • Chat (needs low latency)
    • Batch (can tolerate queue)
    • Long context (memory critical)
```

### With Catalogs (resource-aware)
```
Workload-specific optimization:

Chat/Interactive          Code Generation         Batch Inference
┌──────────────┐          ┌──────────────┐        ┌──────────────┐
│ Queue: 60    │          │ Queue: 55    │        │ Queue: 20    │
│ Swap: 25     │          │ Swap: 20     │        │ Swap: 50     │
│ KV: 15       │          │ KV: 25       │        │ KV: 30       │
│              │          │              │        │              │
│ Overload: 8  │          │ Overload: 12 │        │ Overload: 50 │
│ Recovery: 6  │          │ Recovery: 6  │        │ Recovery: 30 │
└──────────────┘          └──────────────┘        └──────────────┘
      ↓                         ↓                       ↓
  Low latency            Balanced            High throughput
  Fast recovery          Medium queue        Tolerant of queue
  Small contexts         Moderate context    Avoid swapping

RAG/Long Context         Default (Backward)
┌──────────────┐          ┌──────────────┐
│ Queue: 30    │          │ Queue: 50    │
│ Swap: 40 🔥  │          │ Swap: 30     │
│ KV: 30       │          │ KV: 20       │
│              │          │              │
│ Overload: 20 │          │ Overload: 10 │
│ Recovery: 10 │          │ Recovery: 5  │
└──────────────┘          └──────────────┘
      ↓                         ↓
  Memory critical         Generic balanced
  Swap catastrophic       Compatible
  Slower recovery         General purpose
```

---

## Metrics Agent Architecture

### Without Agent (Current)
```
┌────────────────┐
│  loxilb        │  No GPU awareness
│                │  • Can't see queue depth
│  Decision:     │  • Can't see KV cache usage
│  Round Robin   │  • Can't see swapping
│                │  • Uses static health probes
└────────────────┘
         │
         ↓
    vLLM Workers
    (GPU metrics invisible to loxilb)
```

### With Agent (resource-aware)
```
┌─────────────────────────────────────────────────────┐
│              loxilb Metrics Agent (NEW)              │
│  ┌────────────────────────────────────────────────┐ │
│  │  Scraper (every 1 second)                      │ │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐    │ │
│  │  │  vLLM    │  │   TGI    │  │  vLLaMA  │    │ │
│  │  │  Plugin  │  │  Plugin  │  │  Plugin  │    │ │
│  │  └────┬─────┘  └────┬─────┘  └────┬─────┘    │ │
│  │       │             │              │           │ │
│  │       └─────────────┴──────────────┘           │ │
│  │                     │                          │ │
│  │              ┌──────▼──────┐                   │ │
│  │              │  Transform  │                   │ │
│  │              │  to Common  │                   │ │
│  │              │  Format     │                   │ │
│  │              └──────┬──────┘                   │ │
│  └─────────────────────┼──────────────────────────┘ │
│                        │                            │
│  ┌─────────────────────▼──────────────────────────┐ │
│  │  Pusher (HTTP POST)                            │ │
│  │  POST /netlox/v1/config/worker/metrics         │ │
│  │  {                                              │ │
│  │    "endpoint": "192.168.1.10:8000",            │ │
│  │    "queue_depth": 2,                           │ │
│  │    "gpu_cache_usage": 0.45,                    │ │
│  │    "num_swaps": 0,                             │ │
│  │    "timestamp": "2025-12-16T10:30:00Z"         │ │
│  │  }                                              │ │
│  └────────────────────┬───────────────────────────┘ │
└───────────────────────┼─────────────────────────────┘
                        │ HTTP
                        ↓
┌─────────────────────────────────────────────────────┐
│                    loxilb                            │
│  • Receives metrics every 1s                        │
│  • Stores in memory map: endpoint → metrics         │
│  • Applies catalog scoring                          │
│  • Makes GPU-aware routing decisions                │
└────────────────┬────────────────────────────────────┘
                 │ Intelligent routing
                 ↓
         vLLM Workers
         (Metrics-driven selection)
```

---

## CHWBL Algorithm Visualization

### Round Robin (Current - Simple but Unaware)
```
Request 1 → Hash → Worker 1
Request 2 → Hash → Worker 2
Request 3 → Hash → Worker 3
Request 4 → Hash → Worker 1
Request 5 → Hash → Worker 2
Request 6 → Hash → Worker 3

Problem:
• Worker 2 might be overloaded (Q=10, KV=90%)
• Still gets equal traffic
• No load awareness
```

### CHWBL (resource-aware - Consistent + Load-Aware)
```
Step 1: Build Hash Ring (initialization)
────────────────────────────────────────
        Virtual Nodes (100 per endpoint)
        
  0°     Worker 1   vnode 0-99
  120°   Worker 2   vnode 100-199
  240°   Worker 3   vnode 200-299

         ┌─────────────────────┐
     350°│                     │10°
        │   ●                  ●  Worker 1
    340°│  ●   ●            ●  │20°
        │   W1    ●      ●     │
    330°│         ●   ●   W2   │30°
        │        ●   ●   ●     │
    320°│       ●     ● ●      │40°
        │      W3       ●      │
    310°├──────────────────────┤50°
        │                      │
        │   Hash Ring          │
        │   (360° coverage)    │
        └─────────────────────┘

Step 2: Consistent Hashing
────────────────────────────────────────
Request (conv_id="conv-123", model="llama")
    ↓
Hash(conv_id + model) = 0x7A3F2B1C
    ↓ Map to degree
    ↓
135° on ring
    ↓ Find nearest vnode clockwise
    ↓
Virtual node 142 → Worker 2

Step 3: Load Bound Check
────────────────────────────────────────
Current State:
  Worker 1: 5 connections  (capacity: 8)
  Worker 2: 10 connections (capacity: 8) ❌ OVERLOADED
  Worker 3: 3 connections  (capacity: 8)

Average load: (5 + 10 + 3) / 3 = 6
Load factor: 1.25
Max allowed: 6 * 1.25 = 7.5

Worker 2 check: 10 > 7.5 ❌ Reject
    ↓ Find next vnode
    ↓
Virtual node 203 → Worker 3
    ↓
Worker 3 check: 3 < 7.5 ✅ Accept
    ↓
Select Worker 3

Result:
• Consistent hashing (same conv_id → same worker)
• Load-aware (avoids overloaded workers)
• Graceful degradation (fallback to next worker)
```

---

## File Structure Comparison

### Current Branch
```
loxilb-enterprise/
├── api/
│   ├── restapi/handler/
│   │   ├── loadbalancer.go      ✅ Basic LB
│   │   └── endpoint.go          ✅ Endpoint state
│   └── swagger.yml               ✅ API spec
├── pkg/loxinet/
│   ├── rules.go                  ✅ LB rules
│   ├── dpebpf_linux.go           ✅ eBPF sync
│   └── apiclient.go              ✅ API handlers
├── loxilb-ebpf/
│   ├── common/
│   │   ├── sockproxy.c           ⚠️  Partial CHWBL
│   │   ├── sockproxy.h           ⚠️  Data structures
│   │   └── sockproxy_ktls.c      ✅ kTLS
│   └── kernel/
│       └── llb_kern_natlbfwd.c   ✅ NAT/LB kernel
├── catalogs/                     ❌ MISSING
├── cmd/loxilb-metrics-agent/     ❌ MISSING
└── gpu-tests/                    ❌ MISSING
```

### resource-aware Branch
```
loxilb-enterprise/
├── api/
│   ├── restapi/handler/
│   │   ├── loadbalancer.go      ✅ Enhanced LB
│   │   ├── endpoint.go          ✅ Endpoint state
│   │   └── worker.go            ✅ NEW: Worker metrics API
│   └── swagger.yml               ✅ Extended API
├── pkg/loxinet/
│   ├── rules.go                  ✅ Catalog support + weights
│   ├── dpebpf_linux.go           ✅ Weight sync to eBPF
│   ├── apiclient.go              ✅ Metrics API
│   └── metrics.go                ✅ NEW: Metrics handling
├── loxilb-ebpf/
│   ├── common/
│   │   ├── sockproxy.c           ✅ Complete CHWBL + GPU-aware
│   │   ├── sockproxy.h           ✅ Full data structures
│   │   └── sockproxy_ktls.c      ✅ kTLS
│   └── kernel/
│       └── llb_kern_natlbfwd.c   ✅ NAT/LB kernel
├── catalogs/                     ✅ NEW: 5 YAML files
│   ├── default.yaml
│   ├── chat-interactive.yaml
│   ├── code-generation.yaml
│   ├── rag-longcontext.yaml
│   └── batch-inference.yaml
├── cmd/loxilb-metrics-agent/     ✅ NEW: Complete agent
│   ├── main.go
│   ├── collector_vllm.go
│   ├── collector_tgi.go
│   ├── collector_vllama.go
│   ├── pusher.go
│   ├── plugin.go
│   ├── config.yaml
│   └── docs/
├── gpu-tests/                    ✅ NEW: Testing infrastructure
│   ├── TEST_*.md (5 guides)
│   ├── MANUAL_TEST_GUIDE_*.md
│   ├── long_conversation_test.py
│   ├── run_3b_comparison.sh
│   └── rps/ (RPS testing)
└── docs/                         ✅ NEW: 40+ documentation files
    ├── GPU_AWARE_LB_DEVELOPER_GUIDE.md
    ├── 10_P1_CHWBL_Algorithm.md
    ├── 10_P2_Dynamic_Endpint.md
    ├── 10_P3_WRR.md
    └── claudedocs/ (implementation summaries)
```

---

## Migration Visual Roadmap

```
┌──────────────────────────────────────────────────────────────────┐
│                       CURRENT STATE                               │
│  feature/chwbl-gpu-integration branch                            │
│                                                                   │
│  ✅ Basic load balancing (RR, Hash, N-2)                        │
│  ✅ Endpoint state (GREEN/YELLOW/RED)                           │
│  ✅ Health probes                                                │
│  ✅ Conversation tracking                                        │
│  ✅ JSON parsing (jsmn)                                          │
│  ⚠️  CHWBL data structures (no algorithm)                       │
│  ❌ Catalogs                                                     │
│  ❌ Metrics agent                                                │
│  ❌ GPU-aware routing                                            │
└──────────────────────────────────────────────────────────────────┘
                         │
                         │ Week 1-2: Quick Wins
                         ↓
┌──────────────────────────────────────────────────────────────────┐
│                   PHASE 1: Infrastructure                         │
│                   Effort: 🟢 LOW (3-5 days)                      │
│                                                                   │
│  ✅ Add catalog system (copy 5 YAML files)                      │
│  ✅ Catalog loader in Go                                         │
│  ✅ Deploy metrics agent (build + systemd)                      │
│  ✅ Test metrics flow: vLLM → Agent → loxilb                    │
│                                                                   │
│  Result: GPU metrics available, catalogs loaded                  │
└──────────────────────────────────────────────────────────────────┘
                         │
                         │ Week 3-4: Core Algorithms
                         ↓
┌──────────────────────────────────────────────────────────────────┐
│                   PHASE 2: CHWBL Algorithm                        │
│                   Effort: 🔴 HIGH (1-2 weeks)                    │
│                                                                   │
│  ✅ Port chwbl_build_ring()                                      │
│  ✅ Port chwbl_ring_lookup()                                     │
│  ✅ Port chwbl_select_endpoint()                                 │
│  ✅ Port load tracking functions                                 │
│  ✅ Integration testing                                          │
│                                                                   │
│  Result: CHWBL selection mode working                            │
└──────────────────────────────────────────────────────────────────┘
                         │
                         │ Week 4-5: GPU Awareness
                         ↓
┌──────────────────────────────────────────────────────────────────┐
│                   PHASE 3: GPU-Aware Routing                      │
│                   Effort: 🔴 HIGH (1-2 weeks)                    │
│                                                                   │
│  ✅ Port route_llm_request_gpu_aware()                           │
│  ✅ Integrate catalog scoring                                    │
│  ✅ Add metrics staleness detection                              │
│  ✅ Test with real vLLM workers                                  │
│                                                                   │
│  Result: Full GPU-aware load balancing                           │
└──────────────────────────────────────────────────────────────────┘
                         │
                         │ Week 5-6: Validation
                         ↓
┌──────────────────────────────────────────────────────────────────┐
│                   PHASE 4: Testing & Docs                         │
│                   Effort: 🟢 LOW (5-8 days)                      │
│                                                                   │
│  ✅ Copy test suites (gpu-tests/)                               │
│  ✅ Run validation tests                                         │
│  ✅ RPS benchmarks                                               │
│  ✅ Copy documentation                                           │
│  ✅ Create migration guide                                       │
│                                                                   │
│  Result: Production-ready, tested, documented                    │
└──────────────────────────────────────────────────────────────────┘
                         │
                         │ COMPLETE
                         ↓
┌──────────────────────────────────────────────────────────────────┐
│                       TARGET STATE                                │
│  Full resource-aware capabilities                                │
│                                                                   │
│  ✅ All selection algorithms (RR, Hash, CHWBL, GPU-aware)       │
│  ✅ Catalog-based workload optimization                          │
│  ✅ Real-time GPU metrics integration                            │
│  ✅ Dynamic scoring and overload protection                      │
│  ✅ Conversation tracking with validation                        │
│  ✅ Comprehensive testing infrastructure                         │
│  ✅ Production-grade documentation                               │
│                                                                   │
│  Timeline: 4-6 weeks total                                       │
│  Risk: Medium (well-documented, tested in resource-aware)        │
│  ROI: High (optimal GPU utilization, better UX)                  │
└──────────────────────────────────────────────────────────────────┘
```

---

## Performance Impact Visualization

### Request Distribution

#### Current (Round Robin)
```
Time →
Worker 1: ████████████████████████  (25% - equal)
Worker 2: ████████████████████████  (25% - equal) ⚠️ Overloaded (Q=10)
Worker 3: ████████████████████████  (25% - equal)
Worker 4: ████████████████████████  (25% - equal)

Problem: Worker 2 is overloaded but still gets 25% of traffic
```

#### resource-aware (GPU-Aware)
```
Time →
Worker 1: ████████████████████████████████  (35% - healthy, low score)
Worker 2: ██████                            (7% - overloaded, high score)
Worker 3: ████████████████████████████      (33% - healthy, low score)
Worker 4: █████████████████████             (25% - moderate score)

Result: Traffic automatically shifts away from overloaded Worker 2
```

### Latency Distribution

#### Current (Round Robin)
```
P50:  120ms  ─────────────┤
P90:  250ms  ──────────────────────────┤
P95:  450ms  ────────────────────────────────────────┤
P99:  1200ms ─────────────────────────────────────────────────────────────────────────────────────────┤

Tail latency spikes when hitting overloaded workers
```

#### resource-aware (GPU-Aware)
```
P50:  110ms  ────────────┤
P90:  180ms  ──────────────────┤
P95:  220ms  ─────────────────────┤
P99:  380ms  ────────────────────────────────┤

Much tighter distribution - avoids overloaded workers
```

---

## Cost-Benefit Analysis

### Implementation Cost
```
Component                 Effort    Risk    Complexity
─────────────────────────────────────────────────────
Catalog System            1-2 days  🟢 Low  🟢 Simple (YAML)
Metrics Agent             2-3 days  🟢 Low  🟡 Medium (Go app)
CHWBL Algorithm           1-2 weeks 🔴 High 🔴 Complex (hash ring)
GPU-Aware Routing         1-2 weeks 🟡 Med  🔴 Complex (scoring)
Testing & Documentation   5-8 days  🟢 Low  🟢 Simple (scripts)
─────────────────────────────────────────────────────
TOTAL                     4-6 weeks 🟡 Med  🟡 Medium

Development Cost: ~$20K - $40K (1 senior engineer, 4-6 weeks)
```

### Expected Benefits
```
Metric                    Improvement  Annual Value (est.)
──────────────────────────────────────────────────────────
GPU Utilization           +15-25%      $50K - $100K savings
Tail Latency (P99)        -25-40%      Better UX, retention
Request Success Rate      +2-5%        Fewer retries
Operational Efficiency    +30%         Less manual tuning
Developer Productivity    +20%         Better observability
──────────────────────────────────────────────────────────

Annual Benefit: $70K - $150K (depending on scale)
ROI: 2x - 4x in first year
Payback Period: 3-6 months
```

---

For detailed analysis, see:
- **`RESOURCE_AWARE_DELTA_ANALYSIS.md`** - Complete technical analysis
- **`QUICK_DELTA_SUMMARY.md`** - 5-minute executive summary
