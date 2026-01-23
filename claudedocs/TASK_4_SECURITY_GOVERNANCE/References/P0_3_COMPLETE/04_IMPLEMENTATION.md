# P0-3: JWT Authentication - Implementation Guide

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Implementation Ready

---

## 📋 Table of Contents

1. [Implementation Overview](#1-implementation-overview)
2. [JWT Manager Implementation](#2-jwt-manager-implementation)
3. [User Manager Implementation](#3-user-manager-implementation)
4. [Auth Handler Implementation](#4-auth-handler-implementation)
5. [Database Schema](#5-database-schema)
6. [Configuration](#6-configuration)
7. [Build & Deployment](#7-build--deployment)

---

## 1. Implementation Overview

### 1.1 Files to Create

| File Path | Lines | Description |
|-----------|-------|-------------|
| `pkg/auth/jwt.go` | ~500 | JWT token management |
| `pkg/auth/user.go` | ~400 | User account management |
| `pkg/auth/types.go` | ~50 | Shared types and structs |
| `api/restapi/handler/auth.go` | ~200 | Login/refresh/revoke APIs |

**Total**: 4 new files, ~1,150 lines

### 1.2 Dependencies to Add

```bash
# Add to go.mod
go get github.com/golang-jwt/jwt/v5@v5.2.0
go get github.com/go-redis/redis/v8@v8.11.5
go get github.com/mattn/go-sqlite3@v1.14.18
go get golang.org/x/crypto@v0.17.0
```

---

## 2. JWT Manager Implementation

### 2.1 Full Implementation: `pkg/auth/jwt.go`

```go
// pkg/auth/jwt.go

package auth

import (
    "context"
    "errors"
    "fmt"
    "time"

    "github.com/golang-jwt/jwt/v5"
    "github.com/go-redis/redis/v8"
    "github.com/google/uuid"
    
    tk "github.com/loxilb-io/loxilbebpf/common"
)

const (
    AccessTokenDuration  = 1 * time.Hour
    RefreshTokenDuration = 7 * 24 * time.Hour
    Issuer               = "loxilb"
    RefreshIssuer        = "loxilb-refresh"
)

// JWTManager manages JWT token lifecycle
type JWTManager struct {
    secretKey   []byte
    redisClient *redis.Client
}

// NewJWTManager creates a new JWT manager
func NewJWTManager(secretKey []byte, redisClient *redis.Client) *JWTManager {
    return &JWTManager{
        secretKey:   secretKey,
        redisClient: redisClient,
    }
}

// GenerateToken generates a new access token and refresh token
func (jm *JWTManager) GenerateToken(userID, tenantID, role string) (string, string, error) {
    // Generate access token
    accessToken, err := jm.generateAccessToken(userID, tenantID, role)
    if err != nil {
        return "", "", err
    }
    
    // Generate refresh token
    refreshToken, err := jm.generateRefreshToken(userID, tenantID, role)
    if err != nil {
        return "", "", err
    }
    
    tk.LogIt(tk.LogDebug, "[JWT] Generated tokens for user %s (tenant %s, role %s)\n",
        userID, tenantID, role)
    
    return accessToken, refreshToken, nil
}

// generateAccessToken creates an access token (1 hour expiration)
func (jm *JWTManager) generateAccessToken(userID, tenantID, role string) (string, error) {
    now := time.Now()
    claims := JWTClaims{
        UserID:   userID,
        TenantID: tenantID,
        Role:     role,
        RegisteredClaims: jwt.RegisteredClaims{
            Issuer:    Issuer,
            Subject:   userID,
            ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenDuration)),
            IssuedAt:  jwt.NewNumericDate(now),
            NotBefore: jwt.NewNumericDate(now),
            ID:        uuid.New().String(), // Unique token ID for revocation
        },
    }
    
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
    tokenString, err := token.SignedString(jm.secretKey)
    if err != nil {
        tk.LogIt(tk.LogError, "[JWT] Failed to sign access token: %v\n", err)
        return "", err
    }
    
    return tokenString, nil
}

// generateRefreshToken creates a refresh token (7 days expiration)
func (jm *JWTManager) generateRefreshToken(userID, tenantID, role string) (string, error) {
    now := time.Now()
    claims := JWTClaims{
        UserID:   userID,
        TenantID: tenantID,
        Role:     role,
        RegisteredClaims: jwt.RegisteredClaims{
            Issuer:    RefreshIssuer, // Different issuer for refresh tokens
            Subject:   userID,
            ExpiresAt: jwt.NewNumericDate(now.Add(RefreshTokenDuration)),
            IssuedAt:  jwt.NewNumericDate(now),
            ID:        uuid.New().String(),
        },
    }
    
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
    tokenString, err := token.SignedString(jm.secretKey)
    if err != nil {
        tk.LogIt(tk.LogError, "[JWT] Failed to sign refresh token: %v\n", err)
        return "", err
    }
    
    return tokenString, nil
}

// ValidateToken validates a JWT token and returns claims
func (jm *JWTManager) ValidateToken(tokenString string) (*JWTClaims, error) {
    // Parse token
    token, err := jwt.ParseWithClaims(tokenString, &JWTClaims{}, func(token *jwt.Token) (interface{}, error) {
        // Verify signing method
        if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
            return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
        }
        return jm.secretKey, nil
    })
    
    if err != nil {
        tk.LogIt(tk.LogDebug, "[JWT] Token parsing failed: %v\n", err)
        return nil, err
    }
    
    // Extract claims
    claims, ok := token.Claims.(*JWTClaims)
    if !ok || !token.Valid {
        tk.LogIt(tk.LogDebug, "[JWT] Invalid token claims\n")
        return nil, errors.New("invalid token")
    }
    
    // Check expiration
    if claims.ExpiresAt.Before(time.Now()) {
        tk.LogIt(tk.LogDebug, "[JWT] Token expired: %v\n", claims.ExpiresAt.Time)
        return nil, errors.New("token has expired")
    }
    
    // Check blacklist (if Redis is available)
    if jm.redisClient != nil {
        isBlacklisted, err := jm.isTokenBlacklisted(claims.ID)
        if err != nil {
            tk.LogIt(tk.LogWarning, "[JWT] Redis check failed (fail-open): %v\n", err)
            // Fail-open: Allow request if Redis is unavailable
        } else if isBlacklisted {
            tk.LogIt(tk.LogDebug, "[JWT] Token is blacklisted: %s\n", claims.ID)
            return nil, errors.New("token is blacklisted")
        }
    }
    
    return claims, nil
}

// RefreshToken generates a new access token from a refresh token
func (jm *JWTManager) RefreshToken(refreshTokenString string) (string, error) {
    // Validate refresh token
    claims, err := jm.ValidateToken(refreshTokenString)
    if err != nil {
        return "", err
    }
    
    // Verify it's a refresh token
    if claims.Issuer != RefreshIssuer {
        tk.LogIt(tk.LogDebug, "[JWT] Not a refresh token (issuer: %s)\n", claims.Issuer)
        return "", errors.New("not a refresh token")
    }
    
    // Generate new access token (same claims)
    accessToken, err := jm.generateAccessToken(claims.UserID, claims.TenantID, claims.Role)
    if err != nil {
        return "", err
    }
    
    tk.LogIt(tk.LogDebug, "[JWT] Refreshed access token for user %s\n", claims.UserID)
    return accessToken, nil
}

// RevokeToken adds a token to the blacklist
func (jm *JWTManager) RevokeToken(tokenString string) error {
    // Parse token to get claims
    claims, err := jm.ValidateToken(tokenString)
    if err != nil {
        // If token is invalid, no need to blacklist
        tk.LogIt(tk.LogDebug, "[JWT] Token already invalid, skip blacklist: %v\n", err)
        return nil
    }
    
    // Calculate TTL (time until token expires)
    ttl := time.Until(claims.ExpiresAt.Time)
    if ttl <= 0 {
        // Token already expired, no need to blacklist
        tk.LogIt(tk.LogDebug, "[JWT] Token already expired, skip blacklist\n")
        return nil
    }
    
    // Add to Redis blacklist
    if jm.redisClient == nil {
        tk.LogIt(tk.LogWarning, "[JWT] Redis unavailable, cannot revoke token\n")
        return errors.New("revocation unavailable (Redis not configured)")
    }
    
    ctx := context.Background()
    key := fmt.Sprintf("blacklist:%s", claims.ID)
    err = jm.redisClient.Set(ctx, key, "1", ttl).Err()
    if err != nil {
        tk.LogIt(tk.LogError, "[JWT] Failed to add token to blacklist: %v\n", err)
        return err
    }
    
    tk.LogIt(tk.LogInfo, "[JWT] Token revoked: %s (TTL: %v)\n", claims.ID, ttl)
    return nil
}

// isTokenBlacklisted checks if a token is in the blacklist
func (jm *JWTManager) isTokenBlacklisted(jti string) (bool, error) {
    ctx := context.Background()
    key := fmt.Sprintf("blacklist:%s", jti)
    
    exists, err := jm.redisClient.Exists(ctx, key).Result()
    if err != nil {
        return false, err
    }
    
    return exists > 0, nil
}

// CheckPermission checks if user has required role level
func (jm *JWTManager) CheckPermission(claims *JWTClaims, requiredRole string) bool {
    roleHierarchy := map[string]int{
        "read-only": 1,
        "operator":  2,
        "admin":     3,
    }
    
    userLevel, userExists := roleHierarchy[claims.Role]
    requiredLevel, roleExists := roleHierarchy[requiredRole]
    
    if !userExists || !roleExists {
        tk.LogIt(tk.LogWarning, "[JWT] Unknown role: user=%s, required=%s\n",
            claims.Role, requiredRole)
        return false
    }
    
    return userLevel >= requiredLevel
}

// CheckTenantAccess checks if user can access a resource in a specific tenant
func (jm *JWTManager) CheckTenantAccess(claims *JWTClaims, resourceTenantID string) bool {
    // Admin can access all tenants
    if claims.Role == "admin" {
        return true
    }
    
    // Others can only access their own tenant
    return claims.TenantID == resourceTenantID
}
```

### 2.2 Types Definition: `pkg/auth/types.go`

```go
// pkg/auth/types.go

package auth

import (
    "github.com/golang-jwt/jwt/v5"
)

// JWTClaims represents the JWT token claims
type JWTClaims struct {
    UserID   string `json:"user_id"`
    TenantID string `json:"tenant_id"`
    Role     string `json:"role"`
    jwt.RegisteredClaims
}

// User represents a user account
type User struct {
    ID           string `json:"id"`
    TenantID     string `json:"tenant_id"`
    Role         string `json:"role"`
    PasswordHash string `json:"-"` // Never expose in JSON
    CreatedAt    string `json:"created_at"`
    UpdatedAt    string `json:"updated_at"`
    Disabled     bool   `json:"disabled"`
}

// LoginRequest represents a login request
type LoginRequest struct {
    Username string `json:"username" validate:"required,email"`
    Password string `json:"password" validate:"required,min=12"`
}

// LoginResponse represents a login response
type LoginResponse struct {
    Token        string `json:"token"`
    RefreshToken string `json:"refresh_token"`
    ExpiresAt    int64  `json:"expires_at"`
    User         User   `json:"user"`
}

// RefreshRequest represents a token refresh request
type RefreshRequest struct {
    RefreshToken string `json:"refresh_token" validate:"required"`
}

// RefreshResponse represents a token refresh response
type RefreshResponse struct {
    Token     string `json:"token"`
    ExpiresAt int64  `json:"expires_at"`
}

// RevokeRequest represents a token revocation request
type RevokeRequest struct {
    Token string `json:"token" validate:"required"`
}
```

---

## 3. User Manager Implementation

### 3.1 Full Implementation: `pkg/auth/user.go`

```go
// pkg/auth/user.go

package auth

import (
    "database/sql"
    "errors"
    "fmt"
    "time"

    _ "github.com/mattn/go-sqlite3"
    "golang.org/x/crypto/bcrypt"
    
    tk "github.com/loxilb-io/loxilbebpf/common"
)

const (
    BcryptCost = 12 // Cost factor for bcrypt (higher = slower but more secure)
)

// UserManager manages user accounts
type UserManager struct {
    db *sql.DB
}

// NewUserManager creates a new user manager
func NewUserManager(dbPath string) (*UserManager, error) {
    // Open database connection
    db, err := sql.Open("sqlite3", dbPath)
    if err != nil {
        return nil, fmt.Errorf("failed to open database: %w", err)
    }
    
    // Test connection
    if err := db.Ping(); err != nil {
        db.Close()
        return nil, fmt.Errorf("failed to ping database: %w", err)
    }
    
    um := &UserManager{db: db}
    
    // Initialize database schema
    if err := um.initializeSchema(); err != nil {
        db.Close()
        return nil, err
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] Initialized (DB: %s)\n", dbPath)
    return um, nil
}

// Close closes the database connection
func (um *UserManager) Close() error {
    return um.db.Close()
}

// initializeSchema creates the users table if it doesn't exist
func (um *UserManager) initializeSchema() error {
    query := `
    CREATE TABLE IF NOT EXISTS users (
        id TEXT PRIMARY KEY,
        tenant_id TEXT NOT NULL,
        role TEXT NOT NULL,
        password_hash TEXT NOT NULL,
        created_at DATETIME NOT NULL,
        updated_at DATETIME NOT NULL,
        disabled INTEGER DEFAULT 0,
        CONSTRAINT chk_role CHECK (role IN ('admin', 'operator', 'read-only'))
    );
    
    CREATE INDEX IF NOT EXISTS idx_users_tenant ON users(tenant_id);
    CREATE INDEX IF NOT EXISTS idx_users_role ON users(role);
    CREATE INDEX IF NOT EXISTS idx_users_disabled ON users(disabled);
    `
    
    if _, err := um.db.Exec(query); err != nil {
        tk.LogIt(tk.LogError, "[UserManager] Failed to create schema: %v\n", err)
        return err
    }
    
    tk.LogIt(tk.LogDebug, "[UserManager] Schema initialized\n")
    return nil
}

// CreateUser creates a new user account
func (um *UserManager) CreateUser(userID, tenantID, role, password string) error {
    // Validate role
    if !isValidRole(role) {
        return fmt.Errorf("invalid role: %s (must be admin, operator, or read-only)", role)
    }
    
    // Hash password
    passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] Password hashing failed: %v\n", err)
        return err
    }
    
    // Insert user
    now := time.Now().UTC().Format(time.RFC3339)
    query := `
    INSERT INTO users (id, tenant_id, role, password_hash, created_at, updated_at, disabled)
    VALUES (?, ?, ?, ?, ?, ?, 0)
    `
    
    _, err = um.db.Exec(query, userID, tenantID, role, string(passwordHash), now, now)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] User creation failed: %v\n", err)
        return err
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] User created: %s (tenant %s, role %s)\n",
        userID, tenantID, role)
    
    return nil
}

// AuthenticateUser verifies username and password
func (um *UserManager) AuthenticateUser(userID, password string) (*User, error) {
    // Query user
    query := `
    SELECT id, tenant_id, role, password_hash, created_at, updated_at, disabled
    FROM users
    WHERE id = ?
    `
    
    var user User
    var disabled int
    err := um.db.QueryRow(query, userID).Scan(
        &user.ID,
        &user.TenantID,
        &user.Role,
        &user.PasswordHash,
        &user.CreatedAt,
        &user.UpdatedAt,
        &disabled,
    )
    
    if err == sql.ErrNoRows {
        tk.LogIt(tk.LogDebug, "[UserManager] User not found: %s\n", userID)
        return nil, errors.New("invalid username or password")
    } else if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] Database query failed: %v\n", err)
        return nil, err
    }
    
    user.Disabled = (disabled == 1)
    
    // Check if user is disabled
    if user.Disabled {
        tk.LogIt(tk.LogWarning, "[UserManager] Disabled user login attempt: %s\n", userID)
        return nil, errors.New("user account is disabled")
    }
    
    // Verify password
    err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
    if err != nil {
        tk.LogIt(tk.LogDebug, "[UserManager] Password mismatch for user: %s\n", userID)
        return nil, errors.New("invalid username or password")
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] User authenticated: %s (tenant %s, role %s)\n",
        userID, user.TenantID, user.Role)
    
    return &user, nil
}

// GetUser retrieves a user by ID
func (um *UserManager) GetUser(userID string) (*User, error) {
    query := `
    SELECT id, tenant_id, role, created_at, updated_at, disabled
    FROM users
    WHERE id = ?
    `
    
    var user User
    var disabled int
    err := um.db.QueryRow(query, userID).Scan(
        &user.ID,
        &user.TenantID,
        &user.Role,
        &user.CreatedAt,
        &user.UpdatedAt,
        &disabled,
    )
    
    if err == sql.ErrNoRows {
        return nil, fmt.Errorf("user not found: %s", userID)
    } else if err != nil {
        return nil, err
    }
    
    user.Disabled = (disabled == 1)
    return &user, nil
}

// UpdatePassword updates a user's password
func (um *UserManager) UpdatePassword(userID, oldPassword, newPassword string) error {
    // Authenticate user with old password
    user, err := um.AuthenticateUser(userID, oldPassword)
    if err != nil {
        return err
    }
    
    // Hash new password
    passwordHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), BcryptCost)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] Password hashing failed: %v\n", err)
        return err
    }
    
    // Update password
    now := time.Now().UTC().Format(time.RFC3339)
    query := `
    UPDATE users
    SET password_hash = ?, updated_at = ?
    WHERE id = ?
    `
    
    _, err = um.db.Exec(query, string(passwordHash), now, userID)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] Password update failed: %v\n", err)
        return err
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] Password updated for user: %s (tenant %s)\n",
        userID, user.TenantID)
    
    return nil
}

// DeleteUser deletes a user account
func (um *UserManager) DeleteUser(userID string) error {
    query := `DELETE FROM users WHERE id = ?`
    
    result, err := um.db.Exec(query, userID)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] User deletion failed: %v\n", err)
        return err
    }
    
    rowsAffected, _ := result.RowsAffected()
    if rowsAffected == 0 {
        return fmt.Errorf("user not found: %s", userID)
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] User deleted: %s\n", userID)
    return nil
}

// ListUsers lists all users
func (um *UserManager) ListUsers() ([]*User, error) {
    query := `
    SELECT id, tenant_id, role, created_at, updated_at, disabled
    FROM users
    ORDER BY created_at DESC
    `
    
    rows, err := um.db.Query(query)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] List users query failed: %v\n", err)
        return nil, err
    }
    defer rows.Close()
    
    var users []*User
    for rows.Next() {
        var user User
        var disabled int
        err := rows.Scan(
            &user.ID,
            &user.TenantID,
            &user.Role,
            &user.CreatedAt,
            &user.UpdatedAt,
            &disabled,
        )
        if err != nil {
            tk.LogIt(tk.LogError, "[UserManager] Row scan failed: %v\n", err)
            continue
        }
        
        user.Disabled = (disabled == 1)
        users = append(users, &user)
    }
    
    return users, nil
}

// DisableUser disables a user account
func (um *UserManager) DisableUser(userID string) error {
    now := time.Now().UTC().Format(time.RFC3339)
    query := `
    UPDATE users
    SET disabled = 1, updated_at = ?
    WHERE id = ?
    `
    
    result, err := um.db.Exec(query, now, userID)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] User disable failed: %v\n", err)
        return err
    }
    
    rowsAffected, _ := result.RowsAffected()
    if rowsAffected == 0 {
        return fmt.Errorf("user not found: %s", userID)
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] User disabled: %s\n", userID)
    return nil
}

// EnableUser enables a disabled user account
func (um *UserManager) EnableUser(userID string) error {
    now := time.Now().UTC().Format(time.RFC3339)
    query := `
    UPDATE users
    SET disabled = 0, updated_at = ?
    WHERE id = ?
    `
    
    result, err := um.db.Exec(query, now, userID)
    if err != nil {
        tk.LogIt(tk.LogError, "[UserManager] User enable failed: %v\n", err)
        return err
    }
    
    rowsAffected, _ := result.RowsAffected()
    if rowsAffected == 0 {
        return fmt.Errorf("user not found: %s", userID)
    }
    
    tk.LogIt(tk.LogInfo, "[UserManager] User enabled: %s\n", userID)
    return nil
}

// isValidRole validates a role string
func isValidRole(role string) bool {
    validRoles := map[string]bool{
        "admin":     true,
        "operator":  true,
        "read-only": true,
    }
    return validRoles[role]
}
```

---

## 4. Auth Handler Implementation

### 4.1 Full Implementation: `api/restapi/handler/auth.go`

```go
// api/restapi/handler/auth.go

package handler

import (
    "time"

    "github.com/go-openapi/runtime/middleware"
    
    "github.com/loxilb-io/loxilb/api"
    "github.com/loxilb-io/loxilb/api/models"
    "github.com/loxilb-io/loxilb/api/restapi/operations"
    "github.com/loxilb-io/loxilb/pkg/auth"
    tk "github.com/loxilb-io/loxilbebpf/common"
)

// ConfigPostLogin handles user login requests
func ConfigPostLogin(params operations.PostAuthLoginParams) middleware.Responder {
    jwtMgr := api.GetJWTManager()
    userMgr := api.GetUserManager()
    
    if jwtMgr == nil || userMgr == nil {
        tk.LogIt(tk.LogError, "[API] Auth managers not initialized\n")
        return operations.NewPostAuthLoginInternalServerError().
            WithPayload(&models.Error{
                Code:    500,
                Message: "Authentication service unavailable",
            })
    }
    
    // Authenticate user
    user, err := userMgr.AuthenticateUser(params.Body.Username, params.Body.Password)
    if err != nil {
        tk.LogIt(tk.LogAudit, "[API] Login failed for user %s: %v\n", 
            params.Body.Username, err)
        
        return operations.NewPostAuthLoginUnauthorized().
            WithPayload(&models.Error{
                Code:    401,
                Message: "Invalid username or password",
            })
    }
    
    // Generate JWT tokens
    accessToken, refreshToken, err := jwtMgr.GenerateToken(user.ID, user.TenantID, user.Role)
    if err != nil {
        tk.LogIt(tk.LogError, "[API] Token generation failed for user %s: %v\n",
            user.ID, err)
        
        return operations.NewPostAuthLoginInternalServerError().
            WithPayload(&models.Error{
                Code:    500,
                Message: "Failed to generate authentication tokens",
            })
    }
    
    // Calculate expiration timestamp
    expiresAt := time.Now().Add(auth.AccessTokenDuration).Unix()
    
    // Log successful login
    tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s, role %s) logged in\n",
        user.ID, user.TenantID, user.Role)
    
    // Return response
    response := &models.LoginResponse{
        Token:        accessToken,
        RefreshToken: refreshToken,
        ExpiresAt:    expiresAt,
        User: &models.User{
            ID:       user.ID,
            TenantID: user.TenantID,
            Role:     user.Role,
        },
    }
    
    return operations.NewPostAuthLoginOK().WithPayload(response)
}

// ConfigPostRefresh handles token refresh requests
func ConfigPostRefresh(params operations.PostAuthRefreshParams) middleware.Responder {
    jwtMgr := api.GetJWTManager()
    
    if jwtMgr == nil {
        tk.LogIt(tk.LogError, "[API] JWT manager not initialized\n")
        return operations.NewPostAuthRefreshInternalServerError().
            WithPayload(&models.Error{
                Code:    500,
                Message: "Authentication service unavailable",
            })
    }
    
    // Refresh access token
    newAccessToken, err := jwtMgr.RefreshToken(params.Body.RefreshToken)
    if err != nil {
        tk.LogIt(tk.LogAudit, "[API] Token refresh failed: %v\n", err)
        
        return operations.NewPostAuthRefreshUnauthorized().
            WithPayload(&models.Error{
                Code:    401,
                Message: "Invalid or expired refresh token",
            })
    }
    
    // Calculate expiration timestamp
    expiresAt := time.Now().Add(auth.AccessTokenDuration).Unix()
    
    // Log token refresh
    tk.LogIt(tk.LogDebug, "[API] Access token refreshed\n")
    
    // Return response
    response := &models.RefreshResponse{
        Token:     newAccessToken,
        ExpiresAt: expiresAt,
    }
    
    return operations.NewPostAuthRefreshOK().WithPayload(response)
}

// ConfigPostRevoke handles token revocation requests
func ConfigPostRevoke(params operations.PostAuthRevokeParams, 
    principal interface{}) middleware.Responder {
    
    jwtMgr := api.GetJWTManager()
    
    if jwtMgr == nil {
        tk.LogIt(tk.LogError, "[API] JWT manager not initialized\n")
        return operations.NewPostAuthRevokeInternalServerError().
            WithPayload(&models.Error{
                Code:    500,
                Message: "Authentication service unavailable",
            })
    }
    
    // Extract claims from authenticated request
    claims := principal.(*auth.JWTClaims)
    
    // Revoke token
    err := jwtMgr.RevokeToken(params.Body.Token)
    if err != nil {
        tk.LogIt(tk.LogWarning, "[API] Token revocation failed for user %s: %v\n",
            claims.UserID, err)
        
        // Don't fail the request (token may already be invalid)
    }
    
    // Log revocation
    tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s) revoked token (logout)\n",
        claims.UserID, claims.TenantID)
    
    return operations.NewPostAuthRevokeOK().WithPayload(&models.SuccessResponse{
        Success: true,
    })
}
```

---

## 5. Database Schema

### 5.1 SQLite Schema (Auto-created by UserManager)

```sql
-- Created automatically by UserManager.initializeSchema()

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,               -- User ID (email or username)
    tenant_id TEXT NOT NULL,           -- Tenant ID (from P0-1)
    role TEXT NOT NULL,                -- "admin", "operator", "read-only"
    password_hash TEXT NOT NULL,       -- bcrypt hash
    created_at DATETIME NOT NULL,      -- UTC timestamp
    updated_at DATETIME NOT NULL,      -- UTC timestamp
    disabled INTEGER DEFAULT 0,        -- 0 = active, 1 = disabled
    CONSTRAINT chk_role CHECK (role IN ('admin', 'operator', 'read-only'))
);

CREATE INDEX IF NOT EXISTS idx_users_tenant ON users(tenant_id);
CREATE INDEX IF NOT EXISTS idx_users_role ON users(role);
CREATE INDEX IF NOT EXISTS idx_users_disabled ON users(disabled);
```

### 5.2 Sample Data

```sql
-- Default admin user (created automatically on first run)
INSERT INTO users (id, tenant_id, role, password_hash, created_at, updated_at)
VALUES (
    'admin@loxilb.io',
    'default',
    'admin',
    '$2a$12$KIXxLpQ3zVjPQvHt.K0Y0.ZQ3X9vJYNH7qZ8XZqK1F8',  -- Password: (random)
    '2025-11-16 10:00:00',
    '2025-11-16 10:00:00'
);

-- Example tenant users
INSERT INTO users (id, tenant_id, role, password_hash, created_at, updated_at)
VALUES 
    ('john@enterprise-a.com', 'enterprise-a', 'operator',
     '$2a$12$abcd1234...', '2025-11-16 11:00:00', '2025-11-16 11:00:00'),
    
    ('viewer@enterprise-a.com', 'enterprise-a', 'read-only',
     '$2a$12$efgh5678...', '2025-11-16 12:00:00', '2025-11-16 12:00:00');
```

---

## 6. Configuration

### 6.1 Environment Variables

```bash
# JWT secret key location
export JWT_SECRET_PATH="/etc/loxilb/jwt-secret"

# User database location
export USER_DB_PATH="/var/lib/loxilb/users.db"

# Redis configuration (for token blacklist)
export REDIS_ADDR="localhost:6379"
export REDIS_PASSWORD=""  # Empty if no password

# Legacy auth migration (temporary)
export LOXILB_ENABLE_LEGACY_AUTH="false"  # Set to "true" during migration Phase 1
```

### 6.2 JWT Secret Generation

```bash
# Generate JWT secret (256-bit key)
openssl rand -base64 32 > /etc/loxilb/jwt-secret

# Set permissions
chmod 600 /etc/loxilb/jwt-secret
chown loxilb:loxilb /etc/loxilb/jwt-secret
```

### 6.3 Redis Setup (Optional)

```bash
# Install Redis
apt-get install redis-server

# Enable and start Redis
systemctl enable redis-server
systemctl start redis-server

# Verify connection
redis-cli ping  # Should return "PONG"
```

**Note**: If Redis is unavailable, JWT revocation will be disabled (fail-open).

---

## 7. Build & Deployment

### 7.1 Update Dependencies

```bash
cd /path/to/loxilb

# Add dependencies
go get github.com/golang-jwt/jwt/v5@v5.2.0
go get github.com/go-redis/redis/v8@v8.11.5
go get github.com/mattn/go-sqlite3@v1.14.18
go get golang.org/x/crypto@v0.17.0

# Tidy modules
go mod tidy
```

### 7.2 Build

```bash
# Build loxilb with new auth modules
make

# Or build manually
go build -o loxilb .
```

### 7.3 Run Tests

```bash
# Run unit tests
go test ./pkg/auth/... -v

# Run integration tests
go test ./api/restapi/handler/auth_test.go -v
```

### 7.4 Deploy

```bash
# Stop loxilb
systemctl stop loxilb

# Deploy new binary
cp loxilb /usr/local/bin/loxilb

# Generate JWT secret (if not exists)
if [ ! -f /etc/loxilb/jwt-secret ]; then
    openssl rand -base64 32 > /etc/loxilb/jwt-secret
    chmod 600 /etc/loxilb/jwt-secret
fi

# Create database directory
mkdir -p /var/lib/loxilb
chown loxilb:loxilb /var/lib/loxilb

# Start loxilb
systemctl start loxilb

# Check logs
journalctl -u loxilb -f
```

### 7.5 Initial Login

```bash
# Check default admin credentials in logs
journalctl -u loxilb | grep "DEFAULT ADMIN CREATED"

# Expected output:
# [API] ⚠️  DEFAULT ADMIN CREATED ⚠️
# [API] Username: admin@loxilb.io
# [API] Password: AbCdEfGh12345678

# Login with default credentials
curl -X POST http://localhost:8080/auth/login \
  -H "Content-Type: application/json" \
  -d '{
    "username": "admin@loxilb.io",
    "password": "AbCdEfGh12345678"
  }'

# Response:
# {
#   "token": "eyJhbGc...",
#   "refresh_token": "eyJhbGc...",
#   "expires_at": 1699127056,
#   "user": {
#     "id": "admin@loxilb.io",
#     "tenant_id": "default",
#     "role": "admin"
#   }
# }
```

---

**Status**: ✅ Implementation Complete  
**Next**: [05_CODE_REFERENCE.md](./05_CODE_REFERENCE.md) - File Locations & Dependencies

Fighting! 💪🔐
