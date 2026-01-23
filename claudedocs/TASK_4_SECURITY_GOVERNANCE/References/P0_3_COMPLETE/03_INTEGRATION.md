# P0-3: JWT Authentication - API Integration Guide

**Version**: 1.0  
**Date**: 2025-11-16  
**Status**: Design Complete

---

## 📋 Table of Contents

1. [Integration Overview](#1-integration-overview)
2. [API Middleware Setup](#2-api-middleware-setup)
3. [Handler Integration Patterns](#3-handler-integration-patterns)
4. [RBAC Enforcement](#4-rbac-enforcement)
5. [Tenant Isolation Integration](#5-tenant-isolation-integration)
6. [Error Handling Patterns](#6-error-handling-patterns)
7. [Logging & Audit Trail](#7-logging--audit-trail)
8. [Migration Strategy](#8-migration-strategy)

---

## 1. Integration Overview

### 1.1 System Integration Points

```
┌────────────────────────────────────────────────────────────────┐
│                    JWT Integration Points                       │
└────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────┐
│ 1. API Server Initialization (api/api.go)                      │
│    ├─ Initialize JWTManager                                     │
│    ├─ Initialize UserManager                                    │
│    └─ Configure Swagger BearerAuth                              │
└─────────────────┬───────────────────────────────────────────────┘
                  │
                  ▼
┌─────────────────────────────────────────────────────────────────┐
│ 2. Middleware Configuration (api/restapi/configure_loxilb.go)  │
│    ├─ Set BearerAuthAuth handler                               │
│    ├─ Inject JWTManager into handler context                   │
│    └─ Enable auth for all protected endpoints                  │
└─────────────────┬───────────────────────────────────────────────┘
                  │
                  ▼
┌─────────────────────────────────────────────────────────────────┐
│ 3. Handler Updates (api/restapi/handler/*.go)                  │
│    ├─ Extract JWT claims from principal                        │
│    ├─ Check role permissions                                    │
│    ├─ Enforce tenant isolation                                  │
│    └─ Log actions with user_id                                  │
└─────────────────┬───────────────────────────────────────────────┘
                  │
                  ▼
┌─────────────────────────────────────────────────────────────────┐
│ 4. Integration with Existing Systems                           │
│    ├─ P0-1: Tenant Manager (zone mapping)                      │
│    ├─ P0-2: Rate Limiting (quota enforcement)                  │
│    └─ P1-2: Metrics (per-user tracking)                        │
└─────────────────────────────────────────────────────────────────┘
```

### 1.2 File Modifications Summary

| File | Modification Type | Lines Changed | Description |
|------|------------------|---------------|-------------|
| `api/api.go` | Modified | +50 | Initialize JWT/User managers |
| `api/restapi/configure_loxilb.go` | Modified | +80 | Configure BearerAuth handler |
| `api/restapi/handler/loadbalancer.go` | Modified | +30 per handler | Add RBAC checks |
| `api/restapi/handler/firewall.go` | Modified | +30 per handler | Add RBAC checks |
| `api/restapi/handler/tenant.go` | Modified | +30 per handler | Add admin-only checks |
| `api/restapi/handler/auth.go` | NEW | +200 | Login/refresh/revoke handlers |
| `pkg/auth/jwt.go` | NEW | +500 | JWT manager implementation |
| `pkg/auth/user.go` | NEW | +400 | User manager implementation |

**Total**: 6 new files, 5 modified files, ~1,300 lines

---

## 2. API Middleware Setup

### 2.1 Initialize JWT Manager in `api/api.go`

```go
// api/api.go

package api

import (
    "crypto/rand"
    "encoding/base64"
    "os"
    
    "github.com/go-redis/redis/v8"
    
    "github.com/loxilb-io/loxilb/api/restapi"
    "github.com/loxilb-io/loxilb/pkg/auth"
    tk "github.com/loxilb-io/loxilbebpf/common"
)

var (
    jwtManager  *auth.JWTManager
    userManager *auth.UserManager
)

func InitializeJWTAuth() error {
    // 1. Load JWT secret key
    secretKey, err := loadJWTSecret()
    if err != nil {
        tk.LogIt(tk.LogError, "[API] Failed to load JWT secret: %v\n", err)
        return err
    }
    
    // 2. Initialize Redis client for blacklist
    redisClient := redis.NewClient(&redis.Options{
        Addr:     os.Getenv("REDIS_ADDR"), // Default: "localhost:6379"
        Password: os.Getenv("REDIS_PASSWORD"),
        DB:       0,
    })
    
    // 3. Ping Redis to verify connection
    ctx := context.Background()
    if err := redisClient.Ping(ctx).Err(); err != nil {
        tk.LogIt(tk.LogWarning, "[API] Redis unavailable, JWT revocation disabled: %v\n", err)
        // Continue without revocation support (fail-open for availability)
    }
    
    // 4. Initialize JWT Manager
    jwtManager = auth.NewJWTManager(secretKey, redisClient)
    tk.LogIt(tk.LogInfo, "[API] JWT Manager initialized\n")
    
    // 5. Initialize User Manager
    dbPath := os.Getenv("USER_DB_PATH") // Default: "/var/lib/loxilb/users.db"
    if dbPath == "" {
        dbPath = "/var/lib/loxilb/users.db"
    }
    
    userManager, err = auth.NewUserManager(dbPath)
    if err != nil {
        tk.LogIt(tk.LogError, "[API] Failed to initialize UserManager: %v\n", err)
        return err
    }
    tk.LogIt(tk.LogInfo, "[API] User Manager initialized (DB: %s)\n", dbPath)
    
    // 6. Create default admin user if database is empty
    if err := createDefaultAdmin(); err != nil {
        tk.LogIt(tk.LogWarning, "[API] Failed to create default admin: %v\n", err)
    }
    
    return nil
}

func loadJWTSecret() ([]byte, error) {
    secretPath := os.Getenv("JWT_SECRET_PATH")
    if secretPath == "" {
        secretPath = "/etc/loxilb/jwt-secret"
    }
    
    // Try to read existing secret
    secretKey, err := os.ReadFile(secretPath)
    if err == nil {
        tk.LogIt(tk.LogInfo, "[API] Loaded JWT secret from %s\n", secretPath)
        return secretKey, nil
    }
    
    // Generate new secret if not found
    tk.LogIt(tk.LogWarning, "[API] JWT secret not found, generating new key\n")
    secretKey = make([]byte, 32) // 256 bits
    if _, err := rand.Read(secretKey); err != nil {
        return nil, err
    }
    
    // Save to file (chmod 600)
    if err := os.WriteFile(secretPath, secretKey, 0600); err != nil {
        return nil, err
    }
    
    tk.LogIt(tk.LogInfo, "[API] Generated new JWT secret at %s\n", secretPath)
    return secretKey, nil
}

func createDefaultAdmin() error {
    // Check if any admin exists
    users, err := userManager.ListUsers()
    if err != nil {
        return err
    }
    
    for _, user := range users {
        if user.Role == "admin" {
            return nil // Admin already exists
        }
    }
    
    // Create default admin (password should be changed immediately)
    defaultPassword := generateRandomPassword()
    err = userManager.CreateUser("admin@loxilb.io", "default", "admin", defaultPassword)
    if err != nil {
        return err
    }
    
    tk.LogIt(tk.LogCritical, "[API] ⚠️  DEFAULT ADMIN CREATED ⚠️\n")
    tk.LogIt(tk.LogCritical, "[API] Username: admin@loxilb.io\n")
    tk.LogIt(tk.LogCritical, "[API] Password: %s\n", defaultPassword)
    tk.LogIt(tk.LogCritical, "[API] ⚠️  CHANGE THIS PASSWORD IMMEDIATELY ⚠️\n")
    
    return nil
}

func generateRandomPassword() string {
    b := make([]byte, 16)
    rand.Read(b)
    return base64.URLEncoding.EncodeToString(b)[:16]
}

// Export managers for handler use
func GetJWTManager() *auth.JWTManager {
    return jwtManager
}

func GetUserManager() *auth.UserManager {
    return userManager
}
```

### 2.2 Update API Server Initialization

```go
// api/api.go

func InitializeAPIServer() error {
    // Existing initialization...
    
    // Initialize JWT authentication
    if err := InitializeJWTAuth(); err != nil {
        tk.LogIt(tk.LogError, "[API] JWT initialization failed: %v\n", err)
        return err
    }
    
    // Initialize REST API server
    swaggerSpec, err := loads.Embedded(restapi.SwaggerJSON, restapi.FlatSwaggerJSON)
    if err != nil {
        return err
    }
    
    api := operations.NewLoxilbAPI(swaggerSpec)
    server := restapi.NewServer(api)
    
    // Configure authentication
    server.ConfigureAPI()
    
    return nil
}
```

---

## 3. Handler Integration Patterns

### 3.1 Configure BearerAuth Handler

```go
// api/restapi/configure_loxilb.go

package restapi

import (
    "github.com/go-openapi/errors"
    "github.com/loxilb-io/loxilb/api"
    "github.com/loxilb-io/loxilb/pkg/auth"
)

func configureAPI(apiInstance *operations.LoxilbAPI) http.Handler {
    // Configure BearerAuth security handler
    apiInstance.BearerAuthAuth = func(token string) (interface{}, error) {
        jwtMgr := api.GetJWTManager()
        if jwtMgr == nil {
            return nil, errors.New(401, "authentication not initialized")
        }
        
        // Validate JWT token
        claims, err := jwtMgr.ValidateToken(token)
        if err != nil {
            return nil, errors.New(401, "invalid or expired token")
        }
        
        // Return claims as principal (available in all handlers)
        return claims, nil
    }
    
    // Set up handlers
    setupLoadBalancerHandlers(apiInstance)
    setupFirewallHandlers(apiInstance)
    setupAuthHandlers(apiInstance)
    // ... other handlers
    
    return setupGlobalMiddleware(apiInstance.Serve(setupMiddlewares))
}
```

### 3.2 Extract Claims in Handler

#### Pattern 1: Read-Only Handler (No RBAC Check)

```go
// api/restapi/handler/loadbalancer.go

func ConfigGetLoadBalancer(params operations.GetConfigLoadBalancerParams,
    principal interface{}) middleware.Responder {
    
    // 1. Extract JWT claims
    claims := principal.(*auth.JWTClaims)
    
    // 2. Get tenant's zone
    tenantMgr := api.GetTenantManager()
    zone, err := tenantMgr.GetTenantZone(claims.TenantID)
    if err != nil {
        tk.LogIt(tk.LogError, "[API] User %s: tenant %s not found\n", 
            claims.UserID, claims.TenantID)
        return operations.NewGetConfigLoadBalancerUnauthorized()
    }
    
    // 3. Retrieve LB rules (filtered by zone)
    rules := zone.Rules.GetLbRules()
    
    // 4. Log read access
    tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s) listed %d LB rules\n",
        claims.UserID, claims.TenantID, len(rules))
    
    return operations.NewGetConfigLoadBalancerOK().WithPayload(rules)
}
```

#### Pattern 2: Write Handler with RBAC Check

```go
// api/restapi/handler/loadbalancer.go

func ConfigPostLoadBalancer(params operations.PostConfigLoadBalancerParams,
    principal interface{}) middleware.Responder {
    
    // 1. Extract JWT claims
    claims := principal.(*auth.JWTClaims)
    jwtMgr := api.GetJWTManager()
    
    // 2. Check role (must be operator or admin)
    if !jwtMgr.CheckPermission(claims, "operator") {
        tk.LogIt(tk.LogAudit, "[API] User %s (role %s) denied: insufficient permissions\n",
            claims.UserID, claims.Role)
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Insufficient permissions. Required: operator",
            })
    }
    
    // 3. Get tenant's zone
    tenantMgr := api.GetTenantManager()
    zone, err := tenantMgr.GetTenantZone(claims.TenantID)
    if err != nil {
        return operations.NewPostConfigLoadBalancerUnauthorized()
    }
    
    // 4. Validate VIP ownership (P0-1 integration)
    vip := *params.Attr.ServiceArguments.ExternalIP
    if err := tenantMgr.ValidateVIPOwnership(claims.TenantID, vip); err != nil {
        tk.LogIt(tk.LogAudit, "[API] User %s denied: VIP %s not allowed for tenant %s\n",
            claims.UserID, vip, claims.TenantID)
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: fmt.Sprintf("VIP %s not allowed for tenant %s", 
                    vip, claims.TenantID),
            })
    }
    
    // 5. Create LB rule in tenant's zone
    ret, err := zone.Rules.AddLbRule(loxinetapi.LoadBalancerModel{
        Service:   params.Attr.ServiceArguments,
        Endpoints: params.Attr.Endpoints,
    })
    
    if ret != 0 || err != nil {
        tk.LogIt(tk.LogError, "[API] User %s: failed to create LB rule: %v\n",
            claims.UserID, err)
        return operations.NewPostConfigLoadBalancerInternalServerError()
    }
    
    // 6. Log successful creation
    tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s, role %s) created LB rule %s\n",
        claims.UserID, claims.TenantID, claims.Role, vip)
    
    return operations.NewPostConfigLoadBalancerNoContent()
}
```

#### Pattern 3: Admin-Only Handler

```go
// api/restapi/handler/tenant.go

func ConfigPostTenant(params operations.PostConfigTenantParams,
    principal interface{}) middleware.Responder {
    
    // 1. Extract JWT claims
    claims := principal.(*auth.JWTClaims)
    jwtMgr := api.GetJWTManager()
    
    // 2. Check admin role (strict equality check)
    if claims.Role != "admin" {
        tk.LogIt(tk.LogAudit, "[API] User %s (role %s) denied: admin required\n",
            claims.UserID, claims.Role)
        return operations.NewPostConfigTenantForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Insufficient permissions. Required: admin",
            })
    }
    
    // 3. Create tenant (no zone restriction)
    tenantMgr := api.GetTenantManager()
    err := tenantMgr.CreateTenant(params.Attr.TenantID, params.Attr.ZoneID)
    if err != nil {
        tk.LogIt(tk.LogError, "[API] Admin %s: failed to create tenant: %v\n",
            claims.UserID, err)
        return operations.NewPostConfigTenantInternalServerError()
    }
    
    // 4. Log admin action
    tk.LogIt(tk.LogAudit, "[API] Admin %s created tenant %s (zone %s)\n",
        claims.UserID, params.Attr.TenantID, params.Attr.ZoneID)
    
    return operations.NewPostConfigTenantNoContent()
}
```

---

## 4. RBAC Enforcement

### 4.1 Permission Check Helper

```go
// pkg/auth/jwt.go

func (jm *JWTManager) CheckPermission(claims *JWTClaims, requiredRole string) bool {
    roleHierarchy := map[string]int{
        "read-only": 1,
        "operator":  2,
        "admin":     3,
    }
    
    userLevel, userExists := roleHierarchy[claims.Role]
    requiredLevel, roleExists := roleHierarchy[requiredRole]
    
    if !userExists || !roleExists {
        return false
    }
    
    return userLevel >= requiredLevel
}
```

### 4.2 Usage Examples

#### Example 1: Operator-Level Access

```go
// Firewall rule creation (requires operator)
func ConfigPostFwRule(params operations.PostConfigFirewallParams,
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    jwtMgr := api.GetJWTManager()
    
    if !jwtMgr.CheckPermission(claims, "operator") {
        return operations.NewPostConfigFirewallForbidden()
    }
    
    // Proceed with firewall rule creation...
}
```

#### Example 2: Admin-Only Access

```go
// User management (admin only)
func ConfigPostUser(params operations.PostConfigUserParams,
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    
    if claims.Role != "admin" {
        return operations.NewPostConfigUserForbidden()
    }
    
    // Proceed with user creation...
}
```

#### Example 3: Read-Only Access (All Roles)

```go
// View metrics (all authenticated users)
func ConfigGetMetrics(params operations.GetConfigMetricsParams,
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    // No role check needed - just being authenticated is enough
    
    // Get metrics for user's tenant
    zone, _ := tenantMgr.GetTenantZone(claims.TenantID)
    metrics := zone.GetMetrics()
    
    return operations.NewGetConfigMetricsOK().WithPayload(metrics)
}
```

---

## 5. Tenant Isolation Integration

### 5.1 Integration with P0-1 Tenant Manager

```go
// pkg/loxinet/tenant.go (from P0-1)

type TenantManager struct {
    zones map[string]*Zone  // tenant_id → zone
}

func (tm *TenantManager) GetTenantZone(tenantID string) (*Zone, error) {
    zone, exists := tm.zones[tenantID]
    if !exists {
        return nil, fmt.Errorf("tenant %s not found", tenantID)
    }
    return zone, nil
}

func (tm *TenantManager) ValidateVIPOwnership(tenantID, vip string) error {
    zone, err := tm.GetTenantZone(tenantID)
    if err != nil {
        return err
    }
    
    // Check if VIP belongs to tenant's VIP pool (from P0-1)
    if !zone.VIPPool.Contains(vip) {
        return fmt.Errorf("VIP %s not allowed for tenant %s", vip, tenantID)
    }
    
    return nil
}
```

### 5.2 Enforcing Tenant Isolation in Handlers

```go
// api/restapi/handler/loadbalancer.go

func ConfigGetLoadBalancer(params operations.GetConfigLoadBalancerParams,
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    tenantMgr := api.GetTenantManager()
    
    // Admin can specify tenant_id in query param to view other tenants
    targetTenantID := params.TenantID
    if targetTenantID == nil {
        targetTenantID = &claims.TenantID  // Default to user's tenant
    }
    
    // Check if user can access target tenant
    if claims.Role != "admin" && *targetTenantID != claims.TenantID {
        tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s) denied access to tenant %s\n",
            claims.UserID, claims.TenantID, *targetTenantID)
        return operations.NewGetConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Cannot access resources from other tenants",
            })
    }
    
    // Get zone for target tenant
    zone, err := tenantMgr.GetTenantZone(*targetTenantID)
    if err != nil {
        return operations.NewGetConfigLoadBalancerNotFound()
    }
    
    rules := zone.Rules.GetLbRules()
    return operations.NewGetConfigLoadBalancerOK().WithPayload(rules)
}
```

### 5.3 Cross-Tenant Access (Admin Only)

```go
// Helper function for cross-tenant operations
func validateCrossTenantAccess(claims *auth.JWTClaims, targetTenantID string) error {
    // Admin can access all tenants
    if claims.Role == "admin" {
        return nil
    }
    
    // Others can only access their own tenant
    if claims.TenantID != targetTenantID {
        return fmt.Errorf("cross-tenant access denied")
    }
    
    return nil
}
```

---

## 6. Error Handling Patterns

### 6.1 Authentication Errors

```go
// BearerAuthAuth handler in configure_loxilb.go

apiInstance.BearerAuthAuth = func(token string) (interface{}, error) {
    jwtMgr := api.GetJWTManager()
    
    claims, err := jwtMgr.ValidateToken(token)
    if err != nil {
        // Log failed authentication
        tk.LogIt(tk.LogAudit, "[API] Authentication failed: %v\n", err)
        
        // Return appropriate error
        switch {
        case err.Error() == "token has expired":
            return nil, errors.New(401, "Token has expired. Please refresh or re-login.")
        case err.Error() == "invalid signature":
            return nil, errors.New(401, "Invalid token signature")
        case err.Error() == "token is blacklisted":
            return nil, errors.New(401, "Token has been revoked")
        default:
            return nil, errors.New(401, "Invalid token")
        }
    }
    
    return claims, nil
}
```

### 6.2 Authorization Errors

```go
// In handler
if !jwtMgr.CheckPermission(claims, "operator") {
    tk.LogIt(tk.LogAudit, "[API] User %s (role %s) denied: insufficient permissions\n",
        claims.UserID, claims.Role)
    
    return operations.NewPostConfigLoadBalancerForbidden().
        WithPayload(&models.Error{
            Code:    403,
            Message: fmt.Sprintf("Insufficient permissions. Required: operator, Actual: %s", 
                claims.Role),
        })
}
```

### 6.3 Tenant Isolation Errors

```go
// VIP ownership validation
if err := tenantMgr.ValidateVIPOwnership(claims.TenantID, vip); err != nil {
    tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s) denied: VIP %s ownership violation\n",
        claims.UserID, claims.TenantID, vip)
    
    return operations.NewPostConfigLoadBalancerForbidden().
        WithPayload(&models.Error{
            Code:    403,
            Message: fmt.Sprintf("VIP %s not allowed for tenant %s. Check VIP pool configuration.", 
                vip, claims.TenantID),
        })
}
```

---

## 7. Logging & Audit Trail

### 7.1 Audit Log Format

```go
// Standard audit log format
tk.LogIt(tk.LogAudit, "[API] User %s (tenant %s, role %s) %s: %s\n",
    claims.UserID,    // Who
    claims.TenantID,  // Which tenant
    claims.Role,      // What role
    action,           // What action (created, deleted, updated, viewed)
    resource)         // What resource (LB rule 10.0.0.1:80, firewall rule, etc.)
```

### 7.2 Audit Log Examples

```go
// Successful action
tk.LogIt(tk.LogAudit, "[API] User john@enterprise-a.com (tenant enterprise-a, role operator) created: LB rule 10.0.0.1:80\n")

// Failed permission check
tk.LogIt(tk.LogAudit, "[API] User viewer@enterprise-a.com (tenant enterprise-a, role read-only) denied: insufficient permissions for POST /config/loadbalancer\n")

// Failed tenant isolation
tk.LogIt(tk.LogAudit, "[API] User john@enterprise-a.com (tenant enterprise-a) denied: VIP 192.168.1.1 not allowed\n")

// Cross-tenant access (admin)
tk.LogIt(tk.LogAudit, "[API] Admin admin@loxilb.io (tenant default) viewed: LB rules for tenant enterprise-b\n")

// Authentication failure
tk.LogIt(tk.LogAudit, "[API] Authentication failed: token has expired (user unknown)\n")
```

### 7.3 Audit Log Query Examples

```bash
# Find all actions by user
grep "User john@enterprise-a.com" /var/log/loxilb/audit.log

# Find all failed permission checks
grep "denied: insufficient permissions" /var/log/loxilb/audit.log

# Find all LB rule creations
grep "created: LB rule" /var/log/loxilb/audit.log

# Find all admin actions
grep "role admin" /var/log/loxilb/audit.log

# Find all cross-tenant access
grep "viewed: .* for tenant" /var/log/loxilb/audit.log
```

---

## 8. Migration Strategy

### 8.1 Migration Phases

#### Phase 1: Parallel Operation (Week 1)

**Goal**: Deploy JWT auth alongside bearer token auth

```go
// api/restapi/configure_loxilb.go

apiInstance.BearerAuthAuth = func(token string) (interface{}, error) {
    jwtMgr := api.GetJWTManager()
    
    // Try JWT validation first
    claims, err := jwtMgr.ValidateToken(token)
    if err == nil {
        tk.LogIt(tk.LogDebug, "[API] Authenticated with JWT: %s\n", claims.UserID)
        return claims, nil
    }
    
    // Fallback to legacy bearer token (temporary)
    if isValidLegacyToken(token) {
        tk.LogIt(tk.LogWarning, "[API] Authenticated with legacy token (deprecated)\n")
        return &auth.JWTClaims{
            UserID:   "legacy-user",
            TenantID: "default",
            Role:     "admin",  // Legacy tokens get admin access (for now)
        }, nil
    }
    
    return nil, errors.New(401, "invalid token")
}

func isValidLegacyToken(token string) bool {
    // Check against existing bearer token list
    for _, validToken := range legacyBearerTokens {
        if token == validToken {
            return true
        }
    }
    return false
}
```

**Metrics to Monitor**:
- JWT usage: % of requests using JWT vs legacy tokens
- Error rate: authentication failures
- Performance: JWT validation latency (target: <1ms P99)

#### Phase 2: Gradual Cutover (Week 2)

**Goal**: Migrate users to JWT, deprecate legacy tokens

```go
// Add deprecation warning
apiInstance.BearerAuthAuth = func(token string) (interface{}, error) {
    // ... JWT validation (same as Phase 1)
    
    // Fallback to legacy token with WARNING
    if isValidLegacyToken(token) {
        tk.LogIt(tk.LogCritical, "[API] ⚠️  LEGACY TOKEN USED - DEPRECATED ⚠️\n")
        tk.LogIt(tk.LogCritical, "[API] Legacy tokens will be disabled on 2025-11-30\n")
        tk.LogIt(tk.LogCritical, "[API] Please migrate to JWT authentication immediately\n")
        
        return &auth.JWTClaims{
            UserID:   "legacy-user",
            TenantID: "default",
            Role:     "operator",  // Downgrade to operator (force migration)
        }, nil
    }
    
    return nil, errors.New(401, "invalid token")
}
```

**Migration Target**: 80% of users on JWT by end of Week 2

#### Phase 3: Full Migration (Week 3)

**Goal**: Disable legacy tokens completely

```go
// Remove legacy token support
apiInstance.BearerAuthAuth = func(token string) (interface{}, error) {
    jwtMgr := api.GetJWTManager()
    
    // Only JWT validation (no fallback)
    claims, err := jwtMgr.ValidateToken(token)
    if err != nil {
        tk.LogIt(tk.LogAudit, "[API] Authentication failed: %v\n", err)
        return nil, errors.New(401, "invalid or expired token")
    }
    
    return claims, nil
}
```

### 8.2 Rollback Plan

**Trigger**: Error rate >5% OR customer complaints

**Rollback Steps**:

1. **Re-enable legacy token support**:
```bash
# Set environment variable
export LOXILB_ENABLE_LEGACY_AUTH=true

# Restart loxilb
systemctl restart loxilb
```

2. **Update BearerAuth handler** (automatic based on env var):
```go
if os.Getenv("LOXILB_ENABLE_LEGACY_AUTH") == "true" {
    tk.LogIt(tk.LogCritical, "[API] Legacy auth re-enabled (rollback mode)\n")
    // Use Phase 1 logic (JWT + legacy)
}
```

3. **Investigate issues**:
- Check JWT validation errors
- Check Redis connectivity
- Review audit logs for authentication failures

4. **Fix and retry migration** after resolving issues

---

**Status**: ✅ Integration Guide Complete  
**Next**: [04_IMPLEMENTATION.md](./04_IMPLEMENTATION.md) - Go Code Implementation

Fighting! 💪🔐
