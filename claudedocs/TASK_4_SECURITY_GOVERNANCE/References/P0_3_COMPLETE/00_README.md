# Phase 0-3: JWT-Based API Authentication - Complete Implementation Guide

## 📚 Documentation Structure

### **Start Here** 
1. **00_README.md** (this file) - Navigation guide (5 min read)

### Executive Overview
2. **01_EXECUTIVE_SUMMARY.md** - Business value, ROI, security benefits (10 min read)

### Technical Architecture
3. **02_ARCHITECTURE.md** - JWT system design, token lifecycle, RBAC (25 min read)
4. **03_INTEGRATION.md** - API integration, middleware, P0-1 tenant isolation (20 min read)

### Implementation
5. **04_IMPLEMENTATION.md** - Go code implementation (pkg/auth/) (45 min read)
6. **05_CODE_REFERENCE.md** - File locations, dependencies, structure (10 min read)
7. **06_TESTING.md** - Unit tests, integration tests, security tests (25 min read)

---

## 🚀 Quick Start Paths

### Path 1: Executive Overview (20 min)
For managers and security architects:
```
00_README.md → 01_EXECUTIVE_SUMMARY.md → 02_ARCHITECTURE.md
```

### Path 2: Implementation (2.5 hours)
For developers implementing JWT authentication:
```
00_README.md → 02_ARCHITECTURE.md → 03_INTEGRATION.md → 
04_IMPLEMENTATION.md → 05_CODE_REFERENCE.md → 06_TESTING.md
```

### Path 3: Security Audit (1.5 hours)
For security teams reviewing the implementation:
```
01_EXECUTIVE_SUMMARY.md → 02_ARCHITECTURE.md → 06_TESTING.md
```

---

## 🎯 What is Phase 0-3?

**Phase 0-3: JWT-Based API Authentication** replaces loxilb's insecure plain-text bearer token authentication with industry-standard JWT (JSON Web Tokens) authentication, enabling:

### Current Security Gap

```bash
# CURRENT (INSECURE):
$ cat /etc/loxilb/token
my-secret-token-123

# Anyone with this file can access ALL APIs
$ curl -H "Authorization: Bearer my-secret-token-123" \
  http://loxilb:11111/netlox/v1/config/loadbalancer
# ❌ No expiration, no user context, no role restrictions
```

### New Secure Implementation

```bash
# NEW (SECURE):
$ curl -X POST http://loxilb:11111/auth/login \
  -d '{"username": "john", "password": "..."}'
# Returns: JWT token with 1-hour expiration

$ curl -H "Authorization: Bearer eyJhbGc..." \
  http://loxilb:11111/netlox/v1/config/loadbalancer
# ✅ Cryptographically signed
# ✅ 1-hour expiration
# ✅ Contains user_id, tenant_id, role
# ✅ Role-based access control enforced
```

---

## 🏗️ Architecture Overview

```
┌────────────────────────────────────────────────────────────┐
│ JWT Authentication System Architecture                     │
└────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────┐
│ Layer 1: Token Management (pkg/auth/jwt.go)                 │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ • GenerateToken(user, tenant, role) → JWT              │ │
│ │ • ValidateToken(JWT) → Claims (user, tenant, role)     │ │
│ │ • RefreshToken(old JWT) → new JWT                      │ │
│ │ • RevokeToken(JWT) → Blacklist in Redis               │ │
│ └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
                              ↕
┌─────────────────────────────────────────────────────────────┐
│ Layer 2: User Management (pkg/auth/user.go)                 │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ • CreateUser(userID, tenant, role, password)           │ │
│ │ • AuthenticateUser(username, password) → User          │ │
│ │ • UpdatePassword(userID, oldPwd, newPwd)              │ │
│ │ • DeleteUser(userID)                                   │ │
│ │ Storage: SQLite (local) or PostgreSQL (HA)            │ │
│ └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
                              ↕
┌─────────────────────────────────────────────────────────────┐
│ Layer 3: API Integration (api/restapi/handler/*.go)         │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ 1. Extract JWT from Authorization header               │ │
│ │ 2. Validate JWT → Extract claims                       │ │
│ │ 3. Check role permissions                              │ │
│ │ 4. Enforce tenant isolation (P0-1)                     │ │
│ │ 5. Execute API handler                                 │ │
│ └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
```

---

## 🔑 Key Features

### 1. Cryptographic Security
- **Algorithm**: HMAC-SHA256 (symmetric key)
- **Secret Key**: 256-bit, stored in `/etc/loxilb/jwt-secret`
- **Signature Verification**: Every token validated cryptographically

### 2. Token Lifecycle
- **Access Token**: 1-hour expiration (short-lived, for API calls)
- **Refresh Token**: 7-day expiration (long-lived, for getting new access tokens)
- **Revocation**: Blacklist in Redis (logout, security breach)

### 3. Role-Based Access Control (RBAC)
- **Admin** (Level 3): All permissions, cross-tenant access
- **Operator** (Level 2): Create/delete resources in own tenant
- **Read-Only** (Level 1): View resources in own tenant only

### 4. Tenant Isolation
- JWT contains `tenant_id`
- API handlers enforce: `user.tenant_id == resource.tenant_id`
- Admin role can override (cross-tenant access)

---

## 📊 Security Benefits

| Current (Plain Text) | New (JWT) | Improvement |
|---------------------|-----------|-------------|
| ❌ No expiration | ✅ 1-hour expiration | Prevents token reuse after compromise |
| ❌ Single token for all users | ✅ Per-user tokens | Audit trail, revocation |
| ❌ No role concept | ✅ RBAC (admin/operator/read-only) | Principle of least privilege |
| ❌ No tenant context | ✅ Tenant isolation | Multi-tenant security |
| ❌ Plain text storage | ✅ Cryptographic signature | Tamper-proof |

**Compliance Impact**:
- ✅ SOC 2 Type II: Access control requirement
- ✅ ISO 27001: Authentication and authorization controls
- ✅ GDPR: Data access logging (audit trail)

---

## 💻 Implementation Summary

### Files Created (6 new files)
```
pkg/auth/
├── jwt.go              # JWT manager (500 lines)
├── jwt_test.go         # JWT unit tests (300 lines)
├── user.go             # User manager (400 lines)
└── user_test.go        # User unit tests (250 lines)

api/restapi/handler/
├── auth.go             # Login/refresh/revoke APIs (200 lines)
└── auth_test.go        # API integration tests (150 lines)
```

### Files Modified (3 files)
```
api/api.go              # Initialize JWT system (20 lines added)
api/restapi/handler/loadbalancer.go  # Extract JWT claims (30 lines modified)
api/restapi/handler/firewall.go      # Extract JWT claims (30 lines modified)
```

### Dependencies Added
```go
// go.mod
require (
    github.com/golang-jwt/jwt/v5 v5.2.0
    github.com/go-redis/redis/v8 v8.11.5
    github.com/mattn/go-sqlite3 v1.14.18
    golang.org/x/crypto v0.17.0  // bcrypt
)
```

---

## 🧪 Testing Strategy

### Unit Tests (550 lines)
- JWT generation and validation
- Token expiration handling
- Token revocation (blacklist)
- User creation and authentication
- Password hashing (bcrypt)
- Role-based permission checks

### Integration Tests (400 lines)
- Login flow (username/password → JWT)
- API access with valid JWT
- API access with expired JWT
- Token refresh flow
- Token revocation flow
- Multi-tenant isolation

### Security Tests (200 lines)
- Brute force protection (rate limiting)
- SQL injection prevention
- JWT signature tampering detection
- Timing attack mitigation

**Test Coverage Target**: >90%

---

## 📈 Performance Metrics

| Operation | Target | Typical | Measurement |
|-----------|--------|---------|-------------|
| **JWT Generation** | <5ms | ~2ms | Benchmark tests |
| **JWT Validation** | <1ms P99 | ~0.3ms | Prometheus histogram |
| **User Login** | <50ms P99 | ~20ms | API monitoring |
| **Token Refresh** | <10ms P99 | ~3ms | API monitoring |
| **Token Revocation** | <100ms | ~10ms | Redis latency |

**Throughput**: 1000+ login requests/sec on 4-core system

---

## 🚀 Deployment Checklist

### Pre-Deployment
- [ ] Generate JWT secret key (256-bit): `openssl rand -base64 32`
- [ ] Store secret in `/etc/loxilb/jwt-secret` (chmod 600)
- [ ] Deploy Redis (for token blacklist)
- [ ] Create SQLite database for users: `/var/lib/loxilb/users.db`
- [ ] Create admin user: `loxilbctl user create admin ...`

### Implementation
- [ ] Implement `pkg/auth/jwt.go` (JWT manager)
- [ ] Implement `pkg/auth/user.go` (User manager)
- [ ] Implement `api/restapi/handler/auth.go` (Login API)
- [ ] Update all API handlers to extract JWT claims
- [ ] Integrate with P0-1 tenant isolation

### Testing
- [ ] Unit tests passing (>90% coverage)
- [ ] Integration tests passing
- [ ] Security tests passing (penetration testing)
- [ ] Load tests passing (1000+ RPS)

### Documentation
- [ ] API documentation updated (Swagger)
- [ ] Operator guide: "JWT Authentication Setup"
- [ ] Migration guide: "Migrating from Bearer Tokens"
- [ ] Security runbook: "JWT Security Incident Response"

---

## 🔗 Integration with Other Phases

### P0-1: Multi-Tenant Zone Isolation
- JWT contains `tenant_id`
- API handlers call `tenantMgr.ValidateTenantAccess(claims.TenantID, resourceID)`
- Admin role bypasses tenant checks

### P0-2: Token Counting & Rate Limiting
- JWT provides `tenant_id` for rate limit lookup
- Control plane API and data plane use same tenant ID

### P0-4: Control Plane Rate Limiting
- Login API rate-limited (5 req/sec per IP)
- Prevents brute force password attacks

### P1-2: Audit Logging
- JWT provides `user_id` for audit trail
- Log: "User john@enterprise-a created LB rule 20.20.20.1"

---

## 📚 Documentation Cross-References

| Topic | Document |
|-------|----------|
| **JWT Token Structure** | 02_ARCHITECTURE.md, Section 2 |
| **Role Hierarchy** | 02_ARCHITECTURE.md, Section 3 |
| **User Database Schema** | 04_IMPLEMENTATION.md, Section 2 |
| **Login API Flow** | 03_INTEGRATION.md, Section 1 |
| **Security Best Practices** | 06_TESTING.md, Section 4 |
| **Migration from Bearer Tokens** | 01_EXECUTIVE_SUMMARY.md, Section 6 |

---

## 🎓 Learning Resources

### JWT Fundamentals
- [JWT.io](https://jwt.io/) - Token decoder and documentation
- [RFC 7519](https://datatracker.ietf.org/doc/html/rfc7519) - JWT specification

### Go JWT Libraries
- [golang-jwt/jwt](https://github.com/golang-jwt/jwt) - JWT library we use
- [bcrypt](https://pkg.go.dev/golang.org/x/crypto/bcrypt) - Password hashing

### Security
- [OWASP JWT Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/JSON_Web_Token_for_Java_Cheat_Sheet.html)
- [Common JWT Security Vulnerabilities](https://auth0.com/blog/critical-vulnerabilities-in-json-web-token-libraries/)

---

## ❓ Frequently Asked Questions

**Q: Why JWT instead of OAuth 2.0?**
A: loxilb is self-contained infrastructure software. JWT provides sufficient security without external identity providers. For enterprise SSO, JWT can integrate with OAuth/OIDC in Phase 2.

**Q: Why SQLite for user storage?**
A: Simplicity for standalone deployments. For HA clusters, PostgreSQL is supported.

**Q: How do we handle JWT secret key rotation?**
A: Gradual rotation: Accept both old and new keys for 1 hour, then deprecate old key. Details in 02_ARCHITECTURE.md, Section 5.

**Q: What if Redis (blacklist) is unavailable?**
A: Tokens continue to work (fail-open). Revocation delayed until Redis recovers. Acceptable for 99.9% uptime scenarios.

**Q: Can we integrate with LDAP/Active Directory?**
A: Phase 1: No (out of scope). Phase 2: Yes, planned as P2-3 (External Identity Integration).

---

## 📞 Support

**Implementation Questions**: See [04_IMPLEMENTATION.md](./04_IMPLEMENTATION.md)  
**Security Questions**: See [06_TESTING.md](./06_TESTING.md), Section 4  
**Architecture Questions**: See [02_ARCHITECTURE.md](./02_ARCHITECTURE.md)

---

**Status**: ✅ READY FOR IMPLEMENTATION  
**Estimated Development Time**: 1 week (1 developer)  
**Dependencies**: P0-1 (Multi-Tenant Isolation) must be implemented first

Fighting! 💪🔐
