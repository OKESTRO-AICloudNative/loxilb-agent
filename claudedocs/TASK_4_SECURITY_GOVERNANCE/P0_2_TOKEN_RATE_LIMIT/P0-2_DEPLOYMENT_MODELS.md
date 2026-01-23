# P0-2 Token Counting & Rate Limiting - Deployment Models

**Version:** 1.0
**Date:** 2025-11-24
**Status:** 🔵 ARCHITECTURAL CLARIFICATION

---

## 📋 Overview

This document clarifies the **two distinct deployment models** for LoxiLB P0-2 Token Counting & Rate Limiting functionality, and provides guidance on which features to enable based on your architecture.

**Key Principle:** Feature selection depends on whether LoxiLB operates as the **sole gateway** or **behind an existing L7 API Gateway**.

---

## 🏗️ Deployment Model 1: LoxiLB as Sole Gateway

### Architecture

```
┌──────────┐
│  Client  │
└────┬─────┘
     │ HTTPS
     ↓
┌─────────────────────────────────────────────────────────┐
│              LoxiLB (Sole Gateway)                      │
│  ┌───────────────────────────────────────────────────┐  │
│  │ Layer 1: XDP (DDoS Protection)                    │  │
│  │  - SYN Flood Protection (P0-5)                    │  │
│  │  - Connection Rate Limiting (P0-6)                │  │
│  │  - Packet Flood Protection (P0-7)                 │  │
│  └────────────────────┬──────────────────────────────┘  │
│                       ↓                                  │
│  ┌───────────────────────────────────────────────────┐  │
│  │ Layer 2: TC (Connection Tracking)                 │  │
│  └────────────────────┬──────────────────────────────┘  │
│                       ↓                                  │
│  ┌───────────────────────────────────────────────────┐  │
│  │ Layer 3: Sockproxy (L7/HTTP Layer)                │  │
│  │  • TLS Termination                                │  │
│  │  • HTTP Parsing                                   │  │
│  │  ✅ JWT Authentication & Extraction               │  │
│  │  ✅ P0-2: Token Counting                          │  │
│  │  ✅ P0-2: Multi-Window Rate Limiting              │  │
│  │  ✅ P0-2: Per-User Isolation                      │  │
│  │  • P0-3: Conversation Tracking                    │  │
│  │  • P1: GPU-Aware Load Balancing                   │  │
│  │  • P2: Health Checking                            │  │
│  └────────────────────┬──────────────────────────────┘  │
└─────────────────────────┬───────────────────────────────┘
                          ↓ HTTP
                    ┌──────────┐
                    │   vLLM   │
                    │ (Backend)│
                    └──────────┘
```

### Use Case

- **Self-hosted AI infrastructure** (Tier 3)
- **No existing API Gateway** in front of LoxiLB
- **Direct client access** to LoxiLB endpoints
- **Full control** over authentication, rate limiting, and routing

### Feature Configuration

#### ✅ ENABLE: All P0-2 Features

```yaml
# /etc/loxilb/ratelimit.yaml

ratelimit:
  enabled: true                    # ✅ ENABLE
  
  # Backend selection
  backend: "inmemory"              # Use in-memory for single instance
  # OR
  # backend: "redis"               # Use Redis for multi-instance HA

  # Token counting
  token_counter:
    enabled: true                  # ✅ ENABLE
    vocab_path: "/opt/loxilb/tiktoken_vocab.bin"
    vocab_encoding: "cl100k_base"

  # Multi-window rate limiting
  multi_window:
    enabled: true                  # ✅ ENABLE
    windows:
      - duration: "1s"
        limit: 2000
      - duration: "1m"
        limit: 120000
      - duration: "1h"
        limit: 5000000
      - duration: "1d"
        limit: 100000000

  # Per-user limits
  per_user_limits:
    enabled: true                  # ✅ ENABLE
    extract_user_from_jwt: true    # Extract from JWT sub/user_id claim

  # Token strategy
  token_strategy: "total_tokens"   # prompt_tokens | completion_tokens | total_tokens
```

#### ✅ ENABLE: JWT Authentication

```yaml
# /etc/loxilb/auth.yaml

jwt:
  enabled: true                    # ✅ ENABLE
  
  # JWT validation
  verification:
    algorithm: "RS256"             # RS256, HS256, etc.
    public_key_path: "/etc/loxilb/jwt_public_key.pem"
    issuer: "https://auth.example.com"
    audience: "loxilb-api"
  
  # Claim extraction
  claims:
    tenant_id_claim: "tenant_id"   # Extract tenant from JWT
    user_id_claim: "sub"           # Extract user from JWT (standard 'sub' claim)
    permissions_claim: "permissions"
```

### Benefits

| Feature | Benefit |
|---------|---------|
| **Unified Gateway** | Single point of entry - no upstream dependency |
| **Low Latency** | No hop between API GW and LoxiLB (~1-2ms saved) |
| **Full Control** | Complete visibility into tokens, users, rate limits |
| **Simplified Ops** | One system to monitor, configure, and troubleshoot |
| **Cost Effective** | No separate API Gateway license/hosting costs |

### Performance Characteristics

| Metric | Value |
|--------|-------|
| **Throughput** | 150K RPS (in-memory) / 120K RPS (Redis) |
| **Latency P99** | <3.5ms (token counting + rate limiting) |
| **Memory** | ~1MB per instance + ~40KB per tenant (Redis) |

### When to Choose This Model

✅ **Use Model 1 if:**
- You're building a **greenfield AI platform**
- You need **maximum performance** (no extra hop)
- You want **unified AI-specific features** (GPU routing + rate limiting)
- You prefer **simplified architecture** (fewer components)
- You're targeting **Tier 3 (self-hosted)** deployments

❌ **Avoid Model 1 if:**
- You **already have** Kong/AWS API GW/NGINX Plus in production
- You need **advanced API management** (API versioning, transformations, etc.)
- You want to **separate concerns** (L7 vs L4)

---

## 🏗️ Deployment Model 2: LoxiLB Behind API Gateway

### Architecture

```
┌──────────┐
│  Client  │
└────┬─────┘
     │ HTTPS
     ↓
┌─────────────────────────────────────────────────────────┐
│         L7 API Gateway (Kong / AWS / NGINX)             │
│  ✅ TLS Termination                                     │
│  ✅ JWT Authentication & Extraction                     │
│  ✅ Token Counting & Rate Limiting                      │
│  ✅ API Versioning, Transformations                     │
│  ✅ Standard HTTP Features                              │
└─────────────────────┬───────────────────────────────────┘
                      │ HTTP (internal network)
                      │ X-Tenant-ID: tenant-123
                      │ X-User-ID: alice
                      │ X-Conversation-ID: conv-456
                      ↓
┌─────────────────────────────────────────────────────────┐
│              LoxiLB (AI-Specific L4 LB)                 │
│  ┌───────────────────────────────────────────────────┐  │
│  │ Layer 1: XDP (DDoS Protection)                    │  │
│  │  • SYN Flood Protection (P0-5)                    │  │
│  └────────────────────┬──────────────────────────────┘  │
│                       ↓                                  │
│  ┌───────────────────────────────────────────────────┐  │
│  │ Layer 3: Sockproxy (AI-Optimized Routing)         │  │
│  │  ❌ Token Counting (DISABLED - API GW handles)    │  │
│  │  ❌ Rate Limiting (DISABLED - API GW handles)     │  │
│  │  ❌ JWT Auth (DISABLED - API GW handles)          │  │
│  │  ✅ P0-3: Conversation Tracking                   │  │
│  │  ✅ P1: GPU-Aware Load Balancing                  │  │
│  │       - GPU memory usage                          │  │
│  │       - GPU utilization                           │  │
│  │       - Model-specific routing                    │  │
│  │  ✅ P1: Smart Affinity (conversation → GPU)       │  │
│  │  ✅ P2: AI-Specific Health Checks                 │  │
│  │       - GPU availability                          │  │
│  │       - Model ready status                        │  │
│  │       - Inference latency                         │  │
│  └────────────────────┬──────────────────────────────┘  │
└─────────────────────────┬───────────────────────────────┘
                          ↓ HTTP
                    ┌──────────────────────┐
                    │   vLLM Backend       │
                    │  (GPU Inference)     │
                    │                      │
                    │  GPU 0: 80% memory   │
                    │  GPU 1: 45% memory   │
                    │  GPU 2: 90% memory   │
                    └──────────────────────┘
```

### Use Case

- **Enterprise with existing API Gateway** (Kong, AWS API GW, NGINX Plus)
- **Separation of concerns**: L7 features in API GW, L4 GPU routing in LoxiLB
- **Managed SaaS** (Tier 1/2) with standard API management needs
- **Incremental adoption**: Add GPU-aware routing without replacing existing gateway

### Feature Configuration

#### ❌ DISABLE: P0-2 Token Rate Limiting

```yaml
# /etc/loxilb/ratelimit.yaml

ratelimit:
  enabled: false                   # ❌ DISABLE (API GW handles this)
  
  # All P0-2 features disabled
  token_counter:
    enabled: false
  
  multi_window:
    enabled: false
  
  per_user_limits:
    enabled: false
```

#### ❌ DISABLE: JWT Authentication

```yaml
# /etc/loxilb/auth.yaml

jwt:
  enabled: false                   # ❌ DISABLE (API GW handles this)
  
  # Instead: Trust headers from API Gateway
  trusted_headers:
    enabled: true
    tenant_id_header: "X-Tenant-ID"
    user_id_header: "X-User-ID"
    conversation_id_header: "X-Conversation-ID"
```

#### ✅ ENABLE: AI-Specific Features Only

```yaml
# /etc/loxilb/gpu_routing.yaml

gpu_routing:
  enabled: true                    # ✅ ENABLE
  
  # P0-3: Conversation tracking (read from trusted headers)
  conversation_tracking:
    enabled: true
    header_name: "X-Conversation-ID"  # Set by upstream API GW
    affinity_duration_sec: 3600       # Keep conversation on same GPU

  # P1: GPU-aware load balancing
  gpu_aware_lb:
    enabled: true
    algorithm: "chwbl"               # Choices Weighted by Load
    
    # GPU metrics for routing decisions
    metrics:
      - name: "gpu_memory_used"
        weight: 0.4
      - name: "gpu_utilization"
        weight: 0.3
      - name: "queue_depth"
        weight: 0.3
    
    # Refresh GPU metrics every N seconds
    metrics_refresh_interval_sec: 5

  # P1: Smart affinity (conversation → specific GPU)
  smart_affinity:
    enabled: true
    strategy: "gpu_memory_aware"     # Route to GPU with available memory
    
  # P2: AI-specific health checks
  health_checks:
    enabled: true
    
    checks:
      - name: "gpu_available"
        type: "script"
        command: "/opt/loxilb/check_gpu.sh"
        interval_sec: 10
      
      - name: "model_ready"
        type: "http"
        path: "/v1/models"
        interval_sec: 30
      
      - name: "inference_latency"
        type: "http"
        path: "/health"
        timeout_ms: 1000
        interval_sec: 10
```

### API Gateway Configuration (Example: Kong)

```yaml
# Kong configuration (upstream from LoxiLB)

services:
  - name: ai-inference-service
    url: http://loxilb-lb:8080     # Points to LoxiLB
    
    plugins:
      # JWT authentication (Kong handles this)
      - name: jwt
        config:
          claims_to_verify:
            - exp
          key_claim_name: kid
          secret_is_base64: false
      
      # Token rate limiting (Kong handles this)
      - name: ai-token-rate-limiting
        config:
          limit_by: consumer         # Per-user limiting
          policy: redis              # Distributed state
          redis_host: redis.svc
          redis_port: 6379
          
          # Multi-window limits
          limits:
            second: 2000
            minute: 120000
            hour: 5000000
            day: 100000000
          
          # Token counting
          token_counter:
            encoding: cl100k_base
            strategy: total_tokens
      
      # Extract metadata for LoxiLB
      - name: request-transformer
        config:
          add:
            headers:
              - X-Tenant-ID:$(jwt_claim.tenant_id)
              - X-User-ID:$(jwt_claim.sub)
              - X-Conversation-ID:$(header.X-Conversation-ID)
```

### Benefits

| Feature | Benefit |
|---------|---------|
| **Separation of Concerns** | API GW handles L7, LoxiLB handles AI routing |
| **Leverage Existing Investment** | Keep your API GW, add GPU-aware routing |
| **Specialized Optimization** | Each layer does what it's best at |
| **No Duplication** | Single point for auth/rate limiting (API GW) |
| **Flexibility** | Swap API GW without changing GPU routing logic |

### Performance Characteristics

| Metric | Value |
|--------|-------|
| **Throughput** | 200K RPS (no token counting overhead) |
| **Latency P99** | <1ms (GPU routing only, no token counting) |
| **Memory** | ~500KB per instance (no rate limit state) |
| **Extra Hop** | +1-2ms (API GW → LoxiLB) |

### When to Choose This Model

✅ **Use Model 2 if:**
- You **already have** Kong/AWS API GW/NGINX Plus deployed
- You want **separation of concerns** (API management vs GPU routing)
- You need **advanced API features** (transformations, versioning)
- You're targeting **Tier 1/2 (managed SaaS)** deployments
- Your API Gateway **already handles** token rate limiting

❌ **Avoid Model 2 if:**
- You're starting **from scratch** (Model 1 is simpler)
- You need **absolute lowest latency** (extra hop adds 1-2ms)
- Your API Gateway **doesn't support** AI token counting

---

## 📊 Feature Comparison Matrix

| Feature | Model 1: Sole GW | Model 2: Behind API GW | Notes |
|---------|------------------|------------------------|-------|
| **P0-2: Token Counting** | ✅ LoxiLB | ❌ API GW | Avoid duplication |
| **P0-2: Rate Limiting** | ✅ LoxiLB | ❌ API GW | API GW already has this |
| **P0-2: Multi-Window** | ✅ LoxiLB | ❌ API GW | Kong supports this |
| **P0-2: Per-User Limits** | ✅ LoxiLB | ❌ API GW | API GW handles users |
| **JWT Authentication** | ✅ LoxiLB | ❌ API GW | API GW validates JWT |
| **P0-3: Conversation Tracking** | ✅ LoxiLB | ✅ LoxiLB | LoxiLB reads from headers |
| **P0-5: SYN Flood Protection** | ✅ LoxiLB | ✅ LoxiLB | XDP layer (always enabled) |
| **P1: GPU-Aware LB** | ✅ LoxiLB | ✅ LoxiLB | Core AI feature |
| **P1: Smart Affinity** | ✅ LoxiLB | ✅ LoxiLB | Core AI feature |
| **P2: AI Health Checks** | ✅ LoxiLB | ✅ LoxiLB | Core AI feature |

---

## 🔧 Configuration Presets

### Preset 1: Sole Gateway (Full Features)

```bash
# Install LoxiLB with all P0-2 features
./loxilb-install.sh --preset=sole-gateway

# Generates:
# - /etc/loxilb/ratelimit.yaml (enabled: true)
# - /etc/loxilb/auth.yaml (jwt.enabled: true)
# - /etc/loxilb/gpu_routing.yaml (all features enabled)
```

### Preset 2: Behind API Gateway (AI Features Only)

```bash
# Install LoxiLB without L7 duplication
./loxilb-install.sh --preset=behind-api-gateway

# Generates:
# - /etc/loxilb/ratelimit.yaml (enabled: false)
# - /etc/loxilb/auth.yaml (jwt.enabled: false, trusted_headers: true)
# - /etc/loxilb/gpu_routing.yaml (all features enabled)
```

---

## 🚀 Migration Paths

### Path 1: API Gateway → LoxiLB Sole Gateway

**Scenario:** Replace existing API Gateway with LoxiLB for AI workloads

```
BEFORE:
Client → Kong → vLLM

AFTER:
Client → LoxiLB (sole gateway) → vLLM
```

**Steps:**
1. Enable P0-2 features in LoxiLB
2. Migrate JWT configuration to LoxiLB
3. Migrate rate limit policies to LoxiLB
4. Update DNS to point to LoxiLB
5. Decommission Kong for AI traffic

**Benefits:**
- **Lower latency** (~2ms saved)
- **Simpler architecture**
- **AI-optimized features**

### Path 2: LoxiLB Sole Gateway → Behind API Gateway

**Scenario:** Add API Gateway in front of LoxiLB for advanced features

```
BEFORE:
Client → LoxiLB (sole gateway) → vLLM

AFTER:
Client → Kong → LoxiLB (GPU routing) → vLLM
```

**Steps:**
1. Deploy API Gateway in front of LoxiLB
2. Disable P0-2 in LoxiLB (`ratelimit.enabled: false`)
3. Enable trusted headers in LoxiLB
4. Configure API Gateway for token rate limiting
5. Update client endpoints

**Benefits:**
- **Advanced API management**
- **Separation of concerns**
- **Leverage API GW ecosystem**

---

## 📝 Decision Guide

### Choose **Model 1 (Sole Gateway)** if you answer YES to:

- [ ] Are you building a **new AI platform** from scratch?
- [ ] Do you need **maximum performance** (<3.5ms latency)?
- [ ] Do you want **unified AI features** in one place?
- [ ] Are you targeting **self-hosted** (Tier 3) deployments?
- [ ] Do you prefer **simpler architecture** (fewer components)?

### Choose **Model 2 (Behind API GW)** if you answer YES to:

- [ ] Do you **already have** Kong/AWS API GW/NGINX Plus?
- [ ] Do you need **advanced API management** (versioning, transformations)?
- [ ] Do you want **separation of concerns** (L7 vs L4)?
- [ ] Are you targeting **managed SaaS** (Tier 1/2)?
- [ ] Does your API Gateway **already support** AI token rate limiting?

---

## 🎯 Recommendations

### For New Deployments

**Start with Model 1 (Sole Gateway)**
- Simpler to set up and operate
- Best performance
- Can migrate to Model 2 later if needed

### For Existing API Gateway Users

**Use Model 2 (Behind API GW)**
- Leverage existing investment
- Add GPU-aware routing incrementally
- No disruption to existing API management

### For Hybrid Environments

**Mix Both Models**
- Model 1 for **AI-specific APIs** (chat, completions)
- Model 2 for **general APIs** (management, webhooks)

```
AI Traffic:    Client → LoxiLB (sole GW) → vLLM
Other Traffic: Client → API GW → LoxiLB → Backend
```

---

## 📚 Related Documents

- [P0-2 Token Counting & Rate Limiting Design](./P0-2_TOKEN_COUNTING_RATE_LIMITING_DESIGN.md) - Full technical design
- [P0-3 Conversation Tracking](./P0-3_CONVERSATION_TRACKING_DESIGN.md) - Conversation affinity
- [P1 GPU-Aware Load Balancing](../TASK_2_GPU_AWARE_LB/P1_DESIGN.md) - GPU routing algorithms
- [P2 Health Checking](../TASK_3_HEALTH_CHECKS/P2_DESIGN.md) - AI-specific health checks

---

## ✅ Summary

| Aspect | Model 1: Sole GW | Model 2: Behind API GW |
|--------|------------------|------------------------|
| **Architecture** | Client → LoxiLB → vLLM | Client → API GW → LoxiLB → vLLM |
| **P0-2 Features** | ✅ All enabled | ❌ Disabled (API GW handles) |
| **Latency** | <3.5ms | <1ms (no token counting) |
| **Throughput** | 120-150K RPS | 200K RPS |
| **Complexity** | Simple (one gateway) | Moderate (two layers) |
| **Best For** | New deployments, self-hosted | Existing API GW, managed SaaS |

**Key Takeaway:** Both models are valid - choose based on your **existing infrastructure** and **architectural preferences**. The P0-2 design supports both with simple configuration changes.
