# IPsec High Availability (HA) Deployment Guide

**Version:** 1.0  
**Date:** 2026-01-16  
**Audience:** DevOps, Network Engineers, Solution Architects

---

## Executive Summary

This guide describes how to deploy **High Availability (HA) for LoxiLB with IPsec** in bare-metal environments. LoxiLB supports **active-backup** and **active-active** HA modes using:

1. **keepalived + VRRP** - Virtual IP failover (active-backup)
2. **XSync Protocol** - Connection tracking state synchronization (active-active)
3. **BFD (Bidirectional Forwarding Detection)** - Fast failure detection
4. **IPsec State Management** - Automatic IPsec tunnel failover

**Key Benefits:**
- **Sub-second failover** - VRRP detects failure in 1-3 seconds
- **Hitless failover** - Active connections maintained via XSync
- **IPsec tunnel persistence** - strongSwan tunnels automatically re-establish
- **No SPOF** - Dual LoxiLB instances for redundancy

---

## Table of Contents

1. [HA Architecture Overview](#1-ha-architecture-overview)
2. [HA Modes](#2-ha-modes)
3. [Configuration Patterns](#3-configuration-patterns)
4. [IPsec HA Specifics](#4-ipsec-ha-specifics)
5. [Deployment Scenarios](#5-deployment-scenarios)
6. [Testing and Validation](#6-testing-and-validation)
7. [Troubleshooting](#7-troubleshooting)

---

## 1. HA Architecture Overview

### 1.1 LoxiLB HA Components

```
┌─────────────────────────────────────────────────────────────────┐
│                    LoxiLB HA Architecture                       │
└─────────────────────────────────────────────────────────────────┘

┌──────────────────┐                          ┌──────────────────┐
│   LoxiLB-1       │                          │   LoxiLB-2       │
│  (MASTER)        │◄────────────────────────►│  (BACKUP)        │
│                  │    XSync Protocol        │                  │
│  Components:     │   (CT State Sync)        │  Components:     │
│  ┌────────────┐  │                          │  ┌────────────┐  │
│  │keepalived  │  │  ┌────────────────────┐  │  │keepalived  │  │
│  │(VRRP)      │◄─┼──┤ Virtual IP (VIP)   │──┼─►│(VRRP)      │  │
│  └────────────┘  │  │ 11.11.11.11        │  │  └────────────┘  │
│  ┌────────────┐  │  └────────────────────┘  │  ┌────────────┐  │
│  │strongSwan  │  │                          │  │strongSwan  │  │
│  │(IPsec)     │  │  ┌────────────────────┐  │  │(IPsec)     │  │
│  └────────────┘  │  │ IPsec Tunnels      │  │  └────────────┘  │
│  ┌────────────┐  │  │ (Auto Re-establish)│  │  ┌────────────┐  │
│  │LoxiLB API  │  │  └────────────────────┘  │  │LoxiLB API  │  │
│  │(Port 11111)│  │                          │  │(Port 11111)│  │
│  └────────────┘  │  ┌────────────────────┐  │  └────────────┘  │
│  ┌────────────┐  │  │ BFD Session        │  │  ┌────────────┐  │
│  │eBPF Data   │  │  │ (Fast Failure      │  │  │eBPF Data   │  │
│  │Plane       │  │  │  Detection)        │  │  │Plane       │  │
│  └────────────┘  │  └────────────────────┘  │  └────────────┘  │
└──────────────────┘                          └──────────────────┘
       │                                              │
       └──────────────────┬───────────────────────────┘
                          │
                 ┌────────▼────────┐
                 │  Remote Peer    │
                 │  (IPsec Peer)   │
                 │  31.31.31.1     │
                 └─────────────────┘
```

### 1.2 HA State Machine

**State:** MASTER | BACKUP | FAULT | STOP

**Transitions:**
```
┌─────────────────────────────────────────────────────────────┐
│                    HA State Transitions                     │
└─────────────────────────────────────────────────────────────┘

INITIAL ────► BACKUP ────────► MASTER
                │                 │
                │                 │ (peer failure)
                │                 │
                └──────◄──────────┘
                   (peer recovery)

MASTER ────► FAULT ────► BACKUP
          (priority conflict)

* State managed by keepalived VRRP
* LoxiLB notified via /netlox/v1/config/cistate API
* IPsec tunnels re-established on MASTER transition
```

### 1.3 Key HA APIs

**1. Set HA State (called by keepalived notify script):**
```bash
POST /netlox/v1/config/cistate
{
  "instance": "default",
  "state": "MASTER",      # or "BACKUP"
  "vip": "11.11.11.11"
}
```

**2. Get HA State:**
```bash
GET /netlox/v1/config/cistate/all

Response:
{
  "Attr": [
    {
      "instance": "default",
      "state": "MASTER",
      "vip": "11.11.11.11"
    }
  ]
}
```

**3. XSync Peer Configuration (for connection tracking sync):**
```bash
# Configured via command-line flags:
--cluster-peers="192.168.1.2:12121"  # Peer LoxiLB IP:port
```

---

## 2. HA Modes

### 2.1 Mode Comparison

| Feature | Active-Backup | Active-Active |
|---------|---------------|---------------|
| **Traffic Handling** | Only MASTER processes traffic | Both process traffic |
| **VIP Management** | VRRP-managed floating VIP | BGP-managed anycast |
| **State Sync** | Optional (XSync) | Required (XSync) |
| **Failover Time** | 1-3 seconds (VRRP) | Sub-second (BGP) |
| **IPsec Tunnels** | Both maintain tunnels | Both maintain tunnels |
| **Complexity** | Low | Medium |
| **Use Case** | N2 interface (single path) | Multi-homed 5G core |

### 2.2 Mode Selection Criteria

**Choose Active-Backup if:**
- Single uplink to remote peer
- Simple deployment preferred
- 1-3 second failover acceptable
- Cost-sensitive (keepalived only)

**Choose Active-Active if:**
- Multiple uplinks available
- Sub-second failover required
- Load distribution needed
- BGP infrastructure already present

---

## 3. Configuration Patterns

### 3.1 Pattern 1: Active-Backup with keepalived (Recommended for IPsec)

**Architecture:**
```
┌─────────────────────────────────────────────────────────────┐
│              Active-Backup IPsec HA Setup                   │
└─────────────────────────────────────────────────────────────┘

Remote Peer                           LoxiLB Cluster
31.31.31.1                            VIP: 7.7.7.11
    │                                      │
    │         IPsec Tunnel                 │
    │         (to VIP 7.7.7.11)            │
    └─────────────────┬────────────────────┘
                      │
                 ┌────▼─────┐
                 │  Router  │
                 │ 7.7.7.254│
                 └────┬─────┘
                      │
        ┌─────────────┴───────────────┐
        │                             │
   ┌────▼────┐                   ┌────▼────┐
   │ LLB1    │◄────XSync────────►│ LLB2    │
   │ MASTER  │                   │ BACKUP  │
   │7.7.7.1  │                   │7.7.7.2  │
   └─────────┘                   └─────────┘
   VIP: 7.7.7.11                 VIP: 7.7.7.11
   (Active)                      (Standby)
```

**Configuration Files:**

**keepalived.conf (same on both nodes):**
```conf
# /etc/keepalived/keepalived.conf
global_defs {
   router_id loxilb_ipsec
}

vrrp_instance ipsec_ha {
    state BACKUP              # Start as BACKUP on both
    interface eth0            # WAN interface
    virtual_router_id 51
    priority 100              # Equal priority (lowest IP becomes MASTER)
    advert_int 1              # 1-second advertisements
    nopreempt                 # Don't automatically fail back
    
    authentication {
        auth_type PASS
        auth_pass your_secure_password
    }
    
    virtual_ipaddress {
        7.7.7.11/24           # VIP for IPsec tunnels
    }
    
    notify "/etc/keepalived/notify.sh"
}
```

**notify.sh (keepalived state change handler):**
```bash
#!/bin/bash
# /etc/keepalived/notify.sh

logfile=/var/log/keepalived-notify.log
exec >> $logfile 2>&1

echo "$(date): VRRP transition - Type=$1 Instance=$2 State=$3"

declare -A vip
vip["ipsec_ha"]="7.7.7.11"

# Notify LoxiLB of state change
curl -X 'POST' 'http://0.0.0.0:11111/netlox/v1/config/cistate' \
  -H 'Content-Type: application/json' \
  -d '{
    "instance": "'$2'",
    "state": "'$3'",
    "vip": "'${vip[$2]}'"
  }'

# Additional actions on state change
case $3 in
  MASTER)
    echo "$(date): Becoming MASTER - ensuring IPsec tunnels are up"
    # strongSwan will automatically try to establish tunnels
    # No manual intervention needed due to DPD (Dead Peer Detection)
    ;;
  BACKUP)
    echo "$(date): Becoming BACKUP - IPsec tunnels remain configured"
    # Tunnels stay configured but inactive
    ;;
  FAULT)
    echo "$(date): Entering FAULT state - check configuration"
    ;;
esac

exit 0
```

**LoxiLB Startup (both nodes):**
```bash
# Start LoxiLB with XSync enabled
docker run -d --privileged --net=host \
  --name loxilb \
  -v /etc/keepalived:/etc/keepalived \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="<peer_ip>:12121" \
  --bgp=false \
  --egr-hooks

# LLB1: --cluster-peers="7.7.7.2:12121"
# LLB2: --cluster-peers="7.7.7.1:12121"
```

**IPsec Configuration (strongSwan):**

Both nodes should have **identical strongSwan configuration** pointing to the **remote peer**, not to each other.

**ipsec.conf (same on both LLB1 and LLB2):**
```conf
# /etc/ipsec.conf
config setup
    charondebug="ike 2, knl 2, cfg 2, net 2, esp 2, dmn 2, mgr 2"

conn n2-tunnel
    left=7.7.7.11                  # Local VIP (managed by VRRP)
    leftsubnet=192.168.1.0/24      # Local protected network
    right=31.31.31.1               # Remote peer (NOT the other LoxiLB)
    rightsubnet=10.10.10.0/24      # Remote protected network
    
    authby=psk                     # Or certificate
    ike=aes256-sha256-modp2048!
    esp=aes256-sha256-modp2048!
    
    keyexchange=ikev2
    ikelifetime=8h
    lifetime=1h
    margintime=9m
    keyingtries=%forever
    dpdaction=restart
    dpddelay=30s
    dpdtimeout=120s
    
    auto=start                     # Auto-start tunnel
    type=tunnel
```

**Key Points:**
- Both LoxiLB nodes use **same VIP (7.7.7.11)** as `left=` address
- Remote peer (31.31.31.1) sees only the VIP, not individual node IPs
- Only MASTER node owns the VIP at any time
- DPD (Dead Peer Detection) ensures tunnels re-establish after failover

---

### 3.2 Pattern 2: Active-Active with BGP + XSync

**Architecture:**
```
┌─────────────────────────────────────────────────────────────┐
│              Active-Active IPsec HA Setup                   │
└─────────────────────────────────────────────────────────────┘

Remote Peer 1                         Remote Peer 2
31.31.31.1                            32.32.32.1
    │                                      │
    │         IPsec Tunnels                │
    │       (BGP multipath)                │
    └─────────────────┬────────────────────┘
                      │
                 ┌────▼─────┐
                 │  Router  │
                 │   (BGP)  │
                 └────┬─────┘
                      │
        ┌─────────────┴───────────────┐
        │                             │
   ┌────▼────┐                   ┌────▼────┐
   │ LLB1    │◄────XSync────────►│ LLB2    │
   │ ACTIVE  │                   │ ACTIVE  │
   │7.7.7.1  │                   │7.7.7.2  │
   └─────────┘                   └─────────┘
   Both process traffic (load distribution)
```

**Configuration:**

**LoxiLB Startup with BGP:**
```bash
docker run -d --privileged --net=host \
  --name loxilb \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="<peer_ip>:12121" \
  --bgp \
  --bgp-config=/etc/loxilb/bgp.conf
```

**BGP Configuration (gobgp):**
```yaml
# /etc/loxilb/bgp.conf
global:
  config:
    as: 64512
    router-id: 7.7.7.1          # Unique per node

neighbors:
  - config:
      neighbor-address: 7.7.7.254
      peer-as: 64501
    afi-safis:
      - config:
          afi-safi-name: ipv4-unicast
```

**IPsec Configuration (multi-peer):**
```conf
# /etc/ipsec.conf
conn n2-tunnel-peer1
    left=7.7.7.1                   # LLB1's actual IP (not VIP)
    leftsubnet=192.168.1.0/24
    right=31.31.31.1
    rightsubnet=10.10.10.0/24
    # ... same IPsec parameters ...
    auto=start

conn n2-tunnel-peer2
    left=7.7.7.1
    leftsubnet=192.168.1.0/24
    right=32.32.32.1
    rightsubnet=10.20.20.0/24
    # ... same IPsec parameters ...
    auto=start
```

**Key Difference from Active-Backup:**
- Each LoxiLB uses its **own IP** (not VIP) for IPsec
- Both nodes advertise routes via BGP
- Router load-balances across both LoxiLBs using ECMP
- XSync ensures consistent connection tracking

---

## 4. IPsec HA Specifics

### 4.1 IPsec State Persistence

**What Gets Synchronized:**

| State | XSync | Manual Config | Auto-Recover |
|-------|-------|---------------|--------------|
| **IKE SA** | ❌ | ✅ | ✅ (DPD) |
| **IPsec SA** | ❌ | ✅ | ✅ (DPD) |
| **Connection Tracking** | ✅ | ❌ | ❌ |
| **NAT State** | ✅ | ❌ | ❌ |
| **LB Rules** | ❌ | ✅ | N/A |

**Important:** strongSwan SAs are **NOT** synchronized between LoxiLB instances. Instead:
1. Both nodes have **identical strongSwan config**
2. On failover, new MASTER re-establishes tunnels via DPD
3. Connection tracking (CT) is synced via XSync for hitless failover

### 4.2 Failover Behavior

**Active-Backup Failover Timeline:**

```
Time  Event                              LLB1 (MASTER)    LLB2 (BACKUP)
────  ──────────────────────────────────  ────────────────  ────────────────
t=0   Normal operation                   VIP active        VIP standby
                                         Tunnels UP        Tunnels DOWN*
      
t=1   LLB1 failure (power loss)          💥 DEAD           Detecting...
      
t=2   VRRP timeout (no advertisements)   💥 DEAD           No heartbeat
      
t=3   LLB2 detects failure               💥 DEAD           State → MASTER
      Assumes VIP ownership                                VIP → ACTIVE
      
t=4   ARP gratuitous announcement        💥 DEAD           ARP: 7.7.7.11 = LLB2
      Router updates ARP cache                             
      
t=5   strongSwan DPD triggers            💥 DEAD           IKE rekey starts
      Remote peer detects path change                      
      
t=6   IKE SA re-established              💥 DEAD           Tunnel UP
      IPsec SA created                                     
      
t=7   Traffic flows via LLB2             💥 DEAD           🟢 ACTIVE
      
t=8   XSync restores CT state            💥 DEAD           CT entries synced
      Connections resume                                   from last sync

Total Failover Time: 5-8 seconds
  - VRRP: 1-3s (detection + VIP move)
  - strongSwan: 3-5s (DPD + IKE rekey)
  - XSync: instant (already synced)
```

\* In active-backup, BACKUP node tunnels are configured but typically DOWN until becoming MASTER.

### 4.3 Certificate-Based IPsec HA

**Challenge:** Both LoxiLB nodes need certificates, but how?

**Option 1: Shared Certificate (same cert on both nodes)**
```bash
# Upload same certificate to both LoxiLBs
curl -X POST http://llb1:11111/netlox/v1/config/ipsec/certificates \
  -d '{"name":"shared-cert", "certificate":"...", "private_key":"..."}'

curl -X POST http://llb2:11111/netlox/v1/config/ipsec/certificates \
  -d '{"name":"shared-cert", "certificate":"...", "private_key":"..."}'

# strongSwan config uses VIP in certificate's CN/SAN
# CN = 7.7.7.11
```

**Option 2: Individual Certificates with VIP SAN**
```bash
# Certificate 1 (LLB1):
#   CN: llb1.example.com
#   SAN: IP:7.7.7.1, IP:7.7.7.11 (VIP)

# Certificate 2 (LLB2):
#   CN: llb2.example.com
#   SAN: IP:7.7.7.2, IP:7.7.7.11 (VIP)

# Remote peer trusts CA that issued both certs
# Remote peer accepts connection from VIP (7.7.7.11)
```

**Option 3: Remote Peer Certificate Pinning (Production)**
```bash
# Remote peer configured to accept connections from:
#   - IP: 7.7.7.11 (VIP)
#   - Certificate: CN=loxilb-cluster.example.com
#   - SAN: IP:7.7.7.11

# Both LoxiLBs use same cert/key (shared secret)
# This is the RECOMMENDED approach for production
```

### 4.4 Tunnel Re-establishment Process

**Automatic Re-establishment (via DPD):**

```bash
# strongSwan config enables Dead Peer Detection
dpdaction=restart        # Auto-restart tunnel on failure
dpddelay=30s             # Check every 30s
dpdtimeout=120s          # Timeout after 120s

# Process:
# 1. LLB1 (MASTER) fails
# 2. LLB2 becomes MASTER, owns VIP
# 3. Remote peer sends DPD probe to 7.7.7.11 (now LLB2)
# 4. LLB2 responds (new MAC address)
# 5. Remote peer deletes old IKE SA
# 6. Remote peer initiates new IKE to 7.7.7.11 (LLB2)
# 7. Tunnel re-established
```

**Manual Tunnel Restart (if needed):**
```bash
# On new MASTER (LLB2):
$dexec llb2 ipsec restart
$dexec llb2 ipsec status
# Verify tunnels are "ESTABLISHED"
```

---

## 5. Deployment Scenarios

### 5.1 Scenario 1: 5G N2 Interface (Active-Backup)

**Requirements:**
- 2 LoxiLB nodes (bare-metal or VM)
- 1 VIP for IPsec tunnels
- keepalived + strongSwan
- XSync for CT state

**Deployment Steps:**

**Step 1: Prepare Infrastructure**
```bash
# Node 1 (LLB1):
#   WAN: 7.7.7.1/24
#   LAN: 192.168.1.1/24
#   Hostname: llb1

# Node 2 (LLB2):
#   WAN: 7.7.7.2/24
#   LAN: 192.168.1.2/24
#   Hostname: llb2

# VIP: 7.7.7.11/24
```

**Step 2: Install LoxiLB**
```bash
# On both nodes:
docker pull ghcr.io/loxilb-io/loxilb:latest

# Install keepalived
apt-get install -y keepalived

# Create notify script
cat > /etc/keepalived/notify.sh <<'EOF'
#!/bin/bash
declare -A vip
vip["ipsec_ha"]="7.7.7.11"
curl -X POST http://0.0.0.0:11111/netlox/v1/config/cistate \
  -H 'Content-Type: application/json' \
  -d '{"instance":"'$2'","state":"'$3'","vip":"'${vip[$2]}'"}'
EOF
chmod +x /etc/keepalived/notify.sh
```

**Step 3: Configure keepalived**
```bash
# /etc/keepalived/keepalived.conf (same on both)
cat > /etc/keepalived/keepalived.conf <<'EOF'
vrrp_instance ipsec_ha {
    state BACKUP
    interface eth0
    virtual_router_id 51
    priority 100
    advert_int 1
    nopreempt
    authentication {
        auth_type PASS
        auth_pass MySecretPass123
    }
    virtual_ipaddress {
        7.7.7.11/24
    }
    notify "/etc/keepalived/notify.sh"
}
EOF

systemctl restart keepalived
```

**Step 4: Start LoxiLB with XSync**
```bash
# LLB1:
docker run -d --privileged --net=host --name loxilb \
  -v /etc/keepalived:/etc/keepalived \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="7.7.7.2:12121" \
  --bgp=false --egr-hooks

# LLB2:
docker run -d --privileged --net=host --name loxilb \
  -v /etc/keepalived:/etc/keepalived \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="7.7.7.1:12121" \
  --bgp=false --egr-hooks
```

**Step 5: Upload Certificates (both nodes)**
```bash
# Upload CA certificate
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/ca-certificates \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "telco-root-ca",
    "certificate": "'"$(cat ca.crt | sed 's/$/\\n/' | tr -d '\n')"'"
  }'

# Upload device certificate (same on both nodes)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "loxilb-n2",
    "certificate": "'"$(cat loxilb.crt | sed 's/$/\\n/' | tr -d '\n')"'",
    "private_key": "'"$(cat loxilb.key | sed 's/$/\\n/' | tr -d '\n')"'"
  }'
```

**Step 6: Create IPsec Tunnel (both nodes)**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "n2-amf-tunnel",
    "local_addr": "7.7.7.11",          # VIP
    "remote_addr": "31.31.31.1",      # AMF IP
    "local_subnet": "192.168.1.0/24",
    "remote_subnet": "10.10.10.0/24",
    "auth_mode": "certificate",
    "certificate_name": "loxilb-n2",
    "remote_ca_name": "telco-root-ca",
    "ike_version": 2,
    "auto_start": true
  }'
```

**Step 7: Verify HA Status**
```bash
# Check VRRP state
ip addr show | grep 7.7.7.11
# Should show VIP on MASTER only

# Check LoxiLB HA state
curl -X GET http://localhost:11111/netlox/v1/config/cistate/all | jq
# One should be MASTER, one BACKUP

# Check IPsec tunnel
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels/all | jq
# state: "connected" on MASTER
```

**Step 8: Create Load Balancer Rules**
```bash
# On both nodes (config is synchronized):
curl -X POST http://localhost:11111/netlox/v1/config/loadbalancer \
  -H 'Content-Type: application/json' \
  -d '{
    "serviceArguments": {
      "externalIP": "192.168.1.100",
      "port": 5000,
      "protocol": "tcp",
      "mode": "fullnat"
    },
    "endpoints": [
      {"endpointIP": "10.10.10.10", "targetPort": 8080, "weight": 1},
      {"endpointIP": "10.10.10.11", "targetPort": 8080, "weight": 1}
    ]
  }'
```

---

### 5.2 Scenario 2: Multi-Site IPsec (Active-Active)

**Requirements:**
- 2 LoxiLB nodes (multi-homed)
- BGP for route advertisement
- Multiple IPsec peers
- XSync for CT state

**Deployment Steps:**

**Step 1: Configure BGP**
```yaml
# /etc/loxilb/bgp.conf (LLB1)
global:
  config:
    as: 64512
    router-id: 7.7.7.1

neighbors:
  - config:
      neighbor-address: 7.7.7.254
      peer-as: 64501

# /etc/loxilb/bgp.conf (LLB2)
global:
  config:
    as: 64512
    router-id: 7.7.7.2

neighbors:
  - config:
      neighbor-address: 7.7.7.254
      peer-as: 64501
```

**Step 2: Start LoxiLB with BGP**
```bash
# LLB1:
docker run -d --privileged --net=host --name loxilb \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="7.7.7.2:12121" \
  --bgp --bgp-config=/etc/loxilb/bgp.conf

# LLB2:
docker run -d --privileged --net=host --name loxilb \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="7.7.7.1:12121" \
  --bgp --bgp-config=/etc/loxilb/bgp.conf
```

**Step 3: Create IPsec Tunnels (each node to different peers)**
```bash
# LLB1: Tunnel to Site A
curl -X POST http://7.7.7.1:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "site-a-tunnel",
    "local_addr": "7.7.7.1",        # LLB1's own IP
    "remote_addr": "31.31.31.1",   # Site A
    "local_subnet": "192.168.0.0/16",
    "remote_subnet": "10.0.0.0/16",
    "auth_mode": "certificate",
    "certificate_name": "llb1-cert",
    "remote_ca_name": "root-ca",
    "auto_start": true
  }'

# LLB2: Tunnel to Site B
curl -X POST http://7.7.7.2:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "site-b-tunnel",
    "local_addr": "7.7.7.2",        # LLB2's own IP
    "remote_addr": "32.32.32.1",   # Site B
    "local_subnet": "192.168.0.0/16",
    "remote_subnet": "10.1.0.0/16",
    "auth_mode": "certificate",
    "certificate_name": "llb2-cert",
    "remote_ca_name": "root-ca",
    "auto_start": true
  }'
```

**Step 4: Verify BGP Advertisements**
```bash
# On router:
show ip bgp summary
show ip route bgp

# Should see:
# 192.168.0.0/16 via 7.7.7.1 and 7.7.7.2 (ECMP)
```

---

## 6. Testing and Validation

### 6.1 HA State Verification

**Test 1: Check VRRP State**
```bash
# On both nodes:
ip addr show | grep -A2 "inet 7.7.7"

# Expected:
# LLB1 (MASTER): Shows VIP 7.7.7.11
# LLB2 (BACKUP): No VIP

# Check keepalived logs
tail -f /var/log/syslog | grep -i vrrp
# Look for: "Entering MASTER STATE" or "Entering BACKUP STATE"
```

**Test 2: Check LoxiLB HA State**
```bash
# Query HA state on both nodes
curl -X GET http://7.7.7.1:11111/netlox/v1/config/cistate/all | jq
curl -X GET http://7.7.7.2:11111/netlox/v1/config/cistate/all | jq

# Expected:
# {
#   "Attr": [
#     {
#       "instance": "ipsec_ha",
#       "state": "MASTER",         # or "BACKUP"
#       "vip": "7.7.7.11"
#     }
#   ]
# }
```

**Test 3: Verify XSync Connection**
```bash
# On each node, check XSync peer connectivity
docker exec -it loxilb loxicmd get conntrack -o wide | grep -i xsync

# Or check logs:
docker logs loxilb | grep -i xsync
# Look for: "xsync peer connected"
```

### 6.2 Failover Testing

**Test 4: MASTER Node Failure**
```bash
# Step 1: Identify MASTER
master=$(curl -s http://7.7.7.1:11111/netlox/v1/config/cistate/all | \
         jq -r '.Attr[0].state')
if [[ "$master" == "MASTER" ]]; then
    master_ip="7.7.7.1"
    backup_ip="7.7.7.2"
else
    master_ip="7.7.7.2"
    backup_ip="7.7.7.1"
fi

echo "MASTER: $master_ip, BACKUP: $backup_ip"

# Step 2: Start continuous traffic
# From client to service via IPsec tunnel
while true; do
    curl -s http://192.168.1.100:5000 || echo "FAIL"
    sleep 0.5
done &
traffic_pid=$!

# Step 3: Kill MASTER node
docker stop loxilb  # on MASTER node

# Step 4: Observe failover
# Watch for:
# - BACKUP promotes to MASTER (1-3 seconds)
# - VIP moves to new MASTER
# - IPsec tunnel re-establishes (3-5 seconds)
# - Traffic resumes

# Step 5: Verify new state
sleep 10
curl -X GET http://$backup_ip:11111/netlox/v1/config/cistate/all | jq
# Should show "state": "MASTER"

# Step 6: Check IPsec tunnel status
curl -X GET http://$backup_ip:11111/netlox/v1/config/ipsec/tunnels/all | jq
# Should show "state": "connected"

# Step 7: Stop traffic test
kill $traffic_pid
```

**Test 5: Connection Tracking Sync Validation**
```bash
# Step 1: Establish connections on MASTER
for i in {1..10}; do
    curl -s http://192.168.1.100:5000 > /dev/null &
done

# Step 2: Check CT entries on MASTER
docker exec -it loxilb loxicmd get conntrack | wc -l

# Step 3: Wait for XSync (10 seconds)
sleep 15

# Step 4: Check CT entries on BACKUP
ssh backup_node "docker exec -it loxilb loxicmd get conntrack | wc -l"

# Step 5: Compare counts
# Should be similar (within 10-20% due to sync timing)
```

### 6.3 IPsec Tunnel Verification

**Test 6: Tunnel Status After Failover**
```bash
# After failover, check strongSwan status on new MASTER
docker exec -it loxilb ipsec status

# Expected output:
# Security Associations (1 up, 0 connecting):
# n2-amf-tunnel[1]: ESTABLISHED 3 seconds ago, 7.7.7.11[CN=loxilb-n2]...31.31.31.1[CN=amf]
#   n2-amf-tunnel{1}:  INSTALLED, TUNNEL, reqid 1, ESP SPIs: ...
#   n2-amf-tunnel{1}:   192.168.1.0/24 === 10.10.10.0/24

# Verify tunnel is ESTABLISHED (not CONNECTING)
```

**Test 7: Data Plane Traffic Verification**
```bash
# Send ICMP through tunnel
docker exec -it loxilb ping -c 5 10.10.10.1

# Should see:
# 5 packets transmitted, 5 received, 0% packet loss

# Check ESP packets
docker exec -it loxilb tcpdump -ni eth0 esp
# Should see ESP packets to/from 31.31.31.1
```

### 6.4 Performance Testing

**Test 8: Throughput After Failover**
```bash
# Before failover:
iperf3 -c 192.168.1.100 -p 5000 -t 30 -P 4

# During failover (trigger at t=15s):
# docker stop loxilb (on MASTER)

# After failover:
# iperf3 should recover within 5-8 seconds
# Throughput should return to 90%+ of baseline
```

---

## 7. Troubleshooting

### 7.1 Common Issues

**Issue 1: Split-Brain (Both nodes think they are MASTER)**

**Symptoms:**
```bash
# Both nodes show MASTER state
curl http://7.7.7.1:11111/netlox/v1/config/cistate/all | jq -r '.Attr[0].state'
# Output: MASTER

curl http://7.7.7.2:11111/netlox/v1/config/cistate/all | jq -r '.Attr[0].state'
# Output: MASTER
```

**Root Cause:** VRRP advertisements not reaching peer (network partition)

**Solution:**
```bash
# 1. Check network connectivity
ping -c 3 7.7.7.2  # from LLB1
ping -c 3 7.7.7.1  # from LLB2

# 2. Check VRRP multicast
tcpdump -ni eth0 vrrp
# Should see VRRP advertisements every 1 second

# 3. Restart keepalived on BACKUP node
systemctl restart keepalived

# 4. Manually set BACKUP state if needed
curl -X POST http://7.7.7.2:11111/netlox/v1/config/cistate \
  -d '{"instance":"ipsec_ha","state":"BACKUP","vip":"7.7.7.11"}'
```

---

**Issue 2: IPsec Tunnel Not Re-establishing After Failover**

**Symptoms:**
```bash
# Tunnel shows "CONNECTING" instead of "ESTABLISHED"
docker exec -it loxilb ipsec status
# n2-amf-tunnel[1]: CONNECTING...
```

**Root Cause:** Remote peer still using old IKE SA, DPD timeout not expired

**Solution:**
```bash
# 1. Force tunnel restart on new MASTER
docker exec -it loxilb ipsec restart

# 2. On remote peer, clear old IKE SA
ipsec down n2-amf-tunnel
ipsec up n2-amf-tunnel

# 3. Reduce DPD timeout in strongSwan config
# /etc/ipsec.conf
dpddelay=10s              # Reduce from 30s
dpdtimeout=30s            # Reduce from 120s

# 4. Restart strongSwan
systemctl restart strongswan-starter
```

---

**Issue 3: XSync Not Working (CT state not synchronized)**

**Symptoms:**
```bash
# Connection tracking entries differ significantly
docker exec -it loxilb loxicmd get conntrack | wc -l
# LLB1: 500 entries
# LLB2: 0 entries
```

**Root Cause:** XSync peer not reachable, or port 12121 blocked

**Solution:**
```bash
# 1. Check XSync port connectivity
nc -zv 7.7.7.2 12121  # from LLB1
nc -zv 7.7.7.1 12121  # from LLB2

# 2. Check firewall rules
iptables -L -n | grep 12121
# Add rule if needed:
iptables -A INPUT -p tcp --dport 12121 -j ACCEPT

# 3. Check LoxiLB logs for XSync errors
docker logs loxilb 2>&1 | grep -i "xsync\|peer"

# 4. Restart LoxiLB with correct peer IP
docker stop loxilb
docker run -d --privileged --net=host --name loxilb \
  ghcr.io/loxilb-io/loxilb:latest \
  --cluster-peers="<correct_peer_ip>:12121"
```

---

**Issue 4: VIP Not Moving to BACKUP After MASTER Fails**

**Symptoms:**
```bash
# MASTER failed, but BACKUP doesn't have VIP
ip addr show | grep 7.7.7.11
# (no output)
```

**Root Cause:** BACKUP node's keepalived not running, or VRRP priority issue

**Solution:**
```bash
# 1. Check keepalived status on BACKUP
systemctl status keepalived
# Should show "active (running)"

# 2. Check keepalived logs
tail -50 /var/log/syslog | grep keepalived
# Look for errors

# 3. Verify VRRP configuration
cat /etc/keepalived/keepalived.conf
# Check:
# - interface name correct (eth0)
# - virtual_router_id matches (51)
# - auth_pass matches

# 4. Restart keepalived
systemctl restart keepalived

# 5. Manually force MASTER state (emergency)
systemctl stop keepalived
ip addr add 7.7.7.11/24 dev eth0
curl -X POST http://localhost:11111/netlox/v1/config/cistate \
  -d '{"instance":"ipsec_ha","state":"MASTER","vip":"7.7.7.11"}'
```

---

### 7.2 Monitoring and Logging

**Key Metrics to Monitor:**

1. **VRRP State:**
```bash
# Keepalived log monitoring
tail -f /var/log/syslog | grep -E "VRRP|keepalived"
```

2. **LoxiLB HA State:**
```bash
# Poll HA state every 5 seconds
while true; do
    curl -s http://localhost:11111/netlox/v1/config/cistate/all | \
    jq -r '.Attr[0] | "\(.instance): \(.state)"'
    sleep 5
done
```

3. **IPsec Tunnel Status:**
```bash
# Monitor strongSwan
watch -n 5 'docker exec -it loxilb ipsec status'
```

4. **XSync Health:**
```bash
# Check XSync peer connectivity
docker logs loxilb 2>&1 | grep xsync | tail -20
```

5. **Connection Tracking:**
```bash
# Monitor CT entry count
watch -n 5 'docker exec -it loxilb loxicmd get conntrack | wc -l'
```

---

### 7.3 Recommended Monitoring Tools

**Prometheus Metrics (if enabled):**
```yaml
# /etc/prometheus/prometheus.yml
scrape_configs:
  - job_name: 'loxilb'
    static_configs:
      - targets: ['7.7.7.1:11111', '7.7.7.2:11111']
    metrics_path: /netlox/v1/metrics
```

**Grafana Dashboard Queries:**
```promql
# HA State
loxilb_ha_state{instance="ipsec_ha"}

# IPsec Tunnel Status
loxilb_ipsec_tunnel_state{tunnel="n2-amf-tunnel"}

# Connection Tracking Entries
loxilb_conntrack_entries

# XSync Peer Status
loxilb_xsync_peer_connected
```

**Alerting Rules:**
```yaml
# alert_rules.yml
groups:
  - name: loxilb_ha
    rules:
      - alert: LoxiLBHASplitBrain
        expr: count(loxilb_ha_state{state="MASTER"}) > 1
        for: 30s
        annotations:
          summary: "Split-brain detected: multiple MASTERs"
          
      - alert: LoxiLBIPsecTunnelDown
        expr: loxilb_ipsec_tunnel_state != 1
        for: 2m
        annotations:
          summary: "IPsec tunnel {{ $labels.tunnel }} is down"
          
      - alert: LoxiLBXSyncFailed
        expr: loxilb_xsync_peer_connected == 0
        for: 1m
        annotations:
          summary: "XSync peer disconnected"
```

---

## 8. Summary and Best Practices

### 8.1 Deployment Checklist

- [ ] Both LoxiLB nodes have identical strongSwan configuration
- [ ] keepalived installed and configured with notify script
- [ ] XSync enabled with `--cluster-peers` flag
- [ ] Certificates uploaded to both nodes (if using cert-based auth)
- [ ] VIP configured in VRRP and strongSwan `left=` parameter
- [ ] DPD enabled in strongSwan for fast tunnel recovery
- [ ] Load balancer rules configured identically on both nodes
- [ ] Firewall allows VRRP (IP protocol 112) and XSync (TCP 12121)
- [ ] Monitoring configured for HA state, tunnel status, and CT sync

### 8.2 Best Practices

1. **Use `nopreempt` in keepalived** - Prevents unnecessary failbacks
2. **Set DPD aggressively** - `dpddelay=10s` for fast tunnel recovery
3. **Monitor XSync health** - Ensures CT state is syncing
4. **Use shared certificates** - Simplifies certificate management in active-backup
5. **Test failover regularly** - Monthly tests prevent surprises
6. **Log keepalived transitions** - Audit state changes
7. **Use `auto=start` in strongSwan** - Tunnels auto-establish on boot
8. **Configure backup paths** - Multi-homed remote peers for resilience

### 8.3 Performance Expectations

| Metric | Target | Typical |
|--------|--------|---------|
| **Failover Time (VRRP)** | <3s | 1-2s |
| **Tunnel Re-establishment** | <5s | 3-5s |
| **Total Downtime** | <8s | 5-7s |
| **CT Sync Latency** | <10s | 5-10s |
| **XSync Overhead** | <5% | 2-3% |

---

## Related Documents

- [IPSEC_OFFLOAD_API.md](IPSEC_OFFLOAD_API.md) - REST API for tunnel and certificate management
- [IPSEC_DEPLOYMENT_PROCESS.md](IPSEC_DEPLOYMENT_PROCESS.md) - General deployment scenarios
- [CERTIFICATE_MANAGEMENT_ADDITIONS.md](CERTIFICATE_MANAGEMENT_ADDITIONS.md) - Certificate infrastructure
- [IPSEC_OFFLOAD_TESTING_PHASE1.md](IPSEC_OFFLOAD_TESTING_PHASE1.md) - Testing procedures
- [IPSEC_OFFLOAD_INDEX.md](IPSEC_OFFLOAD_INDEX.md) - Master documentation index

---

**Document Version:** 1.0  
**Last Updated:** 2026-01-16  
**Next Review:** After first production HA deployment

---

*Return to: [Documentation Index →](IPSEC_OFFLOAD_INDEX.md)*
