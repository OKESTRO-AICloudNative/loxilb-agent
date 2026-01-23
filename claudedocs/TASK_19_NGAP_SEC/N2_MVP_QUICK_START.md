# N2 Gateway MVP - Quick Start Guide

**Goal:** Get a secure N2 gateway running in 3 weeks

---

## Day 1: Configuration

Create `/etc/loxilb/n2_gateway.yaml`:

```yaml
version: "1.0"

security:
  allowed_ip_ranges:
    - "10.20.0.0/16"           # CHANGE THIS to your gNB network
  max_ue_attach_per_gnb: 1000
  max_ng_setup_per_gnb: 5

failover:
  health_check_interval_ms: 1000
  failover_cooldown_sec: 60
  clear_ue_sessions: true

logging:
  security_events_file: "/var/log/loxilb/n2-security.log"
  log_level: "INFO"

metrics:
  enabled: true
  port: 9090
```

**Done!** That's your entire configuration.

---

## Week 1: Core Implementation

### Monday-Tuesday: NGAP Parser Enhancement
**File:** `loxilb-ebpf/common/ngap_helper.c`

**Add:**
```c
typedef struct ngap_msg_info {
  uint32_t ran_ue_id;
  uint64_t amf_ue_id;
  uint32_t gnb_id;
  bool has_ran_ue_id;
  bool has_amf_ue_id;
  bool has_gnb_id;
  bool is_initial_ue_msg;
  bool is_ng_setup;
  uint8_t procedure_code;
} ngap_msg_info_t;

int ngap_proto_parse_basic(void *msg, size_t len, ngap_msg_info_t *info);
```

**Extract:** RAN_UE_NGAP_ID, AMF_UE_NGAP_ID, gNB ID

---

### Wednesday: IP Allowlist
**File:** `loxilb-ebpf/common/sockproxy_security.c` (new)

**Add:**
```c
typedef struct ip_range {
  uint32_t network;
  uint32_t netmask;
} ip_range_t;

ip_range_t allowed_ranges[MAX_RANGES];
int num_ranges;

bool ip_is_allowed(uint32_t ip) {
  for (int i = 0; i < num_ranges; i++) {
    if ((ip & allowed_ranges[i].netmask) == allowed_ranges[i].network) {
      return true;
    }
  }
  return false;
}
```

**Hook:** Check on SCTP connect, block if not in allowlist

---

### Thursday: Rate Limiter
**File:** `loxilb-ebpf/common/sockproxy_ratelimit.c` (new)

**Add:**
```c
typedef struct token_bucket {
  uint32_t tokens;
  uint32_t capacity;
  uint32_t refill_rate;
  time_t last_refill;
} token_bucket_t;

bool token_bucket_consume(token_bucket_t *bucket, uint32_t cost);
```

**Track:** Per gNB association, limit Initial UE msg and NG Setup

---

### Friday: Integration + Testing
- Load configuration from YAML
- Wire up security checks in proxy path
- Unit tests for parser, allowlist, rate limiter
- Test with gNB simulator

---

## Week 2: Failover + Observability

### Monday-Tuesday: Simple Failover
**File:** `loxilb-ebpf/common/sockproxy.c` (enhance existing)

**Add:**
```c
typedef struct amf_health {
  int ep_idx;
  bool is_up;
  time_t last_check;
  time_t last_failover;
} amf_health_t;

void check_amf_health(proxy_epval_t *epval) {
  // Check SCTP association state
  // If primary down, switch to standby
  // Clear UE sessions
  // Apply cooldown timer
}
```

---

### Wednesday: Metrics Exporter
**File:** `loxilb-ebpf/common/metrics.c` (new)

**Expose Prometheus metrics:**
```
n2_gnb_associations_total
n2_ue_sessions_total
n2_blocked_ips_total
n2_rate_limited_total
n2_amf_failovers_total
n2_ngap_messages_total{type="initial_ue"}
n2_ngap_drops_total{reason="blocked_ip"}
```

**HTTP server:** Simple HTTP server on port 9090

---

### Thursday: Logging
**File:** `loxilb-ebpf/common/logging.c`

**Log to file:**
```json
{
  "timestamp": "2026-01-21T14:30:15Z",
  "level": "WARN",
  "event": "blocked_ip",
  "source_ip": "203.45.67.89",
  "reason": "not_in_allowlist",
  "action": "rejected"
}
```

---

### Friday: Integration + Testing
- Wire up failover logic
- Expose metrics endpoint
- Add logging to all security events
- Integration tests for failover

---

## Week 3: Testing + Polish

### Monday-Tuesday: Integration Testing
Run 7 core test scenarios:
1. Authorized gNB connects
2. Unauthorized IP blocked
3. Rate limit enforcement
4. AMF failover
5. Cooldown prevents flapping
6. Normal UE lifecycle
7. Metrics accuracy

---

### Wednesday: Performance Testing
- 10K UE attachments
- Measure latency (target: < 10ms p99)
- Verify rate limiting overhead
- Failover during load

---

### Thursday: Documentation
- Configuration guide
- Troubleshooting guide
- Metrics reference
- API documentation (for /metrics endpoint)

---

### Friday: Demo + Handoff
- Demonstrate blocking rogue gNB
- Demonstrate AMF failover
- Show metrics dashboard
- Prepare for deployment

---

## Deployment Checklist

### Prerequisites
- [ ] Linux kernel 5.4+ (for eBPF)
- [ ] 4+ CPU cores
- [ ] 8GB+ RAM
- [ ] LoxiLB base installation

### Configuration
- [ ] Update `allowed_ip_ranges` to match your gNB network
- [ ] Set `max_ue_attach_per_gnb` based on your capacity
- [ ] Configure log file path
- [ ] Test configuration: `loxilb --config-check n2_gateway.yaml`

### Testing
- [ ] Connect test gNB from allowed IP (should work)
- [ ] Connect test gNB from blocked IP (should reject)
- [ ] Send 1500 UE attachments/min (should rate limit)
- [ ] Kill primary AMF (should failover)
- [ ] Check metrics: `curl localhost:9090/metrics`

### Monitoring
- [ ] Set up Prometheus scraper for `:9090/metrics`
- [ ] Create Grafana dashboard
- [ ] Configure log aggregation
- [ ] Set up alerts for blocked IPs

---

## Troubleshooting

### "gNB can't connect"
1. Check if gNB IP is in `allowed_ip_ranges`
2. Check logs: `tail -f /var/log/loxilb/n2-security.log`
3. Look for `blocked_ip` events

### "Rate limiting too aggressive"
1. Increase `max_ue_attach_per_gnb` in config
2. Restart LoxiLB: `systemctl restart loxilb`
3. Monitor metrics: `curl localhost:9090/metrics | grep rate_limited`

### "Failover not working"
1. Check AMF SCTP association state
2. Verify `failover_cooldown_sec` not active
3. Check logs for failover events
4. Verify standby AMF is healthy

### "Metrics not showing"
1. Check if metrics server is running: `netstat -ln | grep 9090`
2. Check firewall: `sudo iptables -L | grep 9090`
3. Test locally: `curl localhost:9090/metrics`

---

## Grafana Dashboard

Quick dashboard JSON (import into Grafana):

```json
{
  "dashboard": {
    "title": "N2 Gateway MVP",
    "panels": [
      {
        "title": "Active gNB Associations",
        "targets": [{"expr": "n2_gnb_associations_total"}]
      },
      {
        "title": "UE Sessions",
        "targets": [{"expr": "n2_ue_sessions_total"}]
      },
      {
        "title": "Blocked IPs (Last Hour)",
        "targets": [{"expr": "increase(n2_blocked_ips_total[1h])"}]
      },
      {
        "title": "Rate Limited Events",
        "targets": [{"expr": "rate(n2_rate_limited_total[5m])"}]
      },
      {
        "title": "AMF Failovers",
        "targets": [{"expr": "n2_amf_failovers_total"}]
      }
    ]
  }
}
```

---

## Success Criteria

After 3 weeks, you should have:

✅ IP allowlist blocking unauthorized gNBs  
✅ Rate limiting preventing storms  
✅ AMF failover working in < 10 seconds  
✅ Metrics exposed on port 9090  
✅ Security events logged  
✅ Grafana dashboard showing stats  
✅ All 7 integration tests passing  

**Congratulations!** You have a production-ready secure N2 gateway.

---

## Next Steps (Optional - Week 4+)

### Add Cell Registry (Sprint 2)
- Create `/etc/loxilb/cells.json`
- Enable `enforce_cell_registry: true`
- Add cell validation logic

### Add gNB Identity Binding (Sprint 2)
- Track gNB ID → IP mapping
- Detect identity churn
- Alert on violations

### Add UE Session Tracking (Sprint 3)
- Implement state machine
- Enforce AMF binding
- Session timeout/cleanup

**But start with MVP first!** Add these only if operational experience shows you need them.

---

## Files Modified/Created

### Week 1
- `loxilb-ebpf/common/ngap_helper.c` - Enhanced parser
- `loxilb-ebpf/common/sockproxy_security.c` - IP allowlist (new)
- `loxilb-ebpf/common/sockproxy_ratelimit.c` - Rate limiter (new)
- `/etc/loxilb/n2_gateway.yaml` - Configuration (new)

### Week 2
- `loxilb-ebpf/common/sockproxy.c` - Failover logic
- `loxilb-ebpf/common/metrics.c` - Prometheus exporter (new)
- `loxilb-ebpf/common/logging.c` - Structured logging (new)

### Week 3
- Test scripts in `cicd/n2-gateway/` (new)
- Documentation updates

**Total: ~5 new files, 2 modified files, ~2000 lines of code**

---

## Help & Support

**Questions?** Check the full design document: `docs/N2_GATEWAY_DESIGN.md`

**Issues?** File a GitHub issue with:
- Configuration (sanitized)
- Relevant logs
- Steps to reproduce

**Need features?** After MVP works, refer to Sprint 2-7 in design document for enhancement options.

**Good luck building!** 🚀
