# P0-3: JWT-Based API Authentication (Detailed Implementation)

**Priority:** 🔴 CRITICAL  
**Sprint:** Sprint 2 (Weeks 3-4)  
**Effort:** 1 week  
**Dependencies:** P0-1 (Multi-Tenant Isolation)  
**Status:** READY FOR IMPLEMENTATION

---

## ✅ Architecture Note: Control Plane (Go) Implementation

**This feature is CORRECTLY implemented in Go** because:
1. **Control plane operation** - Authenticates API requests, not data path traffic
2. **Not in critical path** - JWT validation happens once per API call, not per proxied request
3. **Management operation** - User login, token refresh, revocation are configuration tasks

**Data plane (C)** - No changes needed (HTTP proxy doesn't handle authentication)  
**Control plane (Go)** - JWT validation, user management, login API (this document)

**See**: [COMPREHENSIVE_SECURITY_ENHANCEMENT_PLAN.md](./COMPREHENSIVE_SECURITY_ENHANCEMENT_PLAN.md) for architecture clarification.

---

## 📋 Overview

### Objective

Replace insecure bearer token authentication with **JWT-based authentication** for all loxilb control plane APIs. Enable role-based access control and tenant isolation.

### Current Security Gap

```go
// CURRENT (INSECURE):
func BearerAuthAuth(tokenString string) (interface{}, error) {
    // ❌ Plain text file: /etc/loxilb/token
    // ❌ No expiration
    // ❌ No tenant context
    // ❌ No role-based access
    data, err := os.ReadFile("/etc/loxilb/token")
    return tokenString == strings.TrimSpace(string(data))
}
```

### New Implementation (Secure)

```go
// NEW (SECURE):
func BearerAuthAuth(tokenString string) (interface{}, error) {
    // ✅ JWT with cryptographic signature (HMAC-SHA256)
    // ✅ 1-hour expiration
    // ✅ Embedded tenant_id, user_id, role
    // ✅ Role-based access control
    claims, err := jwtManager.ValidateToken(tokenString)
    if err != nil {
        return nil, errors.New("invalid or expired token")
    }
    return claims, nil  // Pass claims to API handlers
}
```

### Business Value

- **Prevent Unauthorized Access** - Only authenticated users can access APIs
- **Tenant Isolation** - Users can only access their own tenant's resources
- **Audit Trail** - Know who performed each action (user_id in JWT)
- **Compliance** - Required for SOC 2, ISO 27001

---

## 🏗️ Architecture

### Component Diagram

```
┌─────────────────────────────────────────────────────────────┐
│              JWT Authentication Architecture                 │
└─────────────────────────────────────────────────────────────┘

Layer 1: JWT Manager (Token Lifecycle)
┌──────────────────────────────────────────────────────────────┐
│  JWTManager (pkg/auth/jwt.go)                                │
│  ├─ GenerateToken(userID, tenantID, role) → JWT             │
│  ├─ ValidateToken(JWT) → Claims                             │
│  ├─ RefreshToken(oldJWT) → newJWT                           │
│  ├─ RevokeToken(JWT) → void (blacklist)                     │
│  └─ CheckPermission(claims, requiredRole) → bool            │
│                                                               │
│  Storage:                                                     │
│  ├─ Secret Key: /etc/loxilb/jwt-secret (256-bit)            │
│  └─ Blacklist: Redis (revoked tokens)                        │
└──────────────────────────────────────────────────────────────┘

Layer 2: User Management
┌──────────────────────────────────────────────────────────────┐
│  UserManager (pkg/auth/user.go)                              │
│  ├─ CreateUser(userID, tenantID, role, password)            │
│  ├─ AuthenticateUser(username, password) → user             │
│  ├─ UpdatePassword(userID, oldPwd, newPwd)                  │
│  └─ DeleteUser(userID)                                       │
│                                                               │
│  Storage:                                                     │
│  ├─ User DB: SQLite (local) or PostgreSQL (HA)              │
│  └─ Password: bcrypt hash (cost=12)                          │
└──────────────────────────────────────────────────────────────┘

Layer 3: API Integration
┌──────────────────────────────────────────────────────────────┐
│  API Handlers (api/restapi/handler/*.go)                     │
│  ├─ Extract JWT from Authorization header                    │
│  ├─ Validate JWT (JWTManager.ValidateToken)                 │
│  ├─ Extract claims (tenantID, role)                          │
│  ├─ Check permissions (role-based access)                    │
│  └─ Enforce tenant isolation (P0-1 integration)              │
└──────────────────────────────────────────────────────────────┘

Layer 4: Login API (New)
┌──────────────────────────────────────────────────────────────┐
│  POST /auth/login                                             │
│  ├─ Input: {username, password}                              │
│  ├─ Output: {token, refresh_token, expires_at}              │
│  └─ Rate limited (10 attempts/min per IP)                    │
│                                                               │
│  POST /auth/refresh                                           │
│  ├─ Input: {refresh_token}                                   │
│  └─ Output: {token, expires_at}                              │
│                                                               │
│  POST /auth/revoke                                            │
│  ├─ Input: {token}                                           │
│  └─ Output: {success: true}                                  │
└──────────────────────────────────────────────────────────────┘
```

### JWT Structure

```json
{
  "header": {
    "alg": "HS256",
    "typ": "JWT"
  },
  "payload": {
    "user_id": "user-123",
    "tenant_id": "enterprise-a",
    "role": "operator",
    "iat": 1699123456,
    "exp": 1699127056,
    "jti": "unique-token-id"
  },
  "signature": "HMACSHA256(base64UrlEncode(header) + '.' + base64UrlEncode(payload), secret)"
}
```

### Role Hierarchy

```
┌─────────────────────────────────────────────────────────────┐
│                     Role-Based Access Control                │
└─────────────────────────────────────────────────────────────┘

Role: admin (Level 3)
  ✅ Create/delete tenants
  ✅ Create/delete users (any tenant)
  ✅ View all resources (cross-tenant)
  ✅ All operator + read-only permissions
  
Role: operator (Level 2)
  ✅ Create/delete LB rules (own tenant only)
  ✅ Create/delete firewall rules (own tenant only)
  ✅ Update rate limits (own tenant only)
  ✅ All read-only permissions
  
Role: read-only (Level 1)
  ✅ List LB rules (own tenant only)
  ✅ Get quota usage (own tenant only)
  ✅ View metrics (own tenant only)
  ❌ Cannot create/update/delete resources
```

---

## 💻 Implementation Details

### 1. JWT Manager (`pkg/auth/jwt.go`)

```go
// pkg/auth/jwt.go (NEW FILE - 500 lines)

package auth

import (
    "crypto/rand"
    "encoding/base64"
    "errors"
    "fmt"
    "time"
    
    "github.com/golang-jwt/jwt/v5"
    "github.com/go-redis/redis/v8"
    tk "github.com/loxilb-io/loxilbdoc/pkg/tk"
)

// JWTManager handles JWT token lifecycle
type JWTManager struct {
    secretKey       []byte
    tokenTTL        time.Duration
    refreshTokenTTL time.Duration
    redis           *redis.Client  // For token blacklist
}

// JWTClaims represents JWT payload
type JWTClaims struct {
    UserID   string `json:"user_id"`
    TenantID string `json:"tenant_id"`
    Role     string `json:"role"`
    jwt.RegisteredClaims
}

// NewJWTManager creates a new JWT manager
func NewJWTManager(secretKey string, redisAddr string) (*JWTManager, error) {
    // Validate secret key length (minimum 32 bytes for HS256)
    if len(secretKey) < 32 {
        return nil, errors.New("secret key must be at least 32 bytes")
    }
    
    // Connect to Redis for blacklist
    rdb := redis.NewClient(&redis.Options{
        Addr: redisAddr,
        DB:   1,  // Use DB 1 for auth (DB 0 for rate limiting)
    })
    
    // Test connection
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    
    if err := rdb.Ping(ctx).Err(); err != nil {
        return nil, fmt.Errorf("failed to connect to Redis: %w", err)
    }
    
    return &JWTManager{
        secretKey:       []byte(secretKey),
        tokenTTL:        1 * time.Hour,        // Access token: 1 hour
        refreshTokenTTL: 7 * 24 * time.Hour,   // Refresh token: 7 days
        redis:           rdb,
    }, nil
}

// GenerateToken creates a new JWT access token
func (jm *JWTManager) GenerateToken(userID, tenantID, role string) (string, error) {
    now := time.Now()
    
    // Generate unique token ID (for revocation)
    tokenID, err := jm.generateTokenID()
    if err != nil {
        return "", err
    }
    
    claims := &JWTClaims{
        UserID:   userID,
        TenantID: tenantID,
        Role:     role,
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(now.Add(jm.tokenTTL)),
            IssuedAt:  jwt.NewNumericDate(now),
            NotBefore: jwt.NewNumericDate(now),
            Issuer:    "loxilb",
            Subject:   userID,
            ID:        tokenID,
        },
    }
    
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
    
    signedToken, err := token.SignedString(jm.secretKey)
    if err != nil {
        return "", fmt.Errorf("failed to sign token: %w", err)
    }
    
    tk.LogIt(tk.LogInfo, "[JWT] Generated token for user %s (tenant %s, role %s)\n", 
        userID, tenantID, role)
    
    return signedToken, nil
}

// GenerateRefreshToken creates a long-lived refresh token
func (jm *JWTManager) GenerateRefreshToken(userID, tenantID, role string) (string, error) {
    now := time.Now()
    
    tokenID, err := jm.generateTokenID()
    if err != nil {
        return "", err
    }
    
    claims := &JWTClaims{
        UserID:   userID,
        TenantID: tenantID,
        Role:     role,
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(now.Add(jm.refreshTokenTTL)),
            IssuedAt:  jwt.NewNumericDate(now),
            Issuer:    "loxilb-refresh",
            Subject:   userID,
            ID:        tokenID,
        },
    }
    
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
    return token.SignedString(jm.secretKey)
}

// ValidateToken verifies JWT and extracts claims
func (jm *JWTManager) ValidateToken(tokenString string) (*JWTClaims, error) {
    // Parse token
    token, err := jwt.ParseWithClaims(tokenString, &JWTClaims{}, 
        func(token *jwt.Token) (interface{}, error) {
            // Validate signing method
            if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
                return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
            }
            return jm.secretKey, nil
        })
    
    if err != nil {
        return nil, fmt.Errorf("failed to parse token: %w", err)
    }
    
    if !token.Valid {
        return nil, errors.New("invalid token")
    }
    
    claims, ok := token.Claims.(*JWTClaims)
    if !ok {
        return nil, errors.New("invalid claims type")
    }
    
    // Check if token is blacklisted (revoked)
    ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
    defer cancel()
    
    isBlacklisted, err := jm.isTokenBlacklisted(ctx, claims.ID)
    if err != nil {
        tk.LogIt(tk.LogWarning, "[JWT] Failed to check blacklist: %v\n", err)
    }
    
    if isBlacklisted {
        return nil, errors.New("token has been revoked")
    }
    
    return claims, nil
}

// RefreshToken generates new access token from refresh token
func (jm *JWTManager) RefreshToken(refreshTokenString string) (string, error) {
    // Validate refresh token
    claims, err := jm.ValidateToken(refreshTokenString)
    if err != nil {
        return "", err
    }
    
    // Verify it's a refresh token
    if claims.Issuer != "loxilb-refresh" {
        return "", errors.New("not a refresh token")
    }
    
    // Generate new access token
    return jm.GenerateToken(claims.UserID, claims.TenantID, claims.Role)
}

// RevokeToken adds token to blacklist
func (jm *JWTManager) RevokeToken(tokenString string) error {
    claims, err := jm.ValidateToken(tokenString)
    if err != nil {
        return err
    }
    
    ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
    defer cancel()
    
    // Add to blacklist with TTL = token expiration
    key := fmt.Sprintf("blacklist:%s", claims.ID)
    ttl := time.Until(claims.ExpiresAt.Time)
    
    if err := jm.redis.Set(ctx, key, "1", ttl).Err(); err != nil {
        return fmt.Errorf("failed to blacklist token: %w", err)
    }
    
    tk.LogIt(tk.LogInfo, "[JWT] Revoked token %s (user %s)\n", claims.ID, claims.UserID)
    
    return nil
}

// CheckPermission validates user has required role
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

// CheckTenantAccess validates user can access resource in tenant
func (jm *JWTManager) CheckTenantAccess(claims *JWTClaims, resourceTenantID string) bool {
    // Admin can access all tenants
    if claims.Role == "admin" {
        return true
    }
    
    // Others can only access their own tenant
    return claims.TenantID == resourceTenantID
}

// isTokenBlacklisted checks if token is revoked
func (jm *JWTManager) isTokenBlacklisted(ctx context.Context, tokenID string) (bool, error) {
    key := fmt.Sprintf("blacklist:%s", tokenID)
    
    exists, err := jm.redis.Exists(ctx, key).Result()
    if err != nil {
        return false, err
    }
    
    return exists > 0, nil
}

// generateTokenID creates unique token identifier
func (jm *JWTManager) generateTokenID() (string, error) {
    b := make([]byte, 16)
    if _, err := rand.Read(b); err != nil {
        return "", err
    }
    return base64.URLEncoding.EncodeToString(b), nil
}

// LoadSecretKey loads JWT secret from file
func LoadSecretKey(path string) (string, error) {
    data, err := os.ReadFile(path)
    if err != nil {
        return "", fmt.Errorf("failed to read secret key: %w", err)
    }
    
    key := strings.TrimSpace(string(data))
    
    if len(key) < 32 {
        return "", errors.New("secret key too short (minimum 32 bytes)")
    }
    
    return key, nil
}

// GenerateSecretKey creates new random secret key
func GenerateSecretKey() (string, error) {
    b := make([]byte, 32)
    if _, err := rand.Read(b); err != nil {
        return "", err
    }
    return base64.StdEncoding.EncodeToString(b), nil
}
```

### 2. User Manager (`pkg/auth/user.go`)

```go
// pkg/auth/user.go (NEW FILE - 400 lines)

package auth

import (
    "database/sql"
    "errors"
    "fmt"
    "time"
    
    _ "github.com/mattn/go-sqlite3"
    "golang.org/x/crypto/bcrypt"
    tk "github.com/loxilb-io/loxilbdoc/pkg/tk"
)

// UserManager manages user accounts
type UserManager struct {
    db *sql.DB
}

// User represents a user account
type User struct {
    ID           string
    TenantID     string
    Role         string
    PasswordHash string
    CreatedAt    time.Time
    UpdatedAt    time.Time
    Disabled     bool
}

// NewUserManager creates a new user manager
func NewUserManager(dbPath string) (*UserManager, error) {
    db, err := sql.Open("sqlite3", dbPath)
    if err != nil {
        return nil, fmt.Errorf("failed to open database: %w", err)
    }
    
    // Test connection
    if err := db.Ping(); err != nil {
        return nil, fmt.Errorf("failed to connect to database: %w", err)
    }
    
    // Create users table
    if err := createUsersTable(db); err != nil {
        return nil, err
    }
    
    return &UserManager{db: db}, nil
}

func createUsersTable(db *sql.DB) error {
    schema := `
    CREATE TABLE IF NOT EXISTS users (
        id TEXT PRIMARY KEY,
        tenant_id TEXT NOT NULL,
        role TEXT NOT NULL,
        password_hash TEXT NOT NULL,
        created_at DATETIME NOT NULL,
        updated_at DATETIME NOT NULL,
        disabled INTEGER DEFAULT 0,
        UNIQUE(id)
    );
    
    CREATE INDEX IF NOT EXISTS idx_users_tenant ON users(tenant_id);
    CREATE INDEX IF NOT EXISTS idx_users_role ON users(role);
    `
    
    _, err := db.Exec(schema)
    return err
}

// CreateUser creates a new user account
func (um *UserManager) CreateUser(userID, tenantID, role, password string) error {
    // Validate role
    validRoles := map[string]bool{
        "admin":     true,
        "operator":  true,
        "read-only": true,
    }
    
    if !validRoles[role] {
        return fmt.Errorf("invalid role: %s", role)
    }
    
    // Hash password (bcrypt cost=12)
    passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
    if err != nil {
        return fmt.Errorf("failed to hash password: %w", err)
    }
    
    // Insert user
    now := time.Now()
    
    _, err = um.db.Exec(`
        INSERT INTO users (id, tenant_id, role, password_hash, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?)
    `, userID, tenantID, role, string(passwordHash), now, now)
    
    if err != nil {
        return fmt.Errorf("failed to create user: %w", err)
    }
    
    tk.LogIt(tk.LogInfo, "[UserMgr] Created user %s (tenant %s, role %s)\n", 
        userID, tenantID, role)
    
    return nil
}

// AuthenticateUser validates username and password
func (um *UserManager) AuthenticateUser(userID, password string) (*User, error) {
    var user User
    
    err := um.db.QueryRow(`
        SELECT id, tenant_id, role, password_hash, created_at, updated_at, disabled
        FROM users WHERE id = ?
    `, userID).Scan(
        &user.ID, &user.TenantID, &user.Role, &user.PasswordHash,
        &user.CreatedAt, &user.UpdatedAt, &user.Disabled,
    )
    
    if err == sql.ErrNoRows {
        return nil, errors.New("invalid username or password")
    } else if err != nil {
        return nil, err
    }
    
    // Check if user is disabled
    if user.Disabled {
        return nil, errors.New("user account is disabled")
    }
    
    // Verify password
    if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
        return nil, errors.New("invalid username or password")
    }
    
    return &user, nil
}

// UpdatePassword changes user's password
func (um *UserManager) UpdatePassword(userID, oldPassword, newPassword string) error {
    // Authenticate with old password
    user, err := um.AuthenticateUser(userID, oldPassword)
    if err != nil {
        return err
    }
    
    // Hash new password
    passwordHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), 12)
    if err != nil {
        return err
    }
    
    // Update database
    _, err = um.db.Exec(`
        UPDATE users SET password_hash = ?, updated_at = ?
        WHERE id = ?
    `, string(passwordHash), time.Now(), user.ID)
    
    return err
}

// DeleteUser removes user account
func (um *UserManager) DeleteUser(userID string) error {
    result, err := um.db.Exec("DELETE FROM users WHERE id = ?", userID)
    if err != nil {
        return err
    }
    
    rows, _ := result.RowsAffected()
    if rows == 0 {
        return errors.New("user not found")
    }
    
    tk.LogIt(tk.LogInfo, "[UserMgr] Deleted user %s\n", userID)
    
    return nil
}

// GetUser retrieves user by ID
func (um *UserManager) GetUser(userID string) (*User, error) {
    var user User
    
    err := um.db.QueryRow(`
        SELECT id, tenant_id, role, created_at, updated_at, disabled
        FROM users WHERE id = ?
    `, userID).Scan(
        &user.ID, &user.TenantID, &user.Role,
        &user.CreatedAt, &user.UpdatedAt, &user.Disabled,
    )
    
    if err == sql.ErrNoRows {
        return nil, errors.New("user not found")
    }
    
    return &user, err
}

// ListUsers returns all users (admin only)
func (um *UserManager) ListUsers() ([]*User, error) {
    rows, err := um.db.Query(`
        SELECT id, tenant_id, role, created_at, updated_at, disabled
        FROM users ORDER BY created_at DESC
    `)
    if err != nil {
        return nil, err
    }
    defer rows.Close()
    
    var users []*User
    
    for rows.Next() {
        var user User
        if err := rows.Scan(
            &user.ID, &user.TenantID, &user.Role,
            &user.CreatedAt, &user.UpdatedAt, &user.Disabled,
        ); err != nil {
            return nil, err
        }
        users = append(users, &user)
    }
    
    return users, nil
}
```

### 3. Authentication API (`api/restapi/handler/auth.go`)

```go
// api/restapi/handler/auth.go (REPLACE EXISTING)

package handler

import (
    "github.com/go-openapi/runtime/middleware"
    "github.com/loxilb-io/loxilb/api/models"
    "github.com/loxilb-io/loxilb/api/restapi/operations"
    "github.com/loxilb-io/loxilb/pkg/auth"
)

var (
    globalJWTManager  *auth.JWTManager
    globalUserManager *auth.UserManager
)

// InitAuth initializes authentication system
func InitAuth(jwtSecret, redisAddr, dbPath string) error {
    var err error
    
    globalJWTManager, err = auth.NewJWTManager(jwtSecret, redisAddr)
    if err != nil {
        return err
    }
    
    globalUserManager, err = auth.NewUserManager(dbPath)
    if err != nil {
        return err
    }
    
    return nil
}

// BearerAuthAuth validates JWT token (replaces insecure bearer token)
func BearerAuthAuth(tokenString string) (interface{}, error) {
    claims, err := globalJWTManager.ValidateToken(tokenString)
    if err != nil {
        return nil, errors.New("invalid or expired token")
    }
    
    return claims, nil
}

// ConfigPostLogin authenticates user and returns JWT
func ConfigPostLogin(params operations.PostAuthLoginParams) middleware.Responder {
    // Authenticate user
    user, err := globalUserManager.AuthenticateUser(
        *params.Credentials.Username,
        *params.Credentials.Password,
    )
    
    if err != nil {
        return operations.NewPostAuthLoginUnauthorized().
            WithPayload(&models.Error{
                Code:    401,
                Message: "Invalid username or password",
            })
    }
    
    // Generate access token
    token, err := globalJWTManager.GenerateToken(user.ID, user.TenantID, user.Role)
    if err != nil {
        return operations.NewPostAuthLoginInternalServerError()
    }
    
    // Generate refresh token
    refreshToken, err := globalJWTManager.GenerateRefreshToken(user.ID, user.TenantID, user.Role)
    if err != nil {
        return operations.NewPostAuthLoginInternalServerError()
    }
    
    return operations.NewPostAuthLoginOK().WithPayload(&models.LoginResponse{
        Token:        token,
        RefreshToken: refreshToken,
        ExpiresAt:    time.Now().Add(1 * time.Hour).Unix(),
        User: &models.UserInfo{
            UserID:   user.ID,
            TenantID: user.TenantID,
            Role:     user.Role,
        },
    })
}

// ConfigPostRefresh refreshes access token
func ConfigPostRefresh(params operations.PostAuthRefreshParams) middleware.Responder {
    newToken, err := globalJWTManager.RefreshToken(*params.RefreshToken.Token)
    if err != nil {
        return operations.NewPostAuthRefreshUnauthorized()
    }
    
    return operations.NewPostAuthRefreshOK().WithPayload(&models.TokenResponse{
        Token:     newToken,
        ExpiresAt: time.Now().Add(1 * time.Hour).Unix(),
    })
}

// ConfigPostRevoke revokes token
func ConfigPostRevoke(params operations.PostAuthRevokeParams, 
    principal interface{}) middleware.Responder {
    
    if err := globalJWTManager.RevokeToken(*params.Token.Token); err != nil {
        return operations.NewPostAuthRevokeBadRequest()
    }
    
    return operations.NewPostAuthRevokeOK()
}
```

---

## 🧪 Testing Strategy

### Unit Tests

```go
// pkg/auth/jwt_test.go

func TestJWTManager_GenerateAndValidate(t *testing.T) {
    jwtMgr, _ := NewJWTManager(testSecretKey, "localhost:6379")
    
    // Generate token
    token, err := jwtMgr.GenerateToken("user-1", "tenant-a", "operator")
    assert.NoError(t, err)
    
    // Validate token
    claims, err := jwtMgr.ValidateToken(token)
    assert.NoError(t, err)
    assert.Equal(t, "user-1", claims.UserID)
    assert.Equal(t, "tenant-a", claims.TenantID)
    assert.Equal(t, "operator", claims.Role)
}

func TestJWTManager_ExpiredToken(t *testing.T) {
    jwtMgr, _ := NewJWTManager(testSecretKey, "localhost:6379")
    jwtMgr.tokenTTL = 1 * time.Second
    
    token, _ := jwtMgr.GenerateToken("user-1", "tenant-a", "operator")
    
    time.Sleep(2 * time.Second)
    
    _, err := jwtMgr.ValidateToken(token)
    assert.Error(t, err)
}
```

### Integration Tests

```bash
#!/bin/bash
# test_jwt_authentication.sh

# Test 1: Login with valid credentials
response=$(curl -s -X POST http://localhost:11111/auth/login \
  -d '{"username": "test-user", "password": "password123"}')

token=$(echo $response | jq -r '.token')
assert_not_empty "$token"

# Test 2: Access API with valid JWT
curl -X GET http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Authorization: Bearer $token"
# Expected: 200 OK

# Test 3: Access API with expired JWT
sleep 3700  # Wait 1 hour + 100 seconds
curl -X GET http://localhost:11111/netlox/v1/config/loadbalancer \
  -H "Authorization: Bearer $token"
# Expected: 401 Unauthorized
```

---

## 📊 Success Metrics

| Metric | Target | Measurement |
|--------|--------|-------------|
| **JWT Validation Latency** | <1ms P99 | Prometheus |
| **Login Success Rate** | >99% | API metrics |
| **Token Revocation Time** | <100ms | Redis latency |

---

**Status:** ✅ READY FOR IMPLEMENTATION  
**Next:** P0-4 (Control Plane Rate Limiting)

Fighting! 💪
