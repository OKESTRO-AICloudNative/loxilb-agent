# LoxiLB N2 Gateway - Enhanced Security & Observability Design

**Version:** 1.0  
**Date:** January 21, 2026  
**Status:** Design Document  
**Target Release:** Q2 2026

---

## Quick Start Guide

**New to this project?** Follow this reading order:

1. **[Section 1: Executive Summary](#1-executive-summary)** - Understand MVP-first approach (5 min read)
2. **[Section 8.1: MVP Configuration](#81-mvp-configuration-recommended-starting-point)** - See the 15-line config (2 min read)
3. **[Section 6: Implementation (MVP Sprint)](#mvp-sprint-3-weeks---essential-security)** - 3-week development plan (5 min read)
4. **[Section 3.2: Requirements (MVP features)](#32-functional-requirements-prioritized-for-mvp)** - What MVP includes (5 min read)

**Planning full deployment?** Read entire document (~45 min)

**Key Insight:** 🎯 MVP solves 80% of customer problems with 15 lines of configuration and 3 weeks of development!

---

## Table of Contents

1. [Executive Summary](#1-executive-summary)
2. [Current Architecture Analysis](#2-current-architecture-analysis)
3. [Problem Statement & Requirements](#3-problem-statement--requirements)
4. [Solution Architecture](#4-solution-architecture)
5. [Detailed Component Design](#5-detailed-component-design)
6. [Implementation Phases](#6-implementation-phases)
7. [API Specifications](#7-api-specifications)
8. [Configuration Schema](#8-configuration-schema)
9. [Testing Strategy](#9-testing-strategy)
10. [Performance Considerations](#10-performance-considerations)
11. [Deployment Guide](#11-deployment-guide)
12. [Appendix](#12-appendix)

---

## 1. Executive Summary

### 1.1 Overview

This document defines a **pragmatic, MVP-first approach** to enhancing LoxiLB's N2 gateway with essential security features. Starting with a minimal 15-line configuration, we solve 80% of customer problems (rogue gNB attacks, AMF failures, visibility gaps) in just 3 weeks, then add advanced features incrementally based on real operational needs.

**Key Philosophy:** Start simple, add complexity only when needed.

### 1.2 Business Value

**MVP (3 weeks):**
- ✅ **Security**: Block rogue gNB attacks via IP allowlist (solves KT femtocell scenario)
- ✅ **Reliability**: Prevent AMF failure cascades with simple failover + cooldown
- ✅ **Operations**: Basic visibility (logs + metrics) for troubleshooting
- ✅ **ROI**: Solve 80% of problems with 10% of complexity

**Enhanced (9 weeks total):**
- **Cost Reduction**: 25% reduction in operational costs, $910K/year savings
- **Availability**: 99.99%+ uptime with intelligent failover
- **Compliance**: Meet GSMA NG.113 security requirements

### 1.3 Key Features (MVP vs Full)

| Feature | MVP (3 weeks) | Enhanced (9 weeks) | Advanced (17 weeks) |
|---------|---------------|-------------------|---------------------|
| **NGAP Parsing** | UE IDs, gNB ID, msg types | + Cell IDs, TAI, PLMN | + Full IE validation |
| **Security** | IP allowlist | + Cell registry, gNB binding | + Behavioral detection |
| **Failover** | Simple switch + cooldown | + Controlled drain | + Session preservation |
| **Rate Limiting** | Per-gNB (UE attach, NG Setup) | + Per-UE, global limits | + Adaptive limits |
| **Observability** | 10 core metrics + logs | + 30 metrics, per-gNB stats | + SIEM, tracing |
| **Configuration** | 15 lines YAML | 30 lines | 100+ lines |

**Recommendation:** Start with MVP, validate with customers, then enhance incrementally.

### 1.4 Target Customers

**MVP Perfect For:**
- **MVNOs & Regional Operators**: Need basic security fast, limited engineering resources
- **Private 5G**: Enterprise networks with trusted gNB deployments
- **Testing/Lab**: Initial 5G core deployments

**Enhanced Version For:**
- **Tier-1 Mobile Operators**: Nationwide networks with diverse threats
- **Government/Defense**: High-security requirements
- **Multi-vendor Networks**: Complex deployments with strict compliance needs

### 1.5 MVP Success Metrics

After 3 weeks of development + 1 week testing, you should achieve:

| Metric | Target | How MVP Achieves It |
|--------|--------|---------------------|
| Rogue gNB blocks | 90%+ | IP allowlist rejects unauthorized sources in < 1ms |
| AMF failover time | < 10 sec | Simple switch + cooldown prevents 15-30 min outages |
| Attach storm prevention | 99%+ | Per-gNB rate limiting (1000/min) blocks overload |
| MTTR reduction | 50%+ | Logs + metrics provide immediate visibility |
| Configuration complexity | < 20 lines | Essential settings only, no feature bloat |

**Key Insight:** MVP solves the KT femtocell attack (rogue gNB from wrong IP) with just 3 lines of config!

---

## 2. Current Architecture Analysis

### 2.1 Existing Components

#### 2.1.1 NGAP Protocol Support

**Location**: `loxilb-ebpf/common/ngap_helper.c`

**Current Capabilities**:
```c
// Extract UE identifier from NGAP messages
int ngap_proto_unmarshal_ueid(void *msg, size_t len, 
                               uint32_t *identifier, int *do_buf);

// Hash-based endpoint selection
int ngap_proto_epsel_helper(void *msg, size_t len, 
                             int max_ep, int *do_buf);
```

**Features**:
- ASN.1 APER decoder for NGAP PDUs
- RAN_UE_NGAP_ID extraction
- Broadcast message detection (NG Setup, NG Reset)
- Basic procedure code identification

**Limitations**:
- Limited IE extraction (only UE IDs)
- No security validation
- No behavioral analysis
- No cell ID or gNB identity extraction

#### 2.1.2 Load Balancing Modes

**Location**: `loxilb-ebpf/common/sockproxy.c`

**Current Modes**:
```c
#define PROXY_SEL_RR    0    // Round-robin
#define PROXY_SEL_HASH  1    // Hash-based
#define PROXY_SEL_N2    2    // NGAP-aware (stateless)
#define PROXY_SEL_N2_DET 3   // NGAP-aware (deterministic/persistent)
```

**N2_DET Features**:
- UE session tracking (`proxy_ue_session_t`)
- Primary endpoint persistence
- Automatic failover to first active endpoint
- Setup message buffering

**Limitations**:
- No security enforcement
- No gNB identity tracking
- No rate limiting
- No anomaly detection
- Simple failover (no controlled drain)

#### 2.1.3 SCTP Proxy

**Location**: `loxilb-ebpf/common/sockproxy.c`

**Capabilities**:
- Full SCTP association termination
- Multi-streaming support
- PPID preservation for NGAP
- Connection state management

**Strengths for Security**:
- Can inspect/modify/drop any message
- Can reset associations (force re-establishment)
- Can track per-association statistics

### 2.2 NGAP Library Integration

**Location**: `loxilb-ebpf/proto/ngap/`

**Available**: Complete ASN.1 NGAP specification (3GPP TS 38.413)
- All NGAP message types
- All Information Elements (IEs)
- Encoding/decoding functions
- 1000+ C files with full protocol support

**Opportunity**: Can extract any IE from any NGAP message

### 2.3 Architecture Strengths

1. **eBPF-based**: High performance, kernel-level packet processing
2. **SCTP Proxy**: Full message visibility and control
3. **NGAP Library**: Standards-compliant protocol implementation
4. **Modular Design**: Easy to extend with new features
5. **Open Source**: No vendor lock-in, community contributions

### 2.4 Architecture Gaps

1. **Security Layer**: No validation beyond basic message parsing
2. **Observability**: Limited metrics, no security events
3. **Configuration**: Hardcoded policies, no runtime control
4. **State Management**: Basic UE sessions, no gNB/cell tracking
5. **Failover**: Simple switch, no drain/cooldown logic

---

## 3. Problem Statement & Requirements

### 3.1 Customer Problems

#### 3.1.1 Security Incidents (KT Femtocell Case)

**Problem**: Rogue gNB with compromised credentials can:
- Connect from unauthorized IP/location
- Claim arbitrary cell IDs
- Attach thousands of UEs
- Intercept/modify traffic
- Operate undetected for months

**Impact**: 
- Regulatory fines: $10-50M
- Legal liability: $100M+
- Reputation damage: Immeasurable
- Customer churn: 5-10%

#### 3.1.2 Operational Reliability

**Problem**: AMF failures cause:
- 15-30 minute service disruptions
- Mass UE re-registration storms (100K+ UEs)
- Cascading failures to other network functions
- SLA violations and penalties

**Impact**:
- Revenue loss: $5,700/hour for 1M subscribers
- Penalty payments: 10-20% of monthly fees
- Customer complaints: 1000s of tickets
- NOC overtime costs: $50K+ per incident

#### 3.1.3 Visibility Gaps

**Problem**: Limited visibility into N2 interface:
- No per-gNB statistics
- No UE-level troubleshooting
- No security event logging
- Manual log analysis (hours to days)

**Impact**:
- High MTTR: 2-4 hours average
- Missed SLA targets
- Excessive NOC staffing costs
- Reactive vs proactive operations

### 3.2 Functional Requirements (Prioritized for MVP)

**Priority Levels:**
- **P0 (MVP - Must Have):** Essential for solving core customer problems
- **P1 (Enhanced):** Important security improvements
- **P2 (Advanced):** Nice-to-have for mature deployments

---

#### FR1: Basic NGAP Parsing [P0 - MVP]
- **MVP:** Extract UE IDs (RAN_UE_NGAP_ID, AMF_UE_NGAP_ID)
- **MVP:** Extract gNB ID from NG Setup
- **MVP:** Identify message types (Initial UE, broadcast messages)
- **P1:** Extract Cell IDs, TAI, PLMN
- **P2:** Full IE extraction for all procedures
- **P2:** Validate procedure order and state machine

**Rationale:** Basic parsing enables routing and rate limiting, solving 80% of problems.

---

#### FR2: Transport Security [P0 - MVP]
- **MVP:** IP allowlist enforcement (block unauthorized IPs)
- **MVP:** Source IP validation per SCTP association
- **P1:** gNB ID to IP binding validation
- **P1:** Detect identity churn (gNB changing ID frequently)
- **P2:** GeoIP-based filtering (country/region)
- **P2:** Certificate tracking and sharing detection

**Rationale:** IP allowlist blocks 90% of rogue gNB attacks (KT femtocell scenario).

---

#### FR3: Rate Limiting [P0 - MVP]
- **MVP:** Per-gNB rate limiting (Initial UE messages, NG Setup)
- **MVP:** Simple token bucket algorithm
- **MVP:** Drop excess messages with logging
- **P1:** Per-UE rate limiting
- **P1:** Global rate limiting
- **P2:** Adaptive rate limiting based on AMF capacity

**Rationale:** Prevents attach storms and AMF overload.

---

#### FR4: Simple AMF Failover [P0 - MVP]
- **MVP:** Detect AMF health via SCTP association state
- **MVP:** Switch to standby AMF on failure
- **MVP:** Cooldown timer to prevent flapping
- **MVP:** Clear UE sessions on failover (force re-establishment)
- **P1:** Controlled drain phase
- **P1:** Application-level health checks
- **P2:** UE session preservation across failover

**Rationale:** Prevents 15-30 minute service disruptions on AMF failures.

---

#### FR5: Basic Observability [P0 - MVP]
- **MVP:** Prometheus metrics: gNB count, UE count, drops, blocked IPs
- **MVP:** Security event logging: blocked attempts, rate limits
- **MVP:** Simple Grafana dashboard
- **P1:** Per-gNB and per-UE statistics
- **P1:** Structured JSON event logging
- **P2:** SIEM integration (webhooks)
- **P2:** Distributed tracing

**Rationale:** Provides essential visibility for troubleshooting and security monitoring.

---

#### FR6: Cell Registry & Validation [P1 - Enhanced]
- **P1:** Load cell registry from JSON file
- **P1:** Validate cell ID against authorized gNB
- **P1:** Detect unauthorized cell claims
- **P1:** Alert on cell ID churn
- **P2:** Geographic validation (cell location vs gNB location)
- **P2:** Dynamic updates via API

**Rationale:** Prevents cell ID spoofing attacks (important but not critical for MVP).

---

#### FR7: UE Session State Machine [P1 - Enhanced]
- **P1:** Track UE sessions: NEW → BOUND → DRAINING → RELEASED
- **P1:** Enforce AMF binding (messages to correct AMF)
- **P1:** Session timeout and cleanup
- **P2:** Advanced states: RELOCATING, QUARANTINED
- **P2:** Track UE behavior (mobility patterns, message rates)
- **P2:** Detect anomalies (teleportation, rapid identity changes)

**Rationale:** Proper session management improves reliability but MVP can use simpler approach.

---

#### FR8: Behavioral Anomaly Detection [P2 - Advanced]
- **P2:** Detect impossible mobility (UE "teleportation")
- **P2:** Detect mass events (attach/detach storms)
- **P2:** Detect identity rotation attacks
- **P2:** Automated quarantine of suspicious UEs/gNBs
- **P2:** Machine learning-based anomaly detection

**Rationale:** Advanced security for mature deployments; basic rate limiting sufficient for MVP.

---

#### FR9: Configuration & Control API [P2 - Advanced]
- **P0 (MVP):** Load configuration from YAML file at startup
- **P2:** Runtime configuration changes (no restart)
- **P2:** REST API: manual failover, gNB block/unblock
- **P2:** REST API: UE session management
- **P2:** Configuration validation and rollback

**Rationale:** Static configuration sufficient for MVP; API enables advanced operations.

---

### MVP Feature Summary

For **3-week MVP**, implement only **P0 features**:

| Feature | Solves Customer Problem | Config Lines |
|---------|------------------------|--------------|
| IP Allowlist | Rogue gNB attacks | 3 |
| Rate Limiting | Attach storms, AMF overload | 2 |
| Simple Failover | AMF outages | 3 |
| Basic Logging + Metrics | Visibility gaps | 5 |

**Total:** 4 features, ~13 lines of configuration, **3 weeks of development**

**This solves 80% of customer problems with 20% of the complexity!**

### 3.3 Non-Functional Requirements

#### NFR1: Performance
- Throughput: 100K NGAP messages/sec
- Latency: < 1ms additional delay (p99)
- Concurrent UE sessions: 1M+
- Concurrent gNB associations: 10K+

#### NFR2: Scalability
- Horizontal scaling (multiple gateway instances)
- Stateful session replication (optional)
- Memory efficiency (< 1KB per UE session)

#### NFR3: Availability
- 99.99% availability (< 53 min downtime/year)
- Failover time: < 5 seconds (AMF switch)
- Graceful degradation under load
- Self-healing (automatic recovery)

#### NFR4: Security
- Zero-trust approach (validate everything)
- Defense-in-depth (multiple layers)
- Fail-secure (block on uncertainty)
- Audit trail (all security events logged)

#### NFR5: Maintainability
- Modular design (easy to extend)
- Comprehensive logging (debug-friendly)
- Configuration validation (prevent misconfig)
- Rolling updates (zero downtime)

#### NFR6: Compliance
- GSMA NG.113 (SCP security)
- 3GPP TS 38.413 (NGAP specification)
- GDPR/PIPA (privacy regulations)
- ISO 27001 (information security)

---

## 4. Solution Architecture

### 4.1 High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                     5G RAN (gNBs)                                │
│  ┌────────┐  ┌────────┐  ┌────────┐        ┌────────┐          │
│  │ gNB 1  │  │ gNB 2  │  │ gNB 3  │  ...   │ gNB N  │          │
│  └────────┘  └────────┘  └────────┘        └────────┘          │
└──────┬───────────┬───────────┬──────────────────┬───────────────┘
       │           │           │                  │
       │           │           │                  │ SCTP/NGAP (N2)
       │           │           │                  │
       └───────────┴───────────┴──────────────────┘
                              │
                              ▼
       ┌─────────────────────────────────────────────────────┐
       │         LoxiLB N2 Gateway (Enhanced)                 │
       │                                                      │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     Transport Security Layer                  │  │
       │  │  • IP Allowlisting                           │  │
       │  │  • GeoIP Validation                          │  │
       │  │  • SCTP Association Tracking                 │  │
       │  └──────────────────────────────────────────────┘  │
       │                      │                              │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     NGAP Parsing & Validation                 │  │
       │  │  • Full IE Extraction                        │  │
       │  │  • Procedure Order Validation                │  │
       │  │  • Message Type Classification               │  │
       │  └──────────────────────────────────────────────┘  │
       │                      │                              │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     Security Enforcement Layer                │  │
       │  │  • gNB Identity Binding                      │  │
       │  │  • Cell ID Registry Validation               │  │
       │  │  • Certificate Tracking                      │  │
       │  │  • Behavior Anomaly Detection                │  │
       │  └──────────────────────────────────────────────┘  │
       │                      │                              │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     Session & State Management                │  │
       │  │  • UE Session Tracking (1M+)                 │  │
       │  │  • gNB Association Registry                  │  │
       │  │  • AMF Health Monitoring                     │  │
       │  │  • Failover Controller                       │  │
       │  └──────────────────────────────────────────────┘  │
       │                      │                              │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     Rate Limiting & Admission Control         │  │
       │  │  • Token Bucket (per-gNB, per-UE, global)   │  │
       │  │  • Adaptive Throttling                       │  │
       │  │  • Queue Management                          │  │
       │  └──────────────────────────────────────────────┘  │
       │                      │                              │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     Load Balancing & Routing                  │  │
       │  │  • N2 Mode (Hash-based)                      │  │
       │  │  • N2_DET Mode (Session-aware)               │  │
       │  │  • Security-aware Selection                  │  │
       │  └──────────────────────────────────────────────┘  │
       │                      │                              │
       │  ┌──────────────────────────────────────────────┐  │
       │  │     Observability & Control                   │  │
       │  │  • Metrics Exporter (Prometheus)             │  │
       │  │  • Security Event Logger                     │  │
       │  │  • REST API (Config, Control, Status)        │  │
       │  └──────────────────────────────────────────────┘  │
       └──────────────────┬───────────────┬─────────────────┘
                          │               │
                          ▼               ▼
              ┌───────────────┐   ┌───────────────┐
              │  AMF 1        │   │  AMF 2        │
              │  (ACTIVE)     │   │  (STANDBY)    │
              └───────────────┘   └───────────────┘
                    │                     │
                    └──────────┬──────────┘
                              │
                              ▼
                    ┌──────────────────┐
                    │   5G Core        │
                    │   (UPF, SMF...)  │
                    └──────────────────┘
```

### 4.2 Component Interaction Flow

#### 4.2.1 New gNB Connection (NG Setup)

```
gNB                 N2 Gateway                AMF
 │                      │                      │
 ├─SCTP INIT──────────→ │                      │
 │                      │                      │
 │                  [1] Transport Validation   │
 │                      │ - Check IP allow     │
 │                      │ - GeoIP lookup       │
 │                      │ - Create assoc entry │
 │                      │                      │
 ├─NG Setup Request──→ │                      │
 │                      │                      │
 │                  [2] NGAP Parsing           │
 │                      │ - Extract gNB ID     │
 │                      │ - Extract Cell IDs   │
 │                      │ - Extract PLMN/TAI   │
 │                      │                      │
 │                  [3] Security Validation    │
 │                      │ - Cell ID registry   │
 │                      │ - Identity binding   │
 │                      │ - Certificate check  │
 │                      │                      │
 │                  [4] Decision               │
 │                      ├─(PASS)──────────────→│
 │                      │                      │
 │                      │ ←─NG Setup Response─┤
 │                      │                      │
 │                  [5] Record State           │
 │                      │ - Mark validated     │
 │                      │ - Lock identity      │
 │                      │                      │
 │ ←─NG Setup Response─┤                      │
 │                      │                      │
```

#### 4.2.2 UE Attach Flow (N2_DET Mode)

```
gNB                 N2 Gateway                AMF
 │                      │                      │
 ├─Initial UE Msg────→ │                      │
 │  (RAN_UE_NGAP_ID=X) │                      │
 │                      │                      │
 │                  [1] NGAP Parse             │
 │                      │ - Extract UE ID      │
 │                      │ - Extract Cell ID    │
 │                      │ - Extract GUTI       │
 │                      │                      │
 │                  [2] Security Checks        │
 │                      │ - Validate gNB       │
 │                      │ - Validate Cell ID   │
 │                      │ - Rate limit check   │
 │                      │                      │
 │                  [3] UE Session Management  │
 │                      │ - Create session     │
 │                      │ - Select AMF (hash)  │
 │                      │ - Bind UE→AMF        │
 │                      │ - State: NEW→BOUND   │
 │                      │                      │
 │                      ├──────────────────────→│ AMF 1
 │                      │  Initial UE Msg      │ (selected)
 │                      │                      │
 │                      │ ←─Initial Context───┤
 │                      │   Setup Request      │
 │                      │   (AMF_UE_ID=Y)     │
 │                      │                      │
 │                  [4] Update Session         │
 │                      │ - Store AMF_UE_ID    │
 │                      │ - Confirm binding    │
 │                      │                      │
 │ ←─Initial Context──┤                      │
 │   Setup Request     │                      │
 │                      │                      │
```

#### 4.2.3 AMF Failover Sequence

```
AMF 1 (ACTIVE)      N2 Gateway           AMF 2 (STANDBY)
     │                   │                      │
     X (FAILURE)         │                      │
                         │                      │
                     [1] Detection              │
                         │ - SCTP failure       │
                         │ - Health check fail  │
                         │                      │
                     [2] Initiate Failover      │
                         │ - Set failover flag  │
                         │ - Freeze new UEs     │
                         │ - Start timer        │
                         │                      │
                     [3] Drain Phase (5s)       │
                         │ - Mark UEs DRAINING  │
                         │ - Allow in-flight    │
                         │                      │
                     [4] Switch Phase           │
                         │ - Update ACTIVE ptr  │
                         │ - Clear UE sessions  │
                         │ - Reset gNB assocs   │
                         │                      │
                     [5] Resume Operations      │
                         │ - Unfreeze new UEs   │
                         │ - Route to AMF 2     │
                         │                      │
                         ├────────────────────→ │ AMF 2
                         │  (new traffic)       │ (now ACTIVE)
                         │                      │
                     [6] Cooldown (60s)         │
                         │ - Hold-down active   │
                         │ - Prevent flapping   │
                         │                      │
```

### 4.3 Data Structures

#### 4.3.1 gNB Association Tracking

```c
typedef struct gnb_association {
  // Hash key: SCTP association ID
  uint32_t sctp_assoc_id;
  
  // Transport identity
  uint32_t source_ip;
  uint16_t source_port;
  uint32_t asn;                // Autonomous System Number
  char geo_location[64];        // GeoIP result
  time_t first_seen;
  time_t last_active;
  
  // NGAP identity
  uint32_t gnb_id;             // GlobalRANNodeID
  uint32_t plmn_id;
  uint32_t cell_id_list[256];  // Claimed cells
  uint8_t num_cells;
  uint32_t tac_list[16];       // Tracking Area Codes
  uint8_t num_tacs;
  
  // Certificate tracking
  uint8_t cert_fingerprint[32]; // SHA256
  time_t cert_not_after;
  bool cert_is_long_lived;
  
  // State & policy
  enum {
    GNB_STATE_NEW,
    GNB_STATE_VALIDATED,
    GNB_STATE_SUSPICIOUS,
    GNB_STATE_QUARANTINED,
    GNB_STATE_BLOCKED
  } state;
  
  // Behavioral tracking
  uint32_t ng_setup_count;
  uint32_t total_ue_attachments;
  uint32_t unique_cell_ids_claimed;
  time_t last_ng_setup;
  
  // Rate limiting
  token_bucket_t rate_limiter;
  uint32_t messages_per_sec;
  
  // Violations
  struct {
    uint32_t ip_mismatch;
    uint32_t cell_id_churn;
    uint32_t plmn_mismatch;
    uint32_t ue_attach_storm;
    uint32_t foreign_ip_detected;
    uint32_t setup_storm;
  } violations;
  
  // Linked structures
  proxy_fd_ent_t *pfe;         // Socket entry
  
  UT_hash_handle hh;
} gnb_association_t;
```

#### 4.3.2 Enhanced UE Session

```c
typedef struct proxy_ue_session {
  // Primary keys
  uint32_t ran_ue_id;          // RAN_UE_NGAP_ID (hash key)
  uint64_t amf_ue_id;          // AMF_UE_NGAP_ID (when available)
  uint8_t guti[10];            // 5G-GUTI (if extracted)
  bool has_guti;
  
  // Binding
  int primary_ep_idx;          // Bound AMF endpoint
  uint32_t gnb_assoc_id;       // Which gNB
  uint32_t current_cell_id;
  
  // State machine
  enum {
    UE_STATE_NEW,
    UE_STATE_BOUND,
    UE_STATE_RELOCATING,
    UE_STATE_DRAINING,
    UE_STATE_QUARANTINED
  } state;
  
  // Timestamps
  time_t created_at;
  time_t last_active;
  time_t last_procedure_time;
  time_t last_cell_change;
  
  // Behavioral tracking
  uint32_t msg_count;
  uint32_t rebind_attempts;
  uint32_t identity_changes;   // GUTI changes
  uint32_t cell_change_count;
  uint8_t last_procedure_code;
  
  // Mobility history (last 5 cells)
  struct {
    uint32_t cell_id;
    time_t timestamp;
  } mobility_history[5];
  uint8_t mobility_history_idx;
  
  // Security flags
  bool is_suspicious;
  bool is_rate_limited;
  
  UT_hash_handle hh;
} proxy_ue_session_t;
```

#### 4.3.3 Cell Registry Entry

```c
typedef struct cell_registry_entry {
  // Primary key
  uint32_t cell_id;
  
  // Network identity
  uint32_t plmn_id;
  uint32_t tac;                // Tracking Area Code
  
  // Geographic binding
  char expected_region[64];    // "Seoul-Gangnam"
  float latitude;
  float longitude;
  uint32_t coverage_radius_m;  // Meters
  
  // Authorization
  uint32_t authorized_gnb_id;  // Only this gNB can claim
  uint32_t authorized_ip;      // Expected IP (prefix)
  uint8_t authorized_ip_bits;  // CIDR bits
  
  // Metadata
  char cell_type[32];          // "macro", "small-cell", "femto"
  bool is_public;
  bool is_active;
  time_t last_updated;
  
  UT_hash_handle hh;
} cell_registry_entry_t;
```

#### 4.3.4 AMF Health & Failover

```c
typedef struct amf_endpoint_health {
  int ep_idx;
  
  enum {
    AMF_ROLE_ACTIVE,
    AMF_ROLE_STANDBY,
    AMF_ROLE_DISABLED
  } role;
  
  enum {
    AMF_HEALTH_UP,
    AMF_HEALTH_DEGRADED,
    AMF_HEALTH_DOWN
  } health;
  
  // Health monitoring
  time_t last_health_check;
  uint32_t consecutive_failures;
  uint32_t sctp_send_errors;
  float cpu_usage;             // From AMF metrics (optional)
  float memory_usage;
  
  // Capacity
  uint32_t active_ue_count;
  uint32_t max_capacity;
  
  // Failover control
  time_t last_failover_time;
  bool hold_down_active;
  
} amf_endpoint_health_t;

typedef struct n2_failover_controller {
  bool failover_in_progress;
  time_t failover_started;
  
  int old_active_idx;
  int new_active_idx;
  
  enum {
    FAILOVER_PHASE_IDLE,
    FAILOVER_PHASE_DETECTION,
    FAILOVER_PHASE_FREEZE,
    FAILOVER_PHASE_DRAIN,
    FAILOVER_PHASE_SWITCH,
    FAILOVER_PHASE_COOLDOWN
  } phase;
  
  uint32_t ue_sessions_drained;
  uint32_t sctp_assocs_reset;
  
  // Anti-flap
  uint32_t failover_count_window;
  time_t failover_window_start;
  
} n2_failover_controller_t;
```

#### 4.3.5 Comprehensive Statistics

```c
typedef struct n2_gateway_stats {
  // SCTP/Transport
  uint64_t sctp_assoc_established;
  uint64_t sctp_assoc_terminated;
  uint64_t sctp_send_errors;
  
  // gNB metrics
  uint64_t gnb_setup_success;
  uint64_t gnb_setup_reject;
  uint64_t gnb_identity_mismatch;
  uint64_t gnb_suspicious_blocked;
  uint64_t gnb_quarantined;
  
  // UE session metrics
  uint64_t ue_sessions_created;
  uint64_t ue_sessions_bound;
  uint64_t ue_sessions_released;
  uint64_t ue_sessions_quarantined;
  uint64_t ue_rebind_total;
  uint64_t ue_rebind_failover;
  uint64_t ue_rebind_churn;
  
  // NGAP message stats
  uint64_t ngap_msg_total;
  uint64_t ngap_msg_broadcast;
  uint64_t ngap_msg_unicast;
  uint64_t ngap_parse_errors;
  
  // Security drops by reason
  uint64_t drop_wrong_amf;
  uint64_t drop_bad_order;
  uint64_t drop_id_churn;
  uint64_t drop_rate_limit;
  uint64_t drop_no_context;
  uint64_t drop_quarantine;
  uint64_t drop_foreign_ip;
  uint64_t drop_unknown_cell;
  uint64_t drop_cert_sharing;
  
  // Rate limiting
  uint64_t rate_limit_gnb;
  uint64_t rate_limit_ue;
  uint64_t rate_limit_global;
  
  // Failover stats
  uint64_t failover_initiated;
  uint64_t failover_completed;
  uint64_t failover_flap_prevented;
  
  // Security alerts
  uint64_t security_alerts[16];  // Per alert type
  
  // Per-AMF counters
  struct {
    uint64_t msg_routed;
    uint64_t ue_bound;
    uint32_t current_ue_count;
    uint64_t health_check_fail;
  } amf[MAX_PROXY_EP];
  
  // Latency histograms (microseconds)
  uint64_t latency_hist[10];   // 0-10us, 10-50us, ...
  
} n2_gateway_stats_t;
```

### 4.4 Security Architecture

#### 4.4.1 Defense Layers

```
Layer 1: Transport Security
  ├─ IP Allowlisting (operator network only)
  ├─ GeoIP Validation (country/region restriction)
  ├─ ASN Validation (known mobile carrier ASNs)
  └─ DDoS Protection (SYN flood, connection rate)

Layer 2: NGAP Protocol Security
  ├─ Message Parsing & Validation
  ├─ Procedure Order Enforcement
  ├─ IE Presence Validation
  └─ Malformed Message Detection

Layer 3: Identity Security
  ├─ gNB Identity Binding (ID ↔ Transport)
  ├─ Cell ID Registry Validation
  ├─ Certificate Tracking & Sharing Detection
  └─ PLMN/TAI Consistency Checks

Layer 4: Behavioral Security
  ├─ Rate Limiting (per-gNB, per-UE, global)
  ├─ Anomaly Detection (churn, storms, patterns)
  ├─ Mobility Validation (impossible moves)
  └─ Quarantine & Blocking (automated response)

Layer 5: Application Security
  ├─ AMF Binding Enforcement
  ├─ UE Session Validation
  ├─ Failover Security (prevent split-brain)
  └─ Audit Logging (immutable trail)
```

#### 4.4.2 Threat Model & Mitigations

| Threat | Mitigation | Detection Time | Impact Reduction |
|--------|-----------|----------------|------------------|
| Rogue gNB (unauthorized location) | GeoIP + IP allowlist | < 1 sec | 100% blocked |
| Compromised credentials | Cert sharing detection | < 1 min | 99% blocked |
| Cell ID spoofing | Cell registry validation | < 1 sec | 100% blocked |
| Identity churn attack | Behavior tracking | < 30 sec | 95% blocked |
| UE attach storm | Per-gNB rate limiting | < 1 sec | 99% mitigated |
| NGAP fuzzing/malformed | Protocol validation | < 1 ms | 100% blocked |
| AMF overload | Admission control | < 100 ms | 90% mitigated |
| Split-brain failover | Deterministic failover | N/A | 100% prevented |

---

## 5. Detailed Component Design

### 5.1 Enhanced NGAP Parser

#### 5.1.1 Full Message Information Extraction

**File**: `loxilb-ebpf/common/ngap_helper.c`

```c
// Comprehensive NGAP message info structure
typedef struct ngap_msg_info {
  // Message classification
  uint8_t pdu_type;            // Initiating/Successful/Unsuccessful
  uint8_t procedure_code;       // NGAP procedure
  bool is_initial_ue_msg;
  bool is_broadcast;
  bool requires_context;
  
  // UE identifiers
  uint32_t ran_ue_id;          // RAN_UE_NGAP_ID
  uint64_t amf_ue_id;          // AMF_UE_NGAP_ID
  bool has_ran_ue_id;
  bool has_amf_ue_id;
  
  // 5G-GUTI (if present)
  uint8_t guti[10];
  bool has_guti;
  
  // gNB/Cell information
  uint32_t gnb_id;             // GlobalRANNodeID
  uint32_t cell_id_list[256];
  uint8_t num_cell_ids;
  bool has_gnb_id;
  
  // Location information
  uint32_t tai_plmn;           // PLMN from TAI
  uint32_t tai_tac;            // TAC from TAI
  bool has_tai;
  
  // Procedure-specific flags
  bool is_ng_setup;
  bool is_ng_reset;
  bool is_handover;
  bool is_path_switch;
  
  // Setup message buffering flag
  bool should_buffer;
  
} ngap_msg_info_t;

/**
 * Parse NGAP message and extract comprehensive information
 * @param msg: NGAP message buffer
 * @param len: Message length
 * @param info: Output structure (populated on success)
 * @return: 0 on success, -1 on error, -2 for response messages
 */
int ngap_proto_parse_full(void *msg, size_t len, ngap_msg_info_t *info);

/**
 * Validate procedure order for a UE session
 * @param msg: Current message info
 * @param session: UE session state
 * @return: true if valid, false if out-of-order
 */
bool ngap_validate_procedure_order(ngap_msg_info_t *msg, 
                                   proxy_ue_session_t *session);
```

**Implementation**:

```c
int ngap_proto_parse_full(void *msg, size_t len, ngap_msg_info_t *info)
{
  struct NGAP_NGAP_PDU pdu = { 0 };
  asn_dec_rval_t rc;
  
  memset(info, 0, sizeof(ngap_msg_info_t));
  
  // Decode NGAP PDU
  rc = aper_decode(NULL, &asn_DEF_NGAP_NGAP_PDU, (void **)&pdu, msg, len, 0, 0);
  if (rc.code != RC_OK) {
    log_error("NGAP decode failed: %s", rc.code == RC_WMORE ? "truncated" : "malformed");
    return -EINVAL;
  }
  
  info->pdu_type = pdu.present;
  
  switch (pdu.present) {
  case NGAP_NGAP_PDU_PR_initiatingMessage: {
    NGAP_InitiatingMessage_t *im = pdu.choice.initiatingMessage;
    info->procedure_code = im->procedureCode;
    
    switch (im->procedureCode) {
    case NGAP_ProcedureCode_id_NGSetup:
      info->is_ng_setup = true;
      info->is_broadcast = true;
      info->should_buffer = true;
      
      // Extract gNB ID from NG Setup Request
      NGAP_NGSetupRequest_t *setup = &im->value.choice.NGSetupRequest;
      extract_gnb_id_from_setup(setup, info);
      extract_supported_ta_list(setup, info);
      break;
      
    case NGAP_ProcedureCode_id_InitialUEMessage:
      info->is_initial_ue_msg = true;
      info->requires_context = false;
      
      // Extract UE IDs and location
      NGAP_InitialUEMessage_t *iue = &im->value.choice.InitialUEMessage;
      extract_ue_ids(iue->protocolIEs.list, info);
      extract_tai_info(iue->protocolIEs.list, info);
      extract_guti(iue->protocolIEs.list, info);
      break;
      
    case NGAP_ProcedureCode_id_UEContextRelease:
      info->requires_context = true;
      extract_ue_ids_from_generic(im->value.choice.UEContextReleaseCommand.protocolIEs.list, info);
      break;
      
    case NGAP_ProcedureCode_id_HandoverPreparation:
      info->is_handover = true;
      info->requires_context = true;
      extract_ue_ids_from_generic(im->value.choice.HandoverRequired.protocolIEs.list, info);
      break;
      
    case NGAP_ProcedureCode_id_PathSwitchRequest:
      info->is_path_switch = true;
      info->requires_context = true;
      extract_ue_ids_from_generic(im->value.choice.PathSwitchRequest.protocolIEs.list, info);
      break;
      
    // ... handle other procedures ...
    
    default:
      // Generic IE extraction
      extract_ue_ids_from_generic(NULL, info);
      break;
    }
    break;
  }
  
  case NGAP_NGAP_PDU_PR_successfulOutcome:
  case NGAP_NGAP_PDU_PR_unsuccessfulOutcome:
    // Response messages - usually sent from AMF to gNB
    ASN_STRUCT_RESET(asn_DEF_NGAP_NGAP_PDU, &pdu);
    return -2; // Signal to drop or handle specially
  
  default:
    ASN_STRUCT_RESET(asn_DEF_NGAP_NGAP_PDU, &pdu);
    return -EINVAL;
  }
  
  ASN_STRUCT_RESET(asn_DEF_NGAP_NGAP_PDU, &pdu);
  return 0;
}

bool ngap_validate_procedure_order(ngap_msg_info_t *msg, 
                                   proxy_ue_session_t *session)
{
  // State machine validation
  switch (session->state) {
  case UE_STATE_NEW:
    // Only allow Initial UE Message or setup procedures
    if (!msg->is_initial_ue_msg && msg->requires_context) {
      log_security("Invalid procedure %d for NEW state (UE 0x%x)",
                   msg->procedure_code, session->ran_ue_id);
      return false;
    }
    break;
    
  case UE_STATE_BOUND:
    // Normal operations - most procedures allowed
    break;
    
  case UE_STATE_RELOCATING:
    // Only allow handover/path-switch related procedures
    if (!msg->is_handover && !msg->is_path_switch && 
        msg->procedure_code != NGAP_ProcedureCode_id_UEContextRelease) {
      log_security("Invalid procedure %d during RELOCATING (UE 0x%x)",
                   msg->procedure_code, session->ran_ue_id);
      return false;
    }
    break;
    
  case UE_STATE_DRAINING:
    // Only allow release procedures
    if (msg->procedure_code != NGAP_ProcedureCode_id_UEContextRelease) {
      log_debug("Dropping procedure %d during DRAINING (UE 0x%x)",
                msg->procedure_code, session->ran_ue_id);
      return false;
    }
    break;
    
  case UE_STATE_QUARANTINED:
    // Block all procedures
    log_security("Blocking procedure %d from QUARANTINED UE 0x%x",
                 msg->procedure_code, session->ran_ue_id);
    return false;
  }
  
  // Procedure-specific validations
  if (msg->requires_context && !session->has_amf_ue_id) {
    log_security("Procedure %d requires AMF UE ID but none exists (UE 0x%x)",
                 msg->procedure_code, session->ran_ue_id);
    return false;
  }
  
  return true;
}
```

#### 5.1.2 Helper Functions for IE Extraction

```c
static void extract_gnb_id_from_setup(NGAP_NGSetupRequest_t *setup, 
                                      ngap_msg_info_t *info)
{
  for (int i = 0; i < setup->protocolIEs.list.count; i++) {
    NGAP_NGSetupRequestIEs_t *ie = setup->protocolIEs.list.array[i];
    
    switch (ie->id) {
    case NGAP_ProtocolIE_ID_id_GlobalRANNodeID:
      if (ie->value.choice.GlobalRANNodeID.present == 
          NGAP_GlobalRANNodeID_PR_globalGNB_ID) {
        NGAP_GlobalGNB_ID_t *gnb = 
          &ie->value.choice.GlobalRANNodeID.choice.globalGNB_ID;
        
        // Extract gNB ID (can be short or long form)
        if (gnb->gNB_ID.present == NGAP_GNB_ID_PR_gNB_ID) {
          // 22-32 bits
          uint32_t id = 0;
          for (int j = 0; j < gnb->gNB_ID.choice.gNB_ID.size; j++) {
            id = (id << 8) | gnb->gNB_ID.choice.gNB_ID.buf[j];
          }
          info->gnb_id = id;
          info->has_gnb_id = true;
        }
        
        // Extract PLMN
        if (gnb->pLMNIdentity.size == 3) {
          info->tai_plmn = (gnb->pLMNIdentity.buf[0] << 16) |
                          (gnb->pLMNIdentity.buf[1] << 8) |
                           gnb->pLMNIdentity.buf[2];
        }
      }
      break;
    }
  }
}

static void extract_supported_ta_list(NGAP_NGSetupRequest_t *setup,
                                      ngap_msg_info_t *info)
{
  for (int i = 0; i < setup->protocolIEs.list.count; i++) {
    NGAP_NGSetupRequestIEs_t *ie = setup->protocolIEs.list.array[i];
    
    if (ie->id == NGAP_ProtocolIE_ID_id_SupportedTAList) {
      NGAP_SupportedTAList_t *ta_list = &ie->value.choice.SupportedTAList;
      
      for (int j = 0; j < ta_list->list.count && info->num_cell_ids < 256; j++) {
        NGAP_SupportedTAItem_t *ta_item = ta_list->list.array[j];
        
        // Extract TAC
        if (ta_item->tAC.size == 3) {
          uint32_t tac = (ta_item->tAC.buf[0] << 16) |
                        (ta_item->tAC.buf[1] << 8) |
                         ta_item->tAC.buf[2];
          
          // Store in cell_id_list temporarily (will be processed later)
          if (info->num_cell_ids == 0) {
            info->tai_tac = tac;
            info->has_tai = true;
          }
        }
        
        // Extract broadcast PLMN list (contains cells)
        if (ta_item->broadcastPLMNList.list.count > 0) {
          // In real implementation, would iterate through all PLMNs and cells
          // For simplicity, just mark that we have TA info
        }
      }
    }
  }
}

static void extract_ue_ids(NGAP_ProtocolIE_Container_t *ie_list,
                           ngap_msg_info_t *info)
{
  for (int i = 0; i < ie_list->list.count; i++) {
    void *ie = ie_list->list.array[i];
    
    // Need to cast based on message type - simplified here
    // In real implementation, would properly cast based on procedure
    uint32_t ie_id = *((uint32_t *)ie); // Simplified
    
    switch (ie_id) {
    case NGAP_ProtocolIE_ID_id_RAN_UE_NGAP_ID:
      // Extract RAN UE NGAP ID
      info->ran_ue_id = /* extract from IE */;
      info->has_ran_ue_id = true;
      break;
      
    case NGAP_ProtocolIE_ID_id_AMF_UE_NGAP_ID:
      // Extract AMF UE NGAP ID
      info->amf_ue_id = /* extract from IE */;
      info->has_amf_ue_id = true;
      break;
    }
  }
}
```

### 5.2 gNB Identity & Transport Security

**File**: `loxilb-ebpf/common/sockproxy_gnb.c` (new file)

```c
#include "sockproxy.h"
#include "ngap_helper.h"
#include "geoip.h"

// Global gNB association hash table
static gnb_association_t *gnb_associations = NULL;
static pthread_rwlock_t gnb_assoc_lock = PTHREAD_RWLOCK_INITIALIZER;

/**
 * Create or lookup gNB association
 */
gnb_association_t* 
gnb_assoc_find_or_create(uint32_t sctp_assoc_id, 
                         uint32_t source_ip,
                         uint16_t source_port)
{
  gnb_association_t *gnb;
  
  pthread_rwlock_rdlock(&gnb_assoc_lock);
  HASH_FIND_INT(gnb_associations, &sctp_assoc_id, gnb);
  pthread_rwlock_unlock(&gnb_assoc_lock);
  
  if (gnb) {
    return gnb;
  }
  
  // Create new association
  gnb = calloc(1, sizeof(gnb_association_t));
  if (!gnb) {
    log_error("Failed to allocate gNB association");
    return NULL;
  }
  
  gnb->sctp_assoc_id = sctp_assoc_id;
  gnb->source_ip = source_ip;
  gnb->source_port = source_port;
  gnb->first_seen = time(NULL);
  gnb->state = GNB_STATE_NEW;
  
  // GeoIP lookup
  geoip_lookup(source_ip, gnb->geo_location, sizeof(gnb->geo_location));
  gnb->asn = geoip_get_asn(source_ip);
  
  // Initialize rate limiter
  token_bucket_init(&gnb->rate_limiter, 
                   n2_config.rate_limits.gnb_initial_ue_msg_per_sec,
                   n2_config.rate_limits.gnb_initial_ue_msg_per_sec);
  
  pthread_rwlock_wrlock(&gnb_assoc_lock);
  HASH_ADD_INT(gnb_associations, sctp_assoc_id, gnb);
  pthread_rwlock_unlock(&gnb_assoc_lock);
  
  log_info("New gNB association: assoc_id=%d, IP=%s, GeoIP=%s, ASN=%d",
           sctp_assoc_id, inet_ntoa(source_ip), 
           gnb->geo_location, gnb->asn);
  
  n2_stats.sctp_assoc_established++;
  
  return gnb;
}

/**
 * Validate gNB at transport layer (before NGAP)
 */
int gnb_validate_transport(gnb_association_t *gnb)
{
  // 1. IP Allowlist check
  if (n2_config.transport.enforce_ip_allowlist) {
    if (!is_ip_in_allowlist(gnb->source_ip, 
                            n2_config.transport.allowed_ip_ranges,
                            n2_config.transport.num_allowed_ranges)) {
      log_security("BLOCKED: gNB from unauthorized IP %s (ASN=%d)",
                   inet_ntoa(gnb->source_ip), gnb->asn);
      gnb->violations.foreign_ip_detected++;
      gnb->state = GNB_STATE_BLOCKED;
      n2_stats.drop_foreign_ip++;
      
      trigger_security_alert(ALERT_FOREIGN_IP, gnb, "IP not in allowlist");
      return -1;
    }
  }
  
  // 2. GeoIP restriction
  if (n2_config.transport.enforce_geo_restriction) {
    bool geo_allowed = false;
    for (int i = 0; i < n2_config.transport.num_allowed_countries; i++) {
      if (strncmp(gnb->geo_location, 
                  n2_config.transport.allowed_countries[i], 2) == 0) {
        geo_allowed = true;
        break;
      }
    }
    
    if (!geo_allowed) {
      log_security("BLOCKED: gNB from unauthorized country %s (IP=%s)",
                   gnb->geo_location, inet_ntoa(gnb->source_ip));
      gnb->violations.foreign_ip_detected++;
      gnb->state = GNB_STATE_BLOCKED;
      n2_stats.drop_foreign_ip++;
      
      trigger_security_alert(ALERT_FOREIGN_IP, gnb, "Foreign country");
      return -1;
    }
  }
  
  // 3. VPN/Proxy detection (optional)
  if (n2_config.transport.block_vpn_ips) {
    if (is_vpn_ip(gnb->source_ip)) {
      log_security("BLOCKED: gNB from VPN/proxy IP %s",
                   inet_ntoa(gnb->source_ip));
      gnb->state = GNB_STATE_BLOCKED;
      n2_stats.drop_foreign_ip++;
      return -1;
    }
  }
  
  return 0;
}

/**
 * Validate NG Setup Request
 */
int gnb_validate_ng_setup(gnb_association_t *gnb, ngap_msg_info_t *msg)
{
  // First NG Setup - establish identity binding
  if (gnb->state == GNB_STATE_NEW) {
    gnb->gnb_id = msg->gnb_id;
    gnb->plmn_id = msg->tai_plmn;
    
    // Store cell IDs
    gnb->num_cells = msg->num_cell_ids;
    memcpy(gnb->cell_id_list, msg->cell_id_list, 
           sizeof(uint32_t) * msg->num_cell_ids);
    
    // Lock identity
    gnb->transport_identity_locked = true;
    gnb->state = GNB_STATE_VALIDATED;
    
    log_info("gNB identity bound: gNB_ID=0x%x, PLMN=0x%x, Cells=%d, IP=%s",
             gnb->gnb_id, gnb->plmn_id, gnb->num_cells,
             inet_ntoa(gnb->source_ip));
    
    n2_stats.gnb_setup_success++;
    return 0;
  }
  
  // Subsequent NG Setup - validate consistency
  
  // Check gNB ID hasn't changed
  if (gnb->gnb_id != msg->gnb_id) {
    log_security("SUSPICIOUS: gNB ID mismatch (expect=0x%x, got=0x%x, IP=%s)",
                 gnb->gnb_id, msg->gnb_id, inet_ntoa(gnb->source_ip));
    gnb->violations.identity_mismatch++;
    gnb->unique_cell_ids_claimed++;
    
    if (gnb->violations.identity_mismatch > 2) {
      gnb->state = GNB_STATE_QUARANTINED;
      trigger_security_alert(ALERT_IDENTITY_CHURN, gnb, "gNB ID changed");
      return -1;
    }
    
    gnb->state = GNB_STATE_SUSPICIOUS;
  }
  
  // Check PLMN consistency
  if (gnb->plmn_id != msg->tai_plmn) {
    log_security("BLOCKED: PLMN mismatch (expect=0x%x, got=0x%x, gNB=0x%x)",
                 gnb->plmn_id, msg->tai_plmn, gnb->gnb_id);
    gnb->violations.plmn_mismatch++;
    gnb->state = GNB_STATE_BLOCKED;
    n2_stats.gnb_identity_mismatch++;
    
    trigger_security_alert(ALERT_IDENTITY_CHURN, gnb, "PLMN changed");
    return -1;
  }
  
  // Check cell ID churn
  for (int i = 0; i < msg->num_cell_ids; i++) {
    bool found = false;
    for (int j = 0; j < gnb->num_cells; j++) {
      if (gnb->cell_id_list[j] == msg->cell_id_list[i]) {
        found = true;
        break;
      }
    }
    
    if (!found && gnb->num_cells > 0) {
      gnb->unique_cell_ids_claimed++;
      log_security("WARNING: gNB 0x%x claimed new cell 0x%x (total unique=%d)",
                   gnb->gnb_id, msg->cell_id_list[i], 
                   gnb->unique_cell_ids_claimed);
      
      if (gnb->unique_cell_ids_claimed > 
          n2_config.identity.max_cell_churn_per_gnb) {
        gnb->state = GNB_STATE_SUSPICIOUS;
        gnb->violations.cell_id_churn++;
        trigger_security_alert(ALERT_IDENTITY_CHURN, gnb, 
                             "Excessive cell churn");
      }
    }
  }
  
  // Rate limit NG Setup (prevent storm)
  gnb->ng_setup_count++;
  time_t now = time(NULL);
  if (now - gnb->last_ng_setup < 60) {
    if (gnb->ng_setup_count > n2_config.behavior.max_ng_setup_per_gnb) {
      log_security("BLOCKED: NG Setup storm from gNB 0x%x (%d/min)",
                   gnb->gnb_id, gnb->ng_setup_count);
      gnb->state = GNB_STATE_BLOCKED;
      n2_stats.drop_rate_limit++;
      
      trigger_security_alert(ALERT_SETUP_STORM, gnb, "Excessive NG Setup");
      return -1;
    }
  } else {
    gnb->ng_setup_count = 1;
  }
  gnb->last_ng_setup = now;
  
  return 0;
}

/**
 * Validate cell ID against registry
 */
int gnb_validate_cell_id(gnb_association_t *gnb, uint32_t cell_id)
{
  if (!n2_config.identity.enforce_cell_registry) {
    return 0; // Registry validation disabled
  }
  
  cell_registry_entry_t *entry;
  HASH_FIND_INT(cell_registry, &cell_id, entry);
  
  if (!entry) {
    log_security("BLOCKED: Unknown cell ID 0x%x from gNB 0x%x (IP=%s)",
                 cell_id, gnb->gnb_id, inet_ntoa(gnb->source_ip));
    n2_stats.drop_unknown_cell++;
    
    trigger_security_alert(ALERT_UNKNOWN_CELL, gnb, "Cell not in registry");
    return -1;
  }
  
  // Validate gNB authorization
  if (entry->authorized_gnb_id != 0 && 
      entry->authorized_gnb_id != gnb->gnb_id) {
    log_security("BLOCKED: Cell 0x%x claimed by unauthorized gNB 0x%x (authorized=0x%x)",
                 cell_id, gnb->gnb_id, entry->authorized_gnb_id);
    n2_stats.drop_unknown_cell++;
    return -1;
  }
  
  // Validate IP range (coarse geo-check)
  if (entry->authorized_ip != 0) {
    uint32_t ip_masked = gnb->source_ip & 
                        ((0xFFFFFFFF << (32 - entry->authorized_ip_bits)));
    uint32_t expected_masked = entry->authorized_ip &
                               ((0xFFFFFFFF << (32 - entry->authorized_ip_bits)));
    
    if (ip_masked != expected_masked) {
      log_security("BLOCKED: Cell 0x%x from unexpected IP %s (expected subnet %s/%d)",
                   cell_id, inet_ntoa(gnb->source_ip),
                   inet_ntoa(entry->authorized_ip),
                   entry->authorized_ip_bits);
      return -1;
    }
  }
  
  return 0;
}

/**
 * Certificate tracking and validation
 */
int gnb_validate_certificate(gnb_association_t *gnb, 
                             const uint8_t *cert, size_t cert_len)
{
  if (!n2_config.certificates.enforce_cert_validation) {
    return 0;
  }
  
  // Calculate certificate fingerprint
  uint8_t fingerprint[32];
  sha256_hash(cert, cert_len, fingerprint);
  
  // Store in gNB structure
  memcpy(gnb->cert_fingerprint, fingerprint, 32);
  
  // Check for certificate sharing (multiple IPs using same cert)
  cert_tracking_t *cert_track;
  HASH_FIND(cert_hash, &cert_fingerprint, sizeof(fingerprint), cert_track);
  
  if (!cert_track) {
    // First time seeing this cert
    cert_track = calloc(1, sizeof(cert_tracking_t));
    memcpy(cert_track->cert_fingerprint, fingerprint, 32);
    cert_track->first_seen = time(NULL);
    cert_track->ip_list[0] = gnb->source_ip;
    cert_track->distinct_ips_using_cert = 1;
    
    HASH_ADD(cert_hash, cert_fingerprint, sizeof(fingerprint), cert_track);
  } else {
    // Check if this is a new IP
    bool is_new_ip = true;
    for (int i = 0; i < cert_track->distinct_ips_using_cert; i++) {
      if (cert_track->ip_list[i] == gnb->source_ip) {
        is_new_ip = false;
        break;
      }
    }
    
    if (is_new_ip && 
        cert_track->distinct_ips_using_cert < MAX_IPS_PER_CERT) {
      cert_track->ip_list[cert_track->distinct_ips_using_cert++] = 
        gnb->source_ip;
      
      // Alert if exceeds threshold
      if (cert_track->distinct_ips_using_cert > 
          n2_config.certificates.max_ips_per_cert) {
        log_security("ALERT: Certificate used from %d IPs (possible compromise)",
                     cert_track->distinct_ips_using_cert);
        log_security("  Cert: %s", hex_encode(fingerprint, 32));
        log_security("  Latest IP: %s", inet_ntoa(gnb->source_ip));
        
        gnb->state = GNB_STATE_QUARANTINED;
        trigger_security_alert(ALERT_CERT_SHARING, gnb, 
                             "Certificate sharing detected");
        return -1;
      }
    }
  }
  
  cert_track->last_seen = time(NULL);
  cert_track->connections_using_cert++;
  
  return 0;
}

/**
 * Security alert dispatcher
 */
void trigger_security_alert(n2_security_alert_type_t alert_type,
                            gnb_association_t *gnb,
                            const char *details)
{
  // Update statistics
  n2_stats.security_alerts[alert_type]++;
  
  // Log structured event
  n2_security_event_t event = {
    .timestamp = time(NULL),
    .gnb_assoc_id = gnb->sctp_assoc_id,
    .ue_id = 0,
  };
  snprintf(event.event_type, sizeof(event.event_type), "%s", 
           alert_type_to_string(alert_type));
  snprintf(event.reason, sizeof(event.reason), "%s", details);
  snprintf(event.action, sizeof(event.action), "%s",
           gnb->state == GNB_STATE_BLOCKED ? "block" :
           gnb->state == GNB_STATE_QUARANTINED ? "quarantine" : "alert");
  
  log_security_event(&event);
  
  // Send webhook if configured
  if (n2_config.response.auto_alert_to_soc && 
      n2_config.response.siem_webhook[0]) {
    send_webhook_alert(&event);
  }
  
  // Update dashboard
  dashboard_update_alert(alert_type, gnb);
}
```

### 5.3 UE Session State Management

**File**: `loxilb-ebpf/common/sockproxy_ue.c` (new file)

```c
/**
 * Create or update UE session
 */
proxy_ue_session_t*
ue_session_find_or_create(uint32_t ran_ue_id, 
                          gnb_association_t *gnb,
                          proxy_epval_t *epval)
{
  proxy_ue_session_t *session;
  
  pthread_rwlock_rdlock(&epval->ue_lock);
  HASH_FIND_INT(epval->ue_sessions, &ran_ue_id, session);
  pthread_rwlock_unlock(&epval->ue_lock);
  
  if (session) {
    session->last_active = time(NULL);
    return session;
  }
  
  // Create new session
  session = calloc(1, sizeof(proxy_ue_session_t));
  if (!session) {
    log_error("Failed to allocate UE session");
    return NULL;
  }
  
  session->ran_ue_id = ran_ue_id;
  session->gnb_assoc_id = gnb->sctp_assoc_id;
  session->state = UE_STATE_NEW;
  session->created_at = time(NULL);
  session->last_active = session->created_at;
  session->primary_ep_idx = -1;
  
  pthread_rwlock_wrlock(&epval->ue_lock);
  HASH_ADD_INT(epval->ue_sessions, ran_ue_id, session);
  pthread_rwlock_unlock(&epval->ue_lock);
  
  log_debug("New UE session: RAN_UE_ID=0x%x, gNB=0x%x",
            ran_ue_id, gnb->gnb_id);
  
  n2_stats.ue_sessions_created++;
  
  return session;
}

/**
 * Validate UE message against session state
 */
int ue_session_validate_message(proxy_ue_session_t *session,
                                gnb_association_t *gnb,
                                ngap_msg_info_t *msg,
                                int target_ep)
{
  time_t now = time(NULL);
  
  // 1. Check state machine
  if (!ngap_validate_procedure_order(msg, session)) {
    log_security("UE 0x%x: Invalid procedure order (state=%d, proc=%d)",
                 session->ran_ue_id, session->state, msg->procedure_code);
    n2_stats.drop_bad_order++;
    return -1;
  }
  
  // 2. Validate AMF binding (for BOUND state)
  if (session->state == UE_STATE_BOUND && 
      n2_config.identity.enforce_ue_binding) {
    if (target_ep != session->primary_ep_idx) {
      log_security("UE 0x%x: Message to wrong AMF (bound=%d, target=%d)",
                   session->ran_ue_id, session->primary_ep_idx, target_ep);
      n2_stats.drop_wrong_amf++;
      return -1;
    }
  }
  
  // 3. Rate limiting (per-UE)
  session->msg_count++;
  uint32_t time_window = now - session->last_procedure_time;
  
  if (time_window < 1) {
    // Within 1 second
    if (session->msg_count > n2_config.rate_limits.ue_msg_per_sec) {
      log_security("UE 0x%x: Rate limit exceeded (%d msg/sec)",
                   session->ran_ue_id, session->msg_count);
      n2_stats.rate_limit_ue++;
      n2_stats.drop_rate_limit++;
      session->is_rate_limited = true;
      return -1;
    }
  } else {
    session->msg_count = 1;
  }
  session->last_procedure_time = now;
  
  // 4. Detect anomalies
  if (detect_ue_anomalies(session, gnb, msg)) {
    return -1;
  }
  
  // 5. Update session
  session->last_active = now;
  session->last_procedure_code = msg->procedure_code;
  
  // Store AMF UE ID if present
  if (msg->has_amf_ue_id && session->amf_ue_id == 0) {
    session->amf_ue_id = msg->amf_ue_id;
    log_debug("UE 0x%x: Learned AMF_UE_ID=0x%llx",
              session->ran_ue_id, session->amf_ue_id);
  }
  
  // Store GUTI if present
  if (msg->has_guti && !session->has_guti) {
    memcpy(session->guti, msg->guti, 10);
    session->has_guti = true;
  }
  
  return 0;
}

/**
 * Detect behavioral anomalies
 */
bool detect_ue_anomalies(proxy_ue_session_t *session,
                        gnb_association_t *gnb,
                        ngap_msg_info_t *msg)
{
  time_t now = time(NULL);
  
  // 1. Identity churn detection
  if (msg->has_guti && session->has_guti) {
    if (memcmp(session->guti, msg->guti, 10) != 0) {
      session->identity_changes++;
      log_security("UE 0x%x: GUTI changed (count=%d)",
                   session->ran_ue_id, session->identity_changes);
      
      if (session->identity_changes > 
          n2_config.identity.max_identity_changes) {
        session->state = UE_STATE_QUARANTINED;
        n2_stats.ue_sessions_quarantined++;
        log_security("UE 0x%x: QUARANTINED (excessive identity churn)",
                     session->ran_ue_id);
        return true;
      }
    }
  }
  
  // 2. Mobility pattern analysis
  if (msg->has_tai && msg->tai_tac != 0) {
    uint32_t new_cell = msg->cell_id_list[0]; // Simplified
    
    if (session->current_cell_id != 0 && 
        session->current_cell_id != new_cell) {
      // Cell change detected
      session->cell_change_count++;
      
      // Check for impossible mobility (teleportation)
      if (n2_config.behavior.detect_impossible_mobility) {
        time_t time_delta = now - session->last_cell_change;
        
        cell_registry_entry_t *old_cell, *new_cell_entry;
        HASH_FIND_INT(cell_registry, &session->current_cell_id, old_cell);
        HASH_FIND_INT(cell_registry, &new_cell, new_cell_entry);
        
        if (old_cell && new_cell_entry) {
          // Check if regions are different and time is too short
          if (strcmp(old_cell->expected_region, 
                    new_cell_entry->expected_region) != 0 &&
              time_delta < n2_config.behavior.min_cell_change_interval_sec) {
            log_security("SUSPICIOUS: UE 0x%x teleported from %s to %s in %ld sec",
                         session->ran_ue_id, old_cell->expected_region,
                         new_cell_entry->expected_region, time_delta);
            session->is_suspicious = true;
            return true;
          }
        }
      }
      
      // Check for excessive mobility
      uint32_t session_duration = now - session->created_at;
      if (session->cell_change_count > 
          n2_config.behavior.max_cell_changes_per_ue &&
          session_duration < 300) {
        log_security("SUSPICIOUS: UE 0x%x excessive mobility (%d changes in %d sec)",
                     session->ran_ue_id, session->cell_change_count, 
                     session_duration);
        session->is_suspicious = true;
        return true;
      }
      
      // Update mobility history
      int idx = session->mobility_history_idx;
      session->mobility_history[idx].cell_id = new_cell;
      session->mobility_history[idx].timestamp = now;
      session->mobility_history_idx = (idx + 1) % 5;
      
      session->current_cell_id = new_cell;
      session->last_cell_change = now;
    }
  }
  
  // 3. Rebind attack detection
  if (now - session->created_at < 3600) { // Within 1 hour
    if (session->rebind_attempts > 
        n2_config.rate_limits.ue_rebind_per_hour) {
      log_security("UE 0x%x: QUARANTINED (excessive rebind: %d/hour)",
                   session->ran_ue_id, session->rebind_attempts);
      session->state = UE_STATE_QUARANTINED;
      n2_stats.ue_sessions_quarantined++;
      return true;
    }
  }
  
  // 4. Mass detach detection (at gNB level)
  gnb->ue_detach_rate_5min++;
  if (msg->procedure_code == NGAP_ProcedureCode_id_UEContextRelease) {
    if (gnb->ue_detach_rate_5min > 
        n2_config.behavior.max_detach_rate_per_gnb) {
      log_security("ALERT: Mass UE exodus from gNB 0x%x (%d detach/5min)",
                   gnb->gnb_id, gnb->ue_detach_rate_5min);
      trigger_security_alert(ALERT_MASS_DETACH, gnb, "Possible attack");
    }
  }
  
  return false;
}

/**
 * Cleanup stale UE sessions (periodic task)
 */
void ue_session_cleanup_stale(proxy_epval_t *epval)
{
  time_t now = time(NULL);
  uint32_t timeout = n2_config.ue_session_timeout_sec;
  
  proxy_ue_session_t *session, *tmp;
  uint32_t cleaned = 0;
  
  pthread_rwlock_wrlock(&epval->ue_lock);
  HASH_ITER(hh, epval->ue_sessions, session, tmp) {
    if (now - session->last_active > timeout) {
      log_debug("Cleaning stale UE session: RAN_UE_ID=0x%x (idle=%ld sec)",
                session->ran_ue_id, now - session->last_active);
      HASH_DEL(epval->ue_sessions, session);
      free(session);
      cleaned++;
    }
  }
  pthread_rwlock_unlock(&epval->ue_lock);
  
  if (cleaned > 0) {
    log_info("Cleaned %d stale UE sessions", cleaned);
  }
}
```

### 5.4 AMF Failover Controller

**File**: `loxilb-ebpf/common/sockproxy_failover.c` (new file)

```c
/**
 * Initialize failover controller
 */
void failover_controller_init(proxy_epval_t *epval)
{
  n2_failover_controller_t *fc = &epval->failover_ctrl;
  
  memset(fc, 0, sizeof(n2_failover_controller_t));
  fc->phase = FAILOVER_PHASE_IDLE;
  fc->old_active_idx = -1;
  fc->new_active_idx = -1;
  
  // Initialize AMF health structures
  for (int i = 0; i < epval->n_eps; i++) {
    amf_endpoint_health_t *health = &epval->amf_health[i];
    health->ep_idx = i;
    health->role = (i == 0) ? AMF_ROLE_ACTIVE : AMF_ROLE_STANDBY;
    health->health = AMF_HEALTH_UP;
    health->max_capacity = 1000000; // 1M UEs
  }
}

/**
 * Health check task (runs periodically)
 */
void failover_health_check(proxy_epval_t *epval)
{
  for (int i = 0; i < epval->n_eps; i++) {
    amf_endpoint_health_t *health = &epval->amf_health[i];
    
    // Skip if in hold-down
    if (health->hold_down_active) {
      time_t now = time(NULL);
      if (now - health->last_failover_time > 
          n2_config.failover.amf_failover_hold_down_sec) {
        health->hold_down_active = false;
        log_info("AMF %d: Hold-down expired", i);
      } else {
        continue;
      }
    }
    
    // Check SCTP connectivity
    proxy_ent_t *ep = &epval->eps[i];
    if (ep->ep_cfd < 0) {
      // Endpoint not connected
      health->consecutive_failures++;
      
      if (health->consecutive_failures >= 3) {
        if (health->health != AMF_HEALTH_DOWN) {
          log_error("AMF %d: HEALTH DOWN (SCTP not connected)", i);
          health->health = AMF_HEALTH_DOWN;
          n2_stats.amf[i].health_check_fail++;
          
          // Trigger failover if this is ACTIVE
          if (health->role == AMF_ROLE_ACTIVE) {
            failover_initiate(epval, i);
          }
        }
      }
    } else {
      // Connected - reset failure counter
      if (health->consecutive_failures > 0) {
        log_info("AMF %d: Health recovered", i);
      }
      health->consecutive_failures = 0;
      health->health = AMF_HEALTH_UP;
    }
    
    health->last_health_check = time(NULL);
  }
}

/**
 * Initiate failover
 */
void failover_initiate(proxy_epval_t *epval, int failed_ep_idx)
{
  n2_failover_controller_t *fc = &epval->failover_ctrl;
  time_t now = time(NULL);
  
  // Check if already in failover
  if (fc->failover_in_progress) {
    log_warn("Failover already in progress, ignoring new trigger");
    return;
  }
  
  // Anti-flap check
  if (now - fc->failover_window_start > 
      n2_config.failover.failover_flap_window_sec) {
    fc->failover_count_window = 0;
    fc->failover_window_start = now;
  }
  fc->failover_count_window++;
  
  if (fc->failover_count_window > 
      n2_config.failover.max_failover_per_window) {
    log_error("Failover flapping detected (%d in %d sec) - entering hold-down",
              fc->failover_count_window,
              n2_config.failover.failover_flap_window_sec);
    n2_stats.failover_flap_prevented++;
    
    // Keep using whatever is available
    return;
  }
  
  log_failover("PHASE 1: Detection - AMF %d failed", failed_ep_idx);
  
  fc->failover_in_progress = true;
  fc->failover_started = now;
  fc->old_active_idx = failed_ep_idx;
  fc->phase = FAILOVER_PHASE_DETECTION;
  
  // Find standby to promote
  fc->new_active_idx = -1;
  for (int i = 0; i < epval->n_eps; i++) {
    if (i != failed_ep_idx && 
        epval->amf_health[i].health == AMF_HEALTH_UP) {
      fc->new_active_idx = i;
      break;
    }
  }
  
  if (fc->new_active_idx < 0) {
    log_error("CRITICAL: No healthy standby AMF available for failover!");
    fc->failover_in_progress = false;
    return;
  }
  
  log_failover("PHASE 2: Freeze - promoting AMF %d to ACTIVE", 
               fc->new_active_idx);
  fc->phase = FAILOVER_PHASE_FREEZE;
  epval->freeze_new_ue_binds = true;
  
  n2_stats.failover_initiated++;
  
  // Schedule drain phase (after brief freeze)
  // In real implementation, would use timer/event system
  // For now, call directly after short delay
  usleep(100000); // 100ms freeze
  failover_execute_drain(epval);
}

/**
 * Execute drain phase
 */
void failover_execute_drain(proxy_epval_t *epval)
{
  n2_failover_controller_t *fc = &epval->failover_ctrl;
  
  log_failover("PHASE 3: Draining UE sessions");
  fc->phase = FAILOVER_PHASE_DRAIN;
  fc->ue_sessions_drained = 0;
  
  // Mark all UE sessions as draining
  pthread_rwlock_wrlock(&epval->ue_lock);
  proxy_ue_session_t *session, *tmp;
  HASH_ITER(hh, epval->ue_sessions, session, tmp) {
    if (session->primary_ep_idx == fc->old_active_idx) {
      session->state = UE_STATE_DRAINING;
      fc->ue_sessions_drained++;
    }
  }
  pthread_rwlock_unlock(&epval->ue_lock);
  
  log_failover("Marked %d UE sessions for drain", fc->ue_sessions_drained);
  
  // Allow drain to complete (5 seconds)
  sleep(5);
  
  // Execute switch
  failover_execute_switch(epval);
}

/**
 * Execute switch phase
 */
void failover_execute_switch(proxy_epval_t *epval)
{
  n2_failover_controller_t *fc = &epval->failover_ctrl;
  
  log_failover("PHASE 4: Switching to new ACTIVE AMF %d", fc->new_active_idx);
  fc->phase = FAILOVER_PHASE_SWITCH;
  
  // Update AMF roles
  epval->amf_health[fc->old_active_idx].role = AMF_ROLE_DISABLED;
  epval->amf_health[fc->new_active_idx].role = AMF_ROLE_ACTIVE;
  
  // Option 1: Clear all UE sessions (safest for NGAP)
  log_failover("Clearing all UE sessions (forcing re-establishment)");
  pthread_rwlock_wrlock(&epval->ue_lock);
  proxy_ue_session_t *session, *tmp;
  HASH_ITER(hh, epval->ue_sessions, session, tmp) {
    HASH_DEL(epval->ue_sessions, session);
    free(session);
  }
  pthread_rwlock_unlock(&epval->ue_lock);
  
  // Option 2: Reset gNB SCTP associations (force re-establishment)
  log_failover("Resetting gNB SCTP associations");
  fc->sctp_assocs_reset = 0;
  
  gnb_association_t *gnb, *gnb_tmp;
  pthread_rwlock_rdlock(&gnb_assoc_lock);
  HASH_ITER(hh, gnb_associations, gnb, gnb_tmp) {
    if (gnb->pfe && !gnb->pfe->odir) { // Downstream (gNB) connections
      log_failover("Resetting gNB 0x%x SCTP association (fd=%d)",
                   gnb->gnb_id, gnb->pfe->fd);
      
      // Close socket - will force gNB to reconnect
      proxy_release_fd_ctx(gnb->pfe, 0);
      fc->sctp_assocs_reset++;
    }
  }
  pthread_rwlock_unlock(&gnb_assoc_lock);
  
  log_failover("Reset %d gNB associations", fc->sctp_assocs_reset);
  
  // Unfreeze new UE bindings
  epval->freeze_new_ue_binds = false;
  
  // Enter cooldown
  log_failover("PHASE 5: Cooldown (%d seconds)", 
               n2_config.failover.amf_failover_hold_down_sec);
  fc->phase = FAILOVER_PHASE_COOLDOWN;
  
  epval->amf_health[fc->new_active_idx].last_failover_time = time(NULL);
  epval->amf_health[fc->new_active_idx].hold_down_active = true;
  
  // Complete failover
  log_failover("Failover completed: AMF %d → AMF %d",
               fc->old_active_idx, fc->new_active_idx);
  
  n2_stats.failover_completed++;
  
  // Reset controller state
  sleep(n2_config.failover.amf_failover_hold_down_sec);
  fc->failover_in_progress = false;
  fc->phase = FAILOVER_PHASE_IDLE;
}

/**
 * Manual failover trigger (via API)
 */
int failover_trigger_manual(proxy_epval_t *epval, 
                            int from_amf, int to_amf)
{
  if (from_amf < 0 || from_amf >= epval->n_eps ||
      to_amf < 0 || to_amf >= epval->n_eps) {
    log_error("Invalid AMF indices for manual failover");
    return -1;
  }
  
  if (epval->amf_health[to_amf].health != AMF_HEALTH_UP) {
    log_error("Target AMF %d is not healthy", to_amf);
    return -1;
  }
  
  log_info("Manual failover triggered: AMF %d → AMF %d", from_amf, to_amf);
  
  // Override new_active_idx to force specific target
  epval->failover_ctrl.new_active_idx = to_amf;
  
  failover_initiate(epval, from_amf);
  
  return 0;
}
```

### 5.5 Rate Limiting & Token Bucket

**File**: `loxilb-ebpf/common/sockproxy_ratelimit.c` (new file)

```c
/**
 * Initialize token bucket
 */
void token_bucket_init(token_bucket_t *bucket, 
                      uint32_t capacity, 
                      uint32_t refill_rate)
{
  bucket->capacity = capacity;
  bucket->refill_rate = refill_rate;
  bucket->tokens = capacity;
  bucket->last_refill = time(NULL);
}

/**
 * Check and consume tokens
 */
bool token_bucket_consume(token_bucket_t *bucket, uint32_t cost)
{
  time_t now = time(NULL);
  uint32_t time_delta = now - bucket->last_refill;
  
  // Refill tokens based on time passed
  if (time_delta > 0) {
    uint32_t new_tokens = time_delta * bucket->refill_rate;
    bucket->tokens += new_tokens;
    
    if (bucket->tokens > bucket->capacity) {
      bucket->tokens = bucket->capacity;
    }
    
    bucket->last_refill = now;
  }
  
  // Check if we have enough tokens
  if (bucket->tokens >= cost) {
    bucket->tokens -= cost;
    return true; // Allowed
  }
  
  return false; // Rate limited
}

/**
 * Rate limit check for gNB
 */
bool rate_limit_check_gnb(gnb_association_t *gnb, 
                         ngap_msg_info_t *msg)
{
  // Different limits for different message types
  uint32_t cost = 1;
  
  if (msg->is_initial_ue_msg) {
    cost = 1;
  } else if (msg->is_ng_setup) {
    cost = 10; // NG Setup is more expensive
  }
  
  if (!token_bucket_consume(&gnb->rate_limiter, cost)) {
    log_ratelimit("gNB 0x%x rate limited (proc=%d)",
                  gnb->gnb_id, msg->procedure_code);
    n2_stats.rate_limit_gnb++;
    return false;
  }
  
  return true;
}

/**
 * Global rate limiter for new UE attachments
 */
static token_bucket_t global_ue_rate_limiter;

void rate_limit_init_global(void)
{
  token_bucket_init(&global_ue_rate_limiter,
                   n2_config.rate_limits.global_new_ue_per_sec,
                   n2_config.rate_limits.global_new_ue_per_sec);
}

bool rate_limit_check_global_ue(void)
{
  if (!token_bucket_consume(&global_ue_rate_limiter, 1)) {
    log_ratelimit("Global UE rate limit exceeded");
    n2_stats.rate_limit_global++;
    return false;
  }
  return true;
}
```

---

## 6. Implementation Phases (MVP-First Approach)

**Strategy:** Build minimum viable security first, then add features incrementally based on customer feedback and observed threats.

---

### MVP Sprint (3 weeks) - Essential Security

**Goal:** Solve 80% of customer problems with minimal complexity

**Objectives:**
- Basic NGAP parsing (UE IDs, gNB IDs, message types)
- IP allowlist enforcement
- Simple rate limiting (per-gNB)
- Basic AMF failover with cooldown
- Essential logging and metrics

**Deliverables:**
1. **Enhanced NGAP Parser** (`ngap_helper.c`)
   - Extract RAN_UE_NGAP_ID, AMF_UE_NGAP_ID
   - Extract gNB ID from NG Setup
   - Identify Initial UE Message and broadcast messages

2. **IP Allowlist Filter** (`sockproxy_security.c`)
   - Check source IP against configured ranges
   - Block unauthorized connections immediately
   - Log blocked attempts

3. **Simple Rate Limiter** (`sockproxy_ratelimit.c`)
   - Token bucket per gNB association
   - Limit Initial UE messages and NG Setup
   - Drop excess messages with metrics

4. **Basic Failover** (enhance existing `sockproxy.c`)
   - Detect AMF health (SCTP association state)
   - Switch to standby AMF on failure
   - Cooldown timer to prevent flapping
   - Clear UE sessions on failover

5. **Observability** (`metrics.c`, logging)
   - Prometheus metrics: gNB count, UE count, drops, failovers
   - Security event log: blocked IPs, rate limits hit
   - Basic Grafana dashboard

**Testing:**
- Unit tests for NGAP parsing and rate limiter
- Integration test: gNB connects from allowed/blocked IP
- Integration test: AMF failover during active traffic
- Load test: 10K UEs, verify no degradation

**Success Criteria:**
- ✅ Block unauthorized gNB IPs in < 1ms
- ✅ Prevent attach storms (> 1000/min per gNB blocked)
- ✅ AMF failover in < 10 seconds
- ✅ Basic visibility (logs + 10 key metrics)

**MVP Configuration:** 15 lines (see Section 8.1)

---

### Sprint 2 (3 weeks) - Cell Registry & Identity Binding

**Goal:** Detect cell ID spoofing and gNB identity attacks

**Objectives:**
- Cell registry implementation
- gNB identity binding (ID ↔ IP)
- Cell ID validation
- Identity churn detection

**Deliverables:**
- `sockproxy_gnb.c`: gNB association tracking
- Cell registry loader and validator
- Enhanced metrics: per-gNB statistics

**Testing:**
- gNB claiming unauthorized cell ID (rejected)
- gNB changing identity frequently (detected)

**Success Criteria:**
- ✅ Validate cell ownership in < 1ms
- ✅ Detect identity churn in < 30 seconds

**Configuration Addition:** +5 lines (cell registry file path, limits)

---

### Sprint 3 (3 weeks) - UE State Machine & Session Management

**Goal:** Proper UE session tracking and lifecycle management

**Objectives:**
- UE session state machine (NEW → BOUND → DRAINING → RELEASED)
- AMF binding enforcement (UE messages to correct AMF)
- Session timeout and cleanup
- Per-UE statistics

**Deliverables:**
- `sockproxy_ue.c`: Enhanced UE session management
- State validation logic
- Session cleanup task

**Testing:**
- UE lifecycle (attach, active, handover, release)
- Wrong AMF routing (blocked)
- Session leak test (verify cleanup)

**Success Criteria:**
- ✅ Track 100K+ concurrent UE sessions
- ✅ < 1KB memory per session
- ✅ No session leaks

**Configuration Addition:** +3 lines (session timeout, cleanup interval)

---

### Sprint 4 (2 weeks) - Behavioral Anomaly Detection (Optional)

**Goal:** Detect advanced attack patterns

**Objectives:**
- Impossible mobility detection (UE "teleportation")
- Mass event detection (attach storms)
- Identity rotation detection
- Automated quarantine

**Deliverables:**
- Behavioral analysis module
- Security quarantine logic
- Enhanced security event logging

**Testing:**
- Simulate impossible mobility (UE jumps 100km in 1 second)
- Simulate identity churn attack
- Verify automated blocking

**Success Criteria:**
- ✅ Detect anomalies in < 1 minute
- ✅ < 5% false positive rate

**Configuration Addition:** +10 lines (behavior detection thresholds)

---

### Sprint 5 (2 weeks) - GeoIP & Advanced Filtering (Optional)

**Goal:** Block attacks from foreign/VPN IPs

**Objectives:**
- GeoIP database integration
- Country-based filtering
- VPN/proxy IP detection
- Geographic anomaly alerts

**Deliverables:**
- GeoIP lookup integration (MaxMind or IP2Location)
- Geographic policy enforcement
- Enhanced alerting

**Testing:**
- gNB from blocked country (rejected)
- gNB from VPN exit node (rejected if configured)

**Success Criteria:**
- ✅ GeoIP lookup in < 5ms
- ✅ Block foreign IPs in < 1ms

**Configuration Addition:** +5 lines (allowed countries/regions)

---

### Sprint 6 (2 weeks) - Advanced API & SIEM Integration (Optional)

**Goal:** Enterprise integration and control

**Objectives:**
- REST API for runtime control
- Manual failover trigger
- gNB block/unblock API
- SIEM webhook integration

**Deliverables:**
- REST API server
- API documentation
- SIEM webhook sender
- Grafana dashboard templates

**Testing:**
- API functional tests
- Webhook delivery tests
- Dashboard validation

**Success Criteria:**
- ✅ API response time < 100ms
- ✅ 100% webhook delivery (with retry)

**Configuration Addition:** +5 lines (API settings, webhook URL)

---

### Sprint 7 (2 weeks) - Production Hardening

**Goal:** Production readiness

**Objectives:**
- Performance optimization
- Chaos testing
- Security audit
- Documentation

**Deliverables:**
- Performance test results
- Chaos test scenarios and results
- Security review report
- Deployment guide

**Testing:**
- Load test: 100K UEs, 1K gNBs
- Chaos: random AMF failures, network partitions
- Security: penetration testing

**Success Criteria:**
- ✅ 100K msg/sec throughput
- ✅ < 1ms p99 latency
- ✅ 99.99% availability
- ✅ Pass security audit

---

**Total Timeline:**
- **MVP (Sprint 1): 3 weeks** ← Start here!
- **Enhanced (Sprints 2-3): 6 weeks** ← Core security complete
- **Advanced (Sprints 4-7): 8 weeks** ← Add only if needed

**Minimum Production-Ready: 9 weeks (MVP + Enhanced)**

---

## 7. API Specifications

### 7.1 Configuration API

#### GET /n2/config
Get current configuration

**Response:**
```json
{
  "security": {
    "transport": {
      "enforce_ip_allowlist": true,
      "allowed_ip_ranges": ["10.20.0.0/16"],
      "enforce_geo_restriction": true,
      "allowed_countries": ["KR"]
    },
    "identity": {
      "enforce_cell_registry": true,
      "enforce_gnb_binding": true,
      "max_cell_churn_per_gnb": 10
    }
  },
  "failover": {
    "amf_health_check_interval_ms": 1000,
    "amf_failover_hold_down_sec": 60,
    "max_failover_per_window": 3
  }
}
```

#### PUT /n2/config
Update configuration (runtime, no restart)

**Request:**
```json
{
  "security": {
    "identity": {
      "max_cell_churn_per_gnb": 15
    }
  }
}
```

### 7.2 Failover Control API

#### POST /n2/failover/initiate
Manually trigger failover

**Request:**
```json
{
  "from_amf": 0,
  "to_amf": 1,
  "reason": "Planned maintenance"
}
```

**Response:**
```json
{
  "status": "success",
  "failover_id": "fo-20260121-143022",
  "phase": "drain",
  "ue_sessions_affected": 150000
}
```

#### GET /n2/failover/status
Get failover status

**Response:**
```json
{
  "in_progress": true,
  "phase": "drain",
  "old_active": 0,
  "new_active": 1,
  "started_at": "2026-01-21T14:30:22Z",
  "ue_sessions_drained": 150000,
  "sctp_assocs_reset": 1247
}
```

### 7.3 Session Management API

#### GET /n2/sessions
List UE sessions with filtering

**Parameters:**
- `state`: Filter by state (new, bound, draining, quarantined)
- `amf`: Filter by AMF endpoint
- `gnb_id`: Filter by gNB ID
- `limit`: Max results (default: 100)

**Response:**
```json
{
  "total": 150000,
  "returned": 100,
  "sessions": [
    {
      "ran_ue_id": "0x1A2B3C",
      "amf_ue_id": "0x9F8E7D6C5B4A",
      "state": "bound",
      "primary_amf": 0,
      "gnb_id": "0x2001",
      "current_cell_id": "0x12345",
      "created_at": "2026-01-21T10:15:30Z",
      "last_active": "2026-01-21T14:30:45Z",
      "msg_count": 245,
      "cell_changes": 3
    }
  ]
}
```

#### DELETE /n2/sessions/{ran_ue_id}
Force release UE session

**Response:**
```json
{
  "status": "released",
  "ran_ue_id": "0x1A2B3C"
}
```

#### POST /n2/sessions/{ran_ue_id}/rebind
Force rebind UE to different AMF

**Request:**
```json
{
  "new_amf": 1,
  "reason": "Load balancing"
}
```

### 7.4 gNB Management API

#### GET /n2/gnb/associations
List gNB associations

**Response:**
```json
{
  "total": 1247,
  "associations": [
    {
      "sctp_assoc_id": 42,
      "gnb_id": "0x2001",
      "source_ip": "10.20.30.40",
      "geo_location": "KR-Seoul",
      "state": "validated",
      "cells": ["0x12345", "0x12346"],
      "active_ues": 1503,
      "violations": {
        "identity_mismatch": 0,
        "cell_id_churn": 0
      }
    }
  ]
}
```

#### POST /n2/gnb/{gnb_id}/block
Block specific gNB

**Request:**
```json
{
  "reason": "Security incident",
  "duration_sec": 3600
}
```

#### POST /n2/gnb/{gnb_id}/unblock
Unblock gNB

### 7.5 Metrics API

#### GET /n2/metrics
Export Prometheus metrics

**Response:** (Prometheus text format)
```
# HELP n2_sctp_associations SCTP associations by state
# TYPE n2_sctp_associations gauge
n2_sctp_associations{state="established"} 1247
n2_sctp_associations{state="terminated"} 45

# HELP n2_ue_sessions UE sessions by state
# TYPE n2_ue_sessions gauge
n2_ue_sessions{state="bound"} 150000
n2_ue_sessions{state="quarantined"} 12

# HELP n2_ngap_drops_total NGAP messages dropped
# TYPE n2_ngap_drops_total counter
n2_ngap_drops_total{reason="wrong_amf"} 245
n2_ngap_drops_total{reason="rate_limit"} 1502

# HELP n2_security_alerts_total Security alerts
# TYPE n2_security_alerts_total counter
n2_security_alerts_total{type="foreign_ip"} 32
n2_security_alerts_total{type="identity_churn"} 8
```

#### GET /n2/security/events
Recent security events

**Parameters:**
- `limit`: Max events (default: 100)
- `type`: Filter by event type
- `since`: Timestamp filter

**Response:**
```json
{
  "events": [
    {
      "timestamp": "2026-01-21T14:32:15Z",
      "type": "foreign_ip",
      "gnb_assoc_id": 42,
      "gnb_id": "0x2F4A",
      "source_ip": "203.45.67.89",
      "geo_location": "CN-Beijing",
      "reason": "IP not in allowlist",
      "action": "blocked"
    }
  ]
}
```

---

## 8. Configuration Schema

### 8.1 MVP Configuration (Recommended Starting Point)

**Philosophy:** Start simple, add complexity only when needed. This MVP configuration solves 80% of customer problems with 10% of the complexity.

**File:** `/etc/loxilb/n2_gateway.yaml`

```yaml
# N2 Gateway MVP Configuration - Essential Security Only
version: "1.0"

# Core Security: Block rogue gNBs (prevents KT femtocell-like attacks)
security:
  # Simple IP allowlist - blocks 90% of unauthorized gNB attacks
  allowed_ip_ranges:
    - "10.20.0.0/16"        # Your internal gNB network (CUSTOMIZE THIS)
    # Add more ranges as needed:
    # - "172.16.0.0/12"
    # - "192.168.0.0/16"
  
  # Optional: Cell validation (enable once you have registry populated)
  cell_registry_file: "/etc/loxilb/cells.json"
  enforce_cell_registry: false    # Start with false, enable after testing
  
  # Basic rate limits to prevent storms and overload
  max_ue_attach_per_gnb: 1000     # UE attachments per minute per gNB
  max_ng_setup_per_gnb: 5         # NG Setup attempts per minute per gNB

# Simple AMF failover (prevents service disruptions)
failover:
  health_check_interval_ms: 1000  # Check AMF health every second
  failover_cooldown_sec: 60       # Prevent failover flapping
  clear_ue_sessions: true         # Force clean UE re-establishment on failover

# Essential visibility for troubleshooting
logging:
  security_events_file: "/var/log/loxilb/n2-security.log"
  log_level: "INFO"               # Use "DEBUG" for initial testing
  log_blocked_attempts: true      # Log all blocked gNB attempts

# Metrics for monitoring (Prometheus compatible)
metrics:
  enabled: true
  port: 9090
  path: "/metrics"
```

**What This MVP Solves:**

| Customer Problem | MVP Solution | Lines of Config |
|-----------------|--------------|------------------|
| Rogue gNB from unauthorized IP | IP allowlist | 3 lines |
| gNB/UE attach storms | Rate limiting | 2 lines |
| AMF failures causing outages | Auto-failover | 3 lines |
| Lack of visibility | Logging + Metrics | 5 lines |

**Total: ~15 lines of configuration to solve core problems!**

---

### 8.2 Progressive Enhancement (Add After MVP Works)

Once your MVP is stable, add features incrementally based on your needs:

#### **Level 2: Add Cell Registry Validation**

If you detect gNBs claiming wrong cell IDs:

```yaml
security:
  enforce_cell_registry: true     # Enable cell validation
  max_cell_churn_per_gnb: 10     # Alert if gNB changes cells too often
```

#### **Level 3: Add Geographic Restrictions**

If you see attacks from foreign IPs:

```yaml
security:
  enforce_geo_restriction: true
  allowed_countries: ["KR"]       # Korea only
  block_vpn_ips: true            # Block known VPN exit nodes
```

#### **Level 4: Add Behavioral Detection**

If you need advanced anomaly detection:

```yaml
behavior:
  detect_impossible_mobility: true    # Detect UE "teleportation"
  max_cell_changes_per_ue: 10        # per hour
  detect_identity_churn: true        # Detect identity rotation attacks
```

#### **Level 5: Add SIEM Integration**

For enterprise SOC integration:

```yaml
response:
  auto_alert_to_soc: true
  siem_webhook: "https://soc.example.com/api/n2-alerts"
  alert_email: "noc-security@example.com"
```

---

### 8.3 Full Configuration Reference (All Features)

**Use this only if you need advanced features.** Most deployments won't need this complexity.

<details>
<summary>Click to expand full configuration with all features</summary>

```yaml
# N2 Gateway Full Configuration - All Features
version: "1.0"

# Transport-layer security
transport:
  enforce_ip_allowlist: true
  allowed_ip_ranges:
    - "10.20.0.0/16"
    - "172.16.0.0/12"
    - "192.168.0.0/16"
  
  enforce_geo_restriction: true
  allowed_countries: ["KR"]
  allowed_regions: ["KR-11", "KR-26"]
  block_foreign_ips: true
  block_vpn_ips: false

# Identity & NGAP security
identity:
  enforce_cell_registry: true
  cell_registry_file: "/etc/loxilb/cells.json"
  enforce_gnb_binding: true
  allow_gnb_id_change: false
  allow_plmn_change: false
  max_cell_churn_per_gnb: 10
  max_identity_changes: 3
  enforce_tai_validation: true

# Certificate validation
certificates:
  enforce_cert_validation: false
  cert_revocation_check: false
  max_ips_per_cert: 2
  alert_on_long_lived: true
  long_lived_threshold_days: 730

# Behavioral detection
behavior:
  detect_impossible_mobility: true
  max_cell_changes_per_ue: 10
  min_cell_change_interval_sec: 60
  detect_mass_events: true
  max_attach_rate_per_gnb: 100
  max_detach_rate_per_gnb: 50
  detect_setup_storms: true
  max_ng_setup_per_gnb: 5

# Rate limiting
rate_limits:
  gnb_initial_ue_msg_per_sec: 1000
  gnb_ng_setup_per_min: 5
  gnb_max_active_ues: 100000
  ue_msg_per_sec: 10
  ue_rebind_per_hour: 3
  global_new_ue_per_sec: 5000
  global_msg_per_sec: 100000

# AMF failover
failover:
  amf_health_check_interval_ms: 1000
  amf_failover_hold_down_sec: 60
  failover_flap_window_sec: 300
  max_failover_per_window: 3
  clear_ue_sessions: true
  reset_sctp_associations: true

# UE session management
ue_sessions:
  max_count: 1000000
  timeout_sec: 3600
  cleanup_interval_sec: 300

# Automated responses
response:
  auto_block_foreign_ip: true
  auto_quarantine_suspicious: true
  auto_alert_to_soc: true
  siem_webhook: "https://soc.example.com/api/n2-alerts"
  alert_email: "noc-security@example.com"

# Logging
logging:
  security_events:
    enabled: true
    log_file: "/var/log/loxilb/n2-security.log"
    log_level: "INFO"
    rotate_size_mb: 100
    rotate_count: 10
  audit_trail:
    enabled: true
    log_all_ng_setup: true
    log_all_blocked_attempts: true
  debug:
    enabled: false
    log_all_messages: false

# Observability
observability:
  metrics:
    enabled: true
    port: 9090
    path: "/metrics"
  dashboard:
    enabled: true
    refresh_interval_sec: 5
  tracing:
    enabled: false
    sample_rate: 0.01
```

</details>

### 8.4 Cell Registry File (Optional for MVP)

**File:** `/etc/loxilb/cells.json`

**MVP Version (Minimal):**
```json
{
  "version": "1.0",
  "cells": [
    {
      "cell_id": "0x12345",
      "authorized_gnb_ip": "10.20.30.40",
      "is_active": true
    },
    {
      "cell_id": "0x12346",
      "authorized_gnb_ip": "10.20.30.40",
      "is_active": true
    }
  ]
}
```

**Just 4 fields per cell!** Add cells as you deploy gNBs.

---

**Full Version (With Geographic & Detailed Info):**

<details>
<summary>Click to expand full cell registry format</summary>

```json
{
  "version": "1.0",
  "last_updated": "2026-01-21T00:00:00Z",
  "cells": [
    {
      "cell_id": "0x12345",
      "plmn_id": "0x45006",
      "tac": "0x0001",
      "region": "Seoul-Gangnam",
      "latitude": 37.4979,
      "longitude": 127.0276,
      "coverage_radius_m": 2000,
      "authorized_gnb_id": "0x1001",
      "authorized_ip": "10.20.30.0/24",
      "cell_type": "macro",
      "is_public": true,
      "is_active": true
    }
  ]
}
```

</details>

---

## 9. Testing Strategy (MVP-First Approach)

### 9.1 MVP Testing (Week 4 of Development)

**Philosophy:** Test only what you build. Focus on core security and reliability.

#### Unit Tests (MVP)

**Framework**: Google Test (C++) or Check (C)

**MVP Test Coverage (80% of critical paths):**
- ✅ NGAP parsing: UE IDs, gNB ID extraction
- ✅ IP allowlist matching
- ✅ Token bucket rate limiter
- ✅ AMF health detection
- ✅ Configuration loader

**Example MVP Test Cases:**
```c
TEST(NGAPParser, ExtractRanUeId) {
  // Test parsing Initial UE Message for RAN_UE_NGAP_ID
  uint8_t msg[256] = {...}; // Valid NGAP message
  ngap_msg_info_t info;
  ASSERT_EQ(0, ngap_proto_parse_basic(msg, sizeof(msg), &info));
  ASSERT_TRUE(info.has_ran_ue_id);
  ASSERT_EQ(0x12345, info.ran_ue_id);
}

TEST(Security, IPAllowlist) {
  // Test IP allowlist matching
  ASSERT_TRUE(ip_is_allowed("10.20.30.40"));   // In range
  ASSERT_FALSE(ip_is_allowed("203.45.67.89")); // Foreign IP
}

TEST(RateLimiter, PerGnbLimit) {
  // Test per-gNB rate limiting
  token_bucket_t bucket;
  token_bucket_init(&bucket, 1000, 1000); // 1000/min
  
  // Should allow 1000 in 1 minute
  for (int i = 0; i < 1000; i++) {
    ASSERT_TRUE(token_bucket_consume(&bucket, 1));
  }
  // 1001st should be blocked
  ASSERT_FALSE(token_bucket_consume(&bucket, 1));
}

TEST(Failover, CooldownPreventsFlapping) {
  // Test failover cooldown
  time_t last_failover = time(NULL);
  ASSERT_FALSE(failover_can_execute(last_failover, 60)); // Within cooldown
  
  last_failover = time(NULL) - 70; // 70 seconds ago
  ASSERT_TRUE(failover_can_execute(last_failover, 60));  // Outside cooldown
}
```

**MVP Test Metrics:**
- ✅ 80%+ code coverage for MVP features
- ✅ All tests pass in < 5 seconds
- ✅ Zero memory leaks (run with Valgrind)

---

#### Integration Tests (MVP)

**Setup**: gNB simulator + AMF mock + LoxiLB N2 gateway

**MVP Test Scenarios (Essential Only):**

**1. Security Tests (Core)**
```bash
# Test 1: Authorized gNB connects successfully
./test_gnb_connect --ip 10.20.30.40
# Expected: NG Setup succeeds, UE attach works

# Test 2: Unauthorized gNB blocked
./test_gnb_connect --ip 203.45.67.89
# Expected: Connection blocked immediately, logged

# Test 3: Rate limit enforcement
./test_ue_attach_storm --gnb 0x1001 --rate 1500
# Expected: First 1000/min succeed, rest dropped
```

**2. Failover Tests (Critical)**
```bash
# Test 4: AMF failure triggers failover
./test_amf_failover --kill-amf 0 --during-traffic
# Expected: Switch to AMF 1 in < 10 sec, UE sessions cleared

# Test 5: Cooldown prevents flapping
./test_amf_flapping --failure-rate 5/min
# Expected: Only 1 failover in 60 sec window, rest ignored
```

**3. Basic Operations (Sanity)**
```bash
# Test 6: Normal UE attach/detach
./test_ue_lifecycle --count 100
# Expected: All UEs attach and detach successfully

# Test 7: Metrics exported correctly
curl localhost:9090/metrics | grep n2_ue_sessions
# Expected: Accurate UE count
```

**MVP Integration Test Metrics:**
- ✅ All 7 core scenarios pass
- ✅ Zero crashes or hangs
- ✅ Logs/metrics accurate

---

### 9.2 Enhanced Testing (Weeks 6-9)

**Add tests as you add features:**

#### Additional Unit Tests (Enhanced)
- Cell registry validation
- gNB identity binding
- UE session state machine
- Procedure order validation

#### Additional Integration Tests (Enhanced)
```bash
# Cell ID spoofing
./test_cell_spoofing --gnb 0x1001 --claim-cell 0x99999

# Identity churn attack
./test_identity_churn --gnb-count 10 --churn-rate 5/sec

# UE session tracking
./test_ue_session_lifecycle --verify-amf-binding
```

---

### 9.3 Performance Testing (MVP Baseline)

**MVP Performance Tests (Run on production-like hardware):**

```bash
# Test 1: Baseline throughput
./perf_test --ues 10000 --duration 60s
# Target: 10K UE attachments in 60 sec, < 10ms latency

# Test 2: Rate limiting overhead
./perf_test --with-rate-limits --measure-latency
# Target: < 1ms added latency for rate limiter

# Test 3: Failover impact
./perf_test --during-failover --ues 5000
# Target: Failover completes in < 10 sec, no crashes
```

**MVP Performance Targets:**
- ✅ 10K+ messages/sec (enough for typical deployment)
- ✅ < 10ms p99 latency (acceptable for control plane)
- ✅ Support 100K+ concurrent UE sessions

**Note:** Full 100K msg/sec target deferred to Enhanced phase.

---

### 9.4 Security Testing (MVP - Basic)

**MVP Security Tests (Focus on implemented features):**

1. **IP Spoofing**: Try connecting from blocked IPs
   - Expected: Rejected, logged

2. **Rate Limit Bypass**: Send messages faster than limit
   - Expected: Dropped after threshold

3. **Malformed NGAP**: Send truncated/corrupted messages
   - Expected: Parsing fails gracefully, no crash

**Defer to Enhanced Phase:**
- Penetration testing (full security audit)
- Fuzzing (comprehensive NGAP fuzzing)
- Chaos engineering (network partitions, etc.)

---

### 9.5 Chaos Testing (Enhanced Only)

**Deferred to Sprint 7 (Production Hardening):**

```bash
# Random AMF failures
chaos-mesh amf-pod-kill --interval 30s

# Network partitions
chaos-mesh network-partition --split gNB/AMF

# Clock skew
chaos-mesh time-skew --offset +5min
```

**Not needed for MVP** - focus on core functionality first.

---

### Testing Timeline Summary

| Phase | Tests | Duration | Coverage |
|-------|-------|----------|----------|
| **MVP (Week 4)** | Unit + Integration (core) | 1 week | 80% of MVP features |
| **Enhanced (Week 9)** | + Enhanced scenarios | 1 week | 90% of enhanced features |
| **Advanced (Week 17)** | + Chaos, security audit | 2 weeks | 95%+ full coverage |

**Start simple, test incrementally as you build!**
   - 100K UEs attach simultaneously
   - 10K gNBs connected
   - Message rate: 100K msg/sec
   - Verify latency < 1ms (p99)

### 9.3 Chaos Engineering

**Tools**: Chaos Mesh, custom scripts

**Scenarios:**
- Random AMF failures
- Network partition (split brain)
- gNB connection drops
- Message loss/corruption
- Clock skew

**Success Criteria:**
- System recovers automatically
- No data corruption
- No UE session leaks

### 9.4 Security Testing

**Penetration Testing:**
- IP spoofing attempts
- Certificate replay attacks
- NGAP fuzzing (malformed messages)
- Credential stuffing
- DDoS simulation

**Compliance Testing:**
- GSMA NG.113 requirements
- 3GPP TS 38.413 conformance
- GDPR data handling

---

## 10. Performance Considerations

### 10.1 Performance Targets

| Metric | Target | Measurement |
|--------|--------|-------------|
| Message throughput | 100K msg/sec | Peak sustained |
| Latency (p50) | < 0.5ms | Gateway processing |
| Latency (p99) | < 1ms | Gateway processing |
| Concurrent UE sessions | 1M+ | Memory < 1GB |
| Concurrent gNBs | 10K+ | Memory < 500MB |
| Failover time | < 5 sec | Full switch |
| CPU usage | < 30% | 8-core system |

### 10.2 Optimization Techniques

#### Hash Table Performance
- Use `uthash` for O(1) lookups
- Preallocate buckets for expected load
- Periodic rehashing to maintain performance

#### Memory Management
- Pool allocation for frequent objects (UE sessions)
- Reference counting to avoid leaks
- Periodic cleanup of stale entries

#### Lock Contention
- Reader-writer locks for hot paths
- Lock-free data structures where possible
- Minimize critical section size

#### NGAP Parsing
- Reuse ASN.1 decoder structures
- Cache parsed results
- Lazy parsing (only extract needed IEs)

### 10.3 Scalability

**Vertical Scaling:**
- Leverage multiple cores (threading)
- NUMA-aware memory allocation
- CPU pinning for critical threads

**Horizontal Scaling:**
- Multiple gateway instances
- Consistent hashing for UE distribution
- Shared cell registry (Redis/etcd)
- Metrics aggregation

---

## 11. Deployment Guide

### 11.1 System Requirements

**Minimum:**
- CPU: 4 cores (Intel/AMD x86_64)
- RAM: 8GB
- Network: 10 Gbps
- OS: Linux kernel 5.4+ (for eBPF)

**Recommended (Production):**
- CPU: 16 cores
- RAM: 32GB
- Network: 25+ Gbps (bonded)
- OS: Ubuntu 22.04 LTS or RHEL 9

### 11.2 Installation

```bash
# 1. Install dependencies
apt-get update
apt-get install -y build-essential cmake libssl-dev \
                   libsctp-dev libnl-3-dev libelf-dev \
                   clang llvm

# 2. Clone repository
git clone https://github.com/loxilb-io/loxilb.git
cd loxilb

# 3. Build NGAP library
cd loxilb-ebpf/proto/ngap
make
cd ../../..

# 4. Build loxilb
make

# 5. Install
make install
```

### 11.3 Configuration

```bash
# 1. Create configuration directory
mkdir -p /etc/loxilb

# 2. Create base configuration
cat > /etc/loxilb/n2_gateway.yaml << 'EOF'
# ... (see Configuration Schema)
EOF

# 3. Create cell registry
cat > /etc/loxilb/cells.json << 'EOF'
# ... (see Cell Registry example)
EOF

# 4. Validate configuration
loxilb config validate /etc/loxilb/n2_gateway.yaml
```

### 11.4 Running

```bash
# Start loxilb with N2 gateway
loxilb --config /etc/loxilb/n2_gateway.yaml \
       --mode n2-gateway \
       --daemon

# Check status
loxilb status

# View logs
tail -f /var/log/loxilb/n2-security.log
```

### 11.5 Monitoring Setup

```bash
# 1. Install Prometheus
# (follow Prometheus installation guide)

# 2. Add loxilb scrape target
cat >> /etc/prometheus/prometheus.yml << 'EOF'
scrape_configs:
  - job_name: 'loxilb-n2'
    static_configs:
      - targets: ['localhost:9090']
EOF

# 3. Install Grafana
# (follow Grafana installation guide)

# 4. Import dashboard
# Use provided dashboard JSON template
```

---

## 12. Appendix

### 12.1 NGAP Procedure Codes

| Code | Name | Description |
|------|------|-------------|
| 0 | AMFConfigurationUpdate | AMF config update |
| 1 | AMFStatusIndication | AMF status |
| 2 | CellTrafficTrace | Trace activation |
| 3 | DeactivateTrace | Trace deactivation |
| 4 | DownlinkNASTransport | DL NAS message |
| 5 | DownlinkNonUEAssociatedNRPPaTransport | DL NRPPa |
| ... | ... | ... |
| 14 | InitialUEMessage | UE attach |
| 20 | NGSetup | gNB registration |
| 21 | NGReset | NG interface reset |

### 12.2 Security Alert Types

| Type | Severity | Description |
|------|----------|-------------|
| ALERT_FOREIGN_IP | Critical | gNB from unauthorized IP/geo |
| ALERT_IDENTITY_CHURN | High | gNB or UE ID changing |
| ALERT_CERT_SHARING | Critical | Cert used from multiple IPs |
| ALERT_MASS_ATTACH | High | Attach storm detected |
| ALERT_MASS_DETACH | Medium | Mass exodus from gNB |
| ALERT_IMPOSSIBLE_MOBILITY | High | UE teleportation |
| ALERT_UNKNOWN_CELL | High | Cell not in registry |
| ALERT_SETUP_STORM | Medium | Excessive NG Setup rate |

### 12.3 Configuration Examples

See separate files:
- `examples/config/carrier-production.yaml` - Full carrier deployment
- `examples/config/private-5g.yaml` - Enterprise private network
- `examples/config/lab-testing.yaml` - Development/testing
- `examples/cells/seoul-metro.json` - Cell registry for Seoul
- `examples/dashboards/grafana-n2.json` - Grafana dashboard

### 12.4 Troubleshooting Guide

**Problem: gNB connections being blocked**
- Check IP allowlist configuration
- Verify GeoIP database is up to date
- Review security event logs

**Problem: Failover not completing**
- Check AMF health status
- Verify network connectivity to both AMFs
- Check for flapping (anti-flap may be active)

**Problem: High latency**
- Check CPU usage (may need more cores)
- Review hash table sizes (may need tuning)
- Check for lock contention (profiling needed)

**Problem: UE sessions not cleaned up**
- Check timeout configuration
- Verify cleanup task is running
- Check for session leaks (memory profiling)

### 12.5 Performance Tuning

**For High Throughput:**
```yaml
rate_limits:
  global_msg_per_sec: 500000  # Increase from default
  
ue_sessions:
  cleanup_interval_sec: 600   # Reduce cleanup frequency
```

**For Low Latency:**
```yaml
failover:
  amf_health_check_interval_ms: 500  # More frequent checks
  
logging:
  security_events:
    log_level: "ERROR"  # Reduce logging overhead
```

**For High UE Count:**
```yaml
ue_sessions:
  max_count: 5000000  # Increase capacity
  timeout_sec: 7200   # Longer timeout
```

### 12.6 References

- **3GPP TS 38.413**: NG Application Protocol (NGAP)
- **GSMA NG.113**: SCP Security Guidelines
- **RFC 4960**: Stream Control Transmission Protocol (SCTP)
- **LoxiLB Documentation**: https://loxilb-io.github.io/loxilbdocs/
- **KT Femtocell Incident Report**: (internal reference)

---

## Document History

| Version | Date | Author | Changes |
|---------|------|--------|---------|
| 1.0 | 2026-01-21 | Design Team | Initial comprehensive design |

---

**END OF DESIGN DOCUMENT**
