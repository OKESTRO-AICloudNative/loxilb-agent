# cluster-intKA Clustering with Internal Keepalived CICD Scenario

ref: https://github.com/loxilb-io/loxilb/tree/main/cicd/cluster-intKA

## Overview

**cluster-intKA** is a high availability (HA) clustering test scenario for LoxiLB that validates **KeepAlived-based failover with integrated BGP routing and internal VRRP state synchronization**. The "intKA" designation indicates **internal KeepAlived** (running inside loxilb containers), making it more sophisticated than the basic ha1 scenario by adding BGP route advertisement for dynamic routing integration.

## Key Differences from HA1

| Aspect | ha1 | cluster-intKA |
|--------|-----|---------------|
| **Keepalived Location** | External (`--with-ka out`) | Internal (`--with-ka in`) |
| **BGP Integration** | No BGP | Full BGP with goBGP + Quagga |
| **Network Topology** | Simple single-router | Complex dual-router with VLANs |
| **VIP Management** | Basic VRRP virtual IP | BGP-advertised VIP with routes |
| **Service Advertisement** | No | Yes, via BGP (20.20.20.1/32) |
| **Failover Mechanism** | VRRP with external notify | VRRP + BGP state sync |

## Network Topology

```
                    [user]
                      |
                   (VLAN 1.1.1.0/24)
                      |
                    [r1] (Router 1 - Border Router)
                   /    \
          (VLAN11)      (VLAN11)
           /              \
        [llb1]          [llb2]
    (10.10.10.1)    (10.10.10.2)
   eBPF LB Master   eBPF LB Backup
        |               |
     (VLAN10)        (VLAN10)
        |               |
        \-------[r2]--------/  (Router 2 - Backend Router)
               (10.10.10.254)
              /      |       \
          (VLAN31) (VLAN32) (VLAN33)
           /         |         \
        [ep1]      [ep2]      [ep3]
  (31.31.31.1) (32.32.32.1) (33.33.33.1)
   TCP Server  TCP Server   TCP Server
```

### Network Details

**VIP (Virtual IP):** 11.11.11.11 on VLAN 11 (Management/LB control plane)
**Service IP:** 20.20.20.1 (Advertised via BGP)

**VLAN Segments:**
- **VLAN 1.1.1.0/24:** Client access network (user ↔ r1)
- **VLAN 11:** Management/control plane (LB internal state)
- **VLAN 10:** LB-to-router backend connectivity (BGP, health checks)
- **VLANs 31, 32, 33:** Isolated backend networks per endpoint

## Configuration Components

### LoxiLB Instances

Both llb1 and llb2 are initialized with internal keepalived and BGP:

```bash
spawn_docker_host --dock-type loxilb --dock-name llb1 \
  --with-bgp yes --bgp-config $(pwd)/llb1_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config

spawn_docker_host --dock-type loxilb --dock-name llb2 \
  --with-bgp yes --bgp-config $(pwd)/llb2_gobgp_config \
  --with-ka in --ka-config $(pwd)/keepalived_config
```

**Key Features:**
- Internal KeepAlived with shared config
- goBGP for BGP route advertisement
- Shared VLAN 11 for control plane communication

### BGP Configuration

**llb1 goBGP (gobgp_loxilb.yaml):**
```yaml
global:
  config:
    as: 64512
    router-id: 10.10.10.1
neighbors:
  - config:
      neighbor-address: 10.10.10.254  # r2 router
      peer-as: 64512
```

**llb2 goBGP:** Similar with router-id: 10.10.10.2

**r2 Router (Quagga bgpd.conf):**
```
router bgp 64512
bgp router-id 10.10.10.254
neighbor 10.10.10.1 remote-as 64512  # llb1
neighbor 10.10.10.2 remote-as 64512  # llb2
redistribute kernel
redistribute connected
```

**BGP Purpose:**
- Acts as route reflector
- Redistributes kernel and connected routes
- Enables service IP (20.20.20.1) advertisement

### KeepAlived Configuration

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
        11.11.11.11
    }

    notify "/etc/keepalived/notify.sh"
}
```

**Running inside loxilb containers** (in-cluster mode)
- VRRP on VLAN 11 (management plane)
- VIP: 11.11.11.11 (owned by master LB)
- notify.sh updates LoxiLB state via REST API

### Notify Script

```bash
#!/bin/bash
declare -A vip
vip["default"]="11.11.11.11"

echo $1 $2 is in $3 state vip ${vip[$2]} > /etc/shared/keepalive.state

# Sync state to LoxiLB control plane
curl -X 'POST' 'http://0.0.0.0:11111/netlox/v1/config/cistate' \
  -H 'accept: application/json' \
  -H 'Content-Type: application/json' \
  -d '{
    "instance": "'$2'",
    "state": "'$3'",
    "vip": "'${vip[$2]}'"
  }'
```

## Load Balancing Configuration

```bash
# Create LB rule on both nodes
create_lb_rule llb1 20.20.20.1 \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=fullnat \
  --bgp

create_lb_rule llb2 20.20.20.1 \
  --tcp=2020:8080 \
  --endpoints=31.31.31.1:1,32.32.32.1:1,33.33.33.1:1 \
  --mode=fullnat \
  --bgp
```

**Service Details:**
- **Service VIP:** 20.20.20.1 (external service IP)
- **Frontend Port:** 2020 (TCP)
- **Backend Port:** 8080 (on endpoints)
- **Mode:** Full NAT (source and destination address translation)
- **BGP Flag:** Enables BGP route advertisement of 20.20.20.1/32
- **Endpoints:** 3 backend servers on VLAN 31, 32, 33
- **Load Distribution:** Round-robin across three endpoints

## Test Scenarios

### Phase 1: Master Node Functionality

**Steps:**

1. **Establish HA State**
   - Wait for one node to become MASTER, other BACKUP
   - Poll `/netlox/v1/config/cistate/all` endpoint until states determined

2. **Verify BGP Connectivity**
   - Confirm both master and backup have "Estab" BGP neighbor connections
   - Check via `gobgp neigh | grep "Estab"`

3. **Validate Load Balancing on Master**
   - Start TCP servers on all three endpoints
   - Verify BGP service route exists on r2 router via master's IP:
     ```bash
     hexec r2 ip route list match 20.20.20.1 | grep ${llbIp[$1]}
     ```
   - Test traffic flow through VIP (20.20.20.1:2020)
   - Verify round-robin distribution across 3 servers

4. **Save LB Rules (Checkpoint)**
   ```bash
   dexec $master loxicmd save --lb
   ```

5. **Trigger Failover**
   - Kill master LB process
   - Delete llb0 interface to trigger keepalived failover
   - Restart LoxiLB with saved configuration

**Success Criteria:**
- VRRP states correctly established
- BGP sessions established on both nodes
- Service routes advertised via master's IP
- Round-robin load balancing functional

### Phase 2: Failover & Backup Node Functionality

**Steps:**

1. **Verify State Transition**
   - Wait for VRRP to promote BACKUP to MASTER
   - Validate new master has MASTER state, old master has BACKUP state

2. **Verify BGP After Failover**
   - Confirm both nodes still have established BGP connections
   - Validates BGP session resilience during failover

3. **Validate Load Balancing on New Master**
   - Re-run load balancing tests on promoted node
   - Verify round-robin functionality maintained
   - Ensure traffic flows through new master's IP

**Success Criteria:**
- States transition correctly (BACKUP → MASTER)
- BGP sessions remain stable
- Load balancing continues on new master
- Service routes updated to new master's IP

## Test Execution Flow

```
config.sh (Setup)
    ↓
[Wait 60 seconds for KeepAlived to stabilize]
    ↓
validation.sh (Phase 1)
    ↓
[Determine Master/Backup from VRRP state]
    ↓
[Verify BGP "Estab" on both nodes]
    ↓
[Run traffic validation on Master]
    ↓
[Save LB config]
    ↓
[Kill Master, force failover]
    ↓
[Wait for state transition]
    ↓
[Verify BGP "Estab" again]
    ↓
[Run traffic validation on New Master]
    ↓
rmconfig.sh (Cleanup)
```

## Critical Test Assertions

| Assertion | Purpose | Validation Method |
|-----------|---------|-------------------|
| BGP connection established | Ensures route advertisement works | `gobgp neigh \| grep "Estab"` |
| VRRP master/backup states | Ensures HA election works | REST API `/cistate/all` query |
| Service route advertised | Ensures BGP spreads LB IP | `ip route list match 20.20.20.1` |
| Traffic reaches endpoints | Ensures LB forwarding works | TCP curl to VIP:2020 |
| Round-robin distribution | Ensures load distribution | Server ID cycling (1→2→3→1) |
| Failover state transition | Ensures VRRP failover works | States switch correctly |
| BGP survives failover | Ensures control plane stability | BGP neighbors remain "Estab" |
| Backup accepts traffic | Ensures redundancy | LB rules survive, endpoints respond |

## Advanced Features Tested

### Internal KeepAlived Integration
- KeepAlived runs inside loxilb container (not external)
- State synchronization via notify script → REST API
- Shared configuration for both nodes

### BGP Route Synchronization
- Service IP (20.20.20.1) advertised via BGP
- Both master and backup maintain BGP sessions
- Router r2 receives routes from active LB node

### State Persistence
- `loxicmd save --lb` persists LB rules to disk
- Restart survives rule loss and reloads saved config
- Enables graceful failover without configuration loss

### Failover Resilience
- BGP sessions remain stable during VRRP transitions
- Service remains available on backup node
- No traffic interruption with VRRP + BGP coordination

## Network Isolation & Security

- **VLAN 11:** Management/control plane (LB internal state)
- **VLAN 10:** LB-to-router backend connectivity (BGP, health checks)
- **VLANs 31, 32, 33:** Isolated backend networks per endpoint
- **VLAN 1.1.1.0/24:** External client access network

This topology isolates data plane traffic from control plane, enabling secure and stable failover operations.

## Configuration Files

| File | Purpose |
|------|---------|
| `config.sh` | Environment setup, BGP and keepalived initialization |
| `validation.sh` | Two-phase testing: master validation + failover validation |
| `keepalived_config/keepalived.conf` | VRRP configuration |
| `keepalived_config/notify.sh` | State change notification handler |
| `llb1_gobgp_config/gobgp_loxilb.yaml` | llb1 BGP configuration |
| `llb2_gobgp_config/gobgp_loxilb.yaml` | llb2 BGP configuration |
| `quagga_config/bgpd.conf` | Router BGP configuration |
| `rmconfig.sh` | Cleanup and teardown |

## Summary

**cluster-intKA** validates a production-ready HA clustering architecture where:
- Two LoxiLB nodes maintain synchronization via internal KeepAlived + VRRP
- Service IPs are advertised via BGP for external accessibility
- Failover is automated and transparent to clients
- Load balancing rules persist across restarts
- BGP route advertisement ensures traffic reaches the active node

This scenario is more sophisticated than **ha1** because it adds BGP route advertisement, making it suitable for cloud-native and telco deployments where external routers need dynamic routing updates.
