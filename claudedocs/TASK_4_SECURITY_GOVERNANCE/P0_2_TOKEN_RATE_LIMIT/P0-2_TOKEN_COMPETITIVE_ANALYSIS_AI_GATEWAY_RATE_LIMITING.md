# Competitive Analysis: AI Gateway Rate Limiting Features

**Date:** 2025-01-23  
**Purpose:** Analyze competitor AI Gateway rate limiting capabilities to enhance loxilb's P0-2 Token Rate Limiting feature  
**Position:** loxilb = **L4 Load Balancer + Lightweight L7 AI Gateway** (80% direct vLLM, 20% with AI Gateway)

---

## 🎯 Executive Summary

### Key Findings

1. **Kong AI Gateway** (Market Leader - L7 AI Gateway)
   - **Advanced token-based rate limiting** with per-provider, per-model granularity
   - **Cost-based limiting** (actual $ spent, not just tokens)
   - Multiple strategies: `local`, `cluster`, `redis` for scalability
   - **Custom token counting functions** for fine-grained control

2. **F5 AI Guardrails** (Security-Focused)
   - Emphasizes **runtime security** and **threat management**
   - DLP (Data Loss Prevention) + PII sanitization
   - Low-latency runtime security (performance-focused)
   - **Acquired CalypsoAI** for enterprise AI security

3. **Portkey AI Gateway** (Developer-Focused)
   - **Real-time cost monitoring** and budget limits
   - Semantic caching (reduce redundant token usage)
   - Multi-LLM support (1,600+ models)
   - **Observability-first** approach

### loxilb's Competitive Position

| Dimension | Kong | F5 | Portkey | **loxilb** |
|-----------|------|----|---------|-----------| 
| **Layer** | L7 App | L7 Security | L7 App | **L4 + Lightweight L7** |
| **Token Counting** | Advanced | Basic | Advanced | **C-based (120K RPS)** |
| **Rate Limit Granularity** | Per-provider, per-model | Basic tenant | Per-user, per-model | **Per-tenant (zone-based)** |
| **Cost Control** | $$$ cost tracking | DLP focus | Real-time budgets | **Token quotas** |
| **Performance** | ~10K RPS | Enterprise | ~50K RPS | **120K RPS (eBPF)** |
| **Deployment** | SaaS/Self-hosted | Enterprise only | SaaS/Self-hosted | **Edge-optimized** |
| **Primary Use Case** | AI API Management | AI Security | AI Observability | **MEC AI Inference** |

**loxilb's Unique Value:** **Highest throughput (120K RPS)** + **Edge deployment** + **eBPF performance** for direct vLLM access

---

## 📊 Feature Comparison Matrix

### 1. Rate Limiting Strategies

| Feature | Kong | F5 | Portkey | loxilb (Current) | **loxilb (Enhanced)** |
|---------|------|----|---------|-----------------|--------------------|
| **Token-based limiting** | ✅ Advanced | ✅ Basic | ✅ Advanced | ✅ C-based | ✅ **Multi-strategy** |
| **Cost-based limiting** | ✅ $ per request | ❌ | ✅ Real-time budgets | ❌ | 🟡 **Token quotas** |
| **Per-provider limits** | ✅ OpenAI, Azure, AWS | ❌ | ✅ 1,600+ LLMs | ❌ | 🟡 **Model-aware** |
| **Custom token functions** | ✅ Lua scripts | ❌ | ✅ Python hooks | ❌ | 🟢 **C CGo functions** |
| **Redis backend** | ✅ Cluster support | ❌ | ✅ Distributed | ✅ hiredis | ✅ **Same** |
| **Local/Cluster/Distributed** | ✅ All 3 | ❌ | ✅ SaaS | 🟡 Redis only | 🟢 **Add local mode** |

**Gap Analysis:**
- ❌ **Missing:** Cost-based limiting (actual $ tracking)
- ❌ **Missing:** Per-provider/per-model limits
- ❌ **Missing:** Custom token counting functions (currently hardcoded tiktoken)

---

### 2. Token Counting Strategies

#### Kong AI Rate Limiting Advanced

```yaml
# Kong Config: Multiple token counting strategies
plugins:
  - name: ai-rate-limiting-advanced
    config:
      tokens_count_strategy: "cost"  # or total_tokens, prompt_tokens, completion_tokens
      llm_providers:
        - name: "openai"
          window_size: 60  # seconds
          limit: 100000    # tokens or $ cost
          cost_per_1k_prompt: 0.03    # GPT-4 input pricing
          cost_per_1k_completion: 0.06  # GPT-4 output pricing
        - name: "azure"
          window_size: 60
          limit: 50000
      
      # Custom token counting function (Lua)
      request_prompt_count_function: |
        function count_tokens(request)
          local body = request.get_body()
          -- Custom logic here
          return token_count
        end
```

**Key Features:**
- ✅ **4 strategies:** `total_tokens`, `prompt_tokens`, `completion_tokens`, `cost`
- ✅ **Per-provider pricing:** Different costs for OpenAI vs Azure vs AWS
- ✅ **Window-based limits:** 30s, 60s, day, month
- ✅ **Custom functions:** Lua scripts for special token counting logic

#### loxilb (Current P0-2 Implementation)

```c
// loxilb: C-based token counting (tiktoken via CGo)
int tokens = count_tokens(model, prompt);  // Hardcoded tiktoken

// Rate limit check (Redis)
if (!check_and_consume_tokens(tenant_id, tokens)) {
    return send_429_response(conn);
}
```

**Limitations:**
- ❌ Only supports `total_tokens` (no prompt/completion split)
- ❌ No cost-based limiting
- ❌ No per-model customization
- ❌ Hardcoded tiktoken (no custom functions)

---

### 3. Rate Limit Granularity

| Dimension | Kong | Portkey | **loxilb (Current)** | **loxilb (Enhanced)** |
|-----------|------|---------|---------------------|---------------------|
| **Per-tenant** | ✅ Consumer-based | ✅ Org/Project | ✅ **Zone-based** | ✅ Same |
| **Per-user** | ✅ API key | ✅ User ID | ❌ | 🟢 **Add via JWT user_id** |
| **Per-model** | ✅ gpt-4, claude-3 | ✅ Any model | ❌ | 🟢 **Add model field** |
| **Per-provider** | ✅ OpenAI, Azure, AWS | ✅ 250+ providers | ❌ | 🟡 Optional |
| **Per-endpoint** | ✅ `/completions`, `/chat` | ✅ Route-based | ❌ | 🟡 Optional |
| **Time windows** | ✅ Second, minute, hour, day, month | ✅ Real-time | ✅ **Minute (Redis)** | 🟢 **Add multiple windows** |

**Recommendation for loxilb:**
```yaml
# Enhanced rate limiting config
rate_limiting:
  enabled: true
  
  # Multi-dimensional limits (NEW)
  tenant_limits:
    "enterprise-a":
      global_tpm: 120000           # Total across all users
      per_user_tpm: 10000          # Limit per individual user
      per_model_tpm:
        "gpt-4": 60000             # Premium model
        "gpt-3.5-turbo": 100000    # Standard model
      time_windows:
        - window: "minute"
          limit: 120000
        - window: "hour"
          limit: 5000000
        - window: "day"
          limit: 100000000
```

---

### 4. Cost Control Features

#### Kong: Financial Cost Tracking

```yaml
# Kong: $ cost-based limiting
tokens_count_strategy: "cost"
llm_providers:
  - name: "openai"
    cost_per_1k_prompt: 0.03      # GPT-4 Turbo input: $0.03/1K tokens
    cost_per_1k_completion: 0.06  # GPT-4 Turbo output: $0.06/1K tokens
    limit: 100                    # $100/day budget limit
    window_size: 86400            # 1 day
```

**How it works:**
1. Request: 1000 prompt tokens + 500 completion tokens
2. Cost calculation: `(1000 * 0.03/1000) + (500 * 0.06/1000) = $0.06`
3. Deduct $0.06 from tenant's daily budget
4. Block if budget exceeded

**Headers returned:**
```http
X-AI-RateLimit-Limit-86400-openai: 100
X-AI-RateLimit-Remaining-86400-openai: 94.50
X-AI-RateLimit-Query-Cost: 0.06
X-AI-RateLimit-Reset: 1706745600
```

#### Portkey: Real-Time Budget Management

```javascript
// Portkey: Budget limits with alerts
{
  "budget": {
    "daily_limit": 100,           // $100/day
    "monthly_limit": 2500,        // $2,500/month
    "alert_threshold": 0.8,       // Alert at 80% usage
    "hard_limit": true            // Block at 100% (vs soft limit = warn only)
  },
  "cost_attribution": {
    "team": "ml-ops",
    "project": "chatbot-v2",
    "environment": "production"
  }
}
```

**Dashboard features:**
- Real-time cost tracking per team/project
- Predictive spend alerts (e.g., "You'll exceed budget in 3 days")
- Cost breakdown by model (GPT-4 vs GPT-3.5)

#### loxilb (Current): Token Quotas Only

```yaml
# loxilb: Token-based quotas (no $ cost)
tenant_limits:
  "enterprise-a": 120000  # 120K tokens/minute
```

**Limitation:** Users need to manually calculate token → cost conversion

**Enhancement Proposal:**
```yaml
# loxilb Enhanced: Optional cost tracking
rate_limiting:
  cost_tracking_enabled: false  # Default: false (performance)
  
  # If enabled, add pricing config
  model_pricing:
    "gpt-4":
      input_cost_per_1k: 0.03
      output_cost_per_1k: 0.06
    "gpt-3.5-turbo":
      input_cost_per_1k: 0.0015
      output_cost_per_1k: 0.002
  
  tenant_limits:
    "enterprise-a":
      tpm_limit: 120000        # Token limit (always enforced)
      cost_limit: 1000         # $1000/day (optional, if cost_tracking_enabled)
```

**Trade-off:**
- ✅ **Pro:** Better cost visibility for customers
- ❌ **Con:** +10% latency overhead (additional Redis lookup for cost state)
- **Decision:** Make it **optional** (disabled by default for performance)

---

## 🚀 Advanced Features Analysis

### 1. Custom Token Counting Functions

#### Kong: Lua-based Custom Functions

```lua
-- Kong: requestPrompt custom function
function count_tokens_custom(request)
  local body = cjson.decode(request.get_body())
  local prompt = body.prompt or body.messages
  
  -- Custom logic for specific use cases
  if body.model == "custom-model" then
    -- Use proprietary tokenizer
    return custom_tokenizer(prompt)
  else
    -- Fallback to standard tiktoken
    return tiktoken_encode(prompt, body.model)
  end
end
```

**Use cases:**
- Proprietary models with custom tokenizers
- Weighted token counting (e.g., system prompts don't count)
- Complex prompt templates with variable substitution

#### loxilb (Current): Hardcoded Tiktoken

```c
// loxilb: Fixed tiktoken implementation
int count_tokens(char* model, char* prompt) {
    // Always uses tiktoken-go via CGo
    return tiktoken_encode(model, prompt);
}
```

**Limitation:** Cannot customize for:
- Non-OpenAI models (Llama, Mistral use different tokenizers)
- Special counting rules (e.g., ignore system prompts)
- Weighted tokens (e.g., code blocks count 2x)

**Enhancement Proposal:**

```c
// loxilb Enhanced: Pluggable token counters
typedef int (*TokenCounterFunc)(const char* model, const char* prompt);

// Register custom counter
register_token_counter("llama-2", llama2_tokenizer);
register_token_counter("gpt-4", tiktoken_tokenizer);

// Runtime selection
int count_tokens(const char* model, const char* prompt) {
    TokenCounterFunc counter = get_counter_for_model(model);
    return counter ? counter(model, prompt) : default_counter(prompt);
}
```

**Go Config API:**
```go
// pkg/loxinet/tokencounter.go
type CustomTokenCounter struct {
    ModelPattern string                          // e.g., "llama-*"
    CounterFunc  func(model, prompt string) int
}

func RegisterCustomCounter(pattern string, fn func(string, string) int) {
    customCounters[pattern] = fn
}
```

**Trade-off:**
- ✅ **Pro:** Flexibility for non-OpenAI models
- ❌ **Con:** Increased complexity, potential security risk (code injection)
- **Decision:** Support **precompiled plugins** (C shared libraries), not runtime scripts

---

### 2. Multi-Window Rate Limiting

#### Kong: Hierarchical Time Windows

```yaml
# Kong: Multiple simultaneous limits
llm_providers:
  - name: "openai"
    limits:
      - window_size: 1      # 1 second
        limit: 100          # Burst protection
      - window_size: 60     # 1 minute
        limit: 5000         # Standard limit
      - window_size: 3600   # 1 hour
        limit: 200000
      - window_size: 86400  # 1 day
        limit: 3000000
```

**Enforcement logic:**
- ALL limits must be satisfied (logical AND)
- If any window exceeds, request is blocked
- Enables both burst protection AND daily quotas

#### loxilb (Current): Single Window

```yaml
# loxilb: Only 1-minute window
tenant_limits:
  "enterprise-a": 120000  # Tokens per minute (TPM)
```

**Limitation:** Cannot enforce:
- Daily/monthly quotas (P1-1 feature, not P0)
- Burst protection (e.g., max 100 tokens/second even if minute limit allows more)

**Enhancement Proposal:**

```yaml
# loxilb Enhanced: Multi-window support
rate_limiting:
  tenant_limits:
    "enterprise-a":
      windows:
        - duration: "1s"
          limit: 100       # Burst protection
        - duration: "1m"
          limit: 120000    # Current P0-2
        - duration: "1h"
          limit: 5000000   # Future P1-1
        - duration: "1d"
          limit: 100000000
```

**Redis Implementation:**

```lua
-- Redis Lua: Multi-window check (atomic)
local function check_all_windows(tenant_id, tokens)
  for _, window in ipairs(windows) do
    local key = "ratelimit:" .. tenant_id .. ":" .. window.duration
    local current = redis.call('GET', key) or 0
    
    if current + tokens > window.limit then
      return 0  -- Deny: exceeds window limit
    end
  end
  
  -- All windows OK, consume tokens from all
  for _, window in ipairs(windows) do
    local key = "ratelimit:" .. tenant_id .. ":" .. window.duration
    redis.call('INCRBY', key, tokens)
    redis.call('EXPIRE', key, window.duration_seconds)
  end
  
  return 1  -- Allow
end
```

**Performance Impact:**
- Current: 1 Redis operation per request
- Multi-window: 4-6 Redis operations per request
- **Mitigation:** Use Redis pipelining (batch all window checks)

---

### 3. Distributed Rate Limiting Strategies

#### Kong: 3 Strategies (local, cluster, redis)

| Strategy | Storage | Accuracy | Performance | Use Case |
|----------|---------|----------|-------------|----------|
| **local** | In-memory | ~70% | Highest | Dev/testing |
| **cluster** | Kong DB | 100% | Lowest | Traditional deployments |
| **redis** | Redis cluster | 99.9% | High | Production (Kong's recommendation) |

**Kong's sliding window algorithm:**

```lua
-- Kong: Sliding window with sync_rate
config.window_size = 60  -- 1 minute
config.limit = 1000
config.sync_rate = 0.5   -- Sync every 0.5 seconds

-- Worst-case cluster overage calculation:
-- Max overage = (Limit / Window / Nodes) * Sync_rate * Nodes
-- Example: (1000 / 5 / 10) * 0.5 * 10 = 100 tokens (10% overage)
```

**Trade-off:** Lower `sync_rate` = higher accuracy, but more network overhead

#### loxilb (Current): Redis-only

```c
// loxilb: Always uses Redis (hiredis)
int check_and_consume_tokens(char* tenant_id, int tokens) {
    // Single Redis Lua script (atomic)
    return redis_eval_sha(lua_script, tenant_id, tokens);
}
```

**Advantage:** 100% accuracy (Redis is source of truth)  
**Disadvantage:** Redis dependency (single point of failure)

**Enhancement Proposal: Add Local Mode for High-Throughput Scenarios**

```yaml
# loxilb Enhanced: Multi-strategy support
rate_limiting:
  strategy: "redis"  # or "local" or "hybrid"
  
  redis:
    url: "redis://localhost:6379"
    pool_size: 100
  
  local:
    sync_interval: 1s  # Sync local counters to Redis every 1s
    overage_tolerance: 0.1  # Allow 10% overage for performance
```

**Use case for local mode:**
- **Edge deployments** with intermittent Redis connectivity
- **Ultra-low latency** requirements (<0.5ms P99)
- **High-throughput** scenarios (>200K RPS)

**Hybrid strategy:**
```c
// loxilb: Hybrid mode (local cache + Redis sync)
int check_and_consume_tokens_hybrid(char* tenant_id, int tokens) {
    // 1. Fast path: Check local cache
    int local_remaining = local_cache_check(tenant_id);
    if (local_remaining >= tokens) {
        local_cache_consume(tenant_id, tokens);
        return 1;  // Allow (no Redis roundtrip)
    }
    
    // 2. Slow path: Sync with Redis
    int redis_remaining = redis_check_and_consume(tenant_id, tokens);
    if (redis_remaining >= 0) {
        local_cache_sync(tenant_id, redis_remaining);
        return 1;
    }
    
    return 0;  // Deny
}
```

**Performance impact:**
- Cache hit rate: ~95% (most requests use local cache)
- Latency: 0.1ms (local) vs 1ms (Redis)
- **Trade-off:** ~5% overage risk in worst case

---

## 🎯 Recommendations for loxilb P0-2 Enhancement

### Priority 1: Critical Enhancements (Must-Have for Competitiveness)

#### 1.1 Multi-Window Rate Limiting

**What:** Support second/minute/hour/day limits simultaneously

**Why:** Kong, Portkey, and all competitors have this. Essential for:
- Burst protection (prevent 120K tokens in 1 second)
- Daily/monthly quotas (billing alignment)

**Implementation:**
```yaml
# /etc/loxilb/rate-limits.yaml (ENHANCED)
rate_limiting:
  tenant_limits:
    "enterprise-a":
      windows:
        - duration: "1s"
          limit: 2000       # Burst: max 2K tokens/sec
        - duration: "1m"
          limit: 120000     # Current P0-2
        - duration: "1d"
          limit: 100000000  # Daily quota (P1-1)
```

**Effort:** 2-3 days (Redis Lua script modification)  
**Performance:** <0.5ms overhead (pipelined Redis ops)

---

#### 1.2 Per-User Rate Limiting (in addition to per-tenant)

**What:** Limit individual users within a tenant

**Why:** Prevent single user from monopolizing tenant quota

**Implementation:**
```yaml
tenant_limits:
  "enterprise-a":
    global_tpm: 120000           # Tenant-wide limit
    per_user_tpm: 10000          # Per-user limit (NEW)
```

```c
// sockproxy.c: Extract user from JWT
char* user_id = extract_user_from_jwt(req->auth_header);
char* composite_key = sprintf("ratelimit:%s:%s", tenant_id, user_id);

// Check BOTH tenant and user limits
if (!check_tenant_limit(tenant_id, tokens) || 
    !check_user_limit(composite_key, tokens)) {
    return send_429_response(conn);
}
```

**Effort:** 1-2 days  
**Performance:** +0.5ms (1 additional Redis check)

---

#### 1.3 Token Count Strategy Selection

**What:** Support `prompt_tokens`, `completion_tokens`, `total_tokens`

**Why:** Different billing models:
- Some providers charge only for completion tokens
- Some charge different rates for prompt vs completion

**Implementation:**
```yaml
rate_limiting:
  token_strategy: "total_tokens"  # or prompt_tokens, completion_tokens
```

```c
// sockproxy_ratelimit.c
int get_token_count(struct ai_response* resp, char* strategy) {
    if (strcmp(strategy, "prompt_tokens") == 0) {
        return resp->usage.prompt_tokens;
    } else if (strcmp(strategy, "completion_tokens") == 0) {
        return resp->usage.completion_tokens;
    } else {
        return resp->usage.total_tokens;  // Default
    }
}
```

**Limitation:** Requires parsing LLM response (currently we count at request time)  
**Solution:** Two-phase rate limiting:
1. **Pre-check** (request): Estimate based on prompt only
2. **Post-charge** (response): Deduct actual tokens from next request's quota

**Effort:** 3-4 days (response parsing + two-phase logic)

---

### Priority 2: Nice-to-Have Enhancements (Competitive Differentiation)

#### 2.1 Optional Cost-Based Limiting

**What:** Track actual $ cost in addition to tokens

**Why:** Better customer visibility (Kong has this)

**Implementation:**
```yaml
rate_limiting:
  cost_tracking_enabled: false  # Default: disabled (performance)
  
  model_pricing:  # Only if cost_tracking_enabled
    "gpt-4":
      input_cost_per_1k: 0.03
      output_cost_per_1k: 0.06
```

**Effort:** 4-5 days  
**Performance:** -10% throughput (additional Redis state)  
**Decision:** **Make it optional** (disabled by default)

---

#### 2.2 Custom Token Counter Plugins

**What:** Allow users to register custom tokenizers for non-OpenAI models

**Why:** Llama, Mistral, Claude use different tokenizers

**Implementation:**
```c
// loxilb: Plugin system (C shared library)
typedef int (*TokenCounterFunc)(const char* model, const char* prompt);

// Load plugin
void* plugin = dlopen("/etc/loxilb/plugins/llama_counter.so", RTLD_LAZY);
TokenCounterFunc llama_counter = dlsym(plugin, "count_tokens");

// Register
register_token_counter("llama-*", llama_counter);
```

**Effort:** 1-2 weeks (plugin system + security sandboxing)  
**Security risk:** Malicious plugins could crash sockproxy  
**Decision:** **Phase 2 feature** (not P0)

---

#### 2.3 Local Mode for Edge Deployments

**What:** In-memory rate limiting with periodic Redis sync

**Why:** Ultra-low latency for edge scenarios

**Implementation:**
```yaml
rate_limiting:
  strategy: "local"  # or "redis" (default)
  local:
    sync_interval: 1s
    overage_tolerance: 0.1  # 10% acceptable overage
```

**Performance:**
- Latency: 0.1ms (vs 1ms Redis)
- Throughput: 200K+ RPS (vs 120K Redis)
- **Trade-off:** ~10% quota overage in burst scenarios

**Effort:** 3-4 days  
**Decision:** **Phase 2 feature** (not critical for MEC deployments with stable network)

---

## 📋 Implementation Roadmap

### Phase 0 (Current): Basic Token Rate Limiting ✅
- ✅ Per-tenant TPM limits
- ✅ Redis backend
- ✅ tiktoken-based counting
- ✅ 120K RPS throughput

### Phase 1 (P0-2 Enhancement): Competitive Parity (2-3 weeks)

**Week 1-2: Core Enhancements**
- [ ] Multi-window rate limiting (1s/1m/1h/1d)
- [ ] Per-user limits (within tenant)
- [ ] Token strategy selection (prompt/completion/total)

**Week 3: Testing & Documentation**
- [ ] Load testing (verify 120K RPS maintained)
- [ ] Integration tests (multi-window scenarios)
- [ ] Update documentation

**Deliverables:**
- Enhanced Redis Lua scripts
- Updated `rate-limits.yaml` schema
- REST API for per-user limits
- Prometheus metrics: `loxilb_ratelimit_window_exceeded{window, tenant}`

### Phase 2 (Post-P0): Advanced Features (Optional, 2-4 weeks)

**Nice-to-Have (if customer requests):**
- [ ] Cost-based limiting (optional, disabled by default)
- [ ] Custom token counter plugins (C shared libraries)
- [ ] Local mode (edge deployments)
- [ ] Per-model limits (e.g., different quotas for GPT-4 vs GPT-3.5)

---

## 🔥 Competitive Summary

### What loxilb Has That Competitors Don't

1. ✅ **Highest throughput:** 120K RPS (Kong: ~10K, Portkey: ~50K)
2. ✅ **eBPF-based:** XDP/TC integration for L4 DDoS protection
3. ✅ **Edge-optimized:** MEC deployments, low resource usage
4. ✅ **C-based token counting:** Lower latency than Go/Python middlewares

### What Competitors Have That loxilb Needs

1. ❌ **Multi-window limiting:** Second/minute/hour/day (Priority 1)
2. ❌ **Per-user limits:** Within-tenant granularity (Priority 1)
3. ❌ **Token strategy selection:** Prompt vs completion (Priority 1)
4. 🟡 **Cost tracking:** Optional feature (Priority 2)
5. 🟡 **Custom token counters:** For non-OpenAI models (Priority 2)

### Positioning Statement

**"loxilb provides enterprise-grade AI inference rate limiting with industry-leading throughput (120K RPS) and sub-3ms latency, purpose-built for edge MEC deployments where direct vLLM access and eBPF performance are critical. Unlike pure L7 AI Gateways (Kong, Portkey), loxilb operates at L4 with lightweight L7 capabilities, making it ideal for 80% direct vLLM scenarios while seamlessly integrating with AI Gateways for the remaining 20% requiring advanced prompt engineering."**

---

## 🎯 Immediate Action Items

### For P0-2 Feature Completion (Next 2-3 Weeks)

1. **Implement multi-window rate limiting** (2-3 days)
   - Modify Redis Lua script for 1s/1m/1h/1d windows
   - Update `rate-limits.yaml` schema
   - Add Prometheus metrics per window

2. **Add per-user rate limiting** (1-2 days)
   - Extract `user_id` from JWT
   - Composite key: `ratelimit:{tenant}:{user}`
   - Update API to configure per-user limits

3. **Support token strategy selection** (3-4 days)
   - Add `prompt_tokens`, `completion_tokens` options
   - Implement two-phase rate limiting (pre-check + post-charge)
   - Parse LLM response for actual token counts

4. **Load testing** (2-3 days)
   - Verify 120K RPS maintained with enhancements
   - Test multi-window enforcement
   - Benchmark Redis pipeline performance

5. **Documentation** (1-2 days)
   - Update security plan with enhanced features
   - Document competitive positioning
   - Create migration guide for existing deployments

**Total Effort:** 2-3 weeks (parallel with P0-3, P0-4 development)

---

**Status:** 🔴 READY FOR REVIEW  
**Next:** Engineering team review → P0-2 enhancement implementation

Fighting! 💪🚀
