# LoxiLB Security Priorities: No Conflict with AI Gateway

**Date:** 2025-11-15  
**Context:** Infrastructure-layer security that does NOT overlap with AI Gateway responsibilities  
**Target:** Production-ready MEC deployment (Topology 1 & 2)

---

## Executive Summary

Based on the **LOXILB_AI_VALUE_POSITION.md** positioning ("We handle L4 infrastructure, they handle L7 features"), here are security features that are **100% loxilb's responsibility** and do NOT conflict with AI Gateway capabilities.

### 🎯 **Clear Division of Labor**

```yaml
AI Gateway (Kong/Portkey) Territory:
  ❌ Semantic caching
  ❌ Prompt injection detection (L7 guardrails)
  ❌ Multi-model routing
  ❌ LLM-specific security (jailbreak detection)
  ❌ Content moderation

LoxiLB Territory (NO CONFLICT):
  ✅ Infrastructure authentication (API access control)
  ✅ Multi-tenant network isolation (L4 firewall)
  ✅ GPU resource quota enforcement
  ✅ Telco protocol security (SCTP, GTP)
  ✅ Control plane protection (API rate limiting)
  ✅ Audit logging (infrastructure events)
  ✅ Secret management (TLS certs, tokens)
  ✅ mTLS for backend endpoints
```

---

## Priority Matrix: Infrastructure Security Features

| Feature | Priority | No Conflict? | AI Gateway Has This? | Why LoxiLB Must Own |
|---------|----------|--------------|----------------------|---------------------|
| **1. Multi-Tenant Network Isolation** | 🔴 **P0** | ✅ YES | ❌ NO | L4 firewall, eBPF enforcement, VLAN tagging |
| **2. GPU Quota Enforcement** | 🔴 **P0** | ✅ YES | ❌ NO | Infrastructure-layer token counting, eBPF metering |
| **3. API Authentication & RBAC** | 🔴 **P0** | ✅ YES | ⚠️ PARTIAL | Kong has API auth, but not for loxilb's control plane |
| **4. Control Plane Rate Limiting** | 🔴 **P0** | ✅ YES | ❌ NO | Protect loxilb API from DDoS |
| **5. Structured Audit Logging** | 🟠 **P1** | ✅ YES | ⚠️ PARTIAL | Kong logs L7, loxilb logs L4/infrastructure |
| **6. mTLS for vLLM Backends** | 🟠 **P1** | ✅ YES | ❌ NO | Infrastructure endpoint authentication |
| **7. Secret Management (Certs/Keys)** | 🟠 **P1** | ✅ YES | ❌ NO | TLS certificates, API tokens for loxilb |
| **8. Telco Protocol Security** | 🟠 **P1** | ✅ YES | ❌ NO | SCTP auth, GTP tunnel security (5G specific) |
| **9. Input Validation (Config API)** | 🟡 **P2** | ✅ YES | ❌ NO | Validate LB rules, firewall configs |
| **10. PII Filtering (Packet-Level)** | 🟡 **P2** | ⚠️ GRAY AREA | ✅ YES | Kong does L7 PII, but loxilb could do L4 DPI |

---

## P0 Features: Critical & No Conflict

### 🔴 **P0-1: Multi-Tenant Network Isolation**

**Why No Conflict:**
- AI Gateway operates at L7 (HTTP routing), has no visibility into L4 network isolation
- Kong cannot enforce VLAN separation or eBPF-based tenant tagging
- This is **pure infrastructure**, AI Gateway doesn't touch it

**Implementation:**
```go
// LoxiLB owns this 100%
type TenantNetworkPolicy struct {
  TenantID       string
  AllowedVIPs    []string  // Tenant's VIPs (cannot access other tenants')
  AllowedSrcIPs  []string  // Whitelisted client IPs
  VLANTag        uint16    // Network isolation
  EBPFMark       uint32    // eBPF tenant marker
}

// Example: Tenant A can only access their own VIP
func EnforceTenantIsolation(srcIP, dstVIP string) bool {
  tenant := getTenantByIP(srcIP)
  if !contains(tenant.AllowedVIPs, dstVIP) {
    logSecurityEvent("cross_tenant_access_blocked", srcIP, dstVIP)
    return false  // Drop packet
  }
  return true
}
```

**Market Differentiation:**
> "Kong routes HTTP requests to backends. LoxiLB ensures Tenant A's network traffic physically cannot reach Tenant B's GPU cluster."

---

### 🔴 **P0-2: GPU Resource Quota Enforcement**

**Why No Conflict:**
- AI Gateway has no concept of GPU quotas (it's application-layer)
- LoxiLB must count tokens at L4 (before traffic reaches vLLM)
- Requires eBPF hooks for real-time metering

**Implementation:**
```go
// LoxiLB-specific: GPU quota manager
type TenantGPUQuota struct {
  TenantID            string
  MonthlyTokenLimit   uint64   // 1M tokens/month
  CurrentTokenCount   uint64   // Incremented by eBPF
  TokensPerSecondMax  int      // Rate limit: 100 req/sec
  
  // Enforcement actions
  OnQuotaExceeded     QuotaAction  // "block", "throttle", "alert"
}

// eBPF integration (counted at packet level)
func OnPacketIngress(ctx *PacketContext) int {
  tenant := extractTenant(ctx.DestIP)
  
  // Estimate tokens from packet size (AI inference requests are ~1-10KB)
  estimatedTokens := estimateTokensFromPacket(ctx.PacketSize)
  
  if !tenant.Quota.AllowTokens(estimatedTokens) {
    return DROP  // Quota exceeded, drop at L4
  }
  
  // Allow and increment counter
  tenant.Quota.IncrementTokens(estimatedTokens)
  return PASS
}
```

**AI Gateway Cannot Do This:**
- Kong sees HTTP requests, not eBPF packet counts
- Kong cannot enforce "1M tokens/month" across all backend workers
- Kong has no GPU utilization awareness

**Market Differentiation:**
> "Kong routes API calls. LoxiLB enforces 'Enterprise A gets 1M tokens/month, Enterprise B gets 100K' at the infrastructure layer."

---

### 🔴 **P0-3: Control Plane API Authentication**

**Why No Conflict:**
- This is for **loxilb's own REST API** (`http://loxilb:11111/netlox/v1/...`)
- AI Gateway protects **vLLM's API** (`http://vllm:8000/v1/chat/completions`)
- Completely different APIs, no overlap

**Current Gap:**
```go
// Today: Weak authentication
func BearerAuthAuth(tokenString string) (interface{}, error) {
  // ❌ No expiration check
  // ❌ No rate limiting
  // ❌ Simple file-based token
  return ManualTokenValidate(tokenString)
}
```

**Required Fix:**
```go
// NEW: JWT with expiration for loxilb control plane
type LoxiLBAuthManager struct {
  jwtSecret        []byte
  tokenTTL         time.Duration  // 1 hour
  refreshTokenTTL  time.Duration  // 7 days
}

func (am *LoxiLBAuthManager) ValidateToken(tokenString string) (*UserClaims, error) {
  token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
    return am.jwtSecret, nil
  })
  
  if err != nil {
    return nil, err
  }
  
  claims := token.Claims.(jwt.MapClaims)
  
  // ✅ Check expiration
  if exp := claims["exp"].(float64); time.Now().Unix() > int64(exp) {
    return nil, ErrTokenExpired
  }
  
  // ✅ Check tenant isolation
  tenantID := claims["tenant_id"].(string)
  if !isActiveTenant(tenantID) {
    return nil, ErrTenantDisabled
  }
  
  return &UserClaims{
    UserID:   claims["user_id"].(string),
    TenantID: tenantID,
    Role:     claims["role"].(string),
  }, nil
}
```

**AI Gateway Parallel:**
```yaml
Kong API Gateway:
  Protects: http://vllm:8000/v1/chat/completions
  Auth: API keys for AI inference requests
  
LoxiLB API:
  Protects: http://loxilb:11111/netlox/v1/config/loadbalancer
  Auth: JWT for infrastructure configuration
  
No Conflict: Different APIs, different auth systems
```

---

### 🔴 **P0-4: Control Plane Rate Limiting**

**Why No Conflict:**
- AI Gateway rate-limits **AI inference requests** (user traffic)
- LoxiLB needs to rate-limit **configuration API calls** (operator traffic)

**Attack Scenario (Unique to LoxiLB):**
```bash
# Attacker floods loxilb's configuration API
for i in {1..10000}; do
  curl -X POST http://loxilb:11111/netlox/v1/config/loadbalancer \
    -H "Authorization: Bearer $STOLEN_TOKEN" \
    -d '{"service": "test-'$i'", ...}' &
done

# Result:
# - Database corruption (10K LB rules created)
# - eBPF map overflow
# - Control plane CPU exhaustion
# - Legitimate operators locked out

# Kong has NO visibility into loxilb's API, cannot help
```

**Implementation:**
```go
// NEW: Rate limiter for loxilb REST API
type ControlPlaneRateLimiter struct {
  limits map[string]*RateLimit  // per-endpoint limits
}

var APIRateLimits = map[string]*RateLimit{
  "POST:/netlox/v1/config/loadbalancer": {
    RequestsPerSecond: 10,   // Max 10 LB rule creations/sec
    BurstSize:         20,
  },
  "DELETE:/netlox/v1/config/loadbalancer": {
    RequestsPerSecond: 5,
    BurstSize:         10,
  },
  "POST:/netlox/v1/config/firewall": {
    RequestsPerSecond: 20,
    BurstSize:         40,
  },
  // Per-IP global limit
  "*": {
    RequestsPerSecond: 100,  // 100 API calls/sec per IP
    BurstSize:         200,
  },
}

func (rl *ControlPlaneRateLimiter) Middleware(next http.Handler) http.Handler {
  return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    clientIP := getClientIP(r)
    endpoint := r.Method + ":" + r.URL.Path
    
    // Check per-endpoint limit
    if !rl.allow(endpoint, clientIP) {
      http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
      logSecurityEvent("control_plane_rate_limit", clientIP, endpoint)
      return
    }
    
    next.ServeHTTP(w, r)
  })
}
```

**AI Gateway Cannot Do This:**
- Kong rate-limits user AI requests, not loxilb operator API calls
- Completely separate concern

---

## P1 Features: High Priority & No Conflict

### 🟠 **P1-1: Structured Audit Logging**

**Why No Conflict:**
- AI Gateway logs **L7 application events** (prompt requests, model responses)
- LoxiLB logs **L4 infrastructure events** (firewall changes, LB rule updates, quota violations)

**Example Comparison:**

| Event | Logged By | Log Type |
|-------|-----------|----------|
| User sends prompt "What is 2+2?" | AI Gateway (Kong) | Application log |
| Operator creates LB rule for GPU cluster | LoxiLB | Audit log |
| Tenant A exceeds quota (1M tokens) | LoxiLB | Security event |
| Prompt injection detected | AI Gateway | Security alert |
| Cross-tenant network access blocked | LoxiLB | Security event |

**Implementation:**
```go
// LoxiLB audit logging (infrastructure focus)
type InfrastructureAuditEvent struct {
  Timestamp   time.Time `json:"timestamp"`
  EventType   string    `json:"event_type"`  // "lb_rule_create", "quota_exceeded", etc.
  
  // Identity
  UserID      string    `json:"user_id"`
  TenantID    string    `json:"tenant_id"`
  SourceIP    string    `json:"source_ip"`
  
  // Infrastructure context
  Resource    string    `json:"resource"`     // "loadbalancer", "firewall", "quota"
  Action      string    `json:"action"`       // "create", "delete", "update"
  Result      string    `json:"result"`       // "success", "failure"
  
  // Security context
  QuotaUsage  *QuotaUsage  `json:"quota_usage,omitempty"`
  NetworkZone string       `json:"network_zone,omitempty"`  // 5G network slice
  GPUCluster  string       `json:"gpu_cluster,omitempty"`
}

func LogInfrastructureEvent(event InfrastructureAuditEvent) {
  // Write to structured log (JSON)
  infraLogger.Info().
    Time("timestamp", event.Timestamp).
    Str("event_type", event.EventType).
    Str("user_id", event.UserID).
    Str("tenant_id", event.TenantID).
    Str("resource", event.Resource).
    Msg("Infrastructure Audit Event")
  
  // Also send to TSDB for analytics
  metricsDB.RecordEvent(event)
}
```

**Complementary to AI Gateway:**
```yaml
Kong Audit Log:
  2025-11-15T10:00:00Z: User "alice@enterprise-a.com" sent prompt to GPT-4
  2025-11-15T10:00:01Z: Response generated (150 tokens)
  
LoxiLB Audit Log:
  2025-11-15T09:55:00Z: Operator "admin@enterprise-a.com" created LB rule for GPT-4 cluster
  2025-11-15T10:00:00Z: Tenant "enterprise-a" quota: 150/1000000 tokens used
  2025-11-15T11:00:00Z: Tenant "enterprise-b" quota exceeded, blocked 50 requests
  
Together: Full audit trail from infrastructure to application
```

---

### 🟠 **P1-2: mTLS for Backend Endpoints**

**Why No Conflict:**
- AI Gateway does mTLS **between client and Kong**
- LoxiLB does mTLS **between LoxiLB and vLLM backends**

**Network Topology:**
```
Client → Kong (mTLS #1) → LoxiLB (mTLS #2) → vLLM Backend
         └─────────────┘    └────────────────┘
         AI Gateway owns    LoxiLB owns
```

**Current State:**
```go
// pkg/loxinet/rules.go
// ⚠️ Client certificate validation is OPTIONAL

func (R *RuleH) HTTPSProbe(ep *RuleEpPair) {
  sOk := utils.HTTPSProber(urlStr, R.tlsCert, R.rootCAPool, ep.opts.probeResp)
  // ❌ No enforcement that backend MUST present valid certificate
}
```

**Required Fix:**
```go
// NEW: Mandatory mTLS for backend endpoints

type BackendTLSPolicy struct {
  RequireClientCert bool      // ✅ Mandatory (reject if no cert)
  AllowedCACerts    []string  // Whitelist of trusted CAs
  MinTLSVersion     string    // "TLS1.3" only
}

func (R *RuleH) ValidateBackendTLS(ep *RuleEpPair) error {
  if R.tlsPolicy.RequireClientCert {
    // ✅ Enforce mutual TLS
    tlsConfig := &tls.Config{
      Certificates: []tls.Certificate{R.tlsCert},
      RootCAs:      R.rootCAPool,
      ClientAuth:   tls.RequireAndVerifyClientCert,  // ✅ Mandatory
      MinVersion:   tls.VersionTLS13,                // ✅ Force TLS 1.3
    }
    
    conn, err := tls.Dial("tcp", ep.XIP+":"+ep.XPort, tlsConfig)
    if err != nil {
      return fmt.Errorf("backend mTLS failed: %w", err)
    }
    defer conn.Close()
    
    // ✅ Validate backend certificate
    state := conn.ConnectionState()
    if len(state.PeerCertificates) == 0 {
      return errors.New("backend did not present certificate")
    }
    
    // ✅ Check backend cert is from trusted CA
    backendCert := state.PeerCertificates[0]
    if !R.isTrustedCA(backendCert.Issuer) {
      return errors.New("backend cert not from trusted CA")
    }
  }
  
  return nil
}
```

**Why AI Gateway Doesn't Do This:**
- Kong terminates TLS at its edge, doesn't handle backend mTLS to vLLM
- LoxiLB is the load balancer, owns backend connections

---

### 🟠 **P1-3: Secret Management (TLS Certs, API Tokens)**

**Why No Conflict:**
- AI Gateway manages **its own secrets** (Kong API keys, OAuth secrets)
- LoxiLB manages **infrastructure secrets** (TLS certs for load balancer, control plane tokens)

**Current Gap:**
```go
// api/restapi/handler/auth.go
// ❌ Plain text storage

func ManualTokenValidate(tokenString string) (interface{}, error) {
  data, err := os.ReadFile(manualTokenPath)  // ❌ Plain text file
  manualToken := strings.TrimSpace(string(data))
  return tokenString == manualToken
}
```

**Required Fix:**
```go
// NEW: Encrypted secret storage

type InfrastructureSecretManager struct {
  encryptionKey []byte  // From environment or HSM
  secrets       map[string]string  // In-memory cache
}

func (sm *InfrastructureSecretManager) StoreSecret(name, value string) error {
  // Encrypt secret
  encrypted := sm.encrypt(value)
  
  // Write to secure storage
  secretPath := filepath.Join(SecretDir, name+".enc")
  if err := os.WriteFile(secretPath, encrypted, 0600); err != nil {
    return err
  }
  
  // Cache decrypted version
  sm.secrets[name] = value
  return nil
}

func (sm *InfrastructureSecretManager) GetSecret(name string) (string, error) {
  // Check cache first
  if val, exists := sm.secrets[name]; exists {
    return val, nil
  }
  
  // Read from disk
  secretPath := filepath.Join(SecretDir, name+".enc")
  encrypted, err := os.ReadFile(secretPath)
  if err != nil {
    return "", err
  }
  
  // Decrypt
  decrypted := sm.decrypt(encrypted)
  sm.secrets[name] = string(decrypted)
  
  return string(decrypted), nil
}

// Secrets managed by LoxiLB (not AI Gateway):
// - loxilb_api_token (control plane access)
// - lb_tls_cert (load balancer TLS certificate)
// - lb_tls_key (load balancer private key)
// - backend_ca_cert (for mTLS to vLLM)
// - prometheus_api_key (for metrics export)
```

**AI Gateway Manages Different Secrets:**
- Kong API keys (for AI inference requests)
- OAuth client secrets (for user authentication)
- Model API keys (OpenAI, Anthropic)

**No overlap** - different systems, different secrets.

---

### 🟠 **P1-4: Telco Protocol Security (5G-Specific)**

**Why No Conflict:**
- AI Gateway has **ZERO knowledge** of SCTP, GTP, or 5G protocols
- This is **uniquely loxilb's domain** (telco edge focus)

**Implementation:**
```go
// NEW: SCTP/GTP authentication for 5G MEC

type TelcoSecurityPolicy struct {
  EnableSCTPAuth    bool
  EnableGTPTunnelAuth bool
  Allowed5GSlices   []string  // Network slice identifiers
}

func ValidateSCTPConnection(srcIP string, sliceID string) bool {
  // ✅ Check if source IP is from authorized RAN
  if !isAuthorizedRAN(srcIP) {
    logSecurityEvent("unauthorized_sctp_source", srcIP)
    return false
  }
  
  // ✅ Check if network slice is allowed
  if !contains(allowedSlices, sliceID) {
    logSecurityEvent("unauthorized_network_slice", sliceID)
    return false
  }
  
  return true
}

func ValidateGTPTunnel(teid uint32, ueIP string) bool {
  // ✅ Validate Tunnel Endpoint ID (TEID) is registered
  if !isRegisteredTEID(teid) {
    logSecurityEvent("invalid_gtp_teid", teid)
    return false
  }
  
  // ✅ Check UE (user equipment) is authorized
  if !isAuthorizedUE(ueIP) {
    logSecurityEvent("unauthorized_ue", ueIP)
    return false
  }
  
  return true
}
```

**Market Differentiation:**
> "Kong is a pure HTTP/HTTPS API gateway. LoxiLB is the only load balancer that understands 5G SCTP, GTP, and can enforce network slice isolation for AI workloads at the telco edge."

---

## P2 Features: Medium Priority & No Conflict

### 🟡 **P2-1: Input Validation (Configuration API)**

**Why No Conflict:**
- AI Gateway validates **AI inference requests** (prompt format, model parameters)
- LoxiLB validates **infrastructure configuration** (IP addresses, port ranges, firewall rules)

**Implementation:**
```go
// NEW: Input validation for loxilb config API

type ConfigValidator struct{}

func (v *ConfigValidator) ValidateLoadBalancerRule(rule *cmn.LbRuleMod) error {
  // ✅ Validate VIP format
  if _, _, err := net.ParseCIDR(rule.Serv.ServIP); err != nil {
    return fmt.Errorf("invalid VIP: %w", err)
  }
  
  // ✅ Validate port range
  if rule.Serv.ServPort < 1 || rule.Serv.ServPort > 65535 {
    return fmt.Errorf("invalid port: %d", rule.Serv.ServPort)
  }
  
  // ✅ Validate backend endpoint count
  if len(rule.Eps) > MAX_BACKENDS {
    return fmt.Errorf("too many backends (max %d)", MAX_BACKENDS)
  }
  
  // ✅ Validate tenant ID
  if rule.TenantID == "" {
    return errors.New("tenant_id is required")
  }
  
  return nil
}

func ConfigPostLoadBalancer(params operations.PostConfigLoadBalancerParams, principal interface{}) {
  validator := &ConfigValidator{}
  if err := validator.ValidateLoadBalancerRule(&LbRule); err != nil {
    return operations.NewPostConfigLoadBalancerBadRequest().
      WithPayload(&models.Error{Message: err.Error()})
  }
  
  // Proceed with validated input
  ApiHooks.NetLbRuleAdd(&LbRule)
}
```

---

## Summary: High-Priority, No-Conflict Features

### 📋 **Implementation Priority List**

```yaml
Sprint 1 (Weeks 1-2): Critical Infrastructure Security
  P0-1: Multi-Tenant Network Isolation
    - Tenant-aware firewall rules
    - eBPF tenant marking
    - VLAN separation (optional)
    Effort: 2 weeks
    
  P0-2: GPU Quota Enforcement
    - Token counting (eBPF + Go)
    - Monthly quota tracking
    - Rate limiting (req/sec)
    Effort: 2 weeks

Sprint 2 (Weeks 3-4): Control Plane Protection
  P0-3: API Authentication Hardening
    - JWT with expiration
    - Token refresh mechanism
    - Role-based access control
    Effort: 1 week
    
  P0-4: Control Plane Rate Limiting
    - Per-endpoint limits
    - Per-IP limits
    - DDoS protection
    Effort: 1 week

Sprint 3 (Weeks 5-6): Compliance & Monitoring
  P1-1: Structured Audit Logging
    - JSON-formatted logs
    - Security event tracking
    - TSDB integration
    Effort: 1 week
    
  P1-2: mTLS for Backends
    - Mandatory client cert validation
    - TLS 1.3 enforcement
    - CA whitelist
    Effort: 1 week

Sprint 4 (Weeks 7-8): Secret Management & Telco
  P1-3: Secret Management
    - Encrypted storage
    - Environment variable support
    - Key rotation (manual)
    Effort: 1 week
    
  P1-4: Telco Protocol Security
    - SCTP auth (5G RAN)
    - GTP tunnel validation
    - Network slice isolation
    Effort: 1 week
```

---

## Positioning vs. AI Gateway

### 🤝 **Partnership Message (Sales Script)**

```
Customer: "Do you have prompt injection protection?"

LoxiLB Response:
"LoxiLB focuses on infrastructure-layer security that AI Gateways 
like Kong cannot provide:

Infrastructure Security (LoxiLB):
  ✅ Multi-tenant network isolation (L4 firewall, eBPF)
  ✅ GPU quota enforcement (1M tokens/month per tenant)
  ✅ Telco protocols (SCTP, GTP for 5G MEC)
  ✅ Control plane protection (API rate limiting)
  ✅ Backend mTLS (secure vLLM connections)

Application Security (Kong AI Gateway):
  ✅ Prompt injection detection (semantic analysis)
  ✅ Model routing (GPT-4 vs Claude)
  ✅ Semantic caching (cost optimization)
  ✅ Rate limiting per user

Together: Complete security stack for AI workloads
  - Kong protects your AI prompts (L7)
  - LoxiLB protects your GPU infrastructure (L4)

We can introduce you to Kong if you need L7 features, 
or you can deploy LoxiLB standalone for MEC edge sites 
(most don't need prompt injection protection for B2B users)."
```

---

## Validation: No Overlap Checklist

| Security Feature | LoxiLB Owns | AI Gateway Owns | Conflict? |
|------------------|-------------|-----------------|-----------|
| Multi-tenant network isolation | ✅ | ❌ | ❌ NO |
| GPU quota enforcement | ✅ | ❌ | ❌ NO |
| Control plane API auth | ✅ | ❌ | ❌ NO |
| Control plane rate limiting | ✅ | ❌ | ❌ NO |
| Infrastructure audit logs | ✅ | ❌ | ❌ NO |
| Backend mTLS (LB → vLLM) | ✅ | ❌ | ❌ NO |
| Secret management (infra) | ✅ | ❌ | ❌ NO |
| Telco protocol security | ✅ | ❌ | ❌ NO |
| Input validation (config API) | ✅ | ❌ | ❌ NO |
| | | | |
| Prompt injection detection | ❌ | ✅ | ❌ NO |
| Semantic caching | ❌ | ✅ | ❌ NO |
| Multi-model routing | ❌ | ✅ | ❌ NO |
| User rate limiting (AI requests) | ❌ | ✅ | ❌ NO |
| Application audit logs | ❌ | ✅ | ❌ NO |

**Result:** ✅ **ZERO CONFLICTS** - Clear separation of concerns

---

## Conclusion

### ✅ **Safe to Implement (No Conflict)**

All **P0 and P1 features** listed above are:
1. ✅ Infrastructure-layer (L4, not L7)
2. ✅ Unique to load balancer responsibility
3. ✅ Cannot be provided by AI Gateway
4. ✅ Required for production MEC deployment
5. ✅ Strengthen loxilb's value proposition

### ❌ **Defer to AI Gateway (Conflict)**

- ❌ Prompt injection detection (L7 guardrails)
- ❌ Semantic caching (application-layer)
- ❌ Multi-model routing (Kong's job)
- ❌ Content moderation (LLM-specific)

### 🎯 **Focus Strategy**

**Build:** Infrastructure security (your strength)  
**Partner:** AI Gateway vendors for L7 (their strength)  
**Message:** "Complete stack = LoxiLB + Kong"

---

**Next Steps:**
1. Review this priority list with engineering team
2. Confirm 8-week implementation timeline
3. Start Sprint 1 (Multi-tenant isolation + GPU quotas)
4. Document Kong partnership story for sales

---

**Document Owner:** Product & Engineering  
**Last Updated:** 2025-11-15  
**Status:** Ready for Implementation
