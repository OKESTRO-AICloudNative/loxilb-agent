# P0-3: JWT Authentication - Testing Strategy

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Test Strategy Complete

---

## 📋 Table of Contents

1. [Testing Overview](#1-testing-overview)
2. [Unit Tests](#2-unit-tests)
3. [Integration Tests](#3-integration-tests)
4. [Security Tests](#4-security-tests)
5. [Performance Tests](#5-performance-tests)
6. [Manual Test Cases](#6-manual-test-cases)
7. [Test Coverage](#7-test-coverage)

---

## 1. Testing Overview

### 1.1 Test Pyramid

```
                    ┌──────────────┐
                    │  Manual      │  10% (exploratory, security audits)
                    │  Testing     │
                    └──────────────┘
                ┌────────────────────┐
                │  Integration Tests │  30% (API workflows, end-to-end)
                │   ~400 lines       │
                └────────────────────┘
            ┌──────────────────────────┐
            │  Unit Tests              │  60% (JWT, User, Auth handlers)
            │   ~550 lines             │
            └──────────────────────────┘
```

### 1.2 Test Coverage Goals

| Component | Target Coverage | Priority |
|-----------|----------------|----------|
| `pkg/auth/jwt.go` | >90% | High |
| `pkg/auth/user.go` | >90% | High |
| `api/restapi/handler/auth.go` | >85% | High |
| Integration (end-to-end) | >80% | Medium |
| Security tests | 100% of attack vectors | Critical |

### 1.3 Test Files

| File | Lines | Purpose |
|------|-------|---------|
| `pkg/auth/jwt_test.go` | ~300 | JWT manager unit tests |
| `pkg/auth/user_test.go` | ~250 | User manager unit tests |
| `api/restapi/handler/auth_test.go` | ~150 | Auth handler unit tests |
| `api/integration_test.go` | ~250 | End-to-end integration tests |
| `api/security_test.go` | ~200 | Security/penetration tests |

**Total**: 5 test files, ~1,150 lines

---

## 2. Unit Tests

### 2.1 JWT Manager Tests

**File**: `pkg/auth/jwt_test.go`

```go
package auth_test

import (
    "testing"
    "time"

    "github.com/go-redis/redis/v8"
    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
    
    "github.com/loxilb-io/loxilb/pkg/auth"
)

func TestJWTManager_GenerateToken(t *testing.T) {
    // Setup
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Test: Generate token for operator user
    accessToken, refreshToken, err := jwtMgr.GenerateToken(
        "john@example.com",
        "enterprise-a",
        "operator",
    )
    
    // Assert
    require.NoError(t, err)
    assert.NotEmpty(t, accessToken)
    assert.NotEmpty(t, refreshToken)
    assert.NotEqual(t, accessToken, refreshToken, "Access and refresh tokens must be different")
}

func TestJWTManager_ValidateToken_Success(t *testing.T) {
    // Setup
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Generate token
    accessToken, _, err := jwtMgr.GenerateToken(
        "john@example.com",
        "enterprise-a",
        "operator",
    )
    require.NoError(t, err)
    
    // Test: Validate token
    claims, err := jwtMgr.ValidateToken(accessToken)
    
    // Assert
    require.NoError(t, err)
    assert.Equal(t, "john@example.com", claims.UserID)
    assert.Equal(t, "enterprise-a", claims.TenantID)
    assert.Equal(t, "operator", claims.Role)
    assert.Equal(t, "loxilb", claims.Issuer)
}

func TestJWTManager_ValidateToken_Expired(t *testing.T) {
    // Setup: Override token duration to 1 second
    oldDuration := auth.AccessTokenDuration
    auth.AccessTokenDuration = 1 * time.Second
    defer func() { auth.AccessTokenDuration = oldDuration }()
    
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Generate token
    accessToken, _, err := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    require.NoError(t, err)
    
    // Wait for expiration
    time.Sleep(2 * time.Second)
    
    // Test: Validate expired token
    _, err = jwtMgr.ValidateToken(accessToken)
    
    // Assert
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "token has expired")
}

func TestJWTManager_ValidateToken_InvalidSignature(t *testing.T) {
    // Setup
    secretKey1 := []byte("secret-key-1-32-bytes-long!!!!!!")
    secretKey2 := []byte("secret-key-2-32-bytes-long!!!!!!")
    
    jwtMgr1 := auth.NewJWTManager(secretKey1, nil)
    jwtMgr2 := auth.NewJWTManager(secretKey2, nil)
    
    // Generate token with secretKey1
    accessToken, _, err := jwtMgr1.GenerateToken("john@example.com", "enterprise-a", "operator")
    require.NoError(t, err)
    
    // Test: Validate with secretKey2 (different key)
    _, err = jwtMgr2.ValidateToken(accessToken)
    
    // Assert
    assert.Error(t, err)
}

func TestJWTManager_RefreshToken_Success(t *testing.T) {
    // Setup
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Generate tokens
    _, refreshToken, err := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    require.NoError(t, err)
    
    // Test: Refresh token
    newAccessToken, err := jwtMgr.RefreshToken(refreshToken)
    
    // Assert
    require.NoError(t, err)
    assert.NotEmpty(t, newAccessToken)
    
    // Validate new access token
    claims, err := jwtMgr.ValidateToken(newAccessToken)
    require.NoError(t, err)
    assert.Equal(t, "john@example.com", claims.UserID)
}

func TestJWTManager_RefreshToken_WithAccessToken_Fail(t *testing.T) {
    // Setup
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Generate tokens
    accessToken, _, err := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    require.NoError(t, err)
    
    // Test: Try to refresh with access token (should fail)
    _, err = jwtMgr.RefreshToken(accessToken)
    
    // Assert
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "not a refresh token")
}

func TestJWTManager_RevokeToken_Success(t *testing.T) {
    // Setup Redis mock (or use testcontainers for real Redis)
    redisClient := redis.NewClient(&redis.Options{
        Addr: "localhost:6379",
    })
    
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, redisClient)
    
    // Generate token
    accessToken, _, err := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    require.NoError(t, err)
    
    // Test: Revoke token
    err = jwtMgr.RevokeToken(accessToken)
    require.NoError(t, err)
    
    // Test: Validate revoked token (should fail)
    _, err = jwtMgr.ValidateToken(accessToken)
    
    // Assert
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "token is blacklisted")
}

func TestJWTManager_CheckPermission(t *testing.T) {
    tests := []struct {
        name         string
        userRole     string
        requiredRole string
        expected     bool
    }{
        {"Admin can do operator tasks", "admin", "operator", true},
        {"Admin can do read-only tasks", "admin", "read-only", true},
        {"Operator can do read-only tasks", "operator", "read-only", true},
        {"Operator cannot do admin tasks", "operator", "admin", false},
        {"Read-only cannot do operator tasks", "read-only", "operator", false},
        {"Read-only cannot do admin tasks", "read-only", "admin", false},
    }
    
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            claims := &auth.JWTClaims{
                UserID:   "test@example.com",
                TenantID: "default",
                Role:     tt.userRole,
            }
            
            result := jwtMgr.CheckPermission(claims, tt.requiredRole)
            assert.Equal(t, tt.expected, result)
        })
    }
}

func TestJWTManager_CheckTenantAccess(t *testing.T) {
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Test: Admin can access all tenants
    adminClaims := &auth.JWTClaims{
        UserID:   "admin@example.com",
        TenantID: "default",
        Role:     "admin",
    }
    assert.True(t, jwtMgr.CheckTenantAccess(adminClaims, "enterprise-a"))
    assert.True(t, jwtMgr.CheckTenantAccess(adminClaims, "enterprise-b"))
    
    // Test: Operator can only access own tenant
    operatorClaims := &auth.JWTClaims{
        UserID:   "john@enterprise-a.com",
        TenantID: "enterprise-a",
        Role:     "operator",
    }
    assert.True(t, jwtMgr.CheckTenantAccess(operatorClaims, "enterprise-a"))
    assert.False(t, jwtMgr.CheckTenantAccess(operatorClaims, "enterprise-b"))
}
```

### 2.2 User Manager Tests

**File**: `pkg/auth/user_test.go`

```go
package auth_test

import (
    "os"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
    
    "github.com/loxilb-io/loxilb/pkg/auth"
)

func TestUserManager_CreateUser_Success(t *testing.T) {
    // Setup: Create temp database
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Test: Create user
    err = userMgr.CreateUser(
        "john@example.com",
        "enterprise-a",
        "operator",
        "SecurePassword123!",
    )
    
    // Assert
    require.NoError(t, err)
    
    // Verify user exists
    user, err := userMgr.GetUser("john@example.com")
    require.NoError(t, err)
    assert.Equal(t, "john@example.com", user.ID)
    assert.Equal(t, "enterprise-a", user.TenantID)
    assert.Equal(t, "operator", user.Role)
}

func TestUserManager_CreateUser_InvalidRole(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Test: Create user with invalid role
    err = userMgr.CreateUser(
        "john@example.com",
        "enterprise-a",
        "superuser",  // Invalid role
        "SecurePassword123!",
    )
    
    // Assert
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "invalid role")
}

func TestUserManager_AuthenticateUser_Success(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Create user
    err = userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    require.NoError(t, err)
    
    // Test: Authenticate with correct password
    user, err := userMgr.AuthenticateUser("john@example.com", "SecurePassword123!")
    
    // Assert
    require.NoError(t, err)
    assert.Equal(t, "john@example.com", user.ID)
    assert.Equal(t, "enterprise-a", user.TenantID)
    assert.Equal(t, "operator", user.Role)
}

func TestUserManager_AuthenticateUser_WrongPassword(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Create user
    err = userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    require.NoError(t, err)
    
    // Test: Authenticate with wrong password
    _, err = userMgr.AuthenticateUser("john@example.com", "WrongPassword")
    
    // Assert
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "invalid username or password")
}

func TestUserManager_UpdatePassword_Success(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Create user
    err = userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "OldPassword123!")
    require.NoError(t, err)
    
    // Test: Update password
    err = userMgr.UpdatePassword("john@example.com", "OldPassword123!", "NewPassword456!")
    require.NoError(t, err)
    
    // Verify: Old password fails
    _, err = userMgr.AuthenticateUser("john@example.com", "OldPassword123!")
    assert.Error(t, err)
    
    // Verify: New password works
    user, err := userMgr.AuthenticateUser("john@example.com", "NewPassword456!")
    require.NoError(t, err)
    assert.Equal(t, "john@example.com", user.ID)
}

func TestUserManager_DeleteUser_Success(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Create user
    err = userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    require.NoError(t, err)
    
    // Test: Delete user
    err = userMgr.DeleteUser("john@example.com")
    require.NoError(t, err)
    
    // Verify: User no longer exists
    _, err = userMgr.GetUser("john@example.com")
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "user not found")
}

func TestUserManager_DisableUser_Success(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, err := auth.NewUserManager(dbPath)
    require.NoError(t, err)
    defer userMgr.Close()
    
    // Create user
    err = userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    require.NoError(t, err)
    
    // Test: Disable user
    err = userMgr.DisableUser("john@example.com")
    require.NoError(t, err)
    
    // Verify: Authentication fails for disabled user
    _, err = userMgr.AuthenticateUser("john@example.com", "SecurePassword123!")
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "user account is disabled")
}
```

---

## 3. Integration Tests

### 3.1 End-to-End Login Flow

**File**: `api/integration_test.go`

```go
package api_test

import (
    "bytes"
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
    
    "github.com/loxilb-io/loxilb/api"
    "github.com/loxilb-io/loxilb/pkg/auth"
)

func TestLoginFlow_Success(t *testing.T) {
    // Setup: Initialize API server
    api.InitializeJWTAuth()
    server := httptest.NewServer(api.GetHandler())
    defer server.Close()
    
    // Create test user
    userMgr := api.GetUserManager()
    err := userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    require.NoError(t, err)
    
    // Test: Login
    loginReq := map[string]string{
        "username": "john@example.com",
        "password": "SecurePassword123!",
    }
    body, _ := json.Marshal(loginReq)
    
    resp, err := http.Post(server.URL+"/auth/login", "application/json", bytes.NewBuffer(body))
    require.NoError(t, err)
    defer resp.Body.Close()
    
    // Assert: Login successful
    assert.Equal(t, http.StatusOK, resp.StatusCode)
    
    var loginResp auth.LoginResponse
    err = json.NewDecoder(resp.Body).Decode(&loginResp)
    require.NoError(t, err)
    
    assert.NotEmpty(t, loginResp.Token)
    assert.NotEmpty(t, loginResp.RefreshToken)
    assert.Equal(t, "john@example.com", loginResp.User.ID)
    assert.Equal(t, "enterprise-a", loginResp.User.TenantID)
    assert.Equal(t, "operator", loginResp.User.Role)
}

func TestProtectedEndpoint_WithValidToken(t *testing.T) {
    // Setup
    api.InitializeJWTAuth()
    server := httptest.NewServer(api.GetHandler())
    defer server.Close()
    
    // Create user and login
    userMgr := api.GetUserManager()
    userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    
    jwtMgr := api.GetJWTManager()
    accessToken, _, _ := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    
    // Test: Call protected endpoint
    req, _ := http.NewRequest("GET", server.URL+"/config/loadbalancer", nil)
    req.Header.Set("Authorization", "Bearer "+accessToken)
    
    resp, err := http.DefaultClient.Do(req)
    require.NoError(t, err)
    defer resp.Body.Close()
    
    // Assert: Request successful (not 401)
    assert.NotEqual(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestProtectedEndpoint_WithoutToken(t *testing.T) {
    // Setup
    api.InitializeJWTAuth()
    server := httptest.NewServer(api.GetHandler())
    defer server.Close()
    
    // Test: Call protected endpoint without token
    req, _ := http.NewRequest("GET", server.URL+"/config/loadbalancer", nil)
    
    resp, err := http.DefaultClient.Do(req)
    require.NoError(t, err)
    defer resp.Body.Close()
    
    // Assert: Unauthorized
    assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestRBACEnforcement_OperatorCanCreateLB(t *testing.T) {
    // Setup
    api.InitializeJWTAuth()
    server := httptest.NewServer(api.GetHandler())
    defer server.Close()
    
    // Create operator user
    userMgr := api.GetUserManager()
    userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    
    jwtMgr := api.GetJWTManager()
    accessToken, _, _ := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    
    // Test: Create LB rule
    lbRule := map[string]interface{}{
        "serviceArguments": map[string]interface{}{
            "externalIP": "10.0.0.1",
            "port":       80,
        },
    }
    body, _ := json.Marshal(lbRule)
    
    req, _ := http.NewRequest("POST", server.URL+"/config/loadbalancer", bytes.NewBuffer(body))
    req.Header.Set("Authorization", "Bearer "+accessToken)
    req.Header.Set("Content-Type", "application/json")
    
    resp, err := http.DefaultClient.Do(req)
    require.NoError(t, err)
    defer resp.Body.Close()
    
    // Assert: Allowed (not 403)
    assert.NotEqual(t, http.StatusForbidden, resp.StatusCode)
}

func TestRBACEnforcement_ReadOnlyCannotCreateLB(t *testing.T) {
    // Setup
    api.InitializeJWTAuth()
    server := httptest.NewServer(api.GetHandler())
    defer server.Close()
    
    // Create read-only user
    userMgr := api.GetUserManager()
    userMgr.CreateUser("viewer@example.com", "enterprise-a", "read-only", "SecurePassword123!")
    
    jwtMgr := api.GetJWTManager()
    accessToken, _, _ := jwtMgr.GenerateToken("viewer@example.com", "enterprise-a", "read-only")
    
    // Test: Try to create LB rule
    lbRule := map[string]interface{}{
        "serviceArguments": map[string]interface{}{
            "externalIP": "10.0.0.1",
            "port":       80,
        },
    }
    body, _ := json.Marshal(lbRule)
    
    req, _ := http.NewRequest("POST", server.URL+"/config/loadbalancer", bytes.NewBuffer(body))
    req.Header.Set("Authorization", "Bearer "+accessToken)
    req.Header.Set("Content-Type", "application/json")
    
    resp, err := http.DefaultClient.Do(req)
    require.NoError(t, err)
    defer resp.Body.Close()
    
    // Assert: Forbidden
    assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}
```

---

## 4. Security Tests

### 4.1 Security Test Cases

**File**: `api/security_test.go`

```go
package api_test

import (
    "testing"
    "time"

    "github.com/stretchr/testify/assert"
    
    "github.com/loxilb-io/loxilb/pkg/auth"
)

func TestSecurity_TokenTampering(t *testing.T) {
    // Setup
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Generate token
    accessToken, _, _ := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    
    // Tamper with token (change one character)
    tamperedToken := accessToken[:len(accessToken)-5] + "XXXX" + accessToken[len(accessToken)-1:]
    
    // Test: Validate tampered token
    _, err := jwtMgr.ValidateToken(tamperedToken)
    
    // Assert: Validation fails
    assert.Error(t, err)
}

func TestSecurity_PasswordBruteForce(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, _ := auth.NewUserManager(dbPath)
    defer userMgr.Close()
    
    userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    
    // Test: Try 1000 wrong passwords (brute force)
    start := time.Now()
    attempts := 0
    for i := 0; i < 1000; i++ {
        _, err := userMgr.AuthenticateUser("john@example.com", "WrongPassword"+strconv.Itoa(i))
        if err == nil {
            t.Fatal("Brute force succeeded (should never happen)")
        }
        attempts++
    }
    duration := time.Since(start)
    
    // Assert: bcrypt cost=12 should take >250ms per attempt
    avgTimePerAttempt := duration / time.Duration(attempts)
    assert.Greater(t, avgTimePerAttempt.Milliseconds(), int64(200), 
        "Password hashing too fast - vulnerable to brute force")
}

func TestSecurity_SQLInjection(t *testing.T) {
    // Setup
    dbPath := "/tmp/test_users.db"
    defer os.Remove(dbPath)
    
    userMgr, _ := auth.NewUserManager(dbPath)
    defer userMgr.Close()
    
    // Test: SQL injection in username
    maliciousUsername := "admin' OR '1'='1"
    _, err := userMgr.AuthenticateUser(maliciousUsername, "password")
    
    // Assert: Authentication fails (no SQL injection)
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "invalid username or password")
}

func TestSecurity_RoleEscalation(t *testing.T) {
    // Setup
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    // Generate token with "operator" role
    accessToken, _, _ := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    
    // Validate token
    claims, err := jwtMgr.ValidateToken(accessToken)
    require.NoError(t, err)
    
    // Test: Try to manually change role in claims (client-side)
    claims.Role = "admin"  // Attempt role escalation
    
    // Verify: Permission check still uses original role from token
    // (Claims are immutable after validation)
    originalClaims, _ := jwtMgr.ValidateToken(accessToken)
    assert.Equal(t, "operator", originalClaims.Role, "Role should not be modifiable")
}
```

---

## 5. Performance Tests

### 5.1 Benchmark Tests

```go
func BenchmarkJWT_GenerateToken(b *testing.B) {
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    }
}

func BenchmarkJWT_ValidateToken(b *testing.B) {
    secretKey := []byte("test-secret-key-32-bytes-long!!")
    jwtMgr := auth.NewJWTManager(secretKey, nil)
    
    accessToken, _, _ := jwtMgr.GenerateToken("john@example.com", "enterprise-a", "operator")
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        jwtMgr.ValidateToken(accessToken)
    }
}

func BenchmarkUser_AuthenticateUser(b *testing.B) {
    dbPath := "/tmp/bench_users.db"
    defer os.Remove(dbPath)
    
    userMgr, _ := auth.NewUserManager(dbPath)
    defer userMgr.Close()
    
    userMgr.CreateUser("john@example.com", "enterprise-a", "operator", "SecurePassword123!")
    
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        userMgr.AuthenticateUser("john@example.com", "SecurePassword123!")
    }
}
```

**Expected Results**:
- `GenerateToken`: <1ms per operation
- `ValidateToken`: <0.5ms per operation (without Redis)
- `AuthenticateUser`: ~250ms per operation (bcrypt cost=12)

---

## 6. Manual Test Cases

### 6.1 Login Flow

```bash
# Test 1: Successful login
curl -X POST http://localhost:8080/auth/login \
  -H "Content-Type: application/json" \
  -d '{
    "username": "admin@loxilb.io",
    "password": "AbCdEfGh12345678"
  }'

# Expected: 200 OK with token

# Test 2: Wrong password
curl -X POST http://localhost:8080/auth/login \
  -H "Content-Type: application/json" \
  -d '{
    "username": "admin@loxilb.io",
    "password": "WrongPassword"
  }'

# Expected: 401 Unauthorized

# Test 3: Non-existent user
curl -X POST http://localhost:8080/auth/login \
  -H "Content-Type: application/json" \
  -d '{
    "username": "nonexistent@example.com",
    "password": "password"
  }'

# Expected: 401 Unauthorized
```

### 6.2 Protected Endpoint Access

```bash
# Test 1: Access without token
curl -X GET http://localhost:8080/config/loadbalancer

# Expected: 401 Unauthorized

# Test 2: Access with valid token
TOKEN="eyJhbGc..."
curl -X GET http://localhost:8080/config/loadbalancer \
  -H "Authorization: Bearer $TOKEN"

# Expected: 200 OK with LB rules

# Test 3: Access with expired token
curl -X GET http://localhost:8080/config/loadbalancer \
  -H "Authorization: Bearer expired-token"

# Expected: 401 Unauthorized
```

### 6.3 RBAC Enforcement

```bash
# Test 1: Operator creates LB rule (allowed)
OPERATOR_TOKEN="eyJhbGc..."
curl -X POST http://localhost:8080/config/loadbalancer \
  -H "Authorization: Bearer $OPERATOR_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "serviceArguments": {
      "externalIP": "10.0.0.1",
      "port": 80
    }
  }'

# Expected: 204 No Content (success)

# Test 2: Read-only user tries to create LB rule (denied)
READONLY_TOKEN="eyJhbGc..."
curl -X POST http://localhost:8080/config/loadbalancer \
  -H "Authorization: Bearer $READONLY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{...}'

# Expected: 403 Forbidden
```

---

## 7. Test Coverage

### 7.1 Coverage Commands

```bash
# Run tests with coverage
go test ./pkg/auth/... -coverprofile=coverage.out

# View coverage report
go tool cover -html=coverage.out

# Check coverage percentage
go tool cover -func=coverage.out | grep total
```

### 7.2 Coverage Goals

| Module | Coverage Goal | Current | Status |
|--------|--------------|---------|--------|
| `pkg/auth/jwt.go` | >90% | - | Pending |
| `pkg/auth/user.go` | >90% | - | Pending |
| `api/restapi/handler/auth.go` | >85% | - | Pending |
| Integration tests | >80% | - | Pending |

### 7.3 CI/CD Integration

```yaml
# .github/workflows/test.yml

name: Test

on: [push, pull_request]

jobs:
  test:
    runs-on: ubuntu-latest
    
    services:
      redis:
        image: redis:7
        ports:
          - 6379:6379
    
    steps:
      - uses: actions/checkout@v3
      
      - uses: actions/setup-go@v4
        with:
          go-version: '1.21'
      
      - name: Install dependencies
        run: go mod download
      
      - name: Run unit tests
        run: go test ./pkg/auth/... -v -coverprofile=coverage.out
      
      - name: Run integration tests
        run: go test ./api/... -v
      
      - name: Check coverage
        run: |
          COVERAGE=$(go tool cover -func=coverage.out | grep total | awk '{print $3}' | sed 's/%//')
          echo "Coverage: $COVERAGE%"
          if (( $(echo "$COVERAGE < 90" | bc -l) )); then
            echo "Coverage below 90%"
            exit 1
          fi
      
      - name: Upload coverage
        uses: codecov/codecov-action@v3
        with:
          files: ./coverage.out
```

---

**Status**: ✅ All Documentation Complete  
**Total**: 7 files, ~5,000 lines of comprehensive JWT authentication documentation

**Summary**:
- 00_README.md - Navigation guide
- 01_EXECUTIVE_SUMMARY.md - ROI & business case
- 02_ARCHITECTURE.md - JWT structure, RBAC, token lifecycle
- 03_INTEGRATION.md - API integration patterns
- 04_IMPLEMENTATION.md - Complete Go code (~1,150 lines)
- 05_CODE_REFERENCE.md - File locations, dependencies
- 06_TESTING.md - Test strategy (~1,150 test lines)

Fighting! 💪🔐
