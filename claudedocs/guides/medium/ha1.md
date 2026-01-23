# HA1 High-Availability CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/ha1

## Overview

The **HA1** scenario tests LoxiLB's high-availability configuration using **keepalived VRRP (Virtual Router Redundancy Protocol)** to manage automatic failover between two load balancer instances. This scenario validates that traffic seamlessly switches from the MASTER to BACKUP node when the MASTER fails, ensuring service continuity.

## Network Topology

The test environment consists of 7 Docker hosts:

```
┌─────────────────────────────────────────────────────────┐
│                    User Host (user)                      │
│                   IP: 1.1.1.1/24                         │
└──────────────────┬──────────────────────────────────────┘
                   │ eth0
                   │ 1.1.1.0/24 network
                   │
        ┌──────────▼──────────┐
        │   Router (r1)       │
        │  IP: 1.1.1.254/24   │
        └──┬─────────────────┬┘
           │                 │
    ┌──────▼───────┐  ┌──────▼───────┐
    │   LLB1       │  │   LLB2       │
    │ VLAN11:      │  │ VLAN11:      │
    │11.11.11.1    │  │11.11.11.2    │
    └──┬───────────┘  └──┬───────────┘
       │    Keepalived VRRP Control
       │    VIP: 11.11.11.11
       │    VLAN ID 11 (untagged)
       └────────┬─────────────┘
                │
       ┌────────┼────────┬─────────┐
       │        │        │         │
    ┌──▼──┐ ┌──▼──┐ ┌──▼──┐  ┌──▼──┐
    │ ep1 │ │ ep2 │ │ ep3 │  │ r1  │
    │VLAN11 Backend Endpoints
    │ .3   │ .4   │ .5   │
    └──────┘ └──────┘ └──────┘
```

### Network Configuration

**User Network:** 1.1.1.0/24 (client-facing)
**Backend Network:** 11.11.11.0/24 (VLAN ID 11, untagged)
**Virtual IP (VIP):** 11.11.11.11 (managed by keepalived)

### Node Details

| Node | Role | IP Address | Function |
|------|------|------------|----------|
| **user** | Client | 1.1.1.1 | Traffic source for testing |
| **r1** | Router | 1.1.1.254, 11.11.11.254 | Network gateway |
| **llb1** | LB Primary | 11.11.11.1 | MASTER candidate |
| **llb2** | LB Secondary | 11.11.11.2 | BACKUP candidate |
| **ep1** | Backend | 11.11.11.3 | TCP Server 1 |
| **ep2** | Backend | 11.11.11.4 | TCP Server 2 |
| **ep3** | Backend | 11.11.11.5 | TCP Server 3 |

## Keepalived VRRP Configuration

### VRRP Instance Settings

```
vrrp_instance default {
    state MASTER              # Initial state
    interface vlan11          # VLAN 11 interface
    virtual_router_id 101     # VRRP instance ID
    priority 100              # Equal priority on both nodes
    advert_int 1              # 1-second advertisement interval

    authentication {
        auth_type PASS
        auth_pass 1111
    }

    virtual_ipaddress {
        11.11.11.11           # Shared VIP
    }

    notify "/etc/keepalived/notify.sh"  # State change handler
}
```

### Key VRRP Characteristics

- Both llb1 and llb2 configured with priority 100 (equal priority)
- Node with lowest IP becomes MASTER (llb1: 11.11.11.1)
- Fast failover detection: 1-second advertisement interval
- Notification handler updates LoxiLB state via REST API

### Notify Script

The notify script bridges keepalived state changes to LoxiLB:

```bash
#!/bin/bash
declare -A vip
vip["default"]="11.11.11.11"

# Notify LoxiLB API of state change
curl -X 'POST' 'http://0.0.0.0:11111/netlox/v1/config/cistate' \
  -H 'Content-Type: application/json' \
  -d '{
    "instance": "'$2'",      # Instance name (llb1/llb2)
    "state": "'$3'",         # State: MASTER or BACKUP
    "vip": "'${vip[$2]}'"    # VIP: 11.11.11.11
  }'
```

## Load Balancer Configuration

### Service Setup

Both llb1 and llb2 are configured identically:

```bash
# Service VIP: 20.20.20.1
# Protocol: TCP
# Service Port: 2020
# Backend Port: 8080
# Endpoints:
#   - 11.11.11.3:1 (ep1)
#   - 11.11.11.4:1 (ep2)
#   - 11.11.11.5:1 (ep3)
# Mode: FULLNAT (Full Network Address Translation)
```

### Route Configuration

- VIP route (20.20.20.1/32) on router pointing to 11.11.11.11
- Both LLB nodes have routes to 1.1.1.0/24 via router
- 10-second stabilization wait after setup

## Test Scenarios

### Test Case 1: Pre-Failover Validation

**Objective:** Establish baseline service operation on MASTER node

**Steps:**
1. **State Verification**
   - Query both LLB nodes via REST API
   - Verify one is MASTER, one is BACKUP
   - Expected: llb1=MASTER, llb2=BACKUP

2. **Traffic Validation**
   - Start three Node.js TCP servers on ep1, ep2, ep3
   - Send 4 iterations of 3 requests each to VIP (20.20.20.1:2020)
   - Verify round-robin load balancing across all 3 endpoints
   - Confirm each request returns expected server name

**Success Criteria:**
- State query returns valid MASTER/BACKUP states
- All 12 requests succeed
- Round-robin distribution to all 3 backends

### Test Case 2: Failover Trigger

**Objective:** Simulate MASTER node failure

**Steps:**
1. Restart keepalived container on MASTER
   ```bash
   docker restart ka_$master
   ```
2. Keepalived VRRP detects loss of MASTER advertisements
3. BACKUP automatically transitions to MASTER state

**Success Criteria:**
- Container restarts cleanly
- VRRP failover completes within 5 seconds

### Test Case 3: Post-Failover Validation

**Objective:** Verify service continuity after failover

**Steps:**
1. **State Verification**
   - Query HA states again
   - **Expected Result:** Roles REVERSED
     - Previous BACKUP is now MASTER
     - Previous MASTER is now BACKUP

2. **Traffic Validation**
   - Repeat load-balancing test with same parameters
   - Verify service availability on new MASTER
   - Confirm all requests route correctly to all three endpoints

**Success Criteria:**
- States reversed correctly
- All 12 requests succeed on new MASTER
- Round-robin continues without interruption

## Test Metrics

| Phase | Test | Success Criteria | Validation |
|-------|------|-----------------|-----------|
| **Pre-Failover** | State Check | One MASTER, One BACKUP | API query returns valid states |
| **Pre-Failover** | Traffic | 12 requests all succeed | Round-robin to all 3 backends |
| **Failover** | Master Restart | Container restarts cleanly | docker restart succeeds |
| **Post-Failover** | State Check | Roles reversed | API query confirms state swap |
| **Post-Failover** | Traffic | 12 requests succeed | Round-robin continues |

## High Availability Features Tested

| Feature | Implementation | Test Coverage |
|---------|----------------|---------------|
| **VRRP Protocol** | keepalived VRRP instance | State management, election |
| **Virtual IP** | 11.11.11.11 shared between nodes | Unified access point |
| **Automatic Failover** | VRRP detection + notify script | Role switching on failure |
| **State Synchronization** | LoxiLB REST API updates | CI state reflects keepalived state |
| **Service Continuity** | Identical LB rules on both nodes | Traffic flows on either node |
| **Load Balancing** | Round-robin across 3 endpoints | Consistent distribution |
| **Fast Detection** | 1-second VRRP advertisement | Quick failover (< 5 seconds) |

## Failure Scenarios Handled

The test validates recovery from:
- **Master Node Failure:** MASTER becoming unreachable
- **Keepalived Restart:** Service restart on MASTER
- **State Transitions:** Proper VRRP state machine execution
- **Network Continuity:** Traffic survives state change without packet loss

## Expected Test Output

```
HA-1 HA state llb1-MASTER llb2-BACKUP
Master:llb1 Backup:llb2
server1 UP
server2 UP
server3 UP
HA-1 Phase-1 [OK]
HA-1 HA state llb2-MASTER llb1-BACKUP
HA-1 HA [SUCCESS]
HA-1 [OK]
```

## Critical Dependencies

- **Keepalived Version:** Must support VRRP with notification scripts
- **LoxiLB REST API:** CI state endpoint must be functional
- **Container Networking:** VLAN support and proper connectivity
- **Router Implementation:** Must forward traffic destined for VIP
- **Time Synchronization:** For VRRP advertisement timing

## Configuration Files

| File | Purpose |
|------|---------|
| `config.sh` | Environment setup and LB rule creation |
| `validation.sh` | Test execution and verification |
| `keepalived_config/keepalived.conf` | VRRP configuration |
| `keepalived_config/notify.sh` | State change notification handler |
| `rmconfig.sh` | Cleanup and teardown |

## Summary

The HA1 scenario comprehensively tests **VRRP-based high availability** for LoxiLB with:
- Automatic election of MASTER/BACKUP roles
- Fast failover detection (1-second advertisement)
- State synchronization via REST API
- Complete service continuity after failover
- Load balancing consistency across state transitions

This validates production readiness for active-passive HA deployments where a virtual IP is shared between multiple LoxiLB instances for transparent failover.
