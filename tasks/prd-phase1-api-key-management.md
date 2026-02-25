# PRD: LoxiLB Enterprise AI Gateway — Phase 1: Per-Tenant API Key Management + Data-Plane Enforcement

## System Architecture (Shared Context)

LoxiLB is a two-plane system. The **control plane REST API** (operator-facing, port
11111) configures LoxiLB. The **data plane** — eBPF + C sockproxy — carries actual user
query traffic (e.g., `POST /v1/chat/completions` from applications to vLLM backends).

Every per-request enforcement decision (API key validation, rate limiting) **must
execute inside the C sockproxy data plane**, following the established CGO bridge pattern
in `pkg/loxinet/ai_security.go`:

```
┌─────────────────────────────────────────────────────────┐
│  CONTROL PLANE (port 11111)                             │
│  Operator API → store keys, limits, routing rules in DB │
│  pkg/user/ pkg/ratelimit/ → in-memory enforcement state │
└────────────────────────┬────────────────────────────────┘
                         │ Go public API / shared state
┌────────────────────────▼────────────────────────────────┐
│  CGO BRIDGE  pkg/loxinet/ai_gateway_dp.go               │
│  //export llb_ai_* functions                            │
│  Called by C sockproxy at per-request time              │
└────────────────────────┬────────────────────────────────┘
                         │ C function call (sockproxy_ai_gw.c)
┌────────────────────────▼────────────────────────────────┐
│  DATA PLANE  loxilb-ebpf/  C sockproxy                  │
│  User traffic: POST /v1/chat/completions → VIP:443      │
│  Extracts headers → calls CGO → allow/deny → forward    │
└─────────────────────────────────────────────────────────┘
```

The reference pattern is `ai_security.go` → `llb_llamafirewall_scan()`. Every new
data-plane feature in this PRD follows the same structure.

---

## Phase 1 Goals

- Validate `X-API-Key` header on every user query inside the C sockproxy; reject with
  `401` without touching the backend
- Enforce per-key and per-tenant RPS quotas inside the C sockproxy; reject with `429`
  before reaching the backend
- Store API keys persistently in MySQL; load into in-memory Go state on startup
- Expose a control plane REST API for operators to manage key lifecycle

---

## Quality Gates

These commands must pass for every user story before it is considered complete:

```bash
make build          # Go + eBPF + CGO compile, no new warnings
go test ./...       # All unit tests green
make lint           # golangci-lint --enable-all clean
```

Data plane integration smoke test (where marked **[DP-TEST]**):

```bash
# Verify enforcement behaviour with curl against the VIP (data plane), NOT port 11111
curl -k https://<VIP>/v1/chat/completions -H "X-API-Key: lxb_test" -d '{...}'
```

---

## Phase 1: Per-Tenant API Key Management + Data-Plane Enforcement

### Overview

The single shared `ManualToken` protects the operator control plane (port 11111) and is
completely unrelated to this feature. End-user API keys are entirely separate: they are
created by operators via the control plane REST API, stored in DB, loaded into in-memory
Go state, and validated **at per-request time inside the C sockproxy** via exported Go
CGO functions. End users never talk to port 11111.

---

### US-101: API Key data model and DB schema

**Description:** As a platform operator, I want a persistent API key store so that keys
survive loxilb restarts and are available to the data-plane enforcement layer immediately
on startup.

**Acceptance Criteria:**
- [ ] Add `ApiKeyEntry` struct to `common/common.go`:
  ```go
  type ApiKeyEntry struct {
      KeyID         string     `json:"key_id"`
      KeyHash       string     `json:"-"`              // never serialised out
      TenantID      string     `json:"tenant_id"`
      Name          string     `json:"name"`
      AllowedModels []string   `json:"allowed_models"` // empty = all models allowed
      RateLimitRPS  int        `json:"rate_limit_rps"` // 0 = unlimited
      BurstSize     int        `json:"burst_size"`     // 0 = defaults to 2× RPS
      TokensPerMin  int        `json:"tokens_per_min"` // 0 = unlimited
      CreatedAt     time.Time  `json:"created_at"`
      ExpiresAt     *time.Time `json:"expires_at,omitempty"`
      Enabled       bool       `json:"enabled"`
  }
  type ApiKeySummary struct { /* same fields minus KeyHash */ }
  ```
- [ ] Add DB migration in `pkg/db/db.go` that creates tables `api_keys` and
  `tenant_rate_limits` using `IF NOT EXISTS` (idempotent; runs on every `InitDB()`).
  The DB backend is **MySQL** (`go-sql-driver/mysql`); follow the existing pattern of
  SQL constant strings called via `db.Exec()` in `InitDB()`. Use MySQL DDL syntax:
  ```sql
  CREATE TABLE IF NOT EXISTS api_keys (
      key_id         VARCHAR(64)  NOT NULL PRIMARY KEY,
      key_hash       VARCHAR(64)  NOT NULL,
      tenant_id      VARCHAR(128) NOT NULL,
      name           VARCHAR(255) NOT NULL DEFAULT '',
      allowed_models TEXT         NOT NULL DEFAULT '',
      rate_limit_rps INT          NOT NULL DEFAULT 0,
      burst_size     INT          NOT NULL DEFAULT 0,
      tokens_per_min INT          NOT NULL DEFAULT 0,
      created_at     DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
      expires_at     DATETIME(3)  NULL,
      enabled        TINYINT(1)   NOT NULL DEFAULT 1,
      INDEX idx_tenant_id (tenant_id)
  ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

  CREATE TABLE IF NOT EXISTS tenant_rate_limits (
      tenant_id      VARCHAR(128) NOT NULL PRIMARY KEY,
      rps            INT          NOT NULL DEFAULT 0,
      tokens_per_min INT          NOT NULL DEFAULT 0,
      updated_at     DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
                                            ON UPDATE CURRENT_TIMESTAMP(3)
  ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
  ```
- [ ] `api_keys` table has an index on `tenant_id` for fast per-tenant queries
- [ ] Unit test: marshal `ApiKeyEntry` to JSON; verify `KeyHash` field is absent from
  the output; unmarshal round-trip preserves all other fields

---

### US-102: API Key CRUD service (shared Go state layer)

**Description:** As a platform operator, I want Go service methods in `pkg/user/` that
both the control plane REST handlers and the data-plane CGO bridge can call, so that
there is a single authoritative key store.

**Acceptance Criteria:**
- [ ] Add `pkg/user/api_key.go` implementing:
  - `CreateAPIKey(entry ApiKeyEntry) (rawKey string, err error)` — generates 32-byte
    random key with prefix `lxb_`; stores **SHA-256 hash only** in DB; returns the raw
    key once to the caller
  - `ValidateAPIKey(rawKey string) (*ApiKeyEntry, error)` — go-cache (5 min TTL) → DB
    fallback; this is called from the C sockproxy hot path via CGO, so:
    - cache hit must complete in < 5 µs (no syscalls)
    - goroutine-safe (go-cache is already goroutine-safe)
  - `ListAPIKeys(tenantID string) ([]ApiKeySummary, error)`
  - `RevokeAPIKey(keyID string) error` — sets `enabled=false` in DB and evicts from
    cache synchronously before returning, so the data plane sees revocation within
    the cache TTL maximum of 5 minutes
  - `SetTenantRateLimit(tenantID string, rps, tokensPerMin int) error`
  - `GetTenantRateLimit(tenantID string) (rps, tokensPerMin int)`
- [ ] All methods use `tk.LogIt`; no `fmt.Print` or `log.*`
- [ ] Unit tests ≥ 80% line coverage with a mock DB interface
- [ ] Benchmark:
  ```bash
  go test -bench=BenchmarkValidateAPIKey ./pkg/user/
  # Expected: < 5 µs/op on cache hit
  ```

---

### US-103: Control plane REST API for API key management

**Description:** As a platform operator, I want REST endpoints on the operator port
(11111) to manage API keys so that I can integrate key lifecycle into deployment
pipelines. These endpoints configure the state consumed by the data plane; they are
never called by end users sending AI queries.

**Acceptance Criteria:**
- [ ] Add fully-typed path definitions to `api/swagger.yml` under a new `/config/ai/` path group
  (follow the `IPFilterEntry` pattern at line 3194 — every path needs parameters with `in: body`,
  `schema: $ref`, and explicit `200`/`201`/`204`/`400`/`401`/`500` response blocks):
  ```
  POST   /config/ai/apikey               → 201 ApiKeyCreateResponse
  GET    /config/ai/apikey?tenant_id=    → 200 array of ApiKeySummary
  GET    /config/ai/apikey/{key_id}      → 200 ApiKeySummary
  DELETE /config/ai/apikey/{key_id}      → 204
  POST   /config/ai/tenant/ratelimit     → 204
  GET    /config/ai/tenant/ratelimit/{tenant_id} → 200 TenantRateLimitEntry
  ```
- [ ] Add to `definitions:` section of `api/swagger.yml` with explicit typed properties
  (matching how `IPFilterEntry` has `properties:` with types, not bare `type: object`):
  ```yaml
  ApiKeyCreateRequest:
    type: object
    required: [tenant_id]
    properties:
      tenant_id: {type: string}
      name: {type: string}
      allowed_models: {type: array, items: {type: string}}
      rate_limit_rps: {type: integer, format: int64}
      burst_size: {type: integer, format: int64}
      tokens_per_min: {type: integer, format: int64}
      expires_at: {type: string, format: date-time}

  ApiKeyCreateResponse:
    type: object
    required: [raw_key]
    properties:
      raw_key: {type: string}   # Only ever returned once; never logged

  ApiKeySummary:
    type: object
    properties:
      key_id: {type: string}          # NO key_hash field
      tenant_id: {type: string}
      name: {type: string}
      allowed_models: {type: array, items: {type: string}}
      rate_limit_rps: {type: integer, format: int64}
      burst_size: {type: integer, format: int64}
      tokens_per_min: {type: integer, format: int64}
      created_at: {type: string, format: date-time}
      expires_at: {type: string, format: date-time}
      enabled: {type: boolean}

  TenantRateLimitMod:
    type: object
    required: [tenant_id]
    properties:
      tenant_id: {type: string}
      rps: {type: integer, format: int64}
      tokens_per_min: {type: integer, format: int64}

  TenantRateLimitEntry:
    type: object
    properties:
      tenant_id: {type: string}
      rps: {type: integer, format: int64}
      tokens_per_min: {type: integer, format: int64}
      updated_at: {type: string, format: date-time}
  ```
- [ ] Run `api/build_api.sh` on the remote testbed:
  ```bash
  ./scripts/remote-gate.sh "cd api && ./build_api.sh"
  # Regenerates: api/models/api_key_*.go, api/restapi/operations/post_config_ai_apikey.go, etc.
  ```
- [ ] After codegen, handler function signatures use the generated types:
  ```go
  // params.Attr is *models.ApiKeyCreateRequest — fully typed, not interface{}
  func ConfigPostAIApikey(params operations.PostConfigAiApikeyParams, principal interface{}) middleware.Responder
  func ConfigGetAIApikey(params operations.GetConfigAiApikeyParams, principal interface{}) middleware.Responder
  func ConfigGetAIApikeyKeyID(params operations.GetConfigAiApikeyKeyIDParams, principal interface{}) middleware.Responder
  func ConfigDeleteAIApikeyKeyID(params operations.DeleteConfigAiApikeyKeyIDParams, principal interface{}) middleware.Responder
  func ConfigPostAITenantRatelimit(params operations.PostConfigAiTenantRatelimitParams, principal interface{}) middleware.Responder
  func ConfigGetAITenantRatelimitTenantID(params operations.GetConfigAiTenantRatelimitTenantIDParams, principal interface{}) middleware.Responder
  ```
- [ ] Register **all six** handlers in `api/restapi/configure_loxilb_rest_api.go`
  (follow the ipfilter registration block at ~line 195):
  ```go
  api.PostConfigAiApikeyHandler = operations.PostConfigAiApikeyHandlerFunc(handler.ConfigPostAIApikey)
  api.GetConfigAiApikeyHandler = operations.GetConfigAiApikeyHandlerFunc(handler.ConfigGetAIApikey)
  api.GetConfigAiApikeyKeyIDHandler = operations.GetConfigAiApikeyKeyIDHandlerFunc(handler.ConfigGetAIApikeyKeyID)
  api.DeleteConfigAiApikeyKeyIDHandler = operations.DeleteConfigAiApikeyKeyIDHandlerFunc(handler.ConfigDeleteAIApikeyKeyID)
  api.PostConfigAiTenantRatelimitHandler = operations.PostConfigAiTenantRatelimitHandlerFunc(handler.ConfigPostAITenantRatelimit)
  api.GetConfigAiTenantRatelimitTenantIDHandler = operations.GetConfigAiTenantRatelimitTenantIDHandlerFunc(handler.ConfigGetAITenantRatelimitTenantID)
  ```
  **Note:** If any handler is registered in swagger.yml but not wired here, `make build` will fail
  with "not implemented" linker errors.
- [ ] All endpoints use existing Bearer / ManualToken auth middleware (already wired in `configureAPI`;
  the `principal interface{}` parameter is passed automatically)
- [ ] `POST /config/ai/apikey` returns HTTP `201` with `{"raw_key":"lxb_..."}` — the
  only occasion the raw key is transmitted; never written to any log
- [ ] `DELETE /config/ai/apikey/{key_id}` returns `204`; in-memory cache eviction
  completes synchronously before the HTTP response is sent
- [ ] Operator smoke test (control plane only):
  ```bash
  curl -X POST localhost:11111/config/ai/apikey \
    -H "Authorization: Bearer $TOKEN" \
    -d '{"tenant_id":"acme","name":"prod-key","rate_limit_rps":50}'
  # → 201: {"raw_key":"lxb_..."}
  ```

---

### US-104: Data-plane CGO bridge — API key validation

**Description:** As the C sockproxy, I need an exported Go function to validate the
`X-API-Key` HTTP header on every incoming user query so that invalid or unauthorised
keys are rejected by the data plane before any backend connection is opened.

**Acceptance Criteria:**
- [ ] Create `pkg/loxinet/ai_gateway_dp.go` (new file, parallel to `ai_security.go`):
  - Define C structs in the CGO preamble:
    ```c
    typedef struct {
        int  decision;       // 0=allow, 1=deny_401, 2=deny_403, 3=deny_429
        int  retry_after;    // seconds; valid only when decision=3
        char tenant_id[128];
        char model_name[128];
        char key_id[64];
        char error_code[64]; // "invalid_api_key", "model_not_allowed", etc.
    } ai_gw_decision_t;
    ```
  - Export `llb_ai_validate_key`:
    ```go
    //export llb_ai_validate_key
    func llb_ai_validate_key(
        rawKey    *C.char,
        modelName *C.char,  // value of X-Model header; empty string if absent
        result    *C.ai_gw_decision_t,
    ) C.int
    ```
  - Implementation:
    1. `user.ValidateAPIKey(rawKey)` — cache-first
    2. Missing / disabled / expired key → `decision=1`, `error_code="invalid_api_key"`,
       return -1
    3. `AllowedModels` non-empty AND `modelName` not in set → `decision=2`,
       `error_code="model_not_allowed"`, return -1
    4. Valid → populate `tenant_id`, `key_id`, `model_name`; `decision=0`; return 0
- [ ] Add extern declaration in new header
  `loxilb-ebpf/common/sockproxy_ai_gw.h`:
  ```c
  extern int llb_ai_validate_key(char *raw_key, char *model_name,
                                  ai_gw_decision_t *result);
  ```
- [ ] C sockproxy calls `llb_ai_validate_key` after HTTP header parsing, before backend
  dial; on `decision != 0` sends HTTP error response and closes connection
- [ ] Unit tests: table-driven covering invalid key, expired key, wrong model, success
- [ ] **[DP-TEST]**: request with no `X-API-Key` to VIP:443 → HTTP 401 from data plane;
  backend access log shows zero entries:
  ```bash
  curl -sk https://<VIP>/v1/chat/completions -d '{}' -w "%{http_code}" | grep 401
  ```
- [ ] **[DP-TEST]**: request with valid key → HTTP 200 (proxied to backend)

---

### US-105: Data-plane CGO bridge — RPS rate limiter

**Description:** As the C sockproxy, I need exported Go functions to check per-key and
per-tenant RPS limits on every incoming user query so that bursting clients are throttled
at the data plane with HTTP 429.

**Acceptance Criteria:**
- [ ] Create `pkg/ratelimit/ratelimit.go`:
  - `RateLimiterStore` — goroutine-safe map of ID → `*rate.Limiter`
    (using `golang.org/x/time/rate`, already a transitive dependency)
  - `CheckKey(keyID string, rps, burst int) (allowed bool, retryAfterSecs int)`
  - `CheckTenant(tenantID string, rps int) (allowed bool, retryAfterSecs int)`
  - `UpdateKey(keyID string, rps, burst int)` — called when control plane changes config
  - `UpdateTenant(tenantID string, rps int)`
  - `Cleanup()` goroutine: remove entries inactive for > 10 min
- [ ] Export `llb_ai_ratelimit_check` in `ai_gateway_dp.go`:
  ```go
  //export llb_ai_ratelimit_check
  func llb_ai_ratelimit_check(
      keyID    *C.char,
      tenantID *C.char,
      result   *C.ai_gw_decision_t, // reuses struct from validate_key
  ) C.int
  ```
  - Creates limiter on first call using `ApiKeyEntry.RateLimitRPS` / `BurstSize`
  - Per-key limit checked first; then per-tenant limit
  - Denied: `decision=3`, `error_code="rate_limit_exceeded"` or
    `"tenant_quota_exceeded"`, `retry_after` = seconds until next token
  - C sockproxy calls this immediately after `llb_ai_validate_key`
- [ ] Export `llb_ai_ratelimit_update` — called by control plane when key/tenant limits
  change; synchronously updates in-memory bucket
- [ ] HTTP 429 response body: `{"error":"rate_limit_exceeded","retry_after_seconds":N}`
  with `Retry-After: N` header
- [ ] Unit tests: burst absorption, sustained limit, per-tenant isolation
- [ ] **[DP-TEST]**: key with `rate_limit_rps=2`; send 10 rapid requests to VIP:443
  (data plane); verify at least 7 of the last 8 receive HTTP 429:
  ```bash
  for i in $(seq 1 10); do
    curl -sk -H "X-API-Key: lxb_slow" https://<VIP>/v1/chat/completions \
      -d '{}' -o /dev/null -w "%{http_code}\n"
  done
  # first 2: 200; rest: 429
  ```

---

## Functional Requirements (Phase 1 Scope)

- FR-1: All per-request enforcement (auth, rate limit) executes in the **C sockproxy
  data plane** via CGO-exported Go functions; never in REST API handlers
- FR-2: The operator REST API (port 11111) is exclusively a configuration plane; end
  users' API key credentials are never validated in REST handlers
- FR-3: All CGO bridge functions live in `pkg/loxinet/ai_gateway_dp.go`; C extern
  declarations go in `loxilb-ebpf/common/sockproxy_ai_gw.h`; follow `ai_security.go`
  pattern exactly (`//export llb_ai_*`)
- FR-4: C sockproxy call order per request:
  1. `llb_ai_validate_key` → 401/403 or continue
  2. `llb_ai_ratelimit_check` → 429 or continue
- FR-5: Raw API key is never stored, logged, or transmitted after creation
- FR-6: Rate limiter state is in-memory; resets on restart (acceptable for single-cluster
  deployments; HA aggregation is out of scope)
- FR-8: All `tk.LogIt` calls from CGO bridge use tag `[AIGateway]`
- FR-9: `make build` must succeed with all new CGO exports declared in the `.h` header
- FR-11: Import sections in new Go files: stdlib / external / internal (3 sections)
- FR-12: All new files carry the Apache 2.0 license header

---

## New File Locations

| File | Purpose |
|------|---------|
| `pkg/loxinet/ai_gateway_dp.go` | All `//export llb_ai_*` CGO bridge functions |
| `loxilb-ebpf/common/sockproxy_ai_gw.h` | C extern declarations and `ai_gw_decision_t` struct |
| `pkg/user/api_key.go` | Key CRUD service (called by REST handlers and CGO) |
| `pkg/ratelimit/ratelimit.go` | Token bucket store (called only by CGO exports) |
| `api/restapi/handler/ai_apikey.go` | Control plane REST handlers |

---

## Non-Goals (Out of Scope for Phase 1)

- Protecting the operator control plane (port 11111) — existing ManualToken handles that
- Model-name–keyed routing — Phase 2
- Prometheus metrics — Phase 2
- Audit logging — Phase 3
- SSE connection tuning — Phase 4
- Per-tenant token-per-minute quota — Phase 4 (token buckets created here, quota gate in Phase 4)
- Persistent rate limiter state across restarts
- Cross-replica rate limit aggregation (HA mode)

---

## Success Metrics

- Request with invalid `X-API-Key` receives HTTP 401 from VIP:443 data plane; backend
  access log shows zero entries
- Burst of 100 req/s against a 10 RPS key: ≥ 88 excess requests receive HTTP 429 from
  data plane (not port 11111)

---

## Open Questions

1. Should `llb_ai_validate_key` support an eBPF map-based fast path (sub-100 ns) where
   the control plane pre-populates a BPF hash map with key hashes, avoiding any Go
   invocation for the common allow case?
2. For HA mode (multiple loxilb replicas), rate limiter state must be shared. Is Redis
   the correct store, or should the existing xsync mechanism be extended?
3. Should the PRD explicitly gate AI gateway features on `Mode=LBModeFullProxy`? The
   CGO call chain above only makes sense for L7 full-proxy connections.
