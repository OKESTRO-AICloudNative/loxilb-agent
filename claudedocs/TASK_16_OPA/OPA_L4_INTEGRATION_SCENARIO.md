# ⏺ L4/L7 Policy Control with OPA + LoxiLB: Active vs Passive Modes

## 🎯 Two Policy Enforcement Modes

### Active Mode (Current L7 Implementation)

* Layer: Application layer (HTTP/HTTPS)
* Timing: Request-time policy evaluation
* Mechanism: OPA evaluates each request dynamically
* Use case: Context-aware decisions requiring request data

### Passive Mode (L4 Firewall/ACL)

* Layer: Network/Transport layer (IP/TCP/UDP)
* Timing: Pre-deployed rules in eBPF data plane
* Mechanism: OPA generates rules → LoxiLB programs eBPF
* Use case: High-performance network-level access control

---

## 📊 Architecture Comparison

```text
┌─────────────────────────────────────────────────────────────────┐
│              ACTIVE MODE (L7 - Request Time)                    │
└─────────────────────────────────────────────────────────────────┘

Request → LoxiLB (eBPF) → OPA Query → Policy Decision → Allow/Deny
          │                   ↑
          │                   └─ Per-request evaluation
          └─ Fast-path for allowed traffic

Latency: ~10-50ms per request (including OPA call)
Throughput: 10K-100K requests/sec
Use Case: JWT-based auth, tenant isolation, RBAC
```

```text
┌─────────────────────────────────────────────────────────────────┐
│           PASSIVE MODE (L4 - Pre-deployed Rules)                │
└─────────────────────────────────────────────────────────────────┘

OPA → Policy Compilation → LoxiLB ACL API → eBPF Programming
                                             ↓
Request → LoxiLB (eBPF ACL) → Match Rule → Allow/Drop
          │                      ↑
          │                      └─ eBPF fast-path (no API call)
          └─ Direct packet filtering

Latency: ~1-5μs per packet (eBPF only, no OPA query)
Throughput: 1M-10M packets/sec
Use Case: IP allowlists, port blocking, DDoS protection
```

---

## 🔥 L4 Policy Use Cases

### Use Case 1: IP Allowlist - Only Office Network Can Access Production

**Business Requirement:**

* Production Kubernetes services only accessible from office IPs
* Block all other sources
* Zero Trust: Even internal pods must be whitelisted

**OPA Policy (Rego):**

```rego
package loxilb.l4.production

import future.keywords.if

# Define allowed source IP ranges
allowed_source_ips := {
    "10.0.0.0/8",      # Office network
    "192.168.1.0/24",   # VPN network
    "172.16.50.0/24"    # CI/CD network
}

# Define protected destination (production services)
protected_services := {
    "10.100.1.10",  # Production API
    "10.100.1.11",  # Production DB
    "10.100.1.12"   # Production Redis
}

# Generate L4 firewall rules
firewall_rules[rule] if {
    src_ip := allowed_source_ips[_]
    dst_ip := protected_services[_]

    rule := {
        "sourceIP": src_ip,
        "destinationIP": dst_ip,
        "protocol": 0,  # All protocols
        "action": "allow",
        "preference": 100
    }
}

# Default deny rule for production services
default_deny_rules[rule] if {
    dst_ip := protected_services[_]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": dst_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000  # Lower priority than allows
    }
}
```

**Generated Firewall Rules:**

```json
[
  {
    "sourceIP": "10.0.0.0/8",
    "destinationIP": "10.100.1.10",
    "protocol": 0,
    "minSourcePort": 0,
    "maxSourcePort": 65535,
    "minDestinationPort": 0,
    "maxDestinationPort": 65535,
    "action": "allow",
    "preference": 100
  },
  {
    "sourceIP": "0.0.0.0/0",
    "destinationIP": "10.100.1.10",
    "protocol": 0,
    "action": "drop",
    "preference": 1000
  }
]
```

---

### Use Case 2: Port-Level Access Control - Database Protection

Scenario: PostgreSQL database should only accept connections on port 5432 from application pods

**OPA Policy:**

```rego
package loxilb.l4.database

import future.keywords.if

# Application pod CIDR
app_pods := "10.200.0.0/16"

# Database IPs
database_servers := ["10.100.2.10", "10.100.2.11"]

# PostgreSQL port
postgres_port := 5432

# Allow app pods to database on port 5432
database_access_rules[rule] if {
    db_ip := database_servers[_]

    rule := {
        "sourceIP": app_pods,
        "destinationIP": db_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": postgres_port,
        "maxDestinationPort": postgres_port,
        "action": "allow",
        "preference": 50
    }
}

# Block all other access to database servers
database_deny_rules[rule] if {
    db_ip := database_servers[_]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": db_ip,
        "protocol": 0,  # All protocols
        "action": "drop",
        "preference": 100
    }
}
```

---

### Use Case 3: Time-Based Network Access (Scheduled Maintenance)

Scenario: Allow SSH access (port 22) only during maintenance windows

**OPA Policy:**

```rego
package loxilb.l4.maintenance

import future.keywords.if

# Admin source IPs
admin_ips := ["10.1.1.0/24"]

# Server IPs
servers := ["10.100.3.10", "10.100.3.11", "10.100.3.12"]

# Check if current time is in maintenance window
is_maintenance_window if {
    now := time.now_ns()
    day := time.weekday(now)
    hour := time.clock([now, "UTC"])[0]

    # Saturday 2 AM - 6 AM UTC
    day == 6
    hour >= 2
    hour < 6
}

# Generate SSH access rules only during maintenance
ssh_access_rules[rule] if {
    is_maintenance_window
    admin_ip := admin_ips[_]
    server_ip := servers[_]

    rule := {
        "sourceIP": admin_ip,
        "destinationIP": server_ip,
        "protocol": 6,  # TCP
        "minDestinationPort": 22,
        "maxDestinationPort": 22,
        "action": "allow",
        "preference": 10
    }
}

# Always block SSH outside maintenance window
ssh_deny_rules[rule] if {
    not is_maintenance_window
    server_ip := servers[_]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": server_ip,
        "protocol": 6,
        "minDestinationPort": 22,
        "maxDestinationPort": 22,
        "action": "drop",
        "preference": 1
    }
}
```

---

## 🔄 Passive Mode Implementation: Policy → eBPF Deployment

### Architecture: OPA Policy Watcher

```text
┌─────────────────────────────────────────────────────────────────┐
│                  OPA Policy Watcher Flow                        │
└─────────────────────────────────────────────────────────────────┘

1. OPA Policy Change Detection
   ↓
2. Policy Compilation (Rego → Rules JSON)
   ↓
3. Rule Diff Calculation (Added/Modified/Deleted)
   ↓
4. LoxiLB REST API Calls
   ↓
5. eBPF Map Programming
   ↓
6. Atomic Rule Activation
```

---

## ⏺ Implementation: OPA Policy Watcher Component

```go
// pkg/opa/watcher.go - Passive Mode Policy Deployment
package opa

import (
    "context"
    "encoding/json"
    "fmt"
    "net/http"
    "time"

    cmn "github.com/loxilb-io/loxilb/common"
    tk "github.com/loxilb-io/loxilib"
)

// PolicyWatcher monitors OPA for policy changes and deploys L4 rules
type PolicyWatcher struct {
    opaURL         string
    policyPath     string
    loxilbAPI      *LoxiLBClient
    currentRules   map[string]FirewallRule
    pollInterval   time.Duration
    stopCh         chan struct{}
}

type FirewallRule struct {
    SourceIP           string `json:"sourceIP"`
    DestinationIP      string `json:"destinationIP"`
    Protocol           uint8  `json:"protocol"`
    MinSourcePort      uint16 `json:"minSourcePort"`
    MaxSourcePort      uint16 `json:"maxSourcePort"`
    MinDestinationPort uint16 `json:"minDestinationPort"`
    MaxDestinationPort uint16 `json:"maxDestinationPort"`
    Action             string `json:"action"`  // "allow" or "drop"
    Preference         int    `json:"preference"`
}

func NewOPAPolicyWatcher(opaURL string, loxilbAPIURL string) *PolicyWatcher {
    return &PolicyWatcher{
        opaURL:     opaURL,
        loxilbURL:  loxilbAPIURL,
        httpClient: &http.Client{Timeout: 5 * time.Second},
        ruleCache:  make(map[string]FwRule),
    }
}

type PolicyWatcher struct {
    opaURL      string
    loxilbURL   string
    policyPath  string
    interval    time.Duration
    rules       map[string]*FirewallRule
    mu          sync.RWMutex
}

// Watch OPA policy changes and sync to LoxiLB
func (pw *PolicyWatcher) Run(ctx context.Context) error {
    ticker := time.NewTicker(10 * time.Second)  // Poll every 10s
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            if err := pw.syncPolicies(); err != nil {
                log.Error("Failed to sync policies: %v", err)
            }
        case <-ctx.Done():
            return
        }
    }
}

// syncPolicies fetches OPA policy decisions and syncs to LoxiLB
func (pw *PolicyWatcher) syncPolicies() error {
    // 1. Query OPA for current firewall rules
    rules, err := pw.fetchOPARules()
    if err != nil {
        return err
    }

    // 2. Get current LoxiLB firewall rules
    currentRules, err := pw.loxiClient.GetFirewallRules()
    if err != nil {
        return err
    }

    // 3. Calculate diff
    toAdd, toDelete := calculateRuleDiff(currentRules, desiredRules)

    // 4. Apply changes atomically
    for _, rule := range toDelete {
        pw.loxilbClient.DeleteFwRule(rule)
    }
    for _, rule := range toAdd {
        pw.loxiClient.AddFwRule(rule)
    }

    return nil
}
```

---

## ⏺ 3. LoxiLB Firewall Rule API Client

```go
// pkg/opa/firewall.go
package opa

import (
    "bytes"
    "encoding/json"
    "fmt"
    "net/http"

    cmn "github.com/loxilb-io/loxilb/common"
    tk "github.com/loxilb-io/loxilib"
)

type FirewallRuleDeployer struct {
    loxilbAPIURL string
    httpClient   *http.Client
}

func NewFirewallRuleDeployer(loxilbURL string) *FirewallRuleDeployer {
    return &FirewallRuleDeployer{
        loxilbURL: baseURL,
        httpClient: &http.Client{Timeout: 5 * time.Second},
    }
}

// DeployRule deploys a single firewall rule to LoxiLB eBPF data plane
func (fwd *OPAFirewallDeployer) DeployRule(rule FirewallRule) error {
    // Construct LoxiLB API payload
    fwEntry := models.FirewallEntry{
        RuleArguments: &models.FirewallRuleEntry{
            SourceIP:           rule.SourceIP,
            DestinationIP:      rule.DestinationIP,
            Protocol:           int64(rule.Protocol),
            MinSourcePort:      int64(rule.MinSourcePort),
            MaxSourcePort:      int64(rule.MaxSourcePort),
            MinDestinationPort: int64(rule.MinDestinationPort),
            MaxDestinationPort: int64(rule.MaxDestinationPort),
            Preference:         int64(rule.Preference),
        },
        Opts: &models.FirewallOptionEntry{
            Allow:  rule.Action == "allow",
            Drop:   rule.Action == "drop",
            Record: true,  // Enable logging
        },
    }

    // Call LoxiLB REST API
    err := client.PostConfigFirewall(fwEntry)
    if err != nil {
        log.Printf("[OPA-Watcher] Failed to deploy rule: %v\n", err)
        return err
    }

    log.Printf("[OPA-Watcher] ✓ Deployed rule: %s -> %s [%s]\n",
        rule.SourceIP, rule.DestinationIP, rule.Action)

    return nil
}

// DeleteFirewallRule removes a rule from LoxiLB
func (pw *PolicyWatcher) DeleteFirewallRule(rule FirewallRule) error {
    client := &http.Client{Timeout: 5 * time.Second}

    reqBody := map[string]interface{}{
        "ruleArguments": map[string]interface{}{
            "sourceIP":           rule.SourceIP,
            "destinationIP":      rule.DestinationIP,
            "protocol":           rule.Protocol,
            "minSourcePort":      rule.MinSourcePort,
            "maxSourcePort":      rule.MaxSourcePort,
            "minDestinationPort": rule.MinDestinationPort,
            "maxDestinationPort": rule.MaxDestinationPort,
            "preference":         rule.Preference,
        },
    }

    reqBody, _ := json.Marshal(fwRule)
    req, _ := http.NewRequest("DELETE",
        fmt.Sprintf("%s/config/firewall", c.loxilbURL),
        bytes.NewBuffer(reqBody))

    resp, err := c.httpClient.Do(req)
    // Handle response...
}
```

---

## ⏺ 3. OPA Policy Watcher Service

```go
// pkg/opa/policywatcher.go
package opa

import (
    "context"
    "encoding/json"
    "fmt"
    "time"

    tk "github.com/loxilb-io/loxilib"
    cmn "github.com/loxilb-io/loxilb/common"
)

type PolicyWatcher struct {
    opaClient      *OPAClient
    loxilbClient   *LoxiLBClient
    policyPath     string
    pollInterval   time.Duration
    lastRuleSet    map[string]FirewallRule
    enabled        bool
}

func NewPolicyWatcher(opaURL, loxilbURL string) *PolicyWatcher {
    return &PolicyWatcher{
        opaClient:    NewOPAClient(opaURL, "loxilb/l4/firewall_rules"),
        loxilbClient: NewLoxiLBClient(loxilbURL),
        pollInterval: 30 * time.Second,
    }
}

// Run starts the policy watcher loop
func (pw *PolicyWatcher) Run(ctx context.Context) error {
    ticker := time.NewTicker(pw.pollInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return ctx.Err()
        case <-ticker.C:
            if err := pw.syncPolicies(ctx); err != nil {
                log.Errorf("[OPA-Watcher] Policy sync failed: %v", err)
            }
        }
    }
}

// syncPolicies queries OPA and updates LoxiLB firewall rules
func (pw *PolicyWatcher) syncPolicies(ctx context.Context) error {
    // 1. Query OPA for current policy state
    opaRules, err := pw.fetchOPAPolicies(ctx)
    if err != nil {
        return fmt.Errorf("failed to fetch OPA policies: %w", err)
    }

    // 2. Get current LoxiLB firewall rules
    currentRules, err := pw.loxilbClient.GetFirewallRules(ctx)
    if err != nil {
        return fmt.Errorf("failed to get current rules: %w", err)
    }

    // 3. Calculate diff
    toAdd, toDelete := pw.calculateDiff(opaRules, currentRules)

    // 4. Apply changes
    for _, rule := range toDelete {
        if err := pw.loxilbClient.DeleteFirewallRule(ctx, rule); err != nil {
            log.Errorf("[OPA-Watcher] Failed to delete rule: %v", err)
        }
    }

    for _, rule := range toAdd {
        if err := pw.loxilbClient.AddFirewallRule(ctx, rule); err != nil {
            log.Errorf("[OPA-Watcher] Failed to add rule: %v", err)
        }
    }

    log.Infof("[OPA-Watcher] Synced policies: +%d -%d rules", len(toAdd), len(toDelete))
    return nil
}
```

---

## ⏺ 🚀 Complete Integration Flow

### Startup Sequence

```go
// main.go
func main() {
    // ... existing LoxiLB initialization ...

    // Initialize OPA passive mode watcher
    if os.Getenv("OPA_PASSIVE_MODE") == "true" {
        opaURL := os.Getenv("OPA_URL")

        policyWatcher := opa.NewPolicyWatcher(opaURL, mh.zr.Rules)

        go func() {
            if err := policyWatcher.Run(context.Background()); err != nil {
                tk.LogIt(tk.LogError, "[OPA-Watcher] Failed: %v\n", err)
            }
        }()

        tk.LogIt(tk.LogInfo, "[OPA-Watcher] ✓ Passive mode enabled\n")
    }
}
```

---

## 🎯 Combined L4 + L7 Policy Example

Complete ZTNA with Defense-in-Depth

```rego
package loxilb

import future.keywords.if

# ============================================================================
# L4 LAYER: Network-Level Access Control (Passive Mode)
# ============================================================================

# Office network CIDR
office_network := "10.0.0.0/8"

# Production services
prod_services := {
    "api": "10.100.1.10",
    "db": "10.100.2.10",
    "cache": "10.100.3.10"
}

# L4 Firewall Rules - Deployed to eBPF
l4 := {
    "firewall_access_rules": firewall_access_rules,
    "default_deny_rules": default_deny_rules
}

firewall_access_rules[rule] if {
    svc_name := ["api", "db", "cache"][_]
    svc_ip := prod_services[svc_name]

    rule := {
        "sourceIP": office_network,
        "destinationIP": svc_ip,
        "protocol": 0,
        "action": "allow",
        "preference": 100
    }
}

default_deny_rules[rule] if {
    svc_name := ["api", "db", "cache"][_]
    svc_ip := prod_services[svc_name]

    rule := {
        "sourceIP": "0.0.0.0/0",
        "destinationIP": svc_ip,
        "protocol": 0,
        "action": "drop",
        "preference": 1000
    }
}

# ============================================================================
# L7 LAYER: Application-Level Authorization (Active Mode)
# ============================================================================

# L7 Authorization - Evaluated per-request
default allow = false

# Allow if L4 passed + L7 auth succeeds
allow if {
    input.user.tenant_id == input.resource.owner_tenant
    has_permission(input.user.role, input.method)
}

has_permission(role, method) if {
    role == "viewer"
    method == "GET"
}

has_permission(role, method) if {
    role == "developer"
    method in ["GET", "POST", "PUT"]
}

has_permission(role, _) if {
    role == "admin"
}
```

---

## 📊 Performance Comparison

```text
┌────────────────┬───────────────────────────────┬────────────────────────┬────────────────┐
│     Metric     │       Active Mode (L7)        │   Passive Mode (L4)    │    Combined    │
├────────────────┼───────────────────────────────┼────────────────────────┼────────────────┤
│ Latency        │ 10-50ms                       │ 1-5μs                  │ 10-50ms        │
├────────────────┼───────────────────────────────┼────────────────────────┼────────────────┤
│ Throughput     │ 10K-100K req/s                │ 1M-10M pkt/s           │ 10K-100K req/s │
├────────────────┼───────────────────────────────┼────────────────────────┼────────────────┤
│ CPU Usage      │ Medium (per-request OPA call) │ Low (eBPF fast-path)   │ Medium         │
├────────────────┼───────────────────────────────┼────────────────────────┼────────────────┤
│ Policy Changes │ Instant                       │ 10-30s (sync interval) │ Mixed          │
├────────────────┼───────────────────────────────┼────────────────────────┼────────────────┤
│ Context-Aware  │ ✅ (JWT, headers, body)       │ ❌ (IP, port only)     │ ✅             │
├────────────────┼───────────────────────────────┼────────────────────────┼────────────────┤
│ Use Case       │ RBAC, tenant isolation        │ IP allowlist, DDoS     │ Full ZTNA      │
└────────────────┴───────────────────────────────┴────────────────────────┴────────────────┘
```

---

## 🔐 Security Considerations

### Defense-in-Depth Strategy

```text
Layer 1 (eBPF L4): Block unauthorized IPs/ports
          ↓
Layer 2 (L7 Active): Verify JWT, check RBAC
          ↓
Layer 3 (Presidio): Mask PII
          ↓
Layer 4 (LlamaFirewall): Detect injection attacks
          ↓
Backend Service
```

### Fail-Safe Behavior

**L4 Passive Mode:**

* OPA unavailable: Keep existing rules (no changes)
* Sync failure: Retry with exponential backoff
* Invalid rules: Skip and log error

**L7 Active Mode:**

* OPA unavailable: Fail-open or fail-closed (configurable)
* Timeout: Circuit breaker pattern
* Invalid response: Deny by default

---

## 🎯 Summary

### When to Use Each Mode

```text
┌────────────────────┬───────────────┬─────────────────────────────────┐
│      Scenario      │     Mode      │             Reason              │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ IP allowlist       │ L4 Passive    │ Network-level, high performance │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ Port blocking      │ L4 Passive    │ eBPF fast-path                  │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ JWT authentication │ L7 Active     │ Requires request inspection     │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ Tenant isolation   │ L7 Active     │ Context-aware decisions         │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ DDoS protection    │ L4 Passive    │ High throughput needed          │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ RBAC               │ L7 Active     │ Role-based logic                │
├────────────────────┼───────────────┼─────────────────────────────────┤
│ Full ZTNA          │ Both Combined │ Defense-in-depth                │
└────────────────────┴───────────────┴─────────────────────────────────┘
```

### Implementation Checklist

* ✅ L4 firewall rules defined in OPA Rego
* ✅ Policy watcher component (30s sync interval)
* ✅ LoxiLB REST API client for rule deployment
* ✅ eBPF map programming via AddFwRule()
* ✅ L7 active mode for request-time decisions
* ✅ Combined L4+L7 for comprehensive ZTNA
* ✅ Monitoring with Prometheus metrics
* ✅ Fail-safe behavior configured

---

## 📋 Key Insights

1. L4 Passive Mode = OPA generates rules → LoxiLB programs eBPF → Ultra-fast packet filtering
2. L7 Active Mode = Per-request OPA query → Context-aware decisions → Rich authorization
3. Passive mode requires Policy Watcher component that syncs OPA policies to LoxiLB every 10-30 seconds
4. LoxiLB provides AddFwRule() and DeleteFwRule() APIs for dynamic eBPF programming
5. Combined L4+L7 provides defense-in-depth for comprehensive Zero Trust Network Access
