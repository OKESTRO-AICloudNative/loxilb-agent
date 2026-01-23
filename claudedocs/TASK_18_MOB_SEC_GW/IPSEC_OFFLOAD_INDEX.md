# N2 Interface IPsec Offload - Documentation Index

**Version:** 2.0  
**Date:** 2026-01-17  
**Status:** ✅ **Phase 1 Complete** | 🚧 Phase 2 Next

---

## 🎉 Phase 1 Completion (January 17, 2026)

**Status:** Production-ready REST API with strongSwan integration

**Key Achievements:**
- ✅ 18 REST API endpoints operational
- ✅ PSK and certificate authentication
- ✅ VTI acceleration parameters configurable
- ✅ CICD validation tests passing
- ✅ Configuration reduction: 50 lines → 10 lines

**👉 Start Here:** **[Phase 1 Completion Summary](IPSEC_PHASE1_COMPLETION_SUMMARY.md)**

---

## 📚 NEW Documentation (Post-Phase 1)

### ⭐ **[PHASE 1 COMPLETION SUMMARY](IPSEC_PHASE1_COMPLETION_SUMMARY.md)** - What Was Built
Complete summary of Phase 1 implementation and validation.

**Key Topics:**
- REST API layer (18 endpoints with examples)
- Backend implementation (`pkg/loxinet/ipsec.go` - 997 lines)
- Data structures (9 IPsec types in `common/common.go`)
- strongSwan configuration generation
- Certificate management with validation
- VTI acceleration parameters
- CICD validation results (`cicd/secgw1/`)
- Performance baseline: 10 Gbps kernel XFRM

**Read this for:** Understanding what was actually built, how to use the APIs, and validation test results.

---

### ⭐ **[PHASE 2 REVISED PLAN](IPSEC_PHASE2_REVISED_PLAN.md)** - Next 6 Weeks
Revised eBPF offload implementation plan based on Phase 1 learnings.

**Key Topics:**
- **Week 1-2:** eBPF data structures (SA map, stats map)
- **Week 3-4:** eBPF fast-path (ESP detection, SA lookup, bypass)
- **Week 5:** Control plane integration (XFRM → eBPF sync)
- **Week 6:** CICD validation and performance testing
- **Changes from Original Plan:**
  - ✅ No user-space crypto initially (keep kernel XFRM)
  - ✅ Focus on SA lookup + bypass (not inline decryption)
  - ✅ Leverage VTI infrastructure (most common deployment)
  - ✅ Graceful fallback to kernel
- **Expected Performance:** +20-30% throughput (Phase 2), 10x (Phase 3)

**Read this for:** Practical eBPF implementation plan aligned with loxilb architecture and Phase 1 realities.

---

### ⭐ **[PHASE 2 PRODUCTION READY GUIDE](IPSEC_PHASE2_PRODUCTION_READY.md)** - Production Deployment ⭐
Comprehensive production readiness guide for Phase 2 eBPF offload.

**Key Topics:**
- **eBPF Map Lifecycle Management**
  - Initialization, verification, cleanup
  - SA entry lifecycle (create, update, delete)
  - Memory leak prevention (periodic audits, orphaned entry cleanup)
- **Closed ESP Cases - Edge Case Handling**
  - SA deletion during traffic (XDP_PASS, never DROP)
  - Rekeying overlap (old + new SA coexistence)
  - Stale SPI reuse detection and handling
  - "Fail open, not closed" principle
- **Release Strategy**
  - Feature flag system (instant enable/disable via API)
  - Gradual rollout (10% → 25% → 50% → 100%)
  - Instant rollback procedure (no restart needed)
  - Monitoring integration (Prometheus metrics)
- **Error Handling & Recovery**
  - Sync failure retry logic (exponential backoff)
  - Map full emergency cleanup
  - Transient error handling
- **Testing Strategy**
  - Unit tests (SA lifecycle, SPI collisions, map capacity)
  - Integration tests (sync, rekeying, audit, rollback, memory leak)
  - Production readiness checklist
- **Monitoring & Observability**
  - Key metrics (SA count, throughput, errors, map utilization)
  - Alert thresholds and escalation

**Read this for:** Production deployment best practices, edge case handling, and operational procedures for Phase 2.

---

## 📖 Core Documents (Original Design)

### 1. **[OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md)** - Start Here! 
Executive summary and design decisions.

**Key Topics:**
- Problem statement and current bottlenecks
- Solution architecture (hybrid eBPF bypass approach)
- Performance targets (10x throughput improvement)
- Timeline and milestones (8-10 weeks)
- Success metrics and risk assessment

**Read this first to understand:** Why we need IPsec offload, what approach we chose, and expected outcomes.

---

### 2. **[ARCHITECTURE](IPSEC_OFFLOAD_ARCHITECTURE.md)** - Technical Deep Dive
Detailed system architecture and data structures.

**Key Topics:**
- Component diagram (Control Plane + Data Plane)
- eBPF data structures (SA map, statistics map, config map)
- ESP packet processing flow in XDP
- Anti-replay protection algorithm
- Control plane integration (Go + NETLINK)

**Read this for:** Understanding how the system works internally, eBPF map design, and packet flow.

---

### 3. **[IMPLEMENTATION](IPSEC_OFFLOAD_IMPLEMENTATION.md)** - Developer Guide (Original)
Step-by-step implementation plan with code examples.

**Key Topics:**
- Phase 1: Foundation (Week 1-2) - eBPF setup, ESP detection
- Phase 2: SA Synchronization (Week 3-4) - NETLINK integration
- Phase 3: Performance Optimization (Week 5-6)
- Phase 4: Hardware Offload (Week 7-8)
- Phase 5: Testing & Validation (Week 9-10)
- Code examples for each component

**Read this for:** Original comprehensive implementation approach with all code examples.

---

### 4. **[IMPLEMENTATION PLAN](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)** - Original Phased Delivery Strategy
Original detailed implementation plan (superseded by Phase 1 Completion + Phase 2 Revised).

**Status:** Historical reference - see Phase 1 Completion Summary for actual implementation

**Key Topics:**
- **Phase 1 (Weeks 1-4): strongSwan API Integration** ✅ COMPLETE
  - See [Phase 1 Completion Summary](IPSEC_PHASE1_COMPLETION_SUMMARY.md) for actual implementation
- **Phase 2 (Weeks 5-10): eBPF Bypass + Plugin Architecture** 🚧 REVISED
  - See [Phase 2 Revised Plan](IPSEC_PHASE2_REVISED_PLAN.md) for updated approach
- **Phase 3 (Weeks 11-14): Hardware Offload Plugins** - Future
  - Intel QAT plugin (50-100 Gbps)
  - NXP DPAA2 plugin (40-80 Gbps)

**Read this for:** Original design thinking (historical context). Use new Phase 1/2 docs for current plans.

---

### 5. **[PERFORMANCE](IPSEC_OFFLOAD_PERFORMANCE.md)** - Optimization & Benchmarks
Performance analysis and tuning guide.

**Key Topics:**
- Current baseline (kernel XFRM) performance
- Bottleneck analysis (30µs XFRM, 15µs crypto, 5µs SCTP)
- Expected improvements (5x throughput, 3x latency)
- Testing methodology (iperf3, BPF histograms, stress tests)
- Optimization techniques (eBPF code, memory layout, NIC tuning)

**Read this for:** Understanding performance characteristics, benchmarking procedures, and optimization strategies.

---

### 5. **[API SPECIFICATION](IPSEC_OFFLOAD_API.md)** - REST API & CLI
Complete API documentation for users and integrators.

**Key Topics:**
- REST API endpoints (config, status, SA management, tunnel mgmt)
- **Certificate management APIs** (upload, validate, list, delete certificates)
- CA certificate trust store management
- Certificate-based tunnel creation
- PSK-based tunnel creation (testing/small deployments)
- Request/response formats (JSON)
- CLI commands (`loxicmd` subcommands)
- WebSocket API for real-time updates
- Error codes and handling

**Read this for:** How to interact with the IPsec offload system programmatically, including certificate lifecycle management, including certificate lifecycle management.

---

## 📚 Supplementary Documents

### 6. **[DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md)** - Operational Guide ⭐
Practical deployment workflows for production environments.

**Key Topics:**
- **Scenario 1: Manual PSK Deployment** (Testing, 10-50 tunnels)
  - Quick setup with shared secrets
  - Manual configuration exchange
  - Suitable for lab/dev environments
- **Scenario 2: Certificate-Based Deployment** (Production, 100+ tunnels) ⭐⭐
  - PKI infrastructure setup (CA, certificates)
  - Certificate generation and distribution
  - Automated certificate lifecycle management
  - Mutual authentication
  - Certificate revocation (CRL/OCSP)
- **Scenario 3: Kubernetes Operator** (Cloud-native, 1000+ tunnels)
  - K8s CRDs for tunnel management
  - Cert-manager integration
  - Auto-scaling and high availability
- Information exchange requirements between loxilb and clients (gNodeB/RAN)
- Troubleshooting guides

**Read this for:** Step-by-step operational procedures for deploying IPsec tunnels in production, especially certificate-based PKI workflows.

---

### 7. **[CERTIFICATE MANAGEMENT](CERTIFICATE_MANAGEMENT_ADDITIONS.md)** - Certificate Infrastructure Guide
Comprehensive certificate management implementation details.

**Key Topics:**
- Certificate/PEM key management APIs (8 new endpoints)
- Certificate validation logic (PEM format, key matching, expiry, chain validation)
- Data structures (IPsecCertificate, IPsecCACertificate)
- Handler implementations for certificate operations
- Security considerations (private key protection, access control)
- File system management (/etc/ipsec.d/ structure)
- Integration with strongSwan certificate paths
- Implementation checklist (4 phases)

**Read this for:** Technical details on certificate management infrastructure, validation logic, and implementation tasks.

---

### 8. **[DESIGN REVIEW SUMMARY](DESIGN_REVIEW_SUMMARY.md)** - Pattern Alignment Review
Documentation of design alignment with loxilb codebase patterns.

**Key Topics:**
- 10 critical misalignments identified and fixed
- API path corrections (/netlox/v1 base path)
- Port standardization (11111 instead of 8080)
- Handler pattern alignment (tk.LogIt, ResultResponse, loxiNetH receiver)
- eBPF map pattern fixes (struct bpf_map_def with HAVE_LEGACY_BPF_MAPS)
- Naming convention corrections (Del instead of Delete)
- Interface method patterns (NetIPsecTunnelAdd, NetIPsecTunnelDel)
- Pattern reference guide for future development

**Read this for:** Understanding how IPsec design aligns with existing loxilb patterns and conventions.

---

### 9. **[SWAGGER UPDATES](SWAGGER_YML_UPDATES.md)** - OpenAPI Specification Guide
Documentation of swagger.yml additions for IPsec APIs.

**Key Topics:**
- 22 API endpoints added to swagger.yml
- 14 schema definitions (IPsecCertificateMod, IPsecTunnelMod, etc.)
- OpenAPI 2.0 specification details
- Request/response schemas
- Handler generation workflow (build_api.sh)
- Handler registration pattern
- Testing and validation procedures

**Read this for:** Details on swagger.yml changes and how to regenerate API operations.

---

### 10. **[TESTING PHASE 1](IPSEC_OFFLOAD_TESTING_PHASE1.md)** - Phase 1 Test Suite
Comprehensive testing guide for Phase 1 (strongSwan API integration).

**Key Topics:**
- **Test Suite 1:** Global configuration (2 tests)
- **Test Suite 2:** Certificate management (18 tests)
  - Certificate upload and validation
  - Invalid certificate rejection
  - Certificate lifecycle (list, get, delete)
  - Certificates in use protection
- **Test Suite 3:** Tunnel creation (8 tests)
  - PSK-based tunnels
  - Certificate-based tunnels
  - Certificate validation on tunnel creation
  - IKEv2 vs manual mode distinction
- **Test Suite 4:** End-to-end traffic testing
  - SCTP over IPsec
  - Performance baselines
  - ESP packet verification
- Validation criteria and expected outputs

**Read this for:** Test cases, validation procedures, and acceptance criteria for Phase 1.

---

### 11. **[TESTING STRATEGY](IPSEC_OFFLOAD_TESTING.md)** *(Coming Soon)*
Test plans and validation procedures.

**Key Topics:**
- Unit tests (eBPF maps, Go functions)
- Integration tests (end-to-end scenarios)
- Performance tests (throughput, latency, scalability)
- Security tests (replay attacks, SA expiry)
- Regression tests

---

## 🎯 Quick Navigation by Role

### **For Product Managers:**
1. Read [OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md) for business case and timeline
2. Review [DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md) for production deployment scenarios (especially Scenario 2)
3. Review success metrics in [PERFORMANCE](IPSEC_OFFLOAD_PERFORMANCE.md#performance-comparison-matrix)
4. Check [API SPECIFICATION](IPSEC_OFFLOAD_API.md#2-certificate-management) for certificate management UX
5. Check [API SPECIFICATION](IPSEC_OFFLOAD_API.md#4-tunnel-management-simplified-api) for tunnel management UX

### **For Engineering Managers:**
1. Read [OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md) for project scope
2. Review [IMPLEMENTATION PLAN](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) for phased delivery (strongSwan first, then eBPF)
3. Check [CERTIFICATE MANAGEMENT](CERTIFICATE_MANAGEMENT_ADDITIONS.md) for Phase 1 certificate tasks
4. Review [DESIGN REVIEW SUMMARY](DESIGN_REVIEW_SUMMARY.md) for pattern compliance
5. Check risk mitigation in [OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md#risks-and-mitigations)

### **For eBPF Developers:**
1. Read [ARCHITECTURE](IPSEC_OFFLOAD_ARCHITECTURE.md) for eBPF design
2. Follow [IMPLEMENTATION](IPSEC_OFFLOAD_IMPLEMENTATION.md) Phase 1-3 for eBPF tasks
3. Study [PERFORMANCE](IPSEC_OFFLOAD_PERFORMANCE.md#optimization-techniques) for optimization

### **For Go Developers:**
1. Read [ARCHITECTURE](IPSEC_OFFLOAD_ARCHITECTURE.md#control-plane-integration) for Go integration
2. Review [DESIGN REVIEW SUMMARY](DESIGN_REVIEW_SUMMARY.md) for loxilb handler patterns
3. Follow [IMPLEMENTATION PLAN](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) Phase 1 for strongSwan API tasks
4. Study [CERTIFICATE MANAGEMENT](CERTIFICATE_MANAGEMENT_ADDITIONS.md) for certificate validation logic
5. Implement [API SPECIFICATION](IPSEC_OFFLOAD_API.md) endpoints (especially Section 2: Certificate Management)
6. Check [SWAGGER UPDATES](SWAGGER_YML_UPDATES.md) for API generation workflow

### **For DevOps Engineers:**
1. Read [DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md) for operational workflows (start with Scenario 2)
2. Review [API SPECIFICATION](IPSEC_OFFLOAD_API.md#2-certificate-management) for certificate operations
3. Read [API SPECIFICATION](IPSEC_OFFLOAD_API.md#5-command-line-interface-loxicmd) for CLI
4. Check [IMPLEMENTATION PLAN](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md#milestone-52-simplified-configuration) for auto-config
5. Review [PERFORMANCE](IPSEC_OFFLOAD_PERFORMANCE.md#performance-testing-methodology) for monitoring

### **For QA Engineers:**
1. Read [OVERVIEW](IPSEC_OFFLOAD_OVERVIEW.md#success-metrics) for acceptance criteria
2. Study [TESTING PHASE 1](IPSEC_OFFLOAD_TESTING_PHASE1.md) for Phase 1 test suite (certificate mgmt, tunnels)
3. Review [DEPLOYMENT PROCESS](IPSEC_DEPLOYMENT_PROCESS.md) for end-to-end integration testing scenarios
4. Review [PERFORMANCE](IPSEC_OFFLOAD_PERFORMANCE.md#performance-testing-methodology) for performance test procedures
5. Check [TESTING STRATEGY](IPSEC_OFFLOAD_TESTING.md) for comprehensive test plan (when available)

---

## 🔄 Development Workflow (Updated - Phased Approach)

```
┌─────────────────────────────────────────────────────────┐
│              Week 1-2: API Foundation (Phase 1a)        │
│  Task: Swagger, handlers, certificate management APIs   │
│  Docs: Implementation Plan → API Spec → Swagger Updates │
└───────────────────────┬─────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────┐
│         Week 3-4: strongSwan Integration (Phase 1b)     │
│  Task: Certificate validation, tunnel creation, IKEv2   │
│  Docs: Certificate Management → Deployment Process      │
└───────────────────────┬─────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────┐
│         Week 5-6: eBPF Infrastructure (Phase 2a)        │
│  Task: ESP detection, SA maps, plugin framework         │
│  Docs: Architecture → Implementation Plan Phase 2       │
└───────────────────────┬─────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────┐
│         Week 7-8: Fast-Path Bypass (Phase 2b)           │
│  Task: Kernel plugin, GoCrypto plugin, 2.5x throughput  │
│  Docs: Performance → Implementation Plan Phase 2        │
└───────────────────────┬─────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────┐
│       Week 9-10: Hardware Offload (Phase 3 - Optional)  │
│  Task: QAT/DPAA2 plugins, 50-100 Gbps throughput        │
│  Docs: Implementation Plan Phase 3                      │
└───────────────────────┬─────────────────────────────────┘
                        │
                        ▼
┌─────────────────────────────────────────────────────────┐
│            Week 11-12: Testing & Validation             │
│  Task: Integration tests, performance benchmarks, CICD  │
│  Docs: Testing Phase 1 → Testing Strategy               │
└─────────────────────────────────────────────────────────┘
```

**Key Changes:**
- **Phase 1 (Weeks 1-4):** strongSwan API integration first (working solution fast)
- **Phase 2 (Weeks 5-8):** eBPF bypass for performance (2.5x improvement)
- **Phase 3 (Weeks 9-10):** Hardware offload plugins (50-100 Gbps, optional)
- **Certificate management** integrated in Phase 1 for production deployment

---

## 📊 Performance Targets Summary

| Metric | Current | Target | Improvement |
|--------|---------|---------|-------------|
| **Throughput** | 10 Gbps | 50 Gbps | **5x** |
| **Latency P50** | 50 µs | 15 µs | **3x** |
| **CPU @ 10Gbps** | 80% | 40% | **2x** |
| **Max SAs** | 10K | 100K | **10x** |
| **Config Lines** | 50+ | 10 | **5x** |
| **Max Tunnels (PSK)** | 50 | 50 | Manual limit |
| **Max Tunnels (Cert)** | - | 1000+ | Production scale |
| **Cert Validation** | N/A | <100ms | Upload time |

---

## 🚀 Related Projects

### **Phase 1 (This Project): IPsec Offload**
- Goal: 10x throughput via eBPF bypass
- Timeline: 8-10 weeks
- Status: Design phase

### **Phase 2 (Future): NGAP Deep Packet Inspection**
- Goal: Protocol-aware N2 load balancing
- Dependencies: Phase 1 complete
- Status: Design pending

### **Phase 3 (Future): E2AP Support**
- Goal: O-RAN E2 interface for RIC
- Dependencies: Phase 1 complete
- Status: Research phase

---

## 📝 Document Conventions

### Status Badges
- ✅ **Implemented** - Code complete and tested
- 🚧 **In Progress** - Currently being developed
- 📋 **Planned** - Scheduled for future
- 🔮 **Research** - Exploratory phase

### Code Blocks
- **C code:** eBPF kernel-space code
- **Go code:** Control plane code
- **Bash:** CLI commands and scripts
- **JSON:** API requests/responses

### Diagrams
- **ASCII art:** High-level architecture
- **Mermaid:** Flowcharts and sequences (if needed)

---

## 🤝 Contributing

### Updating Documentation
1. Create feature branch: `git checkout -b doc/ipsec-update`
2. Edit relevant markdown files
3. Update this index if adding new documents
4. Commit with clear message: `docs(ipsec): Add rekey procedure`
5. Create pull request

### Adding New Documents
1. Follow naming convention: `IPSEC_OFFLOAD_<TOPIC>.md`
2. Add entry to this index
3. Link from related documents
4. Update "Related Documents" section in other files

---

## 📧 Contact

**Technical Lead:** TBD  
**eBPF Expert:** TBD  
**Go Backend:** TBD  
**Performance Engineer:** TBD

---

**Last Updated:** 2026-01-16  
**Next Review:** After Phase 1 completion (Week 6)
