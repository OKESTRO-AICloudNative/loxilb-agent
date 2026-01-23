# P0-3: JWT Authentication - Code Reference

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Reference Complete

---

## 📋 Table of Contents

1. [Directory Structure](#1-directory-structure)
2. [File Locations](#2-file-locations)
3. [Dependencies](#3-dependencies)
4. [Configuration Files](#4-configuration-files)
5. [API Endpoints Reference](#5-api-endpoints-reference)
6. [Error Codes](#6-error-codes)
7. [Database Reference](#7-database-reference)
8. [Build System](#8-build-system)

---

## 1. Directory Structure

```
loxilb-enterprise/
├── api/
│   ├── api.go                         # Modified: Initialize JWT/User managers
│   ├── swagger.yml                    # Modified: Add auth endpoints
│   └── restapi/
│       ├── configure_loxilb.go        # Modified: Configure BearerAuth
│       ├── operations/
│       │   ├── post_auth_login.go     # Generated: Login endpoint
│       │   ├── post_auth_refresh.go   # Generated: Refresh endpoint
│       │   └── post_auth_revoke.go    # Generated: Revoke endpoint
│       └── handler/
│           ├── auth.go                # NEW: Auth handlers (200 lines)
│           ├── loadbalancer.go        # Modified: Add RBAC checks
│           ├── firewall.go            # Modified: Add RBAC checks
│           └── tenant.go              # Modified: Add admin-only checks
├── pkg/
│   └── auth/
│       ├── jwt.go                     # NEW: JWT manager (500 lines)
│       ├── user.go                    # NEW: User manager (400 lines)
│       └── types.go                   # NEW: Shared types (50 lines)
├── go.mod                             # Modified: Add dependencies
├── go.sum                             # Generated: Dependency checksums
└── Makefile                           # Modified: Add auth module

External Dependencies:
├── /etc/loxilb/
│   └── jwt-secret                     # JWT secret key (32 bytes)
├── /var/lib/loxilb/
│   └── users.db                       # SQLite user database
└── Redis (optional)
    └── localhost:6379                 # Token blacklist
```

---

## 2. File Locations

### 2.1 New Files

#### JWT Manager
- **Path**: `pkg/auth/jwt.go`
- **Lines**: ~500
- **Purpose**: JWT token lifecycle management
- **Key Functions**:
  - `GenerateToken(userID, tenantID, role)` → access token, refresh token
  - `ValidateToken(tokenString)` → claims, error
  - `RefreshToken(refreshToken)` → new access token
  - `RevokeToken(tokenString)` → error
  - `CheckPermission(claims, requiredRole)` → bool
  - `CheckTenantAccess(claims, resourceTenant)` → bool

#### User Manager
- **Path**: `pkg/auth/user.go`
- **Lines**: ~400
- **Purpose**: User account management
- **Key Functions**:
  - `CreateUser(userID, tenantID, role, password)` → error
  - `AuthenticateUser(username, password)` → User, error
  - `UpdatePassword(userID, oldPwd, newPwd)` → error
  - `DeleteUser(userID)` → error
  - `ListUsers()` → []User, error
  - `DisableUser(userID)` → error
  - `EnableUser(userID)` → error

#### Shared Types
- **Path**: `pkg/auth/types.go`
- **Lines**: ~50
- **Purpose**: Type definitions
- **Types**:
  - `JWTClaims` - JWT token claims
  - `User` - User account struct
  - `LoginRequest`, `LoginResponse`
  - `RefreshRequest`, `RefreshResponse`
  - `RevokeRequest`

#### Auth Handlers
- **Path**: `api/restapi/handler/auth.go`
- **Lines**: ~200
- **Purpose**: HTTP handlers for auth endpoints
- **Handlers**:
  - `ConfigPostLogin(params)` → LoginResponse
  - `ConfigPostRefresh(params)` → RefreshResponse
  - `ConfigPostRevoke(params, principal)` → SuccessResponse

### 2.2 Modified Files

#### API Initialization
- **Path**: `api/api.go`
- **Changes**: +50 lines
- **Modifications**:
  ```go
  // New functions
  func InitializeJWTAuth() error
  func loadJWTSecret() ([]byte, error)
  func createDefaultAdmin() error
  func GetJWTManager() *JWTManager
  func GetUserManager() *UserManager
  ```

#### API Configuration
- **Path**: `api/restapi/configure_loxilb.go`
- **Changes**: +80 lines
- **Modifications**:
  ```go
  // Configure BearerAuth security handler
  apiInstance.BearerAuthAuth = func(token string) (interface{}, error) {
      jwtMgr := api.GetJWTManager()
      claims, err := jwtMgr.ValidateToken(token)
      return claims, err
  }
  ```

#### LoadBalancer Handler
- **Path**: `api/restapi/handler/loadbalancer.go`
- **Changes**: +30 lines per handler
- **Modifications**:
  ```go
  // In each handler
  claims := principal.(*auth.JWTClaims)
  
  // Check permissions
  if !jwtMgr.CheckPermission(claims, "operator") {
      return operations.NewPostConfigLoadBalancerForbidden()
  }
  
  // Validate tenant access
  zone, err := tenantMgr.GetTenantZone(claims.TenantID)
  
  // Log with user_id
  tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s) created LB rule\n",
      claims.UserID, claims.TenantID)
  ```

#### Firewall Handler
- **Path**: `api/restapi/handler/firewall.go`
- **Changes**: +30 lines per handler
- **Modifications**: Same pattern as LoadBalancer handler

#### Tenant Handler
- **Path**: `api/restapi/handler/tenant.go`
- **Changes**: +30 lines per handler
- **Modifications**:
  ```go
  // Admin-only check
  if claims.Role != "admin" {
      return operations.NewPostConfigTenantForbidden()
  }
  ```

---

## 3. Dependencies

### 3.1 Go Modules

```go
// go.mod additions

module github.com/loxilb-io/loxilb

go 1.21

require (
    // JWT library
    github.com/golang-jwt/jwt/v5 v5.2.0
    
    // Redis client (for token blacklist)
    github.com/go-redis/redis/v8 v8.11.5
    
    // SQLite driver
    github.com/mattn/go-sqlite3 v1.14.18
    
    // Password hashing (bcrypt)
    golang.org/x/crypto v0.17.0
    
    // Existing dependencies...
)
```

### 3.2 External Dependencies

#### Redis (Optional)
- **Purpose**: Token blacklist (revocation)
- **Version**: ≥5.0
- **Port**: 6379 (default)
- **Installation**:
  ```bash
  apt-get install redis-server  # Debian/Ubuntu
  brew install redis            # macOS
  ```

#### SQLite
- **Purpose**: User database
- **Version**: ≥3.35
- **Installation**: Included with `mattn/go-sqlite3`

### 3.3 Dependency Installation

```bash
# Install all dependencies
go get github.com/golang-jwt/jwt/v5@v5.2.0
go get github.com/go-redis/redis/v8@v8.11.5
go get github.com/mattn/go-sqlite3@v1.14.18
go get golang.org/x/crypto@v0.17.0

# Update go.mod and go.sum
go mod tidy

# Verify dependencies
go mod verify
```

---

## 4. Configuration Files

### 4.1 JWT Secret Key

**File**: `/etc/loxilb/jwt-secret`

**Format**: Base64-encoded 256-bit key

**Generation**:
```bash
# Generate new secret
openssl rand -base64 32 > /etc/loxilb/jwt-secret

# Set permissions
chmod 600 /etc/loxilb/jwt-secret
chown loxilb:loxilb /etc/loxilb/jwt-secret
```

**Example**:
```
kX8dF2jL9pQ1mN5vR3wT6yU7iO4eA0sD8fG6hJ2lK9zM
```

**Security Requirements**:
- Length: Exactly 32 bytes (256 bits)
- Permissions: 600 (read/write owner only)
- Owner: loxilb user
- Rotation: Every 90 days (see 02_ARCHITECTURE.md Section 5.3)

### 4.2 Environment Variables

**File**: `/etc/systemd/system/loxilb.service` or `.env`

```bash
# JWT Configuration
JWT_SECRET_PATH=/etc/loxilb/jwt-secret
USER_DB_PATH=/var/lib/loxilb/users.db

# Redis Configuration (optional)
REDIS_ADDR=localhost:6379
REDIS_PASSWORD=
REDIS_DB=0

# Migration Configuration (temporary)
LOXILB_ENABLE_LEGACY_AUTH=false

# Logging
LOXILB_LOG_LEVEL=info  # debug, info, warning, error, critical
```

### 4.3 Database Location

**File**: `/var/lib/loxilb/users.db`

**Permissions**:
```bash
chmod 600 /var/lib/loxilb/users.db
chown loxilb:loxilb /var/lib/loxilb/users.db
```

**Backup**:
```bash
# Daily backup
cp /var/lib/loxilb/users.db /var/lib/loxilb/users.db.backup.$(date +%Y%m%d)

# Restore from backup
cp /var/lib/loxilb/users.db.backup.20251116 /var/lib/loxilb/users.db
```

---

## 5. API Endpoints Reference

### 5.1 Authentication Endpoints

#### POST /auth/login

**Request**:
```http
POST /auth/login HTTP/1.1
Host: localhost:8080
Content-Type: application/json

{
  "username": "john@enterprise-a.com",
  "password": "SecurePassword123!"
}
```

**Response (200 OK)**:
```json
{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "refresh_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "expires_at": 1699127056,
  "user": {
    "id": "john@enterprise-a.com",
    "tenant_id": "enterprise-a",
    "role": "operator"
  }
}
```

**Response (401 Unauthorized)**:
```json
{
  "error": {
    "code": 401,
    "message": "Invalid username or password"
  }
}
```

#### POST /auth/refresh

**Request**:
```http
POST /auth/refresh HTTP/1.1
Host: localhost:8080
Content-Type: application/json

{
  "refresh_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."
}
```

**Response (200 OK)**:
```json
{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "expires_at": 1699130656
}
```

#### POST /auth/revoke

**Request**:
```http
POST /auth/revoke HTTP/1.1
Host: localhost:8080
Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...
Content-Type: application/json

{
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."
}
```

**Response (200 OK)**:
```json
{
  "success": true
}
```

### 5.2 Protected Endpoints

All existing endpoints now require JWT authentication:

```http
GET /config/loadbalancer HTTP/1.1
Host: localhost:8080
Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...

POST /config/loadbalancer HTTP/1.1
Host: localhost:8080
Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...
Content-Type: application/json

{...}
```

---

## 6. Error Codes

### 6.1 HTTP Status Codes

| Code | Name | Description | Retry? |
|------|------|-------------|--------|
| 200 | OK | Request successful | N/A |
| 401 | Unauthorized | Invalid/expired token | No (re-login) |
| 403 | Forbidden | Insufficient permissions | No |
| 429 | Too Many Requests | Rate limit exceeded | Yes (after delay) |
| 500 | Internal Server Error | Server error | Yes (backoff) |

### 6.2 Error Response Format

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

### 6.3 Common Errors

#### Authentication Errors

| Error Message | Cause | Solution |
|---------------|-------|----------|
| "Invalid username or password" | Wrong credentials | Check credentials, reset password |
| "Token has expired" | Token >1 hour old | Refresh token or re-login |
| "Invalid token signature" | Token tampered | Re-login (token cannot be fixed) |
| "Token is blacklisted" | Token revoked | Re-login |
| "User account is disabled" | Account disabled by admin | Contact administrator |

#### Authorization Errors

| Error Message | Cause | Solution |
|---------------|-------|----------|
| "Insufficient permissions. Required: operator" | Role too low | Request permission upgrade |
| "VIP X.X.X.X not allowed for tenant Y" | VIP not in tenant's pool | Use allowed VIP or request VIP allocation |
| "Cannot access resources from other tenants" | Cross-tenant access attempt | Use admin account or access own tenant |

---

## 7. Database Reference

### 7.1 SQLite Schema

```sql
-- File: /var/lib/loxilb/users.db

CREATE TABLE users (
    id TEXT PRIMARY KEY,               -- Email or username
    tenant_id TEXT NOT NULL,           -- Tenant ID (from P0-1)
    role TEXT NOT NULL,                -- "admin", "operator", "read-only"
    password_hash TEXT NOT NULL,       -- bcrypt hash (cost=12)
    created_at DATETIME NOT NULL,      -- ISO 8601 UTC timestamp
    updated_at DATETIME NOT NULL,      -- ISO 8601 UTC timestamp
    disabled INTEGER DEFAULT 0,        -- 0=active, 1=disabled
    CONSTRAINT chk_role CHECK (role IN ('admin', 'operator', 'read-only'))
);

CREATE INDEX idx_users_tenant ON users(tenant_id);
CREATE INDEX idx_users_role ON users(role);
CREATE INDEX idx_users_disabled ON users(disabled);
```

### 7.2 Sample Queries

#### List All Users
```sql
SELECT id, tenant_id, role, created_at, disabled
FROM users
ORDER BY created_at DESC;
```

#### Find Users by Tenant
```sql
SELECT id, role, created_at
FROM users
WHERE tenant_id = 'enterprise-a';
```

#### Count Users by Role
```sql
SELECT role, COUNT(*) as count
FROM users
GROUP BY role;
```

#### Find Disabled Users
```sql
SELECT id, tenant_id, role, updated_at
FROM users
WHERE disabled = 1;
```

### 7.3 Redis Schema

#### Blacklist Key Format
```
blacklist:<jti>
```

#### Example
```redis
# Add to blacklist
SET blacklist:f4e7c9a8-1234-5678-90ab-cdef12345678 "1" EX 3600

# Check blacklist
EXISTS blacklist:f4e7c9a8-1234-5678-90ab-cdef12345678

# List all blacklisted tokens
KEYS blacklist:*

# Count blacklisted tokens
EVAL "return #redis.call('keys', 'blacklist:*')" 0
```

---

## 8. Build System

### 8.1 Makefile

**File**: `Makefile`

```makefile
# Existing targets...

# Build with auth modules
build: deps
	@echo "Building loxilb with JWT authentication..."
	go build -o loxilb .

# Install dependencies
deps:
	@echo "Installing dependencies..."
	go get github.com/golang-jwt/jwt/v5@v5.2.0
	go get github.com/go-redis/redis/v8@v8.11.5
	go get github.com/mattn/go-sqlite3@v1.14.18
	go get golang.org/x/crypto@v0.17.0
	go mod tidy

# Run tests
test:
	@echo "Running unit tests..."
	go test ./pkg/auth/... -v
	go test ./api/restapi/handler/auth_test.go -v

# Run with CGO (required for SQLite)
run:
	@echo "Starting loxilb..."
	CGO_ENABLED=1 go run .

# Clean build artifacts
clean:
	rm -f loxilb
	rm -f /var/lib/loxilb/users.db
	go clean
```

### 8.2 Build Commands

```bash
# Install dependencies
make deps

# Build loxilb
make build

# Run tests
make test

# Run loxilb (development)
make run

# Clean build artifacts
make clean

# Full rebuild
make clean deps build
```

### 8.3 CGO Requirements

**SQLite requires CGO**:
```bash
# Enable CGO
export CGO_ENABLED=1

# Build with CGO
go build -o loxilb .

# Or use Makefile
make build
```

**Docker Build** (with CGO):
```dockerfile
FROM golang:1.21-alpine AS builder

# Install build dependencies (for CGO + SQLite)
RUN apk add --no-cache gcc musl-dev sqlite-dev

WORKDIR /app
COPY . .

# Build with CGO enabled
RUN CGO_ENABLED=1 go build -o loxilb .

# Runtime image
FROM alpine:latest
RUN apk add --no-cache ca-certificates sqlite-libs

COPY --from=builder /app/loxilb /usr/local/bin/loxilb
CMD ["loxilb"]
```

### 8.4 Cross-Compilation

```bash
# Linux amd64
GOOS=linux GOARCH=amd64 CGO_ENABLED=1 go build -o loxilb-linux-amd64

# Linux arm64
GOOS=linux GOARCH=arm64 CGO_ENABLED=1 go build -o loxilb-linux-arm64

# macOS amd64
GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 go build -o loxilb-darwin-amd64

# macOS arm64 (M1/M2)
GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go build -o loxilb-darwin-arm64
```

**Note**: Cross-compilation with CGO requires platform-specific toolchains.

---

## 9. Quick Reference

### 9.1 File Summary

| File | Purpose | Lines | Status |
|------|---------|-------|--------|
| `pkg/auth/jwt.go` | JWT manager | ~500 | NEW |
| `pkg/auth/user.go` | User manager | ~400 | NEW |
| `pkg/auth/types.go` | Shared types | ~50 | NEW |
| `api/restapi/handler/auth.go` | Auth handlers | ~200 | NEW |
| `api/api.go` | Initialize auth | +50 | MODIFIED |
| `api/restapi/configure_loxilb.go` | Configure BearerAuth | +80 | MODIFIED |
| `api/restapi/handler/loadbalancer.go` | Add RBAC | +30/handler | MODIFIED |
| `api/restapi/handler/firewall.go` | Add RBAC | +30/handler | MODIFIED |
| `api/restapi/handler/tenant.go` | Admin-only checks | +30/handler | MODIFIED |

**Total**: 4 new files, 5 modified files, ~1,300 lines

### 9.2 Configuration Checklist

- [ ] Generate JWT secret: `openssl rand -base64 32 > /etc/loxilb/jwt-secret`
- [ ] Set permissions: `chmod 600 /etc/loxilb/jwt-secret`
- [ ] Create DB directory: `mkdir -p /var/lib/loxilb`
- [ ] Install Redis (optional): `apt-get install redis-server`
- [ ] Set environment variables in systemd service
- [ ] Build with CGO: `CGO_ENABLED=1 make build`
- [ ] Run tests: `make test`
- [ ] Deploy binary: `cp loxilb /usr/local/bin/`
- [ ] Restart service: `systemctl restart loxilb`
- [ ] Check logs: `journalctl -u loxilb -f`
- [ ] Retrieve default admin password from logs
- [ ] Test login: `curl -X POST .../auth/login -d {...}`

---

**Status**: ✅ Code Reference Complete  
**Next**: [06_TESTING.md](./06_TESTING.md) - Test Strategy & Implementation

Fighting! 💪🔐
