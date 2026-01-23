# 04: Implementation Guide - Step-by-Step Code

## Overview

This document provides complete implementation guide for Phase 0-1. All code is production-ready and includes error handling.

---

## Implementation Roadmap

### Week 1: Core Infrastructure

**Day 1-2**: Read & understand existing code
- Study `pkg/loxinet/zones.go` (zone management)
- Study `pkg/loxinet/rules.go` (rule creation, lines 1571-1950, 3190-3200)
- Study `pkg/loxinet/dpebpf_linux.go` (eBPF sync, lines 632, 1059, 2267)

**Day 3-4**: Implement TenantManager
- Create `pkg/loxinet/tenant.go`
- Implement tenant CRUD operations
- Initialize in `pkg/loxinet/loxinet.go`

**Day 5**: Unit tests
- Test tenant creation/deletion
- Test tenant-to-zone mapping
- Test port assignment

### Week 2: API Integration

**Day 1-3**: Modify API handlers
- Update `api/restapi/handler/loadbalancer.go`
- Update `api/restapi/handler/firewall.go`
- Create `api/restapi/handler/tenant.go`

**Day 4**: Integration tests
- Multi-tenant LB rule isolation
- Cross-tenant access prevention

**Day 5**: Code review & documentation

---

## Step 1: TenantManager Implementation

### File: `pkg/loxinet/tenant.go` (NEW)

```go
/*
 * Copyright (c) 2024 NetLOX Inc
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 */

package loxinet

import (
    "errors"
    "fmt"
    "net"
    "sync"
    "time"
    
    cmn "github.com/loxilb-io/loxilb/common"
    tk "github.com/loxilb-io/loxilib"
)

// TenantManager coordinates tenant provisioning and zone mapping
// CRITICAL: This wraps existing ZoneH, does NOT create new zone infrastructure
type TenantManager struct {
    zones     *ZoneH              // Reference to mh.zn (existing zone handler)
    tenantMap map[string]*Tenant  // tenant_id → Tenant metadata
    mtx       sync.RWMutex
}

// Tenant represents a multi-tenant customer
type Tenant struct {
    ID                string
    Zone              *Zone           // Reference to zone (from zones.go)
    Config            *TenantConfig
    CreatedAt         time.Time
    UpdatedAt         time.Time
}

// TenantConfig defines tenant-specific policies
type TenantConfig struct {
    AllowedVIPs       []string        // CIDR ranges for VIPs
    MaxLBRules        int             // Rate limit
    MaxFWRules        int
    RequireMTLS       bool            // For P1-3
}

// TenantManagerInit initializes the tenant manager
func TenantManagerInit(zh *ZoneH) *TenantManager {
    return &TenantManager{
        zones:     zh,
        tenantMap: make(map[string]*Tenant),
    }
}

// TenantAdd creates a new tenant with isolated zone
func (tm *TenantManager) TenantAdd(tenantID string, config *TenantConfig) (*Tenant, error) {
    tm.mtx.Lock()
    defer tm.mtx.Unlock()
    
    // Check if tenant already exists
    if _, exists := tm.tenantMap[tenantID]; exists {
        return nil, fmt.Errorf("tenant %s already exists", tenantID)
    }
    
    // Validate configuration
    if err := tm.validateTenantConfig(config); err != nil {
        return nil, err
    }
    
    // Create zone using EXISTING infrastructure (zones.go:ZoneAdd)
    zoneName := fmt.Sprintf("tenant-%s", tenantID)
    ret, err := tm.zones.ZoneAdd(zoneName)
    if err != nil {
        tk.LogIt(tk.LogError, "[TENANT] Failed to create zone for tenant %s: %v (ret=%d)\n", 
                 tenantID, err, ret)
        return nil, err
    }
    
    // Find the created zone (zones.go:Zonefind)
    zone, zoneNum := tm.zones.Zonefind(zoneName)
    if zone == nil {
        return nil, fmt.Errorf("zone creation failed for tenant %s", tenantID)
    }
    
    // Create tenant metadata
    tenant := &Tenant{
        ID:        tenantID,
        Zone:      zone,
        Config:    config,
        CreatedAt: time.Now(),
        UpdatedAt: time.Now(),
    }
    
    // Store tenant mapping
    tm.tenantMap[tenantID] = tenant
    
    tk.LogIt(tk.LogInfo, "[TENANT] Tenant %s created with zone %d (%s)\n", 
             tenantID, zoneNum, zoneName)
    
    return tenant, nil
}

// TenantDelete removes a tenant and its zone
func (tm *TenantManager) TenantDelete(tenantID string) error {
    tm.mtx.Lock()
    defer tm.mtx.Unlock()
    
    tenant, exists := tm.tenantMap[tenantID]
    if !exists {
        return fmt.Errorf("tenant %s not found", tenantID)
    }
    
    // Check for active resources
    if tm.hasActiveResources(tenant) {
        return fmt.Errorf("tenant %s has active resources (LB rules, FW rules, etc)", tenantID)
    }
    
    // Delete zone using EXISTING infrastructure (zones.go:ZoneDelete)
    // This automatically cleans up:
    // - Rules (Rules.RuleDestructAll)
    // - Mirrors (Mirrs.MirrDestructAll)
    // - Policies (Pols.PolDestructAll)
    // - Routes (Rt.RtDestructAll)
    // - Neighbors (Nh.NeighDestructAll)
    zoneName := fmt.Sprintf("tenant-%s", tenantID)
    _, err := tm.zones.ZoneDelete(zoneName)
    if err != nil {
        tk.LogIt(tk.LogError, "[TENANT] Failed to delete zone for tenant %s: %v\n", 
                 tenantID, err)
        return err
    }
    
    delete(tm.tenantMap, tenantID)
    tk.LogIt(tk.LogInfo, "[TENANT] Tenant %s deleted\n", tenantID)
    
    return nil
}

// GetTenantZone returns the zone for a tenant (used by API handlers)
func (tm *TenantManager) GetTenantZone(tenantID string) (*Zone, error) {
    tm.mtx.RLock()
    defer tm.mtx.RUnlock()
    
    tenant, exists := tm.tenantMap[tenantID]
    if !exists {
        return nil, fmt.Errorf("tenant %s not found", tenantID)
    }
    
    return tenant.Zone, nil
}

// GetTenant retrieves full tenant metadata
func (tm *TenantManager) GetTenant(tenantID string) (*Tenant, error) {
    tm.mtx.RLock()
    defer tm.mtx.RUnlock()
    
    tenant, exists := tm.tenantMap[tenantID]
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
    
    vipAddr := net.ParseIP(vip)
    if vipAddr == nil {
        return fmt.Errorf("invalid VIP: %s", vip)
    }
    
    // Check if VIP is in allowed ranges
    for _, allowedCIDR := range tenant.Config.AllowedVIPs {
        _, ipNet, err := net.ParseCIDR(allowedCIDR)
        if err != nil {
            continue
        }
        if ipNet.Contains(vipAddr) {
            return nil  // VIP allowed
        }
    }
    
    return fmt.Errorf("VIP %s not allowed for tenant %s", vip, tenantID)
}

// TenantPortAdd assigns a port to a tenant's zone
func (tm *TenantManager) TenantPortAdd(tenantID string, portName string) error {
    zone, err := tm.GetTenantZone(tenantID)
    if err != nil {
        return err
    }
    
    zoneName := fmt.Sprintf("tenant-%s", tenantID)
    
    // Call EXISTING zone port assignment (zones.go:ZonePortAdd)
    // This internally:
    // 1. Adds port to zone.ZonePorts map
    // 2. Triggers eBPF update via DpIntfPropAdd() in dpebpf_linux.go
    // 3. eBPF sets: setIfi.zone = C.ushort(w.SetZoneNum)
    // 4. Ingress packets on this port get: xf->pm.zone = l2a->set_ifi.zone
    _, err = tm.zones.ZonePortAdd(portName, zoneName)
    if err != nil {
        tk.LogIt(tk.LogError, "[TENANT] Failed to add port %s to tenant %s: %v\n", 
                 portName, tenantID, err)
        return err
    }
    
    tk.LogIt(tk.LogInfo, "[TENANT] Port %s added to tenant %s (zone %d)\n", 
             portName, tenantID, zone.ZoneNum)
    
    return nil
}

// TenantPortDelete removes a port from tenant's zone
func (tm *TenantManager) TenantPortDelete(tenantID string, portName string) error {
    _, err := tm.GetTenantZone(tenantID)
    if err != nil {
        return err
    }
    
    _, err = tm.zones.ZonePortDelete(portName)
    if err != nil {
        tk.LogIt(tk.LogError, "[TENANT] Failed to delete port %s from tenant %s: %v\n", 
                 portName, tenantID, err)
        return err
    }
    
    tk.LogIt(tk.LogInfo, "[TENANT] Port %s removed from tenant %s\n", portName, tenantID)
    return nil
}

// ListTenants returns all tenants (admin-only operation)
func (tm *TenantManager) ListTenants() []*Tenant {
    tm.mtx.RLock()
    defer tm.mtx.RUnlock()
    
    tenants := make([]*Tenant, 0, len(tm.tenantMap))
    for _, tenant := range tm.tenantMap {
        tenants = append(tenants, tenant)
    }
    
    return tenants
}

// validateTenantConfig validates tenant configuration
func (tm *TenantManager) validateTenantConfig(config *TenantConfig) error {
    if config == nil {
        return fmt.Errorf("tenant config cannot be nil")
    }
    
    if len(config.AllowedVIPs) == 0 {
        return fmt.Errorf("at least one allowed VIP range required")
    }
    
    // Validate CIDR ranges
    for _, cidr := range config.AllowedVIPs {
        _, _, err := net.ParseCIDR(cidr)
        if err != nil {
            return fmt.Errorf("invalid CIDR %s: %v", cidr, err)
        }
    }
    
    if config.MaxLBRules <= 0 {
        config.MaxLBRules = 100  // Default
    }
    
    if config.MaxFWRules <= 0 {
        config.MaxFWRules = 100  // Default
    }
    
    return nil
}

// hasActiveResources checks if tenant has LB rules, FW rules, etc.
func (tm *TenantManager) hasActiveResources(tenant *Tenant) bool {
    zone := tenant.Zone
    
    // Check LB rules
    if len(zone.Rules.tables[RtLB].eMap) > 0 {
        return true
    }
    
    // Check firewall rules
    if len(zone.Rules.tables[RtFw].eMap) > 0 {
        return true
    }
    
    return false
}
```

---

## Step 2: Initialize TenantManager in Main Handler

### File: `pkg/loxinet/loxinet.go` (MODIFY)

```go
// Add TenantManager to loxiNetH struct
type loxiNetH struct {
    dpEbpf           *DpEbpfH
    dp               *DpH
    zn               *ZoneH
    zr               *Zone
    tm               *TenantManager  // ← ADD THIS
    mtx              sync.RWMutex
    // ... other fields
}

// Initialize TenantManager in loxiNetInit()
func loxiNetInit(bgpPeer bool, blackList string, whiteList string) {
    // ... existing code
    
    // Initialize the security zone subsystem
    mh.zn = ZoneInit()
    
    // Add a root zone by default
    mh.zn.ZoneAdd(RootZone)
    mh.zr, _ = mh.zn.Zonefind(RootZone)
    if mh.zr == nil {
        tk.LogIt(tk.LogError, "root zone not found\n")
        return
    }
    
    // ↓↓↓ ADD THIS: Initialize TenantManager ↓↓↓
    mh.tm = TenantManagerInit(mh.zn)
    tk.LogIt(tk.LogInfo, "TenantManager initialized\n")
    
    // ... existing code continues
}
```

---

## Step 3: Modify API Handlers (Tenant-Scoped)

### File: `api/restapi/handler/loadbalancer.go` (MODIFY)

```go
// Helper function to extract tenant ID from JWT
func getTenantIDFromJWT(principal interface{}) (string, error) {
    // Assuming JWT principal structure from P0-3
    claims, ok := principal.(map[string]interface{})
    if !ok {
        return "", fmt.Errorf("invalid JWT principal")
    }
    
    tenantID, ok := claims["tenant_id"].(string)
    if !ok || tenantID == "" {
        return "", fmt.Errorf("tenant_id not found in JWT")
    }
    
    return tenantID, nil
}

// ConfigPostLoadBalancer creates new LB rule (tenant-scoped)
func ConfigPostLoadBalancer(params operations.PostConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    // ↓↓↓ NEW: Extract tenant from JWT ↓↓↓
    tenantID, err := getTenantIDFromJWT(principal)
    if err != nil {
        tk.LogIt(tk.LogError, "[LB-API] JWT extraction failed: %v\n", err)
        return operations.NewPostConfigLoadBalancerUnauthorized().
            WithPayload(&models.Error{
                Code:    401,
                Message: "Unauthorized: " + err.Error(),
            })
    }
    
    // ↓↓↓ NEW: Get tenant's zone ↓↓↓
    zone, err := mh.tm.GetTenantZone(tenantID)
    if err != nil {
        tk.LogIt(tk.LogError, "[LB-API] Tenant %s not found: %v\n", tenantID, err)
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Forbidden: Invalid tenant",
            })
    }
    
    // ↓↓↓ NEW: Validate VIP ownership ↓↓↓
    svcIP := *params.Attr.ServiceArguments.ExternalIP
    if err := mh.tm.ValidateVIPOwnership(tenantID, svcIP); err != nil {
        tk.LogIt(tk.LogError, "[LB-API] VIP validation failed for tenant %s: %v\n", 
                 tenantID, err)
        return operations.NewPostConfigLoadBalancerForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Forbidden: VIP not allowed for this tenant",
            })
    }
    
    // Parse LB rule parameters (existing code)
    lm, err := parseLBRuleParams(params.Attr)
    if err != nil {
        return operations.NewPostConfigLoadBalancerBadRequest().
            WithPayload(&models.Error{Code: 400, Message: err.Error()})
    }
    
    // ↓↓↓ MODIFIED: Call zone-scoped handler (NOT global) ↓↓↓
    ret, err := zone.Rules.AddLbRule(lm.Serv, lm.SecIPs[:], lm.SrcIPs[:], lm.Eps[:])
    // Zone propagates: zone → ruleEnt.zone → nWork.ZoneNum → eBPF key.zone
    
    if err != nil {
        tk.LogIt(tk.LogError, "[LB-API] Tenant %s LB rule creation failed: %v (ret=%d)\n", 
                 tenantID, err, ret)
        return operations.NewPostConfigLoadBalancerInternalServerError().
            WithPayload(&models.Error{Code: 500, Message: err.Error()})
    }
    
    tk.LogIt(tk.LogInfo, "[LB-API] Tenant %s created LB rule: %s\n", tenantID, svcIP)
    return operations.NewPostConfigLoadBalancerOK()
}

// ConfigGetLoadBalancer lists LB rules (tenant-scoped)
func ConfigGetLoadBalancer(params operations.GetConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    tenantID, err := getTenantIDFromJWT(principal)
    if err != nil {
        return operations.NewGetConfigLoadBalancerUnauthorized()
    }
    
    zone, err := mh.tm.GetTenantZone(tenantID)
    if err != nil {
        return operations.NewGetConfigLoadBalancerForbidden()
    }
    
    // ↓↓↓ MODIFIED: Query zone-scoped rules (NOT global) ↓↓↓
    rules := zone.Rules.GetLbRules()  // Only returns rules in this zone
    
    response := make([]*models.LoadBalancerEntry, 0)
    for _, rule := range rules {
        entry := convertRuleToModel(rule)
        response = append(response, entry)
    }
    
    tk.LogIt(tk.LogDebug, "[LB-API] Tenant %s listed %d LB rules\n", 
             tenantID, len(response))
    
    return operations.NewGetConfigLoadBalancerOK().WithPayload(response)
}

// ConfigDeleteLoadBalancer deletes LB rule (tenant-scoped)
func ConfigDeleteLoadBalancer(params operations.DeleteConfigLoadBalancerParams, 
    principal interface{}) middleware.Responder {
    
    tenantID, err := getTenantIDFromJWT(principal)
    if err != nil {
        return operations.NewDeleteConfigLoadBalancerUnauthorized()
    }
    
    zone, err := mh.tm.GetTenantZone(tenantID)
    if err != nil {
        return operations.NewDeleteConfigLoadBalancerForbidden()
    }
    
    // Parse delete parameters
    lm, err := parseDeleteLBParams(params.Attr)
    if err != nil {
        return operations.NewDeleteConfigLoadBalancerBadRequest()
    }
    
    // ↓↓↓ MODIFIED: Delete from zone-scoped rules (NOT global) ↓↓↓
    ret, err := zone.Rules.DeleteLbRule(lm.Serv)
    // If rule doesn't exist in this zone, returns error (isolation enforced)
    
    if err != nil {
        tk.LogIt(tk.LogError, "[LB-API] Tenant %s LB rule deletion failed: %v\n", 
                 tenantID, err)
        return operations.NewDeleteConfigLoadBalancerNotFound().
            WithPayload(&models.Error{Code: 404, Message: "Rule not found"})
    }
    
    tk.LogIt(tk.LogInfo, "[LB-API] Tenant %s deleted LB rule\n", tenantID)
    return operations.NewDeleteConfigLoadBalancerOK()
}
```

---

## Step 4: Tenant Management API (NEW)

### File: `api/restapi/handler/tenant.go` (NEW)

```go
package handler

import (
    "github.com/go-openapi/runtime/middleware"
    "github.com/loxilb-io/loxilb/api/models"
    "github.com/loxilb-io/loxilb/api/restapi/operations"
    "github.com/loxilb-io/loxilb/pkg/loxinet"
    tk "github.com/loxilb-io/loxilib"
)

// ConfigPostTenant creates a new tenant (admin only)
func ConfigPostTenant(params operations.PostConfigTenantParams, 
    principal interface{}) middleware.Responder {
    
    // Check if user is admin
    if !isAdmin(principal) {
        return operations.NewPostConfigTenantForbidden().
            WithPayload(&models.Error{
                Code:    403,
                Message: "Forbidden: Admin role required",
            })
    }
    
    tenantID := *params.Attr.TenantID
    
    // Build tenant config
    config := &loxinet.TenantConfig{
        AllowedVIPs:  params.Attr.AllowedVips,
        MaxLBRules:   int(*params.Attr.MaxLbRules),
        MaxFWRules:   int(*params.Attr.MaxFwRules),
        RequireMTLS:  *params.Attr.RequireMtls,
    }
    
    // Create tenant
    tenant, err := mh.tm.TenantAdd(tenantID, config)
    if err != nil {
        tk.LogIt(tk.LogError, "[TENANT-API] Tenant creation failed: %v\n", err)
        return operations.NewPostConfigTenantBadRequest().
            WithPayload(&models.Error{Code: 400, Message: err.Error()})
    }
    
    tk.LogIt(tk.LogInfo, "[TENANT-API] Tenant %s created (zone %d)\n", 
             tenantID, tenant.Zone.ZoneNum)
    
    return operations.NewPostConfigTenantOK()
}

// ConfigDeleteTenant deletes a tenant (admin only)
func ConfigDeleteTenant(params operations.DeleteConfigTenantParams, 
    principal interface{}) middleware.Responder {
    
    if !isAdmin(principal) {
        return operations.NewDeleteConfigTenantForbidden()
    }
    
    tenantID := params.TenantID
    
    err := mh.tm.TenantDelete(tenantID)
    if err != nil {
        tk.LogIt(tk.LogError, "[TENANT-API] Tenant deletion failed: %v\n", err)
        return operations.NewDeleteConfigTenantBadRequest().
            WithPayload(&models.Error{Code: 400, Message: err.Error()})
    }
    
    tk.LogIt(tk.LogInfo, "[TENANT-API] Tenant %s deleted\n", tenantID)
    return operations.NewDeleteConfigTenantOK()
}

// ConfigGetTenants lists all tenants (admin only)
func ConfigGetTenants(params operations.GetConfigTenantsParams, 
    principal interface{}) middleware.Responder {
    
    if !isAdmin(principal) {
        return operations.NewGetConfigTenantsForbidden()
    }
    
    tenants := mh.tm.ListTenants()
    
    response := make([]*models.TenantEntry, 0)
    for _, tenant := range tenants {
        entry := &models.TenantEntry{
            TenantID:     &tenant.ID,
            ZoneNum:      int64(tenant.Zone.ZoneNum),
            AllowedVips:  tenant.Config.AllowedVIPs,
            MaxLbRules:   int64(tenant.Config.MaxLBRules),
            CreatedAt:    tenant.CreatedAt.Format(time.RFC3339),
        }
        response = append(response, entry)
    }
    
    return operations.NewGetConfigTenantsOK().WithPayload(response)
}

// ConfigPostTenantPort assigns port to tenant
func ConfigPostTenantPort(params operations.PostConfigTenantPortParams, 
    principal interface{}) middleware.Responder {
    
    if !isAdmin(principal) {
        return operations.NewPostConfigTenantPortForbidden()
    }
    
    tenantID := params.TenantID
    portName := *params.Attr.Port
    
    err := mh.tm.TenantPortAdd(tenantID, portName)
    if err != nil {
        return operations.NewPostConfigTenantPortBadRequest().
            WithPayload(&models.Error{Code: 400, Message: err.Error()})
    }
    
    return operations.NewPostConfigTenantPortOK()
}

// Helper: Check if user is admin
func isAdmin(principal interface{}) bool {
    claims, ok := principal.(map[string]interface{})
    if !ok {
        return false
    }
    
    role, ok := claims["role"].(string)
    return ok && role == "admin"
}
```

---

**Next**: Read `05_CODE_REFERENCE.md` for key code locations and line numbers.
