# Plugin Architecture - Implementation Priority Matrix

**Purpose:** Guide development order for maximum value delivery  
**Timeline:** 4-6 weeks for complete system

---

## Priority Matrix

| Feature | Business Value | Implementation Effort | Priority | Timeline |
|---------|----------------|----------------------|----------|----------|
| **Plugin Core** | HIGH (foundation) | Medium (3-4 days) | 🔴 P0 | Week 1 |
| **OpenAI Parser** | HIGH (80% use cases) | Medium (3-4 days) | 🔴 P0 | Week 1-2 |
| **Service Catalogs** | HIGH (config mgmt) | Medium (3-5 days) | 🔴 P0 | Week 2 |
| **Body Capture** | HIGH (data source) | Low (2-3 days) | 🔴 P0 | Week 2 |
| **File Cleanup** | HIGH (security) | Low (2 days) | 🟡 P1 | Week 3 |
| **PII Redaction** | MEDIUM (compliance) | Medium (3 days) | 🟡 P1 | Week 3 |
| **REST API** | MEDIUM (ops) | Low (2 days) | 🟡 P1 | Week 3 |
| **MCP Parser** | LOW (future) | Medium (3-4 days) | 🟢 P2 | Week 4 |
| **GraphQL Parser** | LOW (niche) | Medium (3-4 days) | 🟢 P2 | Week 5 |
| **Hot Reload** | LOW (nice-to-have) | High (5-7 days) | 🔵 P3 | Future |

---

## Week-by-Week Breakdown

### Week 1: Foundation (Days 1-5) 🔴 CRITICAL

**Goal:** Working plugin system with OpenAI parser

#### Day 1-2: Plugin Core
- [ ] Create `pkg/loxinet/payload_plugin.go` (interface definitions)
- [ ] Create `pkg/loxinet/payload_registry.go` (registry implementation)
- [ ] Create `pkg/plugins/plugins.go` (auto-registration)
- [ ] Write unit tests for registry
- **Deliverable:** Plugin system compiles and registers dummy parser

#### Day 3-5: OpenAI Parser
- [ ] Create `pkg/plugins/openai/openai_parser.go`
- [ ] Implement Parse() for basic fields (model, temperature, prompts)
- [ ] Implement Validate() for OpenAI request detection
- [ ] Write comprehensive unit tests
- [ ] Test with real OpenAI API requests
- **Deliverable:** OpenAI parser extracts 10+ attributes correctly

**Success Criteria:**
```bash
curl http://localhost:11111/config/plugins | jq
# Output: [{"name": "openai_v1", "protocol": "openai", ...}]
```

---

### Week 2: Integration (Days 6-10) 🔴 CRITICAL

**Goal:** End-to-end deep inspection working

#### Day 6-8: Service Catalogs
- [ ] Create `pkg/loxinet/service_catalog.go` (data structures)
- [ ] Create `pkg/loxinet/catalog_cgo_bridge.go` (C ↔ Go bridge)
- [ ] Implement YAML config parsing
- [ ] Add catalog CRUD REST endpoints
- [ ] Write integration tests
- **Deliverable:** Catalogs loaded from YAML and accessible via API

#### Day 9-10: Body Capture (C Dataplane)
- [ ] Implement `capture_body_to_tmpfs()` in sockproxy.c
- [ ] Implement `should_sample()` in sockproxy.c
- [ ] Implement `lookup_catalog_id()` in sockproxy.c
- [ ] Modify `handle_on_body()` to store body
- [ ] Integrate with `emit_trace_event()`
- [ ] Test with curl + large JSON bodies
- **Deliverable:** Bodies captured to tmpfs, events contain filename

**Success Criteria:**
```bash
# After sending POST request
ls /dev/shm/loxilb-trace/
# Output: 12345-0af7abc123.json

# Check event has body reference
curl http://localhost:11111/config/trace/status | jq '.events[0].has_body_file'
# Output: true
```

---

### Week 3: Production Hardening (Days 11-15) 🟡 HIGH

**Goal:** Security, monitoring, operations

#### Day 11-12: File Cleanup
- [ ] Create `pkg/loxinet/lxb_trace_file_reaper.go`
- [ ] Implement background reaper (60s interval)
- [ ] Create `pkg/loxinet/lxb_tmpfs_monitor.go`
- [ ] Implement usage monitoring and alerts
- [ ] Add systemd tmpfiles.d config
- **Deliverable:** Stale files cleaned automatically, no leaks

#### Day 13: PII Redaction
- [ ] Implement email pattern redaction
- [ ] Implement phone number pattern redaction
- [ ] Implement credit card pattern redaction
- [ ] Add per-catalog PII config
- [ ] Test with sensitive data
- **Deliverable:** PII redacted before/after parsing

#### Day 14-15: REST API & Monitoring
- [ ] Add `/config/plugins` endpoints
- [ ] Add `/config/catalogs` endpoints
- [ ] Implement Prometheus metrics for parsers
- [ ] Create Grafana dashboard for deep inspection
- [ ] Write REST API tests
- **Deliverable:** Full operational visibility

**Success Criteria:**
```bash
# No stale files after 2 minutes
sleep 120 && ls /dev/shm/loxilb-trace/ | wc -l
# Output: 0

# PII redacted
curl http://localhost:11111/config/catalogs/1 | jq '.tracing.pii_redaction'
# Output: true
```

---

### Week 4: Future Parsers (Days 16-20) 🟢 MEDIUM

**Goal:** Extend to MCP protocol

#### Day 16-18: MCP Parser
- [ ] Create `pkg/plugins/mcp/mcp_parser.go`
- [ ] Implement JSON-RPC 2.0 parsing
- [ ] Extract: method, tool_name, resource_uri, prompt_name
- [ ] Write unit tests
- **Deliverable:** MCP protocol supported

#### Day 19-20: Testing & Documentation
- [ ] End-to-end tests with MCP server
- [ ] Update documentation
- [ ] Create example MCP service catalog
- **Deliverable:** MCP parser production-ready

---

### Week 5-6: Optional Enhancements 🔵 LOW

**Goal:** Additional protocols, advanced features

#### GraphQL Parser (3-4 days)
- [ ] Create `pkg/plugins/graphql/graphql_parser.go`
- [ ] Extract: operation_name, query_complexity, variables
- [ ] Handle introspection queries
- [ ] Test with real GraphQL APIs

#### Hot Reload (5-7 days)
- [ ] Implement file watcher for plugin updates
- [ ] Add parser versioning and rollback
- [ ] Test hot-reload without downtime
- [ ] Update documentation

---

## Milestone Deliverables

### Milestone 1: MVP (End of Week 2) ✅

**Capabilities:**
- ✅ Plugin system with registry
- ✅ OpenAI parser (10+ attributes)
- ✅ Service catalogs (YAML config)
- ✅ Body capture to tmpfs
- ✅ Basic span enrichment

**Demo:**
```bash
# Send OpenAI-compatible request
curl -X POST http://lb-vip/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"gpt-4","messages":[{"role":"user","content":"test"}]}'

# View in Jaeger with attributes:
# - openai.model = "gpt-4"
# - openai.provider = "openai"
# - openai.message_count = 1
```

---

### Milestone 2: Production-Ready (End of Week 3) ✅

**Capabilities:**
- ✅ File cleanup (no leaks)
- ✅ PII redaction
- ✅ REST API for management
- ✅ Prometheus metrics
- ✅ Security hardening

**Acceptance Criteria:**
- [ ] 24-hour soak test: No file leaks, no panics
- [ ] 10K req/s load test: <1% CPU overhead
- [ ] PII test: Emails/phones/cards redacted
- [ ] API test: All endpoints return 200

---

### Milestone 3: Multi-Protocol (End of Week 4) ✅

**Capabilities:**
- ✅ MCP parser
- ✅ Multi-protocol routing
- ✅ Protocol auto-detection

**Demo:**
```bash
# OpenAI request
curl http://lb-vip/v1/chat/completions -d '{"model":"gpt-4",...}'
# → openai parser → openai.* attributes

# MCP request
curl http://lb-vip/mcp-server -d '{"jsonrpc":"2.0","method":"tools/call",...}'
# → mcp parser → mcp.* attributes

# Both visible in Jaeger with correct protocol tags
```

---

## Risk Assessment

| Risk | Impact | Mitigation | Status |
|------|--------|------------|--------|
| **C body capture memory leak** | HIGH | Add unit tests, valgrind | Week 2 |
| **Parser crashes break tracing** | HIGH | Timeout + panic recovery (built-in) | Week 1 |
| **tmpfs fills disk** | MEDIUM | Size limits + monitoring | Week 3 |
| **PII leaks to Jaeger** | HIGH | Redaction + audit logs | Week 3 |
| **OpenAI API changes** | LOW | Versioned parsers | Week 1 |

---

## Resource Requirements

### Team
- **1 Senior Go Developer** (plugin system, registry, OpenAI parser) - Weeks 1-2
- **1 C Developer** (body capture, catalog lookup) - Week 2
- **1 DevOps Engineer** (monitoring, cleanup, testing) - Week 3

### Infrastructure
- **Development:** 1 VM (4 CPU, 8GB RAM)
- **Staging:** Jaeger + Prometheus + Grafana
- **Testing:** Load testing tool (wrk, k6)

---

## Success Metrics

### Performance (Week 3)
- [ ] Parser overhead: <100µs per request (p95)
- [ ] CPU impact: <1% at 10K req/s
- [ ] Memory leak: 0 over 24 hours
- [ ] File cleanup: <10ms delay (p99)

### Functionality (Week 4)
- [ ] OpenAI parser accuracy: >95% attribute extraction
- [ ] PII redaction: 100% coverage (email, phone, CC)
- [ ] Protocol support: 2+ parsers (OpenAI, MCP)
- [ ] Catalog flexibility: 10+ catalogs configured

### Operations (Week 3)
- [ ] REST API coverage: 100% endpoints tested
- [ ] Monitoring: 10+ Prometheus metrics
- [ ] Documentation: Plugin quick start <5 pages
- [ ] Developer onboarding: <2 hours to first plugin

---

## Go/No-Go Criteria

### Week 1 Gate (Plugin Core)
- ✅ Registry compiles and passes tests
- ✅ OpenAI parser extracts ≥5 attributes
- ✅ Unit test coverage >80%
- **Decision:** Proceed to Week 2

### Week 2 Gate (Integration)
- ✅ Bodies captured to tmpfs
- ✅ Catalogs loaded from YAML
- ✅ End-to-end trace with attributes in Jaeger
- **Decision:** Proceed to Week 3 OR iterate Week 2

### Week 3 Gate (Production)
- ✅ 24-hour soak test passes
- ✅ PII redaction verified
- ✅ No memory leaks detected
- **Decision:** Production deployment OR extend hardening

---

## Rollout Strategy

### Phase 1: Canary (10% traffic)
- Deploy to 1 edge node
- Monitor for 48 hours
- Key metrics: CPU, memory, file count, error rate

### Phase 2: Progressive (50% traffic)
- Deploy to 50% of fleet
- Monitor for 1 week
- Verify Jaeger attributes quality

### Phase 3: Full Rollout (100% traffic)
- Deploy to all nodes
- Enable PII redaction
- Scale monitoring

### Rollback Plan
- Disable deep inspection: `deep_inspection: false` in catalogs
- Falls back to basic HTTP tracing
- No data loss, minimal impact

---

## Conclusion

**Recommended Path:** Focus on **P0 items** (Weeks 1-2) to achieve MVP with OpenAI support. This delivers 80% of value with 40% of effort.

**Next Review:** End of Week 2 (Milestone 1 demo)

**Total Effort:** 15-20 days for production-ready OpenAI deep inspection system.
