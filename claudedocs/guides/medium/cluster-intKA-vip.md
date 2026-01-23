# cluster-intKA-vip Clustering with VIP Management CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/cluster-intKA-vip

## Overview

**cluster-intKA-vip** extends the cluster-intKA scenario by adding **Virtual IP (VIP) management and integration with BGP routing**. This scenario validates a production-ready HA load balancer cluster with automatic VIP failover and dynamic route advertisement, representing a complete enterprise-grade deployment.

## Key Enhancements Over cluster-intKA

| Feature | cluster-intKA | cluster-intKA-vip |
|---------|---------------|------------------|
| **Keepalived** | Basic HA state management | ✅ VIP management + state sync |
| **BGP Integration** | Not used | ✅ Dynamic route advertisement |
| **VIP Failover** | Manual handling | ✅ Automatic via notify.sh |
| **Network Topology** | Simplified | Complex multi-segment routing |
| **Validation** | Basic connectivity | Full LB + failover + routing |

## Network Topology

```
┌──────────────┐
│  user (h)    │  1.1.1.1/24
└──────┬───────┘
       │
   ─────────────  1.1.1.0/24
       │
    ┌──────────────────────┐
    │   r1 (router 1)      │
    │ 1.1.1.254/24         │
    │ 11.11.11.254/24 VLAN │
    └──────┬────────────────┘
           │
    ┌──────┴──────┐
    │    VLAN11   │
────┴─────────────┴──────
    │             │
┌───────────────────────────┐
│ llb1 (10.10.10.1)         │  ← MASTER (initially)
│ llb2 (10.10.10.2)         │  ← BACKUP (initially)
│ VIP: 11.11.11.11/24       │  ← Managed by Keepalived
└────────┬───────────────────┘
    VLAN10 (10.10.10.0/24)
    │
 ┌──────────────┐
 │   r2 (h)     │  Quagga BGP router
 │ 10.10.10.254 │  AS 64512
 └──────────────┘
    │
────┼─────────────────────────────
    │      VLAN10
    │
 ┌──────┬──────┬──────┐
 │ ep1  │ ep2  │ ep3  │  Endpoints
 │ 31.* │ 32.* │ 33.* │  Backend servers
 └──────┴──────┴──────┘
```

### Network Segments

- **1.1.1.0/24:** User ↔ Router1 ↔ LB cluster (mgmt)
- **11.11.11.0/24 (VLAN 11):** Internal keepalived network (VIP zone)
- **10.10.10.0/24 (VLAN 10):** LB datapath ↔ Router2 ↔ Endpoints
- **31/32/33.31.31.0/24 (VLAN 31-33):** Per-endpoint subnets

## Core Components

### Keepalived VIP Management

```conf
vrrp_instance default {
    state MASTER
    interface vlan11
    virtual_router_id 101
    priority 100
    advert_int 1

    authentication {
        auth_type PASS
        auth_pass 1111
    }

    virtual_ipaddress {
        11.11.11.11           # VIP to manage
    }

    notify "/etc/keepalived/notify.sh"
}
```

**VIP Behavior:**
- llb1 starts as MASTER → owns VIP 11.11.11.11
- llb2 starts as BACKUP → standby
- On failover: BACKUP becomes MASTER, acquires VIP
- Triggers notify.sh on state changes

### Notification Handler

```bash
#!/bin/bash
declare -A vip
vip["default"]="11.11.11.11"

curl -X 'POST' 'http://0.0.0.0:11111/netlox/v1/config/cistate' \
  -H 'Content-Type: application/json' \
  -d '{
    "instance": "'$2'",
    "state": "'$3'",
    "vip": "'${vip[$2]}'"
  }'
```

Bridges Keepalived state changes → LoxiLB control plane API

### BGP Configuration

**llb1 BGP:**
```yaml
global:
  config:
    as: 64512
    router-id: 10.10.10.1
neighbors:
  - config:
      neighbor-address: 10.10.10.254  # r2
      peer-as: 64512
```

**External Router (r2):**
```
router bgp 64512
bgp router-id 10.10.10.254
neighbor 10.10.10.1 remote-as 64512   # llb1
neighbor 10.10.10.2 remote-as 64512   # llb2
redistribute kernel
redistribute connected
```

## Configuration Process

### Phase 1: Infrastructure Setup
```bash
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-bgp yes --bgp-config llb1_gobgp_config \
  --with-ka in --ka-config keepalived_config

spawn_docker_host --dock-type loxilb --dock-name llb2 \
  --with-bgp yes --bgp-config llb2_gobgp_config \
  --with-ka in --ka-config keepalived_config
```

### Phase 2: Load Balancer Rules
```bash
create_lb_rule llb1 20.20.20.1 \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=fullnat --bgp

create_lb_rule llb2 20.20.20.1 \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=fullnat --bgp
```

### Phase 3: Wait for HA Convergence
```bash
sleep 60  # Allow Keepalived to converge and elect MASTER
```

## Validation Strategy

### Stage 1: Verify HA State Election
```bash
while : ; do
  status1=$(llb1 curl http://0.0.0.0:11111/netlox/v1/config/cistate/all)
  status2=$(llb2 curl http://0.0.0.0:11111/netlox/v1/config/cistate/all)

  if [[ $status1 == "MASTER" && $status2 == "BACKUP" ]]; then
    break
  fi
done
```

**Expected:** llb1=MASTER, llb2=BACKUP

### Stage 2: Verify BGP Connectivity
```bash
$dexec llb1 gobgp neigh | grep "Estab"
$dexec llb2 gobgp neigh | grep "Estab"
```

**Expected:** Both peers show "Established"

### Stage 3: Load Balancing on MASTER
```bash
# Check BGP route on r2
$hexec r2 ip route list match 11.11.11.11 | grep ${llbIp[$master]}

# Test traffic: user → 20.20.20.1:2020 → endpoints
# Validate round-robin: 4 iterations × 3 requests = 12 total
# Pattern: server1 → server2 → server3 → server1...
```

### Stage 4: Simulate Failover
```bash
$dexec $master loxicmd save --lb     # Save state
docker exec $master kill -9 $pid     # Kill LoxiLB
docker exec $master ip link del llb0 # Remove interface
docker exec -dt $master /root/loxilb-io/loxilb/loxilb $opts
sleep 5
```

**Expected:**
- Keepalived detects llb1 failure
- llb2 transitions to MASTER
- VIP 11.11.11.11 now on llb2
- BGP updates r2 with new route

### Stage 5: Load Balancing on NEW MASTER
```bash
# Same validation as Stage 3, but on promoted node
# Verify: BGP route updated, backends respond, LB continues
```

## Failover & VIP Management Flow

```
NORMAL STATE (MASTER):
  llb1 owns VIP 11.11.11.11
    ↓
  llb1 advertises 20.20.20.1 via BGP
  r2 learns: 20.20.20.1 via 10.10.10.1

FAILURE DETECTION:
  Keepalived on llb2 misses advertisements
  (3-4 second timeout)

FAILOVER TRANSITION:
  llb2 becomes MASTER
  llb2 acquires VIP 11.11.11.11
  notify.sh → LoxiLB API: state=MASTER

ROUTE UPDATE:
  llb2 advertises 20.20.20.1 via BGP
  r2 updates: 20.20.20.1 now via 10.10.10.2
```

## Test Validation

**Expected Test Operations:**
1. Deploy topology + LB rules + Keepalived
2. Verify VRRP state (MASTER/BACKUP)
3. Verify BGP sessions established
4. Test LB on master (round-robin validation)
5. Save master config
6. Trigger failover (kill master)
7. Verify state transition
8. Verify BGP sessions maintained
9. Test LB on new master

**Success Criteria:**
- ✅ HA states correctly established
- ✅ BGP sessions stable
- ✅ VIP ownership transfers
- ✅ Service routes update automatically
- ✅ Load balancing continues seamlessly
- ✅ No traffic interruption

## Why This Scenario is Important

1. **VIP Management:** Automatic Virtual IP ownership through Keepalived
2. **BGP Integration:** Dynamic route updates on failover (cloud-native critical)
3. **State Persistence:** Save/restore of LB rules across failover
4. **Production Readiness:** Fully functional HA load balancer cluster
5. **Automatic Failover:** Zero manual intervention required

## Configuration Files

| File | Purpose |
|------|---------|
| `config.sh` | Deploy topology + LB rules + Keepalived |
| `validation.sh` | Test HA, BGP, LB, failover, recovery |
| `keepalived.conf` | VRRP config with VIP 11.11.11.11 |
| `notify.sh` | Keepalived → LoxiLB API bridge |
| `llb1/llb2_gobgp_config` | BGP advertisement setup |
| `quagga_config/bgpd.conf` | External router BGP peer |
| `rmconfig.sh` | Cleanup infrastructure |

## Summary

**cluster-intKA-vip** is a comprehensive test scenario validating a **production-grade HA load balancer cluster with VIP management and BGP routing**. It extends basic keepalived HA with:
- Automatic VIP failover
- Dynamic BGP route advertisement
- State persistence across failover
- Full service continuity during node failures

This scenario is essential for validating LoxiLB's suitability in enterprise Kubernetes and telco environments where automatic failover and minimal downtime are critical requirements.
