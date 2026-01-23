# P0-1: Multi-Tenant Zone Isolation

**Priority:** 🔴 CRITICAL  
**Sprint:** Sprint 1 (Weeks 1-2)  
**Effort:** 2 weeks  
**Dependencies:** None  
**Status:** READY FOR IMPLEMENTATION

---

## ✅ Architecture Note: Control Plane (Go) Implementation

**This feature is CORRECTLY implemented in Go** because:
1. **Control plane operation** - Manages zone configuration, not per-request processing
2. **No performance impact** - Zone lookup happens in eBPF (C), not Go
3. **API-level isolation** - API handlers validate tenant access (configuration, not data path)

**Data plane (C/eBPF)** - Zone-based packet filtering in eBPF (already exists, no changes)  
**Control plane (Go)** - Tenant management API and validation (this document)

**See**: [COMPREHENSIVE_SECURITY_ENHANCEMENT_PLAN.md](./COMPREHENSIVE_SECURITY_ENHANCEMENT_PLAN.md) for architecture clarification.

---

## 📋 Overview

### Objective

Implement **network-level isolation** between tenants using loxilb's existing Zone architecture. Each tenant gets a dedicated zone, ensuring complete traffic separation at the eBPF layer.

### Key Insight

✅ **Leverage Existing Infrastructure** - loxilb already has zone-based packet marking and routing. We simply map `tenant_id → zone` and enforce tenant-scoped API access.

### Business Value

- **Prevents Cross-Tenant Data Leakage** - Critical for B2B SaaS deployments
- **Regulatory Compliance** - Required for GDPR, SOC 2 multi-tenancy
- **Cost Savings** - Single loxilb instance serves multiple tenants (vs dedicated instances)

---

## 🏗️ Architecture

### Component Diagram

```
┌─────────────────────────────────────────────────────────────┐
│                  Multi-Tenant Architecture                   │
└─────────────────────────────────────────────────────────────┘

Control Plane (New Components)
┌──────────────────────────────────────────────────────────────┐
│  TenantManager (pkg/loxinet/tenant.go)                       │
│  ├─ CreateTenant(tenantID, config) → Zone                    │
│  ├─ DeleteTenant(tenantID) → error                           │
│  ├─ GetTenantZone(tenantID) → *Zone                          │
│  ├─ ValidateTenantOwnership(userJWT, resource) → bool        │
│  └─ ListTenants() → []TenantInfo                             │
│                                                               │
│  Storage: In-memory map + persistent config                  │
│  └─ map[string]*Zone (tenantID → zone reference)             │
└──────────────────────────────────────────────────────────────┘

Data Plane (Existing, No Changes)
┌──────────────────────────────────────────────────────────────┐
│  eBPF Zone Marking (loxilb-ebpf/kernel/llb_kern_entry.c)    │
│  ├─ dp_get_zone_from_port(port) → zoneNum                    │
│  ├─ Store zone in packet metadata (xf->zone)                 │
│  └─ All downstream processing is zone-scoped                 │
│                                                               │
│  Zone-Scoped Processing:                                     │
│  ├─ LB rules: Match only rules in packet's zone              │
│  ├─ Firewall: Apply zone-specific FW rules                   │
│  ├─ NAT: Zone-local SNAT/DNAT state                          │
│  └─ Conntrack: Per-zone connection tracking                  │
└──────────────────────────────────────────────────────────────┘

API Layer (Modified)
┌──────────────────────────────────────────────────────────────┐
│  LoadBalancer API (api/restapi/handler/loadbalancer.go)      │
│  ├─ Extract tenantID from JWT                                │
│  ├─ GetTenantZone(tenantID) → zone                           │
│  ├─ Validate VIP allowed for tenant                          │
│  └─ Create LB rule in tenant's zone (NOT global)             │
│                                                               │
│  Firewall API (api/restapi/handler/firewall.go)              │
│  └─ Same pattern: zone-scoped rule creation                  │
└──────────────────────────────────────────────────────────────┘
```

### Traffic Flow

```
┌──────────────────────────────────────────────────────────────┐
│  Tenant A Traffic (Zone 1)                                   │
└──────────────────────────────────────────────────────────────┘

Client → Ingress Port (VLAN 100)
  ↓
eBPF: dp_get_zone_from_port() → zone=1
  ↓
Packet metadata: xf->zone = 1
  ↓
LB Rule Lookup: Match only rules where rule->zone == 1
  ↓
Firewall: Apply zone 1 FW rules
  ↓
NAT: Zone 1 SNAT pool
  ↓
Backend: 10.0.1.1:8080 (vLLM in Tenant A's network)

┌──────────────────────────────────────────────────────────────┐
│  Tenant B Traffic (Zone 2)                                   │
└──────────────────────────────────────────────────────────────┘

Client → Ingress Port (VLAN 200)
  ↓
eBPF: dp_get_zone_from_port() → zone=2
  ↓
Packet metadata: xf->zone = 2
  ↓
LB Rule Lookup: Match only rules where rule->zone == 2
  ↓
❌ NEVER matches Tenant A's rules (different zone)
  ↓
Backend: 10.0.2.1:8080 (vLLM in Tenant B's network)
```

### Isolation Guarantees

| Attack Vector | Mitigation |
|---------------|------------|
| **Tenant A sends packets to Tenant B's VIP** | eBPF drops - zone mismatch |
| **Tenant A tries to create LB rule for Tenant B's VIP** | API rejects - VIP not in allowed list |
| **Tenant A lists Tenant B's LB rules** | API filters - only returns rules in caller's zone |
| **Tenant A deletes Tenant B's LB rule** | API rejects - resource not found in caller's zone |

---

## 💻 Implementation Details

### 1. Tenant Manager (`pkg/loxinet/tenant.go`)

```go
// pkg/loxinet/tenant.go (NEW FILE - 450 lines)

package loxinet

import (
    "errors"
    "fmt"
    "sync"
    
    tk "github.com/loxilb-io/loxilbdoc/pkg/tk"
)

// TenantManager coordinates tenant provisioning and zone mapping
type TenantManager struct {
    zones     *ZoneH              // Reference to global zone handler
    tenants   map[string]*Tenant  // tenantID → tenant metadata
    mu        sync.RWMutex        // Concurrent access protection
}

// Tenant represents a multi-tenant customer
type Tenant struct {
    ID                string
    Zone              *Zone
    ZoneNum           int
    Config            *TenantConfig
    CreatedAt         time.Time
    UpdatedAt         time.Time
}

// TenantConfig defines tenant-specific policies
type TenantConfig struct {
    // Network isolation
    AllowedVIPs       []string    // VIPs tenant can create LB rules for
    AllowedSourceIPs  []string    // Source IPs allowed to access tenant's services
    VLANs             []int       // VLANs assigned to tenant
    
    // Resource quotas (used by other Phase 0/1 features)
    MonthlyTokenLimit uint64      // Tokens per month (P1-1)
    DailyTokenLimit   uint64      // Tokens per day (P1-1)
    MaxGPUMemoryGB    float64     // GPU VRAM quota (P1-4)
    
    // Operational settings
    EnableAuditLog    bool        // Log all tenant actions (P1-2)
    RequireMTLS       bool        // Enforce mTLS for backends (P1-3)
}

// NewTenantManager initializes the tenant manager
func NewTenantManager(zones *ZoneH) *TenantManager {
    return &TenantManager{
        zones:   zones,
        tenants: make(map[string]*Tenant),
    }
}

// CreateTenant provisions a new tenant with isolated zone
func (tm *TenantManager) CreateTenant(tenantID string, config *TenantConfig) (*Tenant, error) {
    tm.mu.Lock()
    defer tm.mu.Unlock()
    
    // Validate tenant doesn't already exist
    if _, exists := tm.tenants[tenantID]; exists {
        return nil, fmt.Errorf("tenant %s already exists", tenantID)
    }
    
    // Validate configuration
    if err := tm.validateTenantConfig(config); err != nil {
        return nil, fmt.Errorf("invalid config: %w", err)
    }
    
    // Create dedicated zone for tenant
    // Zone name = tenant ID for easy debugging
    if _, err := tm.zones.ZoneAdd(tenantID); err != nil {
        return nil, fmt.Errorf("failed to create zone: %w", err)
    }
    
    // Get zone reference
    zone, zoneNum := tm.zones.Zonefind(tenantID)
    if zone == nil {
        return nil, errors.New("zone creation failed")
    }
    
    // Create tenant object
    tenant := &Tenant{
        ID:        tenantID,
        Zone:      zone,
        ZoneNum:   zoneNum,
        Config:    config,
        CreatedAt: time.Now(),
        UpdatedAt: time.Now(),
    }
    
    // Store tenant metadata
    tm.tenants[tenantID] = tenant
    
    tk.LogIt(tk.LogInfo, "[TenantMgr] Created tenant %s with zone %d\n", 
        tenantID, zoneNum)
    
    // Apply tenant-specific policies to zone
    if err := tm.applyTenantPolicies(tenant); err != nil {
        // Rollback: delete zone
        tm.zones.ZoneDel(tenantID)
        delete(tm.tenants, tenantID)
        return nil, fmt.Errorf("failed to apply policies: %w", err)
    }
    
    return tenant, nil
}

// DeleteTenant removes tenant and associated zone
func (tm *TenantManager) DeleteTenant(tenantID string) error {
    tm.mu.Lock()
    defer tm.mu.Unlock()
    
    tenant, exists := tm.tenants[tenantID]
    if !exists {
        return fmt.Errorf("tenant %s not found", tenantID)
    }
    
    // Check if tenant has active resources
    if tm.hasActiveResources(tenant) {
        return errors.New("cannot delete tenant with active resources (LB rules, FW rules, etc.)")
    }
    
    // Delete zone
    if err := tm.zones.ZoneDel(tenantID); err != nil {
        return fmt.Errorf("failed to delete zone: %w", err)
    }
    
    // Remove tenant metadata
    delete(tm.tenants, tenantID)
    
    tk.LogIt(tk.LogInfo, "[TenantMgr] Deleted tenant %s\n", tenantID)
    
    return nil
}

// GetTenantZone retrieves zone for tenant (used by API handlers)
func (tm *TenantManager) GetTenantZone(tenantID string) (*Zone, error) {
    tm.mu.RLock()
    defer tm.mu.RUnlock()
    
    tenant, exists := tm.tenants[tenantID]
    if !exists {
        return nil, fmt.Errorf("tenant %s not found", tenantID)
    }
    
    return tenant.Zone, nil
}

// GetTenant retrieves full tenant metadata
func (tm *TenantManager) GetTenant(tenantID string) (*Tenant, error) {
    tm.mu.RLock()
    defer tm.mu.RUnlock()
    
    tenant, exists := tm.tenants[tenantID]
    if !exists {
        return nil, fmt.Errorf("tenant %s not found", tenantID)
    }
    
    return tenant, nil
}

// ValidateVIPOwnership checks if tenant owns a VIP
func (tm *TenantManager) ValidateVIPOwnership(tenantID, vip string) error {
    tenant, err := tm.GetTenant(tenantID)
    if err != nil {
        return err
    }
    
    // Check if VIP is in tenant's allowed list
    for _, allowedVIP := range tenant.Config.AllowedVIPs {
        if vip == allowedVIP {
            return nil
        }
    }
    
    return fmt.Errorf("VIP %s not allowed for tenant %s", vip, tenantID)
}

// ListTenants returns all tenants (admin-only operation)
func (tm *TenantManager) ListTenants() []*Tenant {
    tm.mu.RLock()
    defer tm.mu.RUnlock()
    
    tenants := make([]*Tenant, 0, len(tm.tenants))
    for _, tenant := range tm.tenants {
        tenants = append(tenants, tenant)
    }
    
    return tenants
}

// applyTenantPolicies configures zone-specific security policies
func (tm *TenantManager) applyTenantPolicies(tenant *Tenant) error {
    zone := tenant.Zone
    config := tenant.Config
    
    // 1. Store allowed VIPs in zone metadata (for validation)
    // Note: Zone struct needs new fields (see below)
    zone.AllowedVIPs = config.AllowedVIPs
    
    // 2. Configure default-deny firewall rules
    // Only allow traffic from whitelisted source IPs
    for _, srcCIDR := range config.AllowedSourceIPs {
        // Create zone-scoped firewall rule
        fwRule := &FwRule{
            Zone:    zone,
            SrcIP:   srcCIDR,
            DstIP:   "0.0.0.0/0",  // Any destination in tenant's zone
            Action:  "allow",
        }
        
        if err := zone.Rules.AddFwRule(fwRule); err != nil {
            return fmt.Errorf("failed to add FW rule: %w", err)
        }
    }
    
    // 3. Add default deny rule (lowest priority)
    defaultDeny := &FwRule{
        Zone:    zone,
        SrcIP:   "0.0.0.0/0",
        DstIP:   "0.0.0.0/0",
        Action:  "deny",
        Priority: 1000,  // Lowest priority
    }
    zone.Rules.AddFwRule(defaultDeny)
    
    // 4. Store resource quotas (used by P0-2, P1-1, P1-4)
    zone.MonthlyTokenLimit = config.MonthlyTokenLimit
    zone.DailyTokenLimit = config.DailyTokenLimit
    zone.GPUMemoryQuotaGB = config.MaxGPUMemoryGB
    
    tk.LogIt(tk.LogInfo, "[TenantMgr] Applied policies for tenant %s (zone %d)\n", 
        tenant.ID, tenant.ZoneNum)
    
    return nil
}

// validateTenantConfig validates tenant configuration
func (tm *TenantManager) validateTenantConfig(config *TenantConfig) error {
    if len(config.AllowedVIPs) == 0 {
        return errors.New("at least one VIP must be configured")
    }
    
    if config.MonthlyTokenLimit == 0 {
        return errors.New("monthly token limit must be > 0")
    }
    
    if config.MaxGPUMemoryGB <= 0 {
        return errors.New("GPU memory quota must be > 0")
    }
    
    // Validate VIPs are valid IP addresses
    for _, vip := range config.AllowedVIPs {
        if !isValidIP(vip) {
            return fmt.Errorf("invalid VIP: %s", vip)
        }
    }
    
    return nil
}

// hasActiveResources checks if tenant has LB rules, FW rules, etc.
func (tm *TenantManager) hasActiveResources(tenant *Tenant) bool {
    zone := tenant.Zone
    
    // Check if zone has any LB rules
    if zone.Rules.GetNumLbRules() > 0 {
        return true
    }
    
    // Check if zone has any firewall rules (excluding default deny)
    if zone.Rules.GetNumFwRules() > 1 {
        return true
    }
    
    return false
}

// Helper function to validate IP addresses
func isValidIP(ip string) bool {
    // Simple validation - can be enhanced
    return net.ParseIP(ip) != nil
}
```

### 2. Zone Struct Updates (`pkg/loxinet/zone.go`)

```go
// pkg/loxinet/zone.go (MODIFY EXISTING)

type Zone struct {
    Name        string
    Num         int
    
    // NEW: Multi-tenant metadata
    AllowedVIPs       []string    // VIPs this zone can create LB rules for
    MonthlyTokenLimit uint64      // Token quota (P1-1)
    DailyTokenLimit   uint64
    GPUMemoryQuotaGB  float64     // GPU quota (P1-4)
    
    // Existing fields
    Rules       *RuleH
    Ports       *PortsH
    // ... other fields
}
```

### 3. API Handler Updates

#### LoadBalancer API (`api/restapi/handler/loadbalancer.go`)

```go
// api/restapi/handler/loadbalancer.go (MODIFY)

// ConfigPostLoadBalancer creates new LB rule (tenant-scoped)
func ConfigPostLoadBalancer(params operations.PostConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    // 1. Extract tenant ID from JWT claims
    claims, ok := principal.(*auth.JWTClaims)
    if !ok {
        tk.LogIt(tk.LogError, "[API] Invalid JWT claims\n")
        return operations.NewPostConfigLoadBalancerUnauthorized()
    }
    
    tenantID := claims.TenantID
    
    // 2. Get tenant's zone
    zone, err := mh.tenantMgr.GetTenantZone(tenantID)
    if err != nil {
        tk.LogIt(tk.LogError, "[API] Tenant %s not found: %v\n", tenantID, err)
        return operations.NewPostConfigLoadBalancerUnauthorized().
            WithPayload(&models.Error{
                Code:    401,
                Message: "Invalid tenant",
            })
    }
    
    // 3. Validate VIP ownership
    vip := *params.Attr.ServiceArguments.ExternalIP
    if err := mh.tenantMgr.ValidateVIPOwnership(tenantID, vip); err != nil {
        tk.LogIt(tk.LogWarning, "[API] Tenant %s tried to use VIP %s: %v\n", 
            tenantID, vip, err)
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: fmt.Sprintf("VIP %s not allowed for your tenant", vip),
            })
    }
    
    // 4. Create LB rule in tenant's zone (NOT global)
    ret, err := zone.Rules.AddLbRule(
        params.Attr.ServiceArguments,
        params.Attr.SecondaryIPs,
        params.Attr.SrcIPs,
        params.Attr.Endpoints,
    )
    
    if err != nil {
        tk.LogIt(tk.LogError, "[API] Failed to create LB rule for tenant %s: %v\n", 
            tenantID, err)
        return operations.NewPostConfigLoadBalancerBadRequest().
            WithPayload(&models.Error{
                Code:    400,
                Message: err.Error(),
            })
    }
    
    tk.LogIt(tk.LogInfo, "[API] Created LB rule for tenant %s (zone %d): %s\n", 
        tenantID, zone.Num, vip)
    
    return operations.NewPostConfigLoadBalancerOK()
}

// ConfigGetLoadBalancer lists LB rules (tenant-scoped)
func ConfigGetLoadBalancer(params operations.GetConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    tenantID := claims.TenantID
    
    // Get tenant's zone
    zone, err := mh.tenantMgr.GetTenantZone(tenantID)
    if err != nil {
        return operations.NewGetConfigLoadBalancerUnauthorized()
    }
    
    // List only rules in tenant's zone
    rules := zone.Rules.GetLbRules()
    
    // Convert to API response format
    response := make([]*models.LoadBalancerEntry, 0, len(rules))
    for _, rule := range rules {
        response = append(response, convertToAPIModel(rule))
    }
    
    return operations.NewGetConfigLoadBalancerOK().WithPayload(response)
}

// ConfigDeleteLoadBalancer deletes LB rule (tenant-scoped)
func ConfigDeleteLoadBalancer(params operations.DeleteConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    tenantID := claims.TenantID
    
    // Get tenant's zone
    zone, err := mh.tenantMgr.GetTenantZone(tenantID)
    if err != nil {
        return operations.NewDeleteConfigLoadBalancerUnauthorized()
    }
    
    // Delete rule ONLY if it exists in tenant's zone
    vip := *params.Attr.ServiceArguments.ExternalIP
    if err := zone.Rules.DeleteLbRule(vip); err != nil {
        // Rule not found in tenant's zone
        return operations.NewDeleteConfigLoadBalancerNotFound()
    }
    
    tk.LogIt(tk.LogInfo, "[API] Deleted LB rule for tenant %s: %s\n", tenantID, vip)
    
    return operations.NewDeleteConfigLoadBalancerOK()
}
```

### 4. Tenant Management API (New)

```go
// api/restapi/handler/tenant.go (NEW FILE)

package handler

import (
    "github.com/go-openapi/runtime/middleware"
    "github.com/loxilb-io/loxilb/api/models"
    "github.com/loxilb-io/loxilb/api/restapi/operations"
    "github.com/loxilb-io/loxilb/pkg/loxinet"
)

// ConfigPostTenant creates a new tenant
func ConfigPostTenant(params operations.PostConfigTenantParams, 
    principal interface{}) middleware.Responder {
    
    // Only admin users can create tenants
    claims := principal.(*auth.JWTClaims)
    if claims.Role != "admin" {
        return operations.NewPostConfigTenantForbidden()
    }
    
    // Parse tenant configuration
    config := &loxinet.TenantConfig{
        AllowedVIPs:       params.Attr.AllowedVips,
        AllowedSourceIPs:  params.Attr.AllowedSourceIps,
        MonthlyTokenLimit: uint64(*params.Attr.MonthlyTokenLimit),
        DailyTokenLimit:   uint64(*params.Attr.DailyTokenLimit),
        MaxGPUMemoryGB:    float64(*params.Attr.MaxGpuMemoryGb),
    }
    
    // Create tenant
    tenant, err := mh.tenantMgr.CreateTenant(*params.Attr.TenantID, config)
    if err != nil {
        return operations.NewPostConfigTenantBadRequest().
            WithPayload(&models.Error{
                Code:    400,
                Message: err.Error(),
            })
    }
    
    tk.LogIt(tk.LogInfo, "[API] Created tenant %s (zone %d)\n", 
        tenant.ID, tenant.ZoneNum)
    
    return operations.NewPostConfigTenantOK()
}

// ConfigDeleteTenant deletes a tenant
func ConfigDeleteTenant(params operations.DeleteConfigTenantParams, 
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    if claims.Role != "admin" {
        return operations.NewDeleteConfigTenantForbidden()
    }
    
    if err := mh.tenantMgr.DeleteTenant(*params.TenantID); err != nil {
        return operations.NewDeleteConfigTenantBadRequest().
            WithPayload(&models.Error{
                Code:    400,
                Message: err.Error(),
            })
    }
    
    return operations.NewDeleteConfigTenantOK()
}

// ConfigGetTenants lists all tenants (admin only)
func ConfigGetTenants(params operations.GetConfigTenantsParams, 
    principal interface{}) middleware.Responder {
    
    claims := principal.(*auth.JWTClaims)
    if claims.Role != "admin" {
        return operations.NewGetConfigTenantsForbidden()
    }
    
    tenants := mh.tenantMgr.ListTenants()
    
    // Convert to API response
    response := make([]*models.TenantEntry, 0, len(tenants))
    for _, t := range tenants {
        response = append(response, &models.TenantEntry{
            TenantID:          t.ID,
            ZoneNum:           int64(t.ZoneNum),
            AllowedVips:       t.Config.AllowedVIPs,
            MonthlyTokenLimit: int64(t.Config.MonthlyTokenLimit),
            CreatedAt:         t.CreatedAt.String(),
        })
    }
    
    return operations.NewGetConfigTenantsOK().WithPayload(response)
}
```

---

## 🧪 Testing Strategy

### Unit Tests

```go
// pkg/loxinet/tenant_test.go (NEW FILE)

package loxinet

import (
    "testing"
    
    "github.com/stretchr/testify/assert"
)

func TestTenantManager_CreateTenant(t *testing.T) {
    // Setup
    zones := NewZoneH()
    tm := NewTenantManager(zones)
    
    config := &TenantConfig{
        AllowedVIPs:       []string{"20.20.20.1", "20.20.20.2"},
        AllowedSourceIPs:  []string{"192.168.1.0/24"},
        MonthlyTokenLimit: 1000000,
        MaxGPUMemoryGB:    10.0,
    }
    
    // Test: Create tenant
    tenant, err := tm.CreateTenant("enterprise-a", config)
    
    // Assert
    assert.NoError(t, err)
    assert.NotNil(t, tenant)
    assert.Equal(t, "enterprise-a", tenant.ID)
    assert.NotNil(t, tenant.Zone)
    assert.Greater(t, tenant.ZoneNum, 0)
}

func TestTenantManager_CreateTenant_Duplicate(t *testing.T) {
    zones := NewZoneH()
    tm := NewTenantManager(zones)
    
    config := &TenantConfig{
        AllowedVIPs:       []string{"20.20.20.1"},
        MonthlyTokenLimit: 1000000,
        MaxGPUMemoryGB:    10.0,
    }
    
    // Create first tenant
    _, err := tm.CreateTenant("enterprise-a", config)
    assert.NoError(t, err)
    
    // Test: Try to create duplicate
    _, err = tm.CreateTenant("enterprise-a", config)
    
    // Assert: Should fail
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "already exists")
}

func TestTenantManager_ValidateVIPOwnership(t *testing.T) {
    zones := NewZoneH()
    tm := NewTenantManager(zones)
    
    config := &TenantConfig{
        AllowedVIPs:       []string{"20.20.20.1"},
        MonthlyTokenLimit: 1000000,
        MaxGPUMemoryGB:    10.0,
    }
    
    tm.CreateTenant("enterprise-a", config)
    
    // Test: Valid VIP
    err := tm.ValidateVIPOwnership("enterprise-a", "20.20.20.1")
    assert.NoError(t, err)
    
    // Test: Invalid VIP
    err = tm.ValidateVIPOwnership("enterprise-a", "30.30.30.1")
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "not allowed")
}

func TestTenantManager_DeleteTenant_WithActiveResources(t *testing.T) {
    zones := NewZoneH()
    tm := NewTenantManager(zones)
    
    config := &TenantConfig{
        AllowedVIPs:       []string{"20.20.20.1"},
        MonthlyTokenLimit: 1000000,
        MaxGPUMemoryGB:    10.0,
    }
    
    tenant, _ := tm.CreateTenant("enterprise-a", config)
    
    // Add LB rule to tenant's zone
    tenant.Zone.Rules.AddLbRule(/* ... */)
    
    // Test: Try to delete tenant with active resources
    err := tm.DeleteTenant("enterprise-a")
    
    // Assert: Should fail
    assert.Error(t, err)
    assert.Contains(t, err.Error(), "active resources")
}
```

### Integration Tests

```bash
#!/bin/bash
# cicd/test_multitenant_isolation.sh

set -e

LOXILB_URL="http://localhost:11111"
ADMIN_JWT=""  # Set by login

echo "=== Multi-Tenant Isolation Test ==="

# 1. Admin login
echo "[1] Admin login..."
ADMIN_JWT=$(curl -s -X POST $LOXILB_URL/auth/login \
  -d '{"username": "admin", "password": "admin123"}' | jq -r '.token')

# 2. Create Tenant A
echo "[2] Creating Tenant A..."
curl -X POST $LOXILB_URL/netlox/v1/config/tenant \
  -H "Authorization: Bearer $ADMIN_JWT" \
  -d '{
    "tenant_id": "enterprise-a",
    "allowed_vips": ["20.20.20.1", "20.20.20.2"],
    "allowed_source_ips": ["192.168.1.0/24"],
    "monthly_token_limit": 10000000,
    "max_gpu_memory_gb": 20.0
  }'

# 3. Create Tenant B
echo "[3] Creating Tenant B..."
curl -X POST $LOXILB_URL/netlox/v1/config/tenant \
  -H "Authorization: Bearer $ADMIN_JWT" \
  -d '{
    "tenant_id": "enterprise-b",
    "allowed_vips": ["30.30.30.1"],
    "allowed_source_ips": ["192.168.2.0/24"],
    "monthly_token_limit": 5000000,
    "max_gpu_memory_gb": 10.0
  }'

# 4. Create users for each tenant
echo "[4] Creating tenant users..."
# User A (operator in tenant A)
curl -X POST $LOXILB_URL/auth/users \
  -H "Authorization: Bearer $ADMIN_JWT" \
  -d '{
    "user_id": "user-a",
    "tenant_id": "enterprise-a",
    "role": "operator",
    "password": "password123"
  }'

# User B (operator in tenant B)
curl -X POST $LOXILB_URL/auth/users \
  -H "Authorization: Bearer $ADMIN_JWT" \
  -d '{
    "user_id": "user-b",
    "tenant_id": "enterprise-b",
    "role": "operator",
    "password": "password123"
  }'

# 5. Login as Tenant A user
echo "[5] Login as Tenant A user..."
JWT_A=$(curl -s -X POST $LOXILB_URL/auth/login \
  -d '{"username": "user-a", "password": "password123"}' | jq -r '.token')

# 6. Login as Tenant B user
echo "[6] Login as Tenant B user..."
JWT_B=$(curl -s -X POST $LOXILB_URL/auth/login \
  -d '{"username": "user-b", "password": "password123"}' | jq -r '.token')

# 7. Tenant A creates LB rule (SHOULD SUCCEED)
echo "[7] Tenant A creates LB rule for owned VIP..."
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -X POST $LOXILB_URL/netlox/v1/config/loadbalancer \
  -H "Authorization: Bearer $JWT_A" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp"
    },
    "endpoints": [
      {"endpointIP": "10.0.1.1", "targetPort": 8080, "weight": 1}
    ]
  }')

if [ "$HTTP_CODE" -ne 200 ]; then
  echo "❌ FAIL: Tenant A cannot create LB rule for owned VIP (HTTP $HTTP_CODE)"
  exit 1
fi
echo "✅ PASS: Tenant A created LB rule"

# 8. Tenant A tries to create LB rule for Tenant B's VIP (SHOULD FAIL)
echo "[8] Tenant A tries to create LB rule for Tenant B's VIP..."
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -X POST $LOXILB_URL/netlox/v1/config/loadbalancer \
  -H "Authorization: Bearer $JWT_A" \
  -d '{
    "serviceArguments": {
      "externalIP": "30.30.30.1",
      "port": 443,
      "protocol": "tcp"
    },
    "endpoints": [
      {"endpointIP": "10.0.1.1", "targetPort": 8080, "weight": 1}
    ]
  }')

if [ "$HTTP_CODE" -ne 403 ]; then
  echo "❌ FAIL: Tenant A should be blocked from using Tenant B's VIP (HTTP $HTTP_CODE)"
  exit 1
fi
echo "✅ PASS: Tenant A blocked from Tenant B's VIP"

# 9. Tenant B lists LB rules (should NOT see Tenant A's rules)
echo "[9] Tenant B lists LB rules..."
RULES=$(curl -s -X GET $LOXILB_URL/netlox/v1/config/loadbalancer \
  -H "Authorization: Bearer $JWT_B" | jq -r '.[].serviceArguments.externalIP')

if echo "$RULES" | grep -q "20.20.20.1"; then
  echo "❌ FAIL: Tenant B can see Tenant A's LB rules"
  exit 1
fi
echo "✅ PASS: Tenant B cannot see Tenant A's rules"

# 10. Tenant B tries to delete Tenant A's LB rule (SHOULD FAIL)
echo "[10] Tenant B tries to delete Tenant A's LB rule..."
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -X DELETE $LOXILB_URL/netlox/v1/config/loadbalancer \
  -H "Authorization: Bearer $JWT_B" \
  -d '{
    "serviceArguments": {
      "externalIP": "20.20.20.1",
      "port": 443,
      "protocol": "tcp"
    }
  }')

if [ "$HTTP_CODE" -ne 404 ]; then
  echo "❌ FAIL: Tenant B should get 404 for Tenant A's rule (HTTP $HTTP_CODE)"
  exit 1
fi
echo "✅ PASS: Tenant B cannot delete Tenant A's rule"

# 11. Cleanup
echo "[11] Cleanup..."
curl -X DELETE $LOXILB_URL/netlox/v1/config/tenant/enterprise-a \
  -H "Authorization: Bearer $ADMIN_JWT"
curl -X DELETE $LOXILB_URL/netlox/v1/config/tenant/enterprise-b \
  -H "Authorization: Bearer $ADMIN_JWT"

echo ""
echo "=== ✅ ALL TESTS PASSED ==="
echo "Multi-tenant isolation working correctly!"
```

---

## 📊 Success Metrics

| Metric | Target | Actual | Status |
|--------|--------|--------|--------|
| **Tenant Creation Latency** | <100ms | TBD | ⏳ |
| **Cross-Tenant Access Attempts Blocked** | 100% | TBD | ⏳ |
| **Zone Lookup Overhead** | <10μs | TBD | ⏳ |
| **API Validation Latency** | <1ms | TBD | ⏳ |

---

## 📚 Documentation Deliverables

1. **Operator Guide:** "Multi-Tenant Deployment Guide" (`docs/security/multi-tenant-setup.md`)
2. **API Reference:** "Tenant Management API" (`docs/api/tenant-api.md`)
3. **Troubleshooting:** "Cross-Tenant Isolation Issues" (`docs/troubleshooting/isolation.md`)

---

## 🚀 Deployment Checklist

- [ ] `pkg/loxinet/tenant.go` implemented
- [ ] `pkg/loxinet/zone.go` updated with tenant metadata
- [ ] API handlers updated (loadbalancer.go, firewall.go)
- [ ] `api/restapi/handler/tenant.go` created (tenant CRUD API)
- [ ] Unit tests passing (>90% coverage)
- [ ] Integration tests passing (all 11 scenarios)
- [ ] Documentation completed
- [ ] Code review approved
- [ ] Deployed to staging environment
- [ ] Production deployment plan approved

---

**Status:** ✅ READY FOR IMPLEMENTATION  
**Next:** P0-2 (Token Counting & Rate Limiting)

Fighting! 💪
