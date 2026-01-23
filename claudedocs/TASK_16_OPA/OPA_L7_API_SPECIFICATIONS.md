# OPA L7 Active Mode - API Specifications

**Document:** OPA_L7_API_SPECIFICATIONS.md
**Version:** 1.0
**Date:** 2026-01-12
**Audience:** API Developers, DevOps Engineers

---

## Table of Contents

1. [OPA Input Document](#opa-input-document)
2. [OPA Output Document](#opa-output-document)
3. [OPA Policy Examples](#opa-policy-examples)
4. [REST API Extensions](#rest-api-extensions)
5. [Configuration API](#configuration-api)

---

## OPA Input Document

### Format

LoxiLB sends the following JSON document to OPA for authorization:

```json
{
  "input": {
    "request": {
      "method": "GET",
      "path": "/api/v1/users",
      "host": "api.example.com",
      "headers": {
        "Authorization": "Bearer eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9...",
        "User-Agent": "Mozilla/5.0",
        "Content-Type": "application/json"
      },
      "query_params": {
        "page": "1",
        "limit": "10"
      }
    },
    "client": {
      "ip": "192.168.1.100"
    },
    "jwt": {
      "sub": "user123",
      "iss": "https://auth.example.com",
      "exp": 1736956800,
      "role": "admin",
      "tenant_id": "tenant-abc"
    }
  }
}
```

### Field Descriptions

| Field | Type | Description | Example |
|-------|------|-------------|---------|
| `request.method` | string | HTTP method | `"GET"`, `"POST"`, `"DELETE"` |
| `request.path` | string | URL path | `"/api/v1/users"` |
| `request.host` | string | Host header | `"api.example.com"` |
| `request.headers` | object | HTTP headers (key-value) | `{"Authorization": "Bearer..."}` |
| `request.query_params` | object | Query parameters | `{"page": "1"}` |
| `client.ip` | string | Client IP address | `"192.168.1.100"` |
| `jwt.sub` | string | JWT subject (user ID) | `"user123"` |
| `jwt.iss` | string | JWT issuer | `"https://auth.example.com"` |
| `jwt.exp` | number | JWT expiration timestamp | `1736956800` |
| `jwt.role` | string | Custom JWT claim (role) | `"admin"` |
| `jwt.tenant_id` | string | Custom JWT claim (tenant) | `"tenant-abc"` |

**Note:** JWT fields are populated only if `Authorization: Bearer <token>` header is present and valid.

---

## OPA Output Document

### Format

OPA returns the following JSON response:

```json
{
  "result": {
    "allow": true,
    "reason": "user_has_admin_role",
    "user": {
      "id": "user123",
      "role": "admin"
    }
  }
}
```

### Field Descriptions

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `result.allow` | boolean | ✅ Yes | Authorization decision (true = allow, false = deny) |
| `result.reason` | string | ⚠️ Optional | Human-readable reason for decision |
| `result.user.id` | string | ⚠️ Optional | Authenticated user ID |
| `result.user.role` | string | ⚠️ Optional | User role |

**Minimal Valid Response:**
```json
{
  "result": {
    "allow": false
  }
}
```

---

## OPA Policy Examples

### Example 1: Public vs Private API

**Use Case:** Allow unauthenticated access to `/api/v1/public/*`, require authentication for `/api/v1/private/*`

**Rego Policy:**
```rego
package loxilb.l7

# Default deny
default allow = false

# Public endpoints - allow all
allow {
    startswith(input.request.path, "/api/v1/public")
}

# Private endpoints - require authentication
allow {
    startswith(input.request.path, "/api/v1/private")
    input.jwt.sub  # JWT subject must be present
    input.jwt.exp > time.now_ns() / 1000000000  # Token not expired
}

# Reason for decision
reason = msg {
    startswith(input.request.path, "/api/v1/public")
    msg := "public_endpoint"
}

reason = msg {
    startswith(input.request.path, "/api/v1/private")
    not input.jwt.sub
    msg := "authentication_required"
}

reason = msg {
    startswith(input.request.path, "/api/v1/private")
    input.jwt.exp <= time.now_ns() / 1000000000
    msg := "token_expired"
}

reason = msg {
    allow
    msg := "authorized"
}
```

---

### Example 2: Role-Based Access Control (RBAC)

**Use Case:** Admin endpoints require `role=admin`, user endpoints require any authenticated role

**Rego Policy:**
```rego
package loxilb.l7

default allow = false

# Admin endpoints - require admin role
allow {
    startswith(input.request.path, "/api/v1/admin")
    input.jwt.role == "admin"
}

# User endpoints - require authentication
allow {
    startswith(input.request.path, "/api/v1/users")
    input.jwt.sub
    input.jwt.role  # Any role is acceptable
}

# Helper: Extract user info
user = {"id": id, "role": role} {
    id := input.jwt.sub
    role := input.jwt.role
}

# Reason for decision
reason = msg {
    startswith(input.request.path, "/api/v1/admin")
    input.jwt.role != "admin"
    msg := "insufficient_permissions_admin_required"
}
```

---

### Example 3: Multi-Tenant Isolation

**Use Case:** Users can only access their own tenant's data

**Rego Policy:**
```rego
package loxilb.l7

default allow = false

# Extract tenant ID from URL
# Pattern: /api/v1/tenants/{tenant_id}/...
url_tenant_id = tenant_id {
    parts := split(input.request.path, "/")
    parts[3] == "tenants"
    tenant_id := parts[4]
}

# Users can only access their own tenant
allow {
    url_tenant_id
    input.jwt.tenant_id == url_tenant_id
}

# Reason for decision
reason = msg {
    url_tenant_id
    input.jwt.tenant_id != url_tenant_id
    msg := sprintf("tenant_mismatch_required_%s_got_%s", [url_tenant_id, input.jwt.tenant_id])
}
```

---

### Example 4: HTTP Method Restrictions

**Use Case:** Only allow GET for viewers, allow all methods for editors

**Rego Policy:**
```rego
package loxilb.l7

default allow = false

# Viewers can only GET
allow {
    input.jwt.role == "viewer"
    input.request.method == "GET"
}

# Editors can use any method
allow {
    input.jwt.role == "editor"
}

# Admins can use any method
allow {
    input.jwt.role == "admin"
}

# Reason for decision
reason = msg {
    input.jwt.role == "viewer"
    input.request.method != "GET"
    msg := "viewers_can_only_read"
}
```

---

### Example 5: Time-Based Access Control

**Use Case:** Allow access only during business hours (9 AM - 5 PM UTC)

**Rego Policy:**
```rego
package loxilb.l7

import future.keywords.if

default allow = false

# Check if current time is within business hours
is_business_hours if {
    # Get current hour in UTC
    now_ns := time.now_ns()
    now_sec := now_ns / 1000000000
    hour := (now_sec / 3600) % 24

    # Business hours: 9 AM - 5 PM UTC
    hour >= 9
    hour < 17
}

# Allow access during business hours
allow if {
    is_business_hours
    input.jwt.sub  # Must be authenticated
}

# Reason for decision
reason = msg if {
    not is_business_hours
    msg := "access_restricted_outside_business_hours"
}
```

---

### Example 6: Rate Limiting with External Data

**Use Case:** Check rate limit from external Redis via OPA Data API

**Rego Policy:**
```rego
package loxilb.l7

default allow = false

# Get rate limit data from external source
# OPA Data API: http://opa:8181/v1/data/rate_limits
rate_limit := data.rate_limits[input.jwt.sub]

# Allow if under rate limit
allow {
    input.jwt.sub
    rate_limit.requests_per_minute < 100
}

# Reason for decision
reason = msg {
    rate_limit.requests_per_minute >= 100
    msg := sprintf("rate_limit_exceeded_%d_requests", [rate_limit.requests_per_minute])
}
```

---

## REST API Extensions

### Location: `api/swagger.yml`

### New Endpoints for OPA Configuration

#### 1.  `POST /config/opa/l7`

**Description:** Enable or configure OPA L7 Active Mode

**Request Body:**
```json
{
  "enabled": true,
  "opa_url": "http://opa-server:8181",
  "timeout_ms": 5000,
  "cache_size": 10000,
  "cache_ttl": 30,
  "fail_open": false
}
```

**Swagger Definition:**
```yaml
'/config/opa/l7':
  post:
    summary: Configure OPA L7 Active Mode
    description: Enable and configure OPA L7 authorization for HTTP requests
    parameters:
      - name: attr
        in: body
        required: true
        description: OPA L7 configuration
        schema:
          $ref: '#/definitions/OPAL7Config'
    responses:
      '204':
        description: Configuration applied successfully
      '400':
        description: Invalid configuration
        schema:
          $ref: '#/definitions/Error'
      '401':
        description: Invalid authentication credentials
        schema:
          $ref: '#/definitions/Error'
      '500':
        description: Internal service error
        schema:
          $ref: '#/definitions/Error'
```

**Data Model:**
```yaml
definitions:
  OPAL7Config:
    type: object
    required:
      - enabled
    properties:
      enabled:
        type: boolean
        description: Enable OPA L7 authorization
        example: true
      opa_url:
        type: string
        description: OPA server URL
        example: "http://opa-server:8181"
      timeout_ms:
        type: integer
        description: Query timeout in milliseconds
        example: 5000
      cache_size:
        type: integer
        description: Maximum policy cache entries
        example: 10000
      cache_ttl:
        type: integer
        description: Cache TTL in seconds
        example: 30
      fail_open:
        type: boolean
        description: Fail open on OPA error (false = fail closed)
        example: false
```

---

#### 2. `GET /config/opa/l7`

**Description:** Get current OPA L7 configuration

**Response:**
```json
{
  "enabled": true,
  "opa_url": "http://opa-server:8181",
  "timeout_ms": 5000,
  "cache_size": 10000,
  "cache_ttl": 30,
  "fail_open": false
}
```

**Swagger Definition:**
```yaml
'/config/opa/l7':
  get:
    summary: Get OPA L7 configuration
    description: Retrieve current OPA L7 authorization configuration
    responses:
      '200':
        description: Configuration retrieved successfully
        schema:
          $ref: '#/definitions/OPAL7Config'
      '401':
        description: Invalid authentication credentials
        schema:
          $ref: '#/definitions/Error'
      '500':
        description: Internal service error
        schema:
          $ref: '#/definitions/Error'
```

---

#### 3. `DELETE /config/opa/l7`

**Description:** Disable OPA L7 Active Mode

**Response:** `204 No Content`

**Swagger Definition:**
```yaml
'/config/opa/l7':
  delete:
    summary: Disable OPA L7 Active Mode
    description: Disable OPA L7 authorization and revert to no authorization
    responses:
      '204':
        description: OPA L7 disabled successfully
      '401':
        description: Invalid authentication credentials
        schema:
          $ref: '#/definitions/Error'
      '500':
        description: Internal service error
        schema:
          $ref: '#/definitions/Error'
```

---

#### 4. `GET /config/opa/l7/metrics`

**Description:** Get OPA L7 authorization metrics

**Response:**
```json
{
  "requests_total": 100000,
  "requests_allowed": 95000,
  "requests_denied": 4800,
  "requests_errors": 200,
  "cache_hits": 85000,
  "cache_misses": 15000,
  "cache_hit_rate": 85.0,
  "latency_p50_us": 500,
  "latency_p95_us": 5000,
  "latency_p99_us": 10000
}
```

**Swagger Definition:**
```yaml
'/config/opa/l7/metrics':
  get:
    summary: Get OPA L7 metrics
    description: Retrieve OPA L7 authorization statistics and performance metrics
    responses:
      '200':
        description: Metrics retrieved successfully
        schema:
          $ref: '#/definitions/OPAL7Metrics'
      '401':
        description: Invalid authentication credentials
        schema:
          $ref: '#/definitions/Error'
      '500':
        description: Internal service error
        schema:
          $ref: '#/definitions/Error'

definitions:
  OPAL7Metrics:
    type: object
    properties:
      requests_total:
        type: integer
        description: Total authorization requests
      requests_allowed:
        type: integer
        description: Requests allowed
      requests_denied:
        type: integer
        description: Requests denied
      requests_errors:
        type: integer
        description: Authorization errors
      cache_hits:
        type: integer
        description: Policy cache hits
      cache_misses:
        type: integer
        description: Policy cache misses
      cache_hit_rate:
        type: number
        format: float
        description: Cache hit rate percentage
      latency_p50_us:
        type: integer
        description: p50 latency in microseconds
      latency_p95_us:
        type: integer
        description: p95 latency in microseconds
      latency_p99_us:
        type: integer
        description: p99 latency in microseconds
```

---

#### 5.  `POST /config/opa/l7/cache/invalidate`

**Description:** Invalidate OPA policy cache

**Response:** `204 No Content`

**Swagger Definition:**
```yaml
'/config/opa/l7/cache/invalidate':
  post:
    summary: Invalidate OPA policy cache
    description: Clear all cached authorization decisions (forces re-query on next request)
    responses:
      '204':
        description: Cache invalidated successfully
      '401':
        description: Invalid authentication credentials
        schema:
          $ref: '#/definitions/Error'
      '500':
        description: Internal service error
        schema:
          $ref: '#/definitions/Error'
```

---

## Configuration API

### cURL Examples

#### Enable OPA L7 Authorization

```bash
curl -X POST http://loxilb:11111/config/opa/l7 \
  -H "Content-Type: application/json" \
  -d '{
    "enabled": true,
    "opa_url": "http://opa-server:8181",
    "timeout_ms": 5000,
    "cache_size": 10000,
    "cache_ttl": 30,
    "fail_open": false
  }'
```

#### Get Current Configuration

```bash
curl -X GET http://loxilb:11111/config/opa/l7
```

#### Disable OPA L7 Authorization

```bash
curl -X DELETE http://loxilb:11111/config/opa/l7
```

#### Get Metrics

```bash
curl -X GET http://loxilb:11111/config/opa/l7/metrics
```

#### Invalidate Cache

```bash
curl -X POST http://loxilb:11111/config/opa/l7/cache/invalidate
```

---

### Python Client Example

```python
import requests

class LoxiLBOPAClient:
    def __init__(self, loxilb_url):
        self.base_url = f"{loxilb_url}/config/opa/l7"

    def enable_opa(self, opa_url, cache_ttl=30, fail_open=False):
        config = {
            "enabled": True,
            "opa_url": opa_url,
            "timeout_ms": 5000,
            "cache_size": 10000,
            "cache_ttl": cache_ttl,
            "fail_open": fail_open
        }
        response = requests.post(self.base_url, json=config)
        response.raise_for_status()
        return response.status_code == 204

    def get_config(self):
        response = requests.get(self.base_url)
        response.raise_for_status()
        return response.json()

    def get_metrics(self):
        response = requests.get(f"{self.base_url}/metrics")
        response.raise_for_status()
        return response.json()

    def invalidate_cache(self):
        response = requests.post(f"{self.base_url}/cache/invalidate")
        response.raise_for_status()
        return response.status_code == 204

# Usage
client = LoxiLBOPAClient("http://loxilb:11111")
client.enable_opa("http://opa:8181", cache_ttl=30, fail_open=False)
print(client.get_metrics())
```

---

## OPA Server Configuration

### Policy Loading

**Bundle Server Configuration:**
```yaml
# opa-config.yaml
services:
  - name: bundle-server
    url: http://bundle-server:8080

bundles:
  loxilb:
    service: bundle-server
    resource: bundles/loxilb.tar.gz
    polling:
      min_delay_seconds: 10
      max_delay_seconds: 30
```

**Start OPA with Configuration:**
```bash
opa run --server --config-file opa-config.yaml
```

---

### Policy Testing

**Test Policy Locally:**
```bash
# Create test input file
cat > input.json <<EOF
{
  "request": {
    "method": "GET",
    "path": "/api/v1/users",
    "host": "api.example.com",
    "headers": {
      "Authorization": "Bearer eyJ..."
    }
  },
  "client": {
    "ip": "192.168.1.100"
  },
  "jwt": {
    "sub": "user123",
    "role": "admin"
  }
}
EOF

# Test with OPA CLI
opa eval -d policy.rego -i input.json "data.loxilb.l7.allow"
```

---

## Next Steps

### For Deployment
- Review **OPA_L7_DEPLOYMENT.md** for Kubernetes deployment manifests

### For Testing
- Review **OPA_L7_TESTING.md** for policy testing and integration tests

---

**Last Updated:** 2026-01-12
**Next Review:** 2026-04-12
