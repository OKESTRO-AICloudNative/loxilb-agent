# IPsec Client Deployment Guide

**Document Version:** 1.0  
**Date:** 2026-01-17  
**Related:** [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) | [Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md)

---

## Overview

This guide explains how to add new IPsec client endpoints to an existing loxilb deployment **without service disruption**. The API-based approach enables hot configuration updates while existing tunnels remain active.

---

## Key Benefits: Zero-Downtime Tunnel Addition

✅ **No service restart required** - `ipsec reload` hot-reloads configuration  
✅ **Existing tunnels stay active** - traffic continues flowing through established SAs  
✅ **Automatic secrets reload** - PSK and certificates loaded dynamically  
✅ **Immediate activation** - new tunnel establishes in ~2-10 seconds  
✅ **Rollback safe** - failed additions don't affect existing tunnels

---

## Procedure: Adding a New IPsec Client Endpoint

### Step 1: Prepare Client Network Information

**Required Information:**
```yaml
Client Details:
  - Client tunnel name: "client3-to-llb"
  - Client public IP: "8.8.8.3"
  - Client private networks: ["33.33.33.0/24", "34.34.34.0/24"]
  - Authentication: PSK or Certificate
  - PSK secret: "client3-secret-key-2026!"
  - VTI mark: 101 (must be unique per tunnel)
  
Gateway Details:
  - Gateway IP: "7.7.7.1"
  - Gateway tunnel name: "llb-to-client3"
```

### Step 2: Add VTI Interface (If Using Route-Based VPN)

**On Gateway:**
```bash
# Add VTI interface with unique mark
docker exec llb1 ip link add vti101 type vti \
  key 101 \
  remote 8.8.8.3 \
  local 7.7.7.1

docker exec llb1 ip link set vti101 up
docker exec llb1 ip addr add 101.101.101.1/30 remote 101.101.101.2/30 dev vti101
docker exec llb1 sysctl -w "net.ipv4.conf.vti101.disable_policy=1"

# Add routes for client networks
docker exec llb1 ip route add 33.33.33.0/24 via 101.101.101.2 dev vti101
docker exec llb1 ip route add 34.34.34.0/24 via 101.101.101.2 dev vti101
```

**On Client:**
```bash
# Client-side VTI setup (mirror configuration)
ip link add vti101 type vti \
  key 101 \
  remote 7.7.7.1 \
  local 8.8.8.3

ip link set vti101 up
ip addr add 101.101.101.2/30 remote 101.101.101.1/30 dev vti101
sysctl -w "net.ipv4.conf.vti101.disable_policy=1"

# Add routes to gateway-protected networks
ip route add 31.31.31.0/24 via 101.101.101.1 dev vti101
ip route add 32.32.32.0/24 via 101.101.101.1 dev vti101
```

---

### Step 3: Create Tunnel via REST API

**Gateway Configuration (llb1):**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "llb-to-client3",
    "localIp": "7.7.7.1",
    "remoteIp": "8.8.8.3",
    "authMode": "psk",
    "psk": "client3-secret-key-2026!",
    "localId": "7.7.7.1",
    "remoteId": "8.8.8.3",
    "ikeVersion": "ikev2",
    "ikeEncryption": "aes256",
    "ikeIntegrity": "sha256",
    "ikeDhGroup": "modp2048",
    "ikeLifetime": 28800,
    "espEncryption": "aes128",
    "espIntegrity": "sha256",
    "espLifetime": 3600,
    "mark": 101,
    "tunnelMode": "tunnel",
    "installPolicy": true,
    "compress": false,
    "mobike": false,
    "rekey": true,
    "reauth": false,
    "selector": {
      "srcCidr": "0.0.0.0/0",
      "dstCidr": "0.0.0.0/0"
    },
    "dpd": {
      "action": "restart",
      "delay": 10,
      "timeout": 30
    }
  }'
```

**Client Configuration:**
```bash
# On strongSwan client (if using loxilb API)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "client3-to-llb",
    "localIp": "8.8.8.3",
    "remoteIp": "7.7.7.1",
    "authMode": "psk",
    "psk": "client3-secret-key-2026!",
    "localId": "8.8.8.3",
    "remoteId": "7.7.7.1",
    "ikeVersion": "ikev2",
    "ikeEncryption": "aes256",
    "ikeIntegrity": "sha256",
    "ikeDhGroup": "modp2048",
    "ikeLifetime": 28800,
    "espEncryption": "aes128",
    "espIntegrity": "sha256",
    "espLifetime": 3600,
    "mark": 101,
    "tunnelMode": "tunnel",
    "installPolicy": true,
    "compress": false,
    "mobike": false,
    "rekey": true,
    "reauth": false,
    "selector": {
      "srcCidr": "0.0.0.0/0",
      "dstCidr": "0.0.0.0/0"
    },
    "dpd": {
      "action": "restart",
      "delay": 10,
      "timeout": 30
    }
  }'
```

**Expected Response:**
```
HTTP/1.1 204 No Content
```

---

### Step 4: Verify Tunnel Establishment

**Check Tunnel Status (Gateway):**
```bash
docker exec llb1 ipsec statusall
```

**Expected Output:**
```
Security Associations (2 up, 0 connecting):
llb-to-client3[1]: ESTABLISHED 5 seconds ago, 7.7.7.1[7.7.7.1]...8.8.8.3[8.8.8.3]
llb-to-client3[1]: IKEv2 SPIs: ...
llb-to-client3{1}:  INSTALLED, TUNNEL, reqid 2, ESP SPIs: ...
llb-to-client3{1}:  AES_CBC_128/HMAC_SHA2_256_128, 0 bytes_i, 0 bytes_o
llb-to-client3{1}:   0.0.0.0/0 === 0.0.0.0/0

llb1-to-llb2[13]: ESTABLISHED 71 minutes ago, ... (existing tunnel, still active)
```

**Key Indicators:**
- `2 up, 0 connecting` - both tunnels active
- New tunnel shows `ESTABLISHED` state
- **Existing tunnel timestamp unchanged** - proves no disruption

---

### Step 5: Test Connectivity

**From Client to Gateway-Protected Network:**
```bash
# Ping test
ping -c 3 31.31.31.1

# TCP test
curl http://20.20.20.1:2020
```

**Monitor Traffic on Gateway:**
```bash
docker exec llb1 ip -s xfrm state
```

**Expected Output:**
```
src 7.7.7.1 dst 8.8.8.3
  proto esp spi 0xc888dc40 reqid 2 mode tunnel
  replay-window 0 seq 0x00000000 flag af-unspec
  auth-trunc hmac(sha256) 0x... 256
  enc cbc(aes) 0x... 128
  anti-replay context: seq 0x0, oseq 0x32, bitmap 0x00000000
  lifetime current:
    12340 bytes, 154 packets          <--- Traffic flowing
```

---

## Seamless Operation Details

### What Happens During Tunnel Addition?

**Timeline:**
```
T+0ms:   API call received
T+10ms:  Config file generated (/etc/ipsec.d/loxilb/llb-to-client3.conf)
T+20ms:  Secrets file updated (/etc/ipsec.secrets)
T+50ms:  ipsec reload executed (hot reload)
T+150ms: ipsec rereadsecrets executed (async, after API returns 204)
T+2s:    IKE_SA_INIT exchange begins
T+4s:    IKE_AUTH completed, tunnel ESTABLISHED
T+6s:    ESP SAs installed, traffic flows
```

**Existing Tunnels:**
- ✅ **IKE SAs remain active** - no re-authentication
- ✅ **ESP SAs unchanged** - packet counters continue
- ✅ **Zero packet loss** - traffic never interrupted
- ✅ **No rekey triggered** - lifetimes preserved

---

## Certificate-Based Authentication

### Using Certificates Instead of PSK

**Upload Certificate (One-Time):**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "name": "gateway-cert",
    "certificate": "-----BEGIN CERTIFICATE-----\nMIID...\n-----END CERTIFICATE-----",
    "privateKey": "-----BEGIN PRIVATE KEY-----\nMIIE...\n-----END PRIVATE KEY-----"
  }'
```

**Upload CA Certificate:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/ca-certificates \
  -H "Content-Type: application/json" \
  -d '{
    "name": "company-ca",
    "certificate": "-----BEGIN CERTIFICATE-----\nMIID...\n-----END CERTIFICATE-----"
  }'
```

**Create Tunnel with Certificate Authentication:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "llb-to-client3-cert",
    "localIp": "7.7.7.1",
    "remoteIp": "8.8.8.3",
    "authMode": "cert",
    "certificateName": "gateway-cert",
    "caCertificateName": "company-ca",
    "ikeVersion": "ikev2",
    ...
  }'
```

---

## Advanced Scenarios

### Scenario 1: Adding 10 Clients Simultaneously

**Batch Script:**
```bash
#!/bin/bash
for i in {1..10}; do
  CLIENT_IP="8.8.8.$i"
  MARK=$((100 + $i))
  
  # VTI setup
  docker exec llb1 ip link add vti$MARK type vti \
    key $MARK remote $CLIENT_IP local 7.7.7.1
  docker exec llb1 ip link set vti$MARK up
  
  # Tunnel creation (runs in parallel)
  curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
    -H "Content-Type: application/json" \
    -d "{
      \"name\": \"llb-to-client$i\",
      \"localIp\": \"7.7.7.1\",
      \"remoteIp\": \"$CLIENT_IP\",
      \"mark\": $MARK,
      ...
    }" &
done
wait

echo "All 10 tunnels created. Waiting for establishment..."
sleep 10
docker exec llb1 ipsec statusall
```

**Result:** All 10 tunnels establish within 10-15 seconds, existing tunnels unaffected.

---

### Scenario 2: Client Behind NAT

**Configuration Adjustments:**
```json
{
  "name": "llb-to-nat-client",
  "localIp": "7.7.7.1",
  "remoteIp": "203.0.113.45",  // NAT public IP
  "localId": "7.7.7.1",
  "remoteId": "192.168.1.10",  // Client's private IP (identity)
  "mobike": true,              // Enable MOBIKE for NAT-T
  ...
}
```

---

### Scenario 3: Dynamic Endpoint (MOBIKE)

**For Mobile Clients with Changing IPs:**
```json
{
  "name": "llb-to-mobile-client",
  "localIp": "7.7.7.1",
  "remoteIp": "%any",          // Accept from any IP
  "localId": "gateway.example.com",
  "remoteId": "mobile@example.com",
  "mobike": true,              // Enable IP mobility
  ...
}
```

---

## Troubleshooting

### Issue 1: Tunnel Stuck in CONNECTING

**Check:**
```bash
docker exec llb1 ipsec statusall
docker exec llb1 cat /var/log/syslog | grep charon
```

**Common Causes:**
- **Firewall blocking UDP 500/4500** - open ports on both sides
- **Incorrect PSK** - verify `psk` field matches on both endpoints
- **Identity mismatch** - ensure `localId`/`remoteId` match secrets file
- **Mark collision** - use unique VTI mark for each tunnel

---

### Issue 2: Existing Tunnels Interrupted

**This should NEVER happen with API approach**. If it does:
```bash
# Check logs
docker exec llb1 journalctl -u ipsec -n 50

# Verify config syntax
docker exec llb1 ipsec checkconfig
```

**Prevention:**
- ✅ API validates config before reload
- ✅ Async secrets reload prevents blocking
- ✅ strongSwan hot-reload preserves existing SAs

---

### Issue 3: API Call Hangs

**Previously fixed with async secrets reload**. If issue recurs:
```bash
# Check loxilb logs
docker exec llb1 loxicmd get log | grep IPsec

# Manual secrets reload (temporary workaround)
docker exec llb1 ipsec rereadsecrets
```

---

## Best Practices

### 1. VTI Mark Allocation

**Recommended Strategy:**
```
Gateway-to-Gateway: marks 100-199
Gateway-to-Client:  marks 200-299
Gateway-to-Cloud:   marks 300-399
Reserved:           marks 400+
```

### 2. Tunnel Naming Convention

**Format:** `{source}-to-{destination}-{purpose}`

**Examples:**
- `llb1-to-llb2` - gateway-to-gateway
- `llb1-to-client3-office` - gateway-to-client (office)
- `llb1-to-aws-useast1` - gateway-to-cloud

### 3. Security Considerations

**PSK Management:**
- Use strong 20+ character PSKs
- Rotate PSKs quarterly
- Store in secrets manager (Vault, AWS Secrets Manager)

**Certificate Management:**
- Use 2048-bit RSA or 256-bit ECDSA keys
- Set certificate expiry to 1-2 years
- Automate renewal process

---

## Monitoring and Operations

### Health Checks

**Automated Monitoring Script:**
```bash
#!/bin/bash
# check_ipsec_health.sh

TUNNELS=$(docker exec llb1 ipsec status | grep -c "ESTABLISHED")
EXPECTED=10  # Number of configured tunnels

if [ "$TUNNELS" -ne "$EXPECTED" ]; then
  echo "WARNING: Only $TUNNELS/$EXPECTED tunnels active"
  docker exec llb1 ipsec statusall
  exit 1
fi

echo "OK: All $TUNNELS tunnels active"
```

### Statistics Collection

**Query via API:**
```bash
curl http://localhost:11111/netlox/v1/config/ipsec/stats
```

**Expected Response:**
```json
{
  "totalTunnels": 10,
  "activeSAs": 20,
  "bytesEncrypted": 1466631200,
  "bytesDecrypted": 1466629640,
  "packetsEncrypted": 36665780,
  "packetsDecrypted": 36665741,
  "lastUpdated": "2026-01-17T01:47:23Z"
}
```

---

## Summary

**Adding a new IPsec client is a simple 3-step process:**

1. **Configure VTI interface** (route setup, ~30 seconds)
2. **POST tunnel via API** (1 API call, returns immediately)
3. **Verify establishment** (`ipsec statusall`, 5-10 seconds)

**Total time:** ~60 seconds  
**Service disruption:** **ZERO** - existing tunnels remain active throughout

**Key Advantage vs Manual Configuration:**
- Manual: Edit config → restart ipsec → all tunnels reconnect (~5 minutes downtime)
- API: POST request → hot reload → only new tunnel establishes (~10 seconds, zero downtime)

---

**Next:** See [IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) for Phase 2 eBPF acceleration.
