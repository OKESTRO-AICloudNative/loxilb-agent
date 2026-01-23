# P0-3: JWT Authentication - Architecture & Design

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Design Complete

---

## 📋 Table of Contents

1. [System Architecture](#1-system-architecture)
2. [JWT Token Structure](#2-jwt-token-structure)
3. [Role-Based Access Control](#3-role-based-access-control)
4. [Token Lifecycle Management](#4-token-lifecycle-management)
5. [Security Mechanisms](#5-security-mechanisms)
6. [Database Schema](#6-database-schema)
7. [API Endpoints](#7-api-endpoints)
8. [Error Handling](#8-error-handling)

---

## 1. System Architecture

### 1.1 High-Level Overview

```
┌────────────────────────────────────────────────────────────┐
│                 JWT Authentication System                   │
└────────────────────────────────────────────────────────────┘

External                  loxilb Control Plane
┌──────────┐             ┌─────────────────────────────────┐
│  Client  │────────────▶│  API Gateway (api/api.go)       │
│          │  HTTP       │  ├─ JWT Validation Middleware   │
│  (curl,  │  Request    │  └─ Rate Limiting (P0-4)        │
│   UI,    │             └──────────┬──────────────────────┘
│   SDK)   │                        │
└──────────┘                        ▼
                         ┌─────────────────────────────────┐
                         │  API Handlers                    │
                         │  (api/restapi/handler/*.go)      │
                         │  ├─ Extract JWT claims           │
                         │  ├─ Check role permissions       │
                         │  └─ Enforce tenant isolation     │
                         └──────────┬──────────────────────┘
                                    │
                ┌───────────────────┼───────────────────┐
                ▼                   ▼                   ▼
    ┌──────────────────┐ ┌─────────────────┐ ┌──────────────────┐
    │  JWT Manager     │ │  User Manager   │ │  Tenant Manager  │
    │  (pkg/auth/      │ │  (pkg/auth/     │ │  (pkg/loxinet/   │
    │   jwt.go)        │ │   user.go)      │ │   tenant.go)     │
    │                  │ │                 │ │                  │
    │  • Generate      │ │  • Authenticate │ │  • Get Zone      │
    │  • Validate      │ │  • Create User  │ │  • Validate VIP  │
    │  • Revoke        │ │  • Update Pwd   │ │                  │
    │  • Refresh       │ │                 │ │                  │
    └────────┬─────────┘ └────────┬────────┘ └──────────────────┘
             │                    │
             ▼                    ▼
    ┌──────────────────┐ ┌─────────────────┐
    │  Redis           │ │  SQLite/         │
    │  (Blacklist)     │ │  PostgreSQL      │
    │                  │ │  (User DB)       │
    │  • Revoked       │ │  • Users         │
    │    Tokens        │ │  • Passwords     │
    │  • TTL = exp     │ │  • Roles         │
    └──────────────────┘ └─────────────────┘
```

### 1.2 Component Responsibilities

#### JWT Manager (`pkg/auth/jwt.go`)
**Responsibility**: Token lifecycle management

| Operation | Input | Output | Side Effect |
|-----------|-------|--------|-------------|
| `GenerateToken` | user_id, tenant_id, role | JWT string | None |
| `ValidateToken` | JWT string | Claims struct | Check blacklist (Redis) |
| `RefreshToken` | Refresh JWT | New access JWT | None |
| `RevokeToken` | JWT string | void | Add to Redis blacklist |
| `CheckPermission` | Claims, required_role | bool | None |
| `CheckTenantAccess` | Claims, resource_tenant | bool | None |

#### User Manager (`pkg/auth/user.go`)
**Responsibility**: User account management

| Operation | Input | Output | Side Effect |
|-----------|-------|--------|-------------|
| `CreateUser` | user_id, tenant_id, role, password | void | Insert into SQLite |
| `AuthenticateUser` | username, password | User struct | None (read-only) |
| `UpdatePassword` | user_id, old_pwd, new_pwd | void | Update SQLite |
| `DeleteUser` | user_id | void | Delete from SQLite |
| `GetUser` | user_id | User struct | None (read-only) |
| `ListUsers` | void | []User | None (read-only) |

#### API Handlers (`api/restapi/handler/`)
**Responsibility**: HTTP request processing

| Handler | Input | Output | Auth Required |
|---------|-------|--------|---------------|
| `POST /auth/login` | username, password | JWT + refresh token | No |
| `POST /auth/refresh` | refresh token | New JWT | No (refresh token) |
| `POST /auth/revoke` | JWT | success | Yes (self-revoke) |
| `GET /config/loadbalancer` | - | LB rules | Yes |
| `POST /config/loadbalancer` | LB rule | success | Yes (operator+) |

---

## 2. JWT Token Structure

### 2.1 Token Format

JWT consists of three Base64URL-encoded parts separated by dots:

```
<header>.<payload>.<signature>

Example:
eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiam9obiIsInRlbmFudF9pZCI6ImVudGVycHJpc2UtYSIsInJvbGUiOiJvcGVyYXRvciIsImV4cCI6MTY5OTEyNzA1Nn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c
```

### 2.2 Header

```json
{
  "alg": "HS256",
  "typ": "JWT"
}
```

| Field | Value | Description |
|-------|-------|-------------|
| `alg` | "HS256" | HMAC-SHA256 (symmetric key) |
| `typ` | "JWT" | Token type |

**Why HMAC-SHA256?**
- ✅ Symmetric key (simpler key management)
- ✅ Fast (10x faster than RSA)
- ✅ Sufficient security for internal infrastructure
- ❌ Not suitable for public key scenarios (use RSA/ECDSA for that)

### 2.3 Payload (Claims)

#### Access Token Payload

```json
{
  "user_id": "john@example.com",
  "tenant_id": "enterprise-a",
  "role": "operator",
  "iat": 1699123456,
  "exp": 1699127056,
  "nbf": 1699123456,
  "iss": "loxilb",
  "sub": "john@example.com",
  "jti": "f4e7c9a8-1234-5678-90ab-cdef12345678"
}
```

| Field | Type | Description | Example |
|-------|------|-------------|---------|
| `user_id` | string | Unique user identifier | "john@example.com" |
| `tenant_id` | string | Tenant ID (from P0-1) | "enterprise-a" |
| `role` | string | RBAC role | "admin", "operator", "read-only" |
| `iat` | int64 | Issued At (Unix timestamp) | 1699123456 |
| `exp` | int64 | Expiration (Unix timestamp) | 1699127056 (iat + 1 hour) |
| `nbf` | int64 | Not Before (Unix timestamp) | 1699123456 |
| `iss` | string | Issuer | "loxilb" |
| `sub` | string | Subject (user ID) | "john@example.com" |
| `jti` | string | JWT ID (unique token ID) | UUID for revocation |

#### Refresh Token Payload

```json
{
  "user_id": "john@example.com",
  "tenant_id": "enterprise-a",
  "role": "operator",
  "iat": 1699123456,
  "exp": 1699728256,
  "iss": "loxilb-refresh",
  "sub": "john@example.com",
  "jti": "a1b2c3d4-5678-90ab-cdef-1234567890ab"
}
```

**Differences from Access Token**:
- `exp`: 7 days instead of 1 hour
- `iss`: "loxilb-refresh" (distinguishes from access tokens)
- No `nbf` (can be used immediately)

### 2.4 Signature

```
HMACSHA256(
  base64UrlEncode(header) + "." + base64UrlEncode(payload),
  secret_key
)
```

**Secret Key Requirements**:
- Length: ≥256 bits (32 bytes)
- Storage: `/etc/loxilb/jwt-secret` (chmod 600)
- Generation: `openssl rand -base64 32`
- Rotation: Every 90 days (documented in Section 5.3)

---

## 3. Role-Based Access Control (RBAC)

### 3.1 Role Hierarchy

```
┌─────────────────────────────────────────────────────────────┐
│                        Role Hierarchy                        │
└─────────────────────────────────────────────────────────────┘

Level 3: Admin
┌──────────────────────────────────────────────────────────────┐
│  • Create/delete tenants                                     │
│  • Create/delete users (any tenant)                          │
│  • View all resources (cross-tenant)                         │
│  • All operator permissions                                  │
│  • All read-only permissions                                 │
└──────────────────────────────────────────────────────────────┘
                             ▲
                             │ Inherits
                             │
Level 2: Operator
┌──────────────────────────────────────────────────────────────┐
│  • Create/update/delete LB rules (own tenant only)           │
│  • Create/update/delete firewall rules (own tenant only)     │
│  • Update rate limits (own tenant only)                      │
│  • All read-only permissions                                 │
└──────────────────────────────────────────────────────────────┘
                             ▲
                             │ Inherits
                             │
Level 1: Read-Only
┌──────────────────────────────────────────────────────────────┐
│  • List LB rules (own tenant only)                           │
│  • Get quota usage (own tenant only)                         │
│  • View metrics (own tenant only)                            │
│  • Get status                                                │
└──────────────────────────────────────────────────────────────┘
```

### 3.2 Permission Matrix

| Resource | Operation | Read-Only | Operator | Admin |
|----------|-----------|-----------|----------|-------|
| **Load Balancer Rules** | List | ✅ (own tenant) | ✅ (own tenant) | ✅ (all tenants) |
| | Create | ❌ | ✅ (own tenant) | ✅ (any tenant) |
| | Update | ❌ | ✅ (own tenant) | ✅ (any tenant) |
| | Delete | ❌ | ✅ (own tenant) | ✅ (any tenant) |
| **Firewall Rules** | List | ✅ (own tenant) | ✅ (own tenant) | ✅ (all tenants) |
| | Create | ❌ | ✅ (own tenant) | ✅ (any tenant) |
| | Delete | ❌ | ✅ (own tenant) | ✅ (any tenant) |
| **Tenants** | List | ❌ | ❌ | ✅ |
| | Create | ❌ | ❌ | ✅ |
| | Delete | ❌ | ❌ | ✅ |
| **Users** | List | ❌ | ❌ | ✅ |
| | Create (own tenant) | ❌ | ❌ | ✅ |
| | Create (any tenant) | ❌ | ❌ | ✅ |
| | Delete | ❌ | ❌ | ✅ |
| **Metrics** | View | ✅ (own tenant) | ✅ (own tenant) | ✅ (all tenants) |
| **Quotas** | View | ✅ (own tenant) | ✅ (own tenant) | ✅ (all tenants) |
| | Update | ❌ | ❌ | ✅ |

### 3.3 Permission Check Implementation

```go
// pkg/auth/jwt.go

func (jm *JWTManager) CheckPermission(claims *JWTClaims, requiredRole string) bool {
    roleHierarchy := map[string]int{
        "read-only": 1,
        "operator":  2,
        "admin":     3,
    }
    
    userLevel := roleHierarchy[claims.Role]
    requiredLevel := roleHierarchy[requiredRole]
    
    return userLevel >= requiredLevel
}

func (jm *JWTManager) CheckTenantAccess(claims *JWTClaims, resourceTenantID string) bool {
    // Admin can access all tenants
    if claims.Role == "admin" {
        return true
    }
    
    // Others can only access their own tenant
    return claims.TenantID == resourceTenantID
}
```

**Usage in API Handlers**:

```go
// api/restapi/handler/loadbalancer.go

func ConfigPostLoadBalancer(params operations.PostConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    
    // 1. Check role (must be operator or admin)
    if !jwtMgr.CheckPermission(claims, "operator") {
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Insufficient permissions. Required: operator",
            })
    }
    
    // 2. Get tenant's zone
    zone, err := tenantMgr.GetTenantZone(claims.TenantID)
    if err != nil {
        return operations.NewPostConfigLoadBalancerUnauthorized()
    }
    
    // 3. Validate VIP ownership
    vip := *params.Attr.ServiceArguments.ExternalIP
    if err := tenantMgr.ValidateVIPOwnership(claims.TenantID, vip); err != nil {
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: fmt.Sprintf("VIP %s not allowed for tenant %s", 
                    vip, claims.TenantID),
            })
    }
    
    // 4. Create LB rule in tenant's zone
    ret, err := zone.Rules.AddLbRule(...)
    
    tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s, role %s) created LB rule %s\n",
        claims.UserID, claims.TenantID, claims.Role, vip)
    
    return operations.NewPostConfigLoadBalancerOK()
}
```

---

## 4. Token Lifecycle Management

### 4.1 Token Generation Flow

```
User Login Request
  ↓
┌────────────────────────────────────────────────────┐
│ 1. POST /auth/login                                │
│    Input: {username, password}                     │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 2. UserManager.AuthenticateUser                   │
│    ├─ Lookup user in database                     │
│    ├─ Verify password (bcrypt.Compare)            │
│    └─ Return: {id, tenant_id, role}               │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 3. JWTManager.GenerateToken                       │
│    ├─ Create claims: {user_id, tenant_id, role}   │
│    ├─ Set expiration: now + 1 hour                │
│    ├─ Generate unique jti (UUID)                  │
│    ├─ Sign with HMAC-SHA256                       │
│    └─ Return: "eyJhbGc..."                        │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 4. JWTManager.GenerateRefreshToken                │
│    ├─ Same claims                                  │
│    ├─ Set expiration: now + 7 days                │
│    ├─ Set issuer: "loxilb-refresh"                │
│    └─ Return: "eyJhbGc..."                        │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 5. Return Response                                 │
│    {                                               │
│      "token": "eyJ...",  // Access token           │
│      "refresh_token": "eyJ...",                    │
│      "expires_at": 1699127056,                     │
│      "user": {                                     │
│        "user_id": "john@example.com",             │
│        "tenant_id": "enterprise-a",               │
│        "role": "operator"                          │
│      }                                             │
│    }                                               │
└────────────────────────────────────────────────────┘
```

### 4.2 Token Validation Flow

```
API Request with JWT
  ↓
┌────────────────────────────────────────────────────┐
│ 1. Extract JWT from Authorization Header          │
│    Authorization: Bearer eyJhbGc...                │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 2. JWTManager.ValidateToken                       │
│    ├─ Parse JWT (header + payload + signature)    │
│    │                                               │
│    ├─ Verify signature                            │
│    │  expected = HMACSHA256(header.payload, key)  │
│    │  if expected ≠ actual → ❌ Invalid           │
│    │                                               │
│    ├─ Check expiration                            │
│    │  if now > exp → ❌ Expired                   │
│    │                                               │
│    ├─ Check blacklist (Redis)                     │
│    │  if EXISTS blacklist:<jti> → ❌ Revoked      │
│    │                                               │
│    └─ Return: {user_id, tenant_id, role}          │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 3. Check Permissions                               │
│    ├─ Check role (operator, admin, read-only)     │
│    └─ Check tenant access                         │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 4. Execute API Handler                             │
│    - Claims available in handler context           │
│    - Log action with user_id                       │
└────────────────────────────────────────────────────┘
```

### 4.3 Token Refresh Flow

```
Refresh Token Request
  ↓
┌────────────────────────────────────────────────────┐
│ 1. POST /auth/refresh                              │
│    Input: {refresh_token: "eyJ..."}                │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 2. JWTManager.ValidateToken(refresh_token)        │
│    ├─ Verify signature                            │
│    ├─ Check expiration (7 days)                   │
│    ├─ Check blacklist                             │
│    ├─ Verify issuer == "loxilb-refresh"           │
│    └─ Return: claims                              │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 3. JWTManager.GenerateToken                       │
│    - Use same user_id, tenant_id, role            │
│    - New expiration: now + 1 hour                 │
│    - New jti (new access token)                   │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 4. Return New Access Token                        │
│    {                                               │
│      "token": "eyJ...",  // New access token       │
│      "expires_at": 1699130656                      │
│    }                                               │
└────────────────────────────────────────────────────┘
```

**Security Note**: Refresh token is NOT refreshed. User must re-login after 7 days.

### 4.4 Token Revocation Flow

```
Revoke Token Request (Logout)
  ↓
┌────────────────────────────────────────────────────┐
│ 1. POST /auth/revoke                               │
│    Input: {token: "eyJ..."}                        │
│    Authorization: Bearer eyJ... (same token)       │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 2. JWTManager.ValidateToken(token)                │
│    - Extract jti from claims                       │
│    - Extract exp from claims                       │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 3. Add to Redis Blacklist                         │
│    SET blacklist:<jti> "1" EX <ttl>               │
│    where ttl = exp - now (seconds)                │
│                                                    │
│    Example:                                        │
│    SET blacklist:f4e7c9a8-1234 "1" EX 3600        │
└────────────────┬───────────────────────────────────┘
                 ↓
┌────────────────────────────────────────────────────┐
│ 4. Return Success                                  │
│    {success: true}                                 │
└────────────────────────────────────────────────────┘
```

**Blacklist Cleanup**: Redis automatically deletes expired entries (TTL-based).

---

## 5. Security Mechanisms

### 5.1 Password Security

#### Hashing Algorithm: bcrypt
```go
// pkg/auth/user.go

// CreateUser
passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
//                                                                   ^^
//                                                              Cost factor

// AuthenticateUser
err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
```

**Why bcrypt?**
- ✅ Intentionally slow (CPU-intensive)
- ✅ Protects against brute force attacks
- ✅ Salted automatically
- ✅ Cost factor adjustable (12 = ~250ms per hash)

**Cost Factor Selection**:
| Cost | Time per Hash | Brute Force Speed |
|------|---------------|-------------------|
| 10 | ~60ms | 16 attempts/sec |
| 11 | ~120ms | 8 attempts/sec |
| 12 | ~250ms | 4 attempts/sec |
| 13 | ~500ms | 2 attempts/sec |
| 14 | ~1000ms | 1 attempt/sec |

**Choice**: Cost=12 (balances security vs UX)

#### Password Policy
- Minimum length: 12 characters (enforced in UI)
- Must include: uppercase, lowercase, number, special char (enforced in UI)
- No common passwords (check against top 10K list)
- Password history: Last 3 passwords cannot be reused (future enhancement)

### 5.2 Token Tampering Protection

#### Signature Verification

```go
// Attacker modifies payload
originalToken = "eyJhbGc...eyJ1c2Vy...SflKxw..."
                 ^header  ^payload   ^signature

// Attacker changes role: "operator" → "admin"
tamperedToken = "eyJhbGc...eyJ1c2VyX2lkIjoiam9obiIsInJvbGUiOiJhZG1pbiJ9...SflKxw..."
                 ^header  ^MODIFIED PAYLOAD                           ^OLD SIGNATURE

// Validation
newSignature = HMACSHA256(header + tamperedPayload, secret)
if newSignature ≠ oldSignature:
    return error("invalid signature")  // ✅ Tampering detected
```

#### Timing Attack Mitigation
```go
// DON'T: String comparison (vulnerable to timing attacks)
if computedSignature == providedSignature {
    return valid
}

// DO: Constant-time comparison
if hmac.Equal(computedSignature, providedSignature) {
    return valid
}
```

### 5.3 Secret Key Rotation

#### Rotation Procedure (Every 90 Days)

**Step 1: Generate New Secret**
```bash
openssl rand -base64 32 > /etc/loxilb/jwt-secret.new
chmod 600 /etc/loxilb/jwt-secret.new
```

**Step 2: Update JWTManager to Accept Both Keys**
```go
// Temporarily accept both keys
type JWTManager struct {
    secretKey    []byte  // Current key
    oldSecretKey []byte  // Previous key (for 1-hour grace period)
}

func (jm *JWTManager) ValidateToken(tokenString string) (*JWTClaims, error) {
    // Try current key first
    claims, err := jm.validateWithKey(tokenString, jm.secretKey)
    if err == nil {
        return claims, nil
    }
    
    // Fallback to old key (during rotation)
    if jm.oldSecretKey != nil {
        claims, err = jm.validateWithKey(tokenString, jm.oldSecretKey)
        if err == nil {
            tk.LogIt(tk.LogWarning, "[JWT] Token validated with old key, consider re-login\n")
            return claims, nil
        }
    }
    
    return nil, err
}
```

**Step 3: Deploy New Key**
```bash
mv /etc/loxilb/jwt-secret /etc/loxilb/jwt-secret.old
mv /etc/loxilb/jwt-secret.new /etc/loxilb/jwt-secret
systemctl reload loxilb  # Reload without downtime
```

**Step 4: Wait 1 Hour** (all old tokens expire)

**Step 5: Remove Old Key**
```bash
rm /etc/loxilb/jwt-secret.old
systemctl reload loxilb
```

---

## 6. Database Schema

### 6.1 Users Table (SQLite/PostgreSQL)

```sql
CREATE TABLE users (
    id TEXT PRIMARY KEY,               -- User ID (email or username)
    tenant_id TEXT NOT NULL,           -- Tenant ID (from P0-1)
    role TEXT NOT NULL,                -- "admin", "operator", "read-only"
    password_hash TEXT NOT NULL,       -- bcrypt hash
    created_at DATETIME NOT NULL,      -- UTC timestamp
    updated_at DATETIME NOT NULL,      -- UTC timestamp
    disabled INTEGER DEFAULT 0,        -- 0 = active, 1 = disabled
    last_login DATETIME,               -- Last successful login (future)
    failed_login_count INTEGER DEFAULT 0,  -- For account lockout (future)
    
    CONSTRAINT chk_role CHECK (role IN ('admin', 'operator', 'read-only'))
);

CREATE INDEX idx_users_tenant ON users(tenant_id);
CREATE INDEX idx_users_role ON users(role);
CREATE INDEX idx_users_disabled ON users(disabled);
```

#### Field Descriptions

| Field | Type | Nullable | Description |
|-------|------|----------|-------------|
| `id` | TEXT | No | Unique user identifier (email recommended) |
| `tenant_id` | TEXT | No | Tenant ID (FK to tenants table from P0-1) |
| `role` | TEXT | No | RBAC role (admin/operator/read-only) |
| `password_hash` | TEXT | No | bcrypt hash (cost=12) |
| `created_at` | DATETIME | No | User creation timestamp (UTC) |
| `updated_at` | DATETIME | No | Last modification timestamp (UTC) |
| `disabled` | INTEGER | No | Account status (0=active, 1=disabled) |

#### Sample Data

```sql
INSERT INTO users (id, tenant_id, role, password_hash, created_at, updated_at)
VALUES 
    ('admin@loxilb.io', 'default', 'admin', 
     '$2a$12$KIXxLpQ3zVjPQvHt.K0Y0.ZQ3X9vJYNH7qZ8XZqK1F8', 
     '2025-11-16 10:00:00', '2025-11-16 10:00:00'),
    
    ('john@enterprise-a.com', 'enterprise-a', 'operator',
     '$2a$12$abcd1234...', 
     '2025-11-16 11:00:00', '2025-11-16 11:00:00'),
    
    ('viewer@enterprise-a.com', 'enterprise-a', 'read-only',
     '$2a$12$efgh5678...', 
     '2025-11-16 12:00:00', '2025-11-16 12:00:00');
```

### 6.2 Redis Schema (Token Blacklist)

#### Blacklist Key Pattern
```
blacklist:<jti>
```

#### Example
```redis
SET blacklist:f4e7c9a8-1234-5678-90ab-cdef12345678 "1" EX 3600

# Lookup
EXISTS blacklist:f4e7c9a8-1234-5678-90ab-cdef12345678
# Returns: 1 (revoked) or 0 (valid)
```

#### Memory Usage Estimate
- Key size: 50 bytes (`blacklist:<UUID>`)
- Value size: 1 byte (`"1"`)
- Metadata: ~50 bytes (Redis overhead)
- Total per entry: ~100 bytes

**Capacity**: 10K revoked tokens = 1MB memory

---

## 7. API Endpoints

### 7.1 Login API

#### POST /auth/login

**Request**:
```json
POST /auth/login HTTP/1.1
Content-Type: application/json

{
  "username": "john@example.com",
  "password": "SecurePassword123!"
}
```

**Response (Success)**:
```json
HTTP/1.1 200 OK
Content-Type: application/json

{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "refresh_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "expires_at": 1699127056,
  "user": {
    "user_id": "john@example.com",
    "tenant_id": "enterprise-a",
    "role": "operator"
  }
}
```

**Response (Failure)**:
```json
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{
  "error": {
    "code": 401,
    "message": "Invalid username or password"
  }
}
```

### 7.2 Token Refresh API

#### POST /auth/refresh

**Request**:
```json
POST /auth/refresh HTTP/1.1
Content-Type: application/json

{
  "refresh_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."
}
```

**Response (Success)**:
```json
HTTP/1.1 200 OK
Content-Type: application/json

{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "expires_at": 1699130656
}
```

### 7.3 Token Revocation API

#### POST /auth/revoke

**Request**:
```json
POST /auth/revoke HTTP/1.1
Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...
Content-Type: application/json

{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."
}
```

**Response (Success)**:
```json
HTTP/1.1 200 OK
Content-Type: application/json

{
  "success": true
}
```

---

## 8. Error Handling

### 8.1 Error Codes

| HTTP Code | Error Type | Description | Retry? |
|-----------|------------|-------------|--------|
| 400 | Bad Request | Invalid request format | No |
| 401 | Unauthorized | Invalid or expired token | No (re-login) |
| 403 | Forbidden | Insufficient permissions | No |
| 429 | Too Many Requests | Rate limit exceeded | Yes (after delay) |
| 500 | Internal Server Error | Server error | Yes (backoff) |

### 8.2 Error Response Format

```json
{
  "error": {
    "code": 401,
    "message": "Token has expired",
    "type": "authentication_error",
    "details": {
      "expired_at": "2025-11-16T14:30:56Z",
      "current_time": "2025-11-16T15:45:12Z"
    }
  }
}
```

### 8.3 Common Error Scenarios

#### Scenario 1: Expired Token
```
User Request → Expired JWT
  ↓
ValidateToken() → Check exp < now
  ↓
Return: 401 Unauthorized
{
  "error": {
    "message": "Token has expired. Please refresh or re-login.",
    "type": "token_expired"
  }
}
  ↓
Client Action: Call POST /auth/refresh with refresh_token
```

#### Scenario 2: Invalid Signature
```
User Request → Tampered JWT
  ↓
ValidateToken() → Verify signature
  ↓
HMACSHA256(header.payload, key) ≠ provided_signature
  ↓
Return: 401 Unauthorized
{
  "error": {
    "message": "Invalid token signature",
    "type": "authentication_error"
  }
}
  ↓
Client Action: Re-login (token cannot be fixed)
```

#### Scenario 3: Revoked Token
```
User Request → Revoked JWT
  ↓
ValidateToken() → Check blacklist
  ↓
EXISTS blacklist:<jti> → 1 (found)
  ↓
Return: 401 Unauthorized
{
  "error": {
    "message": "Token has been revoked",
    "type": "token_revoked"
  }
}
  ↓
Client Action: Re-login
```

---

**Status**: ✅ Architecture Design Complete  
**Next**: [03_INTEGRATION.md](./03_INTEGRATION.md) - API Integration Details

Fighting! 💪🔐
