# Phase 1 Testing Guide: strongSwan API Integration

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Phase:** 1 - strongSwan API Integration (Weeks 1-4)  
**Related:** [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) | [API Spec](IPSEC_OFFLOAD_API.md)

---

## Overview

This testing guide covers validation for **Phase 1: strongSwan API Integration**, which focuses on:
- REST API endpoints for IPsec tunnel management
- strongSwan configuration auto-generation
- XFRM state monitoring
- Reducing configuration complexity from 50 lines → 10 lines

**Goal:** Verify that IPsec tunnels can be created, monitored, and deleted via REST API with automatic strongSwan configuration.

---

## Test Environment Setup

### Prerequisites

**Hardware Requirements:**
- 2 VMs or bare-metal servers (for tunnel endpoints)
- Each with: 4 CPU cores, 8GB RAM, 2 network interfaces
- Network connectivity between endpoints

**Software Requirements:**
- Ubuntu 22.04 LTS (or 20.04/24.04)
- loxilb compiled with Phase 1 changes
- strongSwan 5.9.x installed
- curl, jq, iperf3, tcpdump
- SCTP kernel module loaded

### Environment Setup Script

```bash
#!/bin/bash
# cicd/ipsec-offload/phase1/setup_env.sh

echo "=== Phase 1 Test Environment Setup ==="

# VM1: 192.168.100.10 (local endpoint)
# VM2: 192.168.100.20 (remote endpoint)

# Install dependencies
sudo apt update
sudo apt install -y strongswan strongswan-pki libcharon-extra-plugins \
    curl jq iperf3 tcpdump sctp-tools

# Load SCTP module
sudo modprobe sctp

# Stop existing strongSwan
sudo systemctl stop strongswan-starter

# Create loxilb IPsec config directory
sudo mkdir -p /etc/ipsec.d/loxilb/
sudo chmod 755 /etc/ipsec.d/loxilb/

# Backup original strongSwan config
sudo cp /etc/ipsec.conf /etc/ipsec.conf.backup
sudo cp /etc/ipsec.secrets /etc/ipsec.secrets.backup

# Configure strongSwan to include loxilb configs
sudo bash -c 'cat >> /etc/ipsec.conf << EOF

# LoxiLB-managed tunnels
include /etc/ipsec.d/loxilb/*.conf
EOF'

# Start loxilb
cd /path/to/loxilb-enterprise
sudo ./loxilb &

# Wait for API server
sleep 5

# Verify API is running
curl -f http://localhost:11111/netlox/v1/config/ipsec || {
    echo "ERROR: loxilb API not responding"
    exit 1
}

echo "Environment setup complete"
```

---

## Test Suite 1: API Basic Functionality

### Test 1.1: Get Default Configuration

**Objective:** Verify GET /config/ipsec returns default configuration

**Test Steps:**
```bash
# Get current IPsec configuration
curl -X GET http://localhost:11111/netlox/v1/config/ipsec | jq .
```

**Expected Response:**
```json
{
  "fast_path_enabled": false,
  "hw_offload_enabled": false,
  "hw_offload_type": "none",
  "anti_replay_enabled": true,
  "sa_lifetime_warn_seconds": 300,
  "seq_overflow_action": "rekey",
  "mtu": 1500,
  "supported_algorithms": [
    "aes-gcm-128",
    "aes-gcm-256",
    "aes-cbc"
  ],
  "hw_capabilities": {
    "qat_available": false,
    "dpaa2_available": false
  }
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ JSON response with all configuration fields
- ✅ `fast_path_enabled` is `false` (not yet implemented in Phase 1)

---

### Test 1.2: Update Global Configuration

**Objective:** Verify POST /config/ipsec updates configuration

**Test Steps:**
```bash
# Enable IPsec (kernel mode only in Phase 1)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -H "Content-Type: application/json" \
  -d '{
    "fast_path_enabled": false,
    "hw_offload_enabled": false,
    "anti_replay_enabled": true,
    "sa_lifetime_warn_seconds": 600,
    "mtu": 1400
  }'
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "IPsec configuration updated"
}
```

**Validation:**
```bash
# Verify configuration was applied
curl -X GET http://localhost:11111/netlox/v1/config/ipsec | jq '.sa_lifetime_warn_seconds, .mtu'
# Should output: 600, 1400
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Configuration persisted
- ✅ GET request confirms changes

---

### Test 1.3: List Tunnels (Empty)

**Objective:** Verify GET /config/ipsec/tunnels/all returns empty list initially

**Note:** loxilb uses `/all` suffix for list endpoints.

**Test Steps:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels/all | jq .
```

**Expected Response:**
```json
{
  "tunnels": []
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Empty array (no tunnels yet)

---

## Test Suite 2: Certificate Management

### Test 2.1: Upload Certificate and Private Key

**Objective:** Verify certificate installation with validation

**Test Steps:**

**Step 1: Generate test certificate:**
```bash
# Generate CA certificate
openssl req -x509 -newkey rsa:2048 -keyout ca.key -out ca.crt -days 3650 -nodes -subj "/CN=Test CA/O=Test Org/C=US"

# Generate device certificate and key
openssl req -newkey rsa:2048 -keyout device.key -out device.csr -nodes -subj "/CN=loxilb-gw-01/O=Test Org/C=US"
openssl x509 -req -in device.csr -CA ca.crt -CAkey ca.key -CAcreateserial -out device.crt -days 365
```

**Step 2: Upload CA certificate:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/ca-certificates \
  -H "Content-Type: application/json" \
  -d "{
    \"name\": \"test-ca\",
    \"certificate\": \"$(cat ca.crt | sed 's/$/\\n/' | tr -d '\n')\"
  }"
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "CA certificate installed",
  "ca_certificate": {
    "name": "test-ca",
    "subject": "CN=Test CA, O=Test Org, C=US",
    "not_after": "2036-01-15T00:00:00Z",
    "is_ca": true
  }
}
```

**Step 3: Upload device certificate:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -d "{
    \"name\": \"loxilb-gw-01\",
    \"certificate\": \"$(cat device.crt | sed 's/$/\\n/' | tr -d '\n')\",
    \"private_key\": \"$(cat device.key | sed 's/$/\\n/' | tr -d '\n')\"
  }"
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "Certificate installed successfully",
  "certificate": {
    "name": "loxilb-gw-01",
    "subject": "CN=loxilb-gw-01, O=Test Org, C=US",
    "issuer": "CN=Test CA, O=Test Org, C=US",
    "not_after": "2027-01-15T00:00:00Z"
  }
}
```

**Validation:**
```bash
# Verify certificate files created
ls -l /etc/ipsec.d/certs/loxilb-gw-01.pem
ls -l /etc/ipsec.d/private/loxilb-gw-01.key
ls -l /etc/ipsec.d/cacerts/test-ca.pem

# Verify certificate readable
openssl x509 -in /etc/ipsec.d/certs/loxilb-gw-01.pem -text -noout | grep Subject
```

**Validation Criteria:**
- ✅ HTTP 201 Created
- ✅ Certificate files created with correct permissions (0644 for cert, 0600 for key)
- ✅ Certificate metadata returned
- ✅ Certificate validated before storage

---

### Test 2.2: Certificate Validation Errors

**Objective:** Verify certificate validation rejects invalid inputs

**2.2.1 - Invalid PEM Format:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "name": "bad-cert",
    "certificate": "NOT A VALID PEM",
    "private_key": "ALSO NOT VALID"
  }'
```

**Expected Response:**
```json
{
  "error": {
    "code": "CERT_VALIDATION_FAILED",
    "message": "invalid certificate PEM format"
  }
}
```

**2.2.2 - Key-Certificate Mismatch:**
```bash
# Generate mismatched key
openssl genrsa -out wrong.key 2048

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -d "{
    \"name\": \"mismatch\",
    \"certificate\": \"$(cat device.crt | sed 's/$/\\\\n/' | tr -d '\n')\",
    \"private_key\": \"$(cat wrong.key | sed 's/$/\\\\n/' | tr -d '\n')\"
  }"
```

**Expected:** HTTP 400, error code `CERT_VALIDATION_FAILED`, message "private key does not match certificate"

**2.2.3 - Expired Certificate:**
```bash
# Generate expired certificate
openssl req -x509 -newkey rsa:2048 -keyout expired.key -out expired.crt \
  -nodes -subj "/CN=expired" -days 1
sleep 86400  # Wait 1 day (or use faketime for testing)

curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -d "{\"name\": \"expired\", \"certificate\": \"...\", \"private_key\": \"...\"}"
```

**Expected:** HTTP 400, error code `CERT_VALIDATION_FAILED`, message "certificate expired"

**Validation Criteria:**
- ✅ HTTP 400 for all invalid inputs
- ✅ No files created on disk
- ✅ Descriptive error messages

---

### Test 2.3: List Certificates

**Objective:** Verify GET /config/ipsec/certificates/all returns installed certificates

**Test Steps:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/all | jq .
```

**Expected Response:**
```json
{
  "certificates": [
    {
      "name": "loxilb-gw-01",
      "subject": "CN=loxilb-gw-01, O=Test Org, C=US",
      "issuer": "CN=Test CA, O=Test Org, C=US",
      "not_after": "2027-01-15T00:00:00Z",
      "status": "valid",
      "days_until_expiry": 365
    }
  ]
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Certificate listed with metadata
- ✅ Private key NOT included in response

---

### Test 2.4: Get Specific Certificate

**Objective:** Verify GET /config/ipsec/certificates/{name} returns detailed info

**Test Steps:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/loxilb-gw-01 | jq .
```

**Expected Response:**
```json
{
  "name": "loxilb-gw-01",
  "subject": "CN=loxilb-gw-01, O=Test Org, C=US",
  "issuer": "CN=Test CA, O=Test Org, C=US",
  "serial": "01:23:45:67:89:ab:cd:ef",
  "not_before": "2026-01-15T00:00:00Z",
  "not_after": "2027-01-15T00:00:00Z",
  "status": "valid",
  "days_until_expiry": 365,
  "key_usage": ["digitalSignature", "keyEncipherment"],
  "public_key_algorithm": "rsaEncryption",
  "public_key_size": 2048,
  "pem": "-----BEGIN CERTIFICATE-----\n..."
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Full certificate details returned
- ✅ PEM included (certificate only, NOT private key)

---

### Test 2.5: Delete Certificate

**Objective:** Verify DELETE /config/ipsec/certificates/{name} removes certificate

**Test Steps:**
```bash
# Delete certificate
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/certificates/loxilb-gw-01
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "Certificate loxilb-gw-01 deleted"
}
```

**Validation:**
```bash
# Verify files removed
ls /etc/ipsec.d/certs/loxilb-gw-01.pem  # Should not exist
ls /etc/ipsec.d/private/loxilb-gw-01.key  # Should not exist

# Verify not in list
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/all | jq '.certificates | length'
# Should be 0
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Certificate files removed from disk
- ✅ Certificate no longer in list

---

### Test 2.6: Cannot Delete Certificate In Use

**Objective:** Verify certificates in use by tunnels cannot be deleted

**Test Steps:**
```bash
# Re-upload certificate
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates -d "..."

# Create tunnel using certificate
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "cert-tunnel",
    "local_addr": "192.168.100.10",
    "remote_addr": "192.168.100.20",
    "auth_mode": "certificate",
    "certificate_name": "loxilb-gw-01",
    "remote_ca_name": "test-ca"
  }'

# Try to delete certificate (should fail)
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/certificates/loxilb-gw-01
```

**Expected Response:**
```json
{
  "error": {
    "code": "CERT_IN_USE",
    "message": "Certificate in use by active tunnels: cert-tunnel"
  }
}
```

**Validation Criteria:**
- ✅ HTTP 409 Conflict
- ✅ Certificate NOT deleted
- ✅ Error message lists tunnels using certificate

---

## Test Suite 3: Tunnel Creation and strongSwan Integration

### Important: IKEv2 vs Manual Mode

**Note:** This test suite covers **two different modes** for IPsec tunnel creation:

1. **IKEv2 Mode (Production)** - strongSwan performs IKE negotiation, SPIs/keys auto-generated
2. **Manual/XFRM-Only Mode (Testing)** - Manually specify SPIs/keys, no IKE negotiation

**For real deployments with gNodeB/RAN clients, always use IKEv2 mode.** Manual mode is only for:
- Testing Phase 1 API functionality without a real client
- Direct XFRM configuration (Phase 2+ bypass scenarios)

See [Deployment Process Guide](IPSEC_DEPLOYMENT_PROCESS.md) for **real-world integration with clients**.

---

### Test 2.1a: Create IKEv2 Tunnel (Production Mode)

**Objective:** Create tunnel with IKE negotiation (real-world scenario)

**Test Steps:**
```bash
# Create IKEv2 tunnel on VM1 (192.168.100.10)
curl -X POST http://192.168.100.10:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-tunnel-ike",
    "mode": "ike",
    "ike_version": 2,
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "local_subnet": "10.0.0.0/24",
    "remote_subnet": "10.1.0.0/24",
    "auth_method": "psk",
    "psk": "MySecurePreSharedKey123!",
    "ike_proposals": ["aes256-sha256-modp2048"],
    "esp_proposals": ["aes256gcm128"],
    "dpd_enabled": true,
    "auto_start": "add"
  }'
```

**Expected strongSwan Config:**
```
conn n2-tunnel-ike
    left=192.168.100.10
    leftsubnet=10.0.0.0/24
    right=192.168.100.20
    rightsubnet=10.1.0.0/24
    authby=psk
    ike=aes256-sha256-modp2048!
    esp=aes256gcm128!
    keyexchange=ikev2
    auto=add
    dpdaction=restart
    dpddelay=30s
    type=tunnel
```

**Client Configuration (VM2):**
```bash
# On VM2 (192.168.100.20), configure matching tunnel
sudo bash -c 'cat >> /etc/ipsec.conf << EOF
conn n2-tunnel-ike
    left=192.168.100.20
    leftsubnet=10.1.0.0/24
    right=192.168.100.10
    rightsubnet=10.0.0.0/24
    authby=psk
    ike=aes256-sha256-modp2048!
    esp=aes256gcm128!
    keyexchange=ikev2
    auto=start
    type=tunnel
EOF'

# Add PSK (same as loxilb)
sudo bash -c 'echo "192.168.100.20 192.168.100.10 : PSK \"MySecurePreSharedKey123!\"" >> /etc/ipsec.secrets'

# Reload and start
sudo ipsec reload
sudo ipsec up n2-tunnel-ike
```

**Verification:**
```bash
# Check IKE SA established
sudo ipsec status | grep n2-tunnel-ike
# Expected: ESTABLISHED

# Check ESP SAs (auto-generated SPIs)
sudo ip xfrm state
# Expected: 2 SAs with SPIs assigned by IKE negotiation
```

---

### Test 2.1b: Create Manual/XFRM Tunnel (Testing Mode)

**Objective:** Create tunnel with manual SPIs/keys (for API testing without client)

**Test Steps:**
```bash
# Create manual tunnel on VM1 (192.168.100.10)
curl -X POST http://192.168.100.10:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-tunnel-manual",
    "mode": "manual",
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "spi_in": "0x00001234",
    "spi_out": "0x00005678",
    "encryption": "aes-gcm-256",
    "authentication": "hmac-sha256",
    "key_in": "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
    "key_out": "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=",
    "selector": {
      "src_cidr": "10.0.0.0/24",
      "dst_cidr": "10.1.0.0/24",
      "protocol": 132,
      "src_port": 0,
      "dst_port": 0
    }
  }'
```

**Expected Response:**
```json
{
  "result": "Success"
}
```

**Validation Steps:**

1. **Check loxilb logs:**
```bash
sudo grep "\[IPsec\]" /var/log/syslog | tail -20
# Expected: "[IPsec] Tunnel n2-tunnel-test1 created: 192.168.100.10 <-> 192.168.100.20"
```

2. **Verify generated strongSwan config:**
```bash
cat /etc/ipsec.d/loxilb/n2-tunnel-test1.conf
```

**Expected Config File:**
```
conn n2-tunnel-test1
    left=192.168.100.10
    right=192.168.100.20
    leftsubnet=10.0.0.0/24
    rightsubnet=10.1.0.0/24
    ike=aes256-sha256-modp2048!
    esp=aes-gcm-256-hmac-sha256!
    keyexchange=ikev2
    auto=route
    type=tunnel
    mark=%unique
```

3. **Verify secrets file:**
```bash
sudo cat /etc/ipsec.secrets | grep "192.168.100"
# Expected: "192.168.100.10 192.168.100.20 : PSK \"<decoded_key>\""
```

4. **Check strongSwan status:**
```bash
sudo ipsec statusall | grep n2-tunnel-test1
# Expected: Connection listed (may show "no matching CHILD_SA found" until peer connects)
```

**Validation Criteria:**
- ✅ HTTP 200 OK with "Success"
- ✅ Config file created in `/etc/ipsec.d/loxilb/`
- ✅ Config file format matches strongSwan syntax
- ✅ Secrets appended to `/etc/ipsec.secrets`
- ✅ strongSwan reloaded successfully
- ✅ Tunnel visible in loxilb state

---

### Test 2.2: Create Tunnel with Invalid Parameters

**Objective:** Verify API validates input parameters

**Test Steps:**

**2.2.1 - Invalid IP Address:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "bad-tunnel",
    "local_ip": "999.999.999.999",
    "remote_ip": "192.168.100.20",
    "spi_in": "0x00001234",
    "spi_out": "0x00005678",
    "encryption": "aes-gcm-256"
  }'
```

**Expected Response:**
```json
{
  "error": {
    "code": "IPSEC_ERR_INVALID_CONFIG",
    "message": "invalid IP address"
  }
}
```

**2.2.2 - Invalid SPI Format:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "bad-spi",
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "spi_in": "12345",
    "spi_out": "0x00005678"
  }'
```

**Expected:** HTTP 400, error code `IPSEC_ERR_INVALID_CONFIG`

**2.2.3 - Unsupported Encryption:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "bad-enc",
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "spi_in": "0x00001234",
    "spi_out": "0x00005678",
    "encryption": "des-cbc"
  }'
```

**Expected:** HTTP 400, error message "unsupported encryption: des-cbc"

**Validation Criteria:**
- ✅ HTTP 400 for all invalid inputs
- ✅ Error messages are descriptive
- ✅ No config files created
- ✅ strongSwan not modified

---

### Test 2.3: Create Duplicate Tunnel

**Objective:** Verify duplicate tunnel names are rejected

**Test Steps:**
```bash
# First tunnel (should succeed)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{"name": "dup-test", "local_ip": "192.168.100.10", "remote_ip": "192.168.100.20", "spi_in": "0x00001111", "spi_out": "0x00002222", "encryption": "aes-gcm-256"}'

# Duplicate tunnel (should fail)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{"name": "dup-test", "local_ip": "192.168.100.10", "remote_ip": "192.168.100.30", "spi_in": "0x00003333", "spi_out": "0x00004444", "encryption": "aes-gcm-256"}'
```

**Expected Response:**
```json
{
  "error": {
    "code": "IPSEC_ERR_TUNNEL_EXISTS",
    "message": "tunnel dup-test already exists"
  }
}
```

**Validation Criteria:**
- ✅ First creation succeeds (HTTP 200)
- ✅ Second creation fails (HTTP 409 Conflict)
- ✅ Only one config file exists

---

### Test 3.4: Create Tunnel with Certificate Authentication

**Objective:** Verify tunnel creation with certificate-based authentication

**Prerequisites:**
- Test 2.1 completed (certificates uploaded)
- CA certificate "test-ca" installed
- Device certificate "loxilb-gw-01" installed

**Test Steps:**

**Step 1: Create certificate-based tunnel:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-cert-tunnel",
    "local_addr": "192.168.100.10",
    "remote_addr": "192.168.100.20",
    "local_subnet": "10.0.0.0/24",
    "remote_subnet": "10.1.0.0/24",
    "auth_mode": "certificate",
    "certificate_name": "loxilb-gw-01",
    "remote_ca_name": "test-ca",
    "ike_version": 2,
    "auto_start": true
  }'
```

**Expected Response:**
```json
{
  "status": "success",
  "message": "IPsec tunnel created and started",
  "tunnel": {
    "name": "n2-cert-tunnel",
    "local_addr": "192.168.100.10",
    "remote_addr": "192.168.100.20",
    "auth_mode": "certificate",
    "state": "connecting"
  }
}
```

**Step 2: Verify strongSwan configuration:**
```bash
cat /etc/ipsec.d/loxilb/n2-cert-tunnel.conf
```

**Expected Config:**
```
conn n2-cert-tunnel
    left=192.168.100.10
    leftsubnet=10.0.0.0/24
    leftcert=loxilb-gw-01.pem
    right=192.168.100.20
    rightsubnet=10.1.0.0/24
    rightca="CN=Test CA, O=Test Org, C=US"
    auto=start
    keyexchange=ikev2
    type=tunnel
```

**Step 3: Verify certificate files referenced:**
```bash
ls -l /etc/ipsec.d/certs/loxilb-gw-01.pem
ls -l /etc/ipsec.d/private/loxilb-gw-01.key
ls -l /etc/ipsec.d/cacerts/test-ca.pem
```

**Step 4: Check strongSwan loaded certificate:**
```bash
sudo ipsec listcerts | grep -A5 "loxilb-gw-01"
```

**Expected Output:**
```
  subject:  "CN=loxilb-gw-01, O=Test Org, C=US"
  issuer:   "CN=Test CA, O=Test Org, C=US"
  validity:  not before Jan 15 00:00:00 2026, ok
             not after  Jan 15 00:00:00 2027, ok (expires in 364 days)
```

**Validation Criteria:**
- ✅ HTTP 201 Created
- ✅ strongSwan config uses `leftcert` (not PSK)
- ✅ strongSwan config references CA with `rightca`
- ✅ Certificate files exist and readable by strongSwan
- ✅ strongSwan logs show certificate loaded

---

### Test 3.5: Certificate Validation on Tunnel Creation

**Objective:** Verify tunnel creation validates certificates

**3.5.1 - Certificate Not Found:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "missing-cert",
    "local_addr": "192.168.100.10",
    "remote_addr": "192.168.100.20",
    "auth_mode": "certificate",
    "certificate_name": "non-existent-cert",
    "remote_ca_name": "test-ca"
  }'
```

**Expected Response:**
```json
{
  "error": {
    "code": "CERT_NOT_FOUND",
    "message": "Certificate non-existent-cert not found"
  }
}
```

**3.5.2 - Expired Certificate:**
```bash
# Upload expired certificate (see Test 2.2.3)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -d '{"name": "expired-cert", "certificate": "...", "private_key": "..."}'

# Try to create tunnel (should fail)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "expired-tunnel",
    "auth_mode": "certificate",
    "certificate_name": "expired-cert",
    "remote_ca_name": "test-ca"
  }'
```

**Expected Response:**
```json
{
  "error": {
    "code": "CERT_EXPIRED",
    "message": "Certificate expired-cert expired on 2025-12-31T23:59:59Z"
  }
}
```

**3.5.3 - CA Certificate Not Found:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "missing-ca",
    "auth_mode": "certificate",
    "certificate_name": "loxilb-gw-01",
    "remote_ca_name": "non-existent-ca"
  }'
```

**Expected Response:**
```json
{
  "error": {
    "code": "CA_NOT_FOUND",
    "message": "CA certificate non-existent-ca not found"
  }
}
```

**Validation Criteria:**
- ✅ HTTP 400/404 for missing certificates/CAs
- ✅ HTTP 400 for expired certificates
- ✅ No tunnel created on validation failure
- ✅ No strongSwan configuration generated

---

## Test Suite 4: End-to-End Traffic Testing

### Test 4.1: Establish Tunnel Between Two Endpoints (PSK)

**Objective:** Verify IPsec tunnel establishment and SCTP traffic flow with PSK authentication

**Setup:**
- VM1 (192.168.100.10): Local subnet 10.0.0.0/24
- VM2 (192.168.100.20): Local subnet 10.1.0.0/24

**Test Steps:**

**Step 1: Create tunnel on VM1:**
```bash
curl -X POST http://192.168.100.10:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-vm1-vm2",
    "local_ip": "192.168.100.10",
    "remote_ip": "192.168.100.20",
    "spi_in": "0x12340001",
    "spi_out": "0x12340002",
    "encryption": "aes-gcm-256",
    "authentication": "hmac-sha256",
    "key_in": "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
    "key_out": "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=",
    "selector": {
      "src_cidr": "10.0.0.0/24",
      "dst_cidr": "10.1.0.0/24",
      "protocol": 132
    }
  }'
```

**Step 2: Create reverse tunnel on VM2:**
```bash
curl -X POST http://192.168.100.20:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "n2-vm2-vm1",
    "local_ip": "192.168.100.20",
    "remote_ip": "192.168.100.10",
    "spi_in": "0x12340002",
    "spi_out": "0x12340001",
    "encryption": "aes-gcm-256",
    "authentication": "hmac-sha256",
    "key_in": "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=",
    "key_out": "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
    "selector": {
      "src_cidr": "10.1.0.0/24",
      "dst_cidr": "10.0.0.0/24",
      "protocol": 132
    }
  }'
```

**Step 3: Wait for SA establishment:**
```bash
sleep 10
```

**Step 4: Verify XFRM state on VM1:**
```bash
sudo ip xfrm state list
# Should show 2 SAs (in/out) with SPI 0x12340001 and 0x12340002
```

**Step 5: Configure test interfaces:**
```bash
# VM1: Add IP in 10.0.0.0/24
sudo ip addr add 10.0.0.1/24 dev lo

# VM2: Add IP in 10.1.0.0/24
sudo ip addr add 10.1.0.1/24 dev lo
```

**Step 6: Test SCTP connectivity:**
```bash
# On VM2: Start SCTP server
iperf3 -s --sctp --bind 10.1.0.1 -p 5001 &

# On VM1: Run SCTP client
iperf3 -c 10.1.0.1 --sctp -p 5001 -t 10 -i 1
```

**Expected Output:**
```
Connecting to host 10.1.0.1, port 5001
[  5] local 10.0.0.1 port 12345 connected to 10.1.0.1 port 5001
[ ID] Interval           Transfer     Bitrate
[  5]   0.00-1.00   sec   XXX MBytes  XXX Mbits/sec
...
[  5]   0.00-10.00  sec  XXX MBytes  XXX Mbits/sec  sender
[  5]   0.00-10.00  sec  XXX MBytes  XXX Mbits/sec  receiver
```

**Step 7: Verify ESP packets on wire:**
```bash
# On VM1: Capture ESP packets
sudo tcpdump -i eth0 -n esp and host 192.168.100.20 -c 10
# Should see ESP packets with SPI 0x12340002
```

**Validation Criteria:**
- ✅ Both tunnels created successfully
- ✅ XFRM SAs established (visible in `ip xfrm state`)
- ✅ SCTP connection succeeds over tunnel
- ✅ Data transfers successfully
- ✅ ESP packets visible on wire (encrypted)
- ✅ No plaintext SCTP packets on physical interface

---

### Test 4.2: Performance Baseline Measurement

**Objective:** Measure Phase 1 performance (kernel XFRM baseline)

**Test Steps:**

**1. Long-duration throughput test:**
```bash
# VM2: Start SCTP server
iperf3 -s --sctp --bind 10.1.0.1 -p 5001

# VM1: Run 60-second test
iperf3 -c 10.1.0.1 --sctp -p 5001 -t 60 -i 5 | tee phase1_baseline.txt
```

**2. Measure CPU utilization:**
```bash
# On VM1 (during iperf3 run):
top -b -n 12 -d 5 | grep -E "Cpu|loxilb|ipsec" > cpu_usage_phase1.txt

# Calculate average CPU
awk '/Cpu/ {sum+=$2; count++} END {print "Avg CPU:", sum/count "%"}' cpu_usage_phase1.txt
```

**3. Measure latency:**
```bash
# VM1: Ping over tunnel
ping -c 100 -i 0.1 10.1.0.1 | tee latency_phase1.txt
# Extract min/avg/max/stddev
```

**Expected Performance (Phase 1 Baseline):**
- **Throughput:** 8-12 Gbps (kernel XFRM)
- **Latency:** 40-60µs (avg)
- **CPU @ 10 Gbps:** 75-85%

**Record results for comparison with Phase 2.**

---

## Test Suite 4: Tunnel Management Operations

### Test 4.1: List Active Tunnels

**Objective:** Verify GET /config/ipsec/tunnels returns all tunnels

**Test Steps:**
```bash
# After creating 2 tunnels
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels | jq .
```

**Expected Response:**
```json
{
  "tunnels": [
    {
      "name": "n2-tunnel-test1",
      "local_ip": "192.168.100.10",
      "remote_ip": "192.168.100.20",
      "state": "active",
      "created_at": "2026-01-16T10:30:00Z"
    },
    {
      "name": "n2-vm1-vm2",
      "local_ip": "192.168.100.10",
      "remote_ip": "192.168.100.20",
      "state": "active",
      "created_at": "2026-01-16T10:35:00Z"
    }
  ]
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Array contains all created tunnels
- ✅ Each tunnel has name, IPs, state, timestamp

---

### Test 4.2: Get Specific Tunnel

**Objective:** Verify GET /config/ipsec/tunnels/{name} returns tunnel details

**Test Steps:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels/n2-tunnel-test1 | jq .
```

**Expected Response:**
```json
{
  "name": "n2-tunnel-test1",
  "local_ip": "192.168.100.10",
  "remote_ip": "192.168.100.20",
  "spi_in": "0x00001234",
  "spi_out": "0x00005678",
  "encryption": "aes-gcm-256",
  "authentication": "hmac-sha256",
  "selector": {
    "src_cidr": "10.0.0.0/24",
    "dst_cidr": "10.1.0.0/24",
    "protocol": 132
  },
  "state": "active",
  "created_at": "2026-01-16T10:30:00Z"
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Full tunnel configuration returned
- ✅ Keys not included (security)

---

### Test 4.3: Delete Tunnel

**Objective:** Verify DELETE /config/ipsec/tunnels/{name} removes tunnel

**Test Steps:**

**1. Delete tunnel:**
```bash
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/tunnels/n2-tunnel-test1
```

**Expected Response:**
```json
{
  "result": "Success"
}
```

**2. Verify config file removed:**
```bash
ls /etc/ipsec.d/loxilb/n2-tunnel-test1.conf
# Should return: No such file or directory
```

**3. Verify secrets entry removed:**
```bash
sudo grep "n2-tunnel-test1" /etc/ipsec.secrets
# Should return empty (no matches)
```

**4. Verify strongSwan reloaded:**
```bash
sudo ipsec statusall | grep n2-tunnel-test1
# Should return empty (connection removed)
```

**5. Verify tunnel not in list:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/tunnels | jq '.tunnels[] | select(.name=="n2-tunnel-test1")'
# Should return empty
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Config file deleted
- ✅ Secrets entry removed
- ✅ strongSwan connection removed
- ✅ Tunnel not in API response
- ✅ Active traffic terminated gracefully

---

### Test 4.4: Delete Non-Existent Tunnel

**Objective:** Verify 404 error for non-existent tunnel

**Test Steps:**
```bash
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/tunnels/non-existent-tunnel
```

**Expected Response:**
```json
{
  "error": {
    "code": "IPSEC_ERR_TUNNEL_NOT_FOUND",
    "message": "tunnel non-existent-tunnel not found"
  }
}
```

**Validation Criteria:**
- ✅ HTTP 404 Not Found
- ✅ Error code is descriptive

---

## Test Suite 5: Security Association Monitoring

### Test 5.1: Query All SAs

**Objective:** Verify GET /config/ipsec/sa/all returns XFRM state

**Test Steps:**
```bash
# After establishing tunnel in Test 3.1
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/sa/all | jq .
```

**Expected Response:**
```json
{
  "sas": [
    {
      "spi": "0x12340001",
      "tunnel_name": "n2-vm1-vm2",
      "local_ip": "192.168.100.10",
      "remote_ip": "192.168.100.20",
      "encryption": "aes-gcm-256",
      "state": "active",
      "bytes_in": 1234567,
      "bytes_out": 2345678,
      "packets_in": 1234,
      "packets_out": 2345,
      "created_at": "2026-01-16T10:35:05Z",
      "expires_at": "2026-01-16T11:35:05Z",
      "sequence_number": 1234,
      "replay_window": 32
    },
    {
      "spi": "0x12340002",
      "tunnel_name": "n2-vm1-vm2",
      ...
    }
  ]
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ All active SAs returned
- ✅ Statistics populated (bytes, packets)
- ✅ Sequence numbers incremented
- ✅ Expiration time correct

---

### Test 5.2: Query Specific SA by SPI

**Objective:** Verify GET /config/ipsec/sa/{spi} returns SA details

**Test Steps:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/sa/0x12340001 | jq .
```

**Expected Response:**
```json
{
  "spi": "0x12340001",
  "tunnel_name": "n2-vm1-vm2",
  "local_ip": "192.168.100.10",
  "remote_ip": "192.168.100.20",
  "encryption": "aes-gcm-256",
  "authentication": "hmac-sha256",
  "state": "active",
  "bytes_in": 1234567,
  "packets_in": 1234,
  "created_at": "2026-01-16T10:35:05Z",
  "sequence_number": 1234,
  "replay_window": 32
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Correct SA returned
- ✅ Real-time statistics

---

### Test 5.3: Get Statistics

**Objective:** Verify GET /config/ipsec/stats returns aggregated stats

**Test Steps:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/stats | jq .
```

**Expected Response:**
```json
{
  "total_tunnels": 2,
  "active_sas": 4,
  "total_bytes_in": 12345678,
  "total_bytes_out": 23456789,
  "total_packets_in": 12345,
  "total_packets_out": 23456,
  "errors": {
    "decrypt_errors": 0,
    "encrypt_errors": 0,
    "replay_errors": 0,
    "seq_overflows": 0
  }
}
```

**Validation Criteria:**
- ✅ HTTP 200 OK
- ✅ Aggregated counts correct
- ✅ Error counters present

---

## Test Suite 6: Stress and Edge Cases

### Test 6.1: Multiple Tunnel Creation

**Objective:** Create 10 tunnels rapidly, verify all succeed

**Test Script:**
```bash
#!/bin/bash
# cicd/ipsec-offload/phase1/stress_test.sh

for i in {1..10}; do
  curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
    -H "Content-Type: application/json" \
    -d "{
      \"name\": \"stress-tunnel-$i\",
      \"local_ip\": \"192.168.100.10\",
      \"remote_ip\": \"192.168.100.$((20+i))\",
      \"spi_in\": \"0x$(printf '%08x' $((0x10000000 + i)))\",
      \"spi_out\": \"0x$(printf '%08x' $((0x20000000 + i)))\",
      \"encryption\": \"aes-gcm-256\",
      \"authentication\": \"hmac-sha256\",
      \"key_in\": \"MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\",
      \"key_out\": \"ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=\",
      \"selector\": {
        \"src_cidr\": \"10.0.$i.0/24\",
        \"dst_cidr\": \"10.1.$i.0/24\",
        \"protocol\": 132
      }
    }" &
done

wait

# Verify all created
count=$(curl -s http://localhost:11111/netlox/v1/config/ipsec/tunnels | jq '.tunnels | length')
echo "Created $count tunnels"
[[ $count -eq 10 ]] && echo "PASS" || echo "FAIL"
```

**Validation Criteria:**
- ✅ All 10 tunnels created
- ✅ No race conditions
- ✅ All config files present
- ✅ strongSwan lists all connections

---

### Test 6.2: Tunnel Deletion During Active Traffic

**Objective:** Delete tunnel while traffic flows, verify graceful termination

**Test Steps:**

**1. Start continuous traffic:**
```bash
# VM2: SCTP server
iperf3 -s --sctp --bind 10.1.0.1 -p 5001

# VM1: Long-running client
iperf3 -c 10.1.0.1 --sctp -p 5001 -t 600 &
IPERF_PID=$!
```

**2. Wait for traffic to stabilize:**
```bash
sleep 10
```

**3. Delete tunnel:**
```bash
curl -X DELETE http://192.168.100.10:11111/netlox/v1/config/ipsec/tunnels/n2-vm1-vm2
```

**4. Check iperf3 output:**
```bash
# iperf3 should terminate with connection error (expected)
```

**5. Verify cleanup:**
```bash
# XFRM SAs should be removed
sudo ip xfrm state list | grep 0x12340001
# Should return empty

# Config files removed
ls /etc/ipsec.d/loxilb/n2-vm1-vm2.conf
# Should return: No such file or directory
```

**Validation Criteria:**
- ✅ Tunnel deletion succeeds during traffic
- ✅ XFRM SAs removed
- ✅ Traffic terminates gracefully (no kernel panic)
- ✅ No leaked resources

---

### Test 6.3: strongSwan Restart During Active Tunnels

**Objective:** Restart strongSwan, verify tunnels re-establish

**Test Steps:**

**1. Create tunnels and establish traffic**

**2. Restart strongSwan:**
```bash
sudo systemctl restart strongswan-starter
```

**3. Wait for re-establishment:**
```bash
sleep 10
```

**4. Verify SAs restored:**
```bash
sudo ipsec statusall | grep "n2-vm1-vm2"
```

**5. Verify traffic resumes:**
```bash
ping -c 10 10.1.0.1
# Should succeed after brief interruption
```

**Validation Criteria:**
- ✅ strongSwan restarts successfully
- ✅ Tunnels re-read from config files
- ✅ SAs re-establish automatically
- ✅ Traffic resumes within 30 seconds

---

## Test Suite 7: Negative Testing

### Test 7.1: API Server Down

**Objective:** Verify behavior when loxilb is stopped

**Test Steps:**
```bash
# Stop loxilb
sudo pkill loxilb

# Try API call
curl -X GET http://localhost:11111/netlox/v1/config/ipsec
# Expected: Connection refused
```

**Validation Criteria:**
- ✅ Existing strongSwan tunnels continue working
- ✅ API unavailable (connection refused)
- ✅ No crashes or resource leaks

---

### Test 7.2: Malformed JSON

**Objective:** Verify API rejects invalid JSON

**Test Steps:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{"name": "bad-json", "local_ip": "192.168.100.10"'  # Missing closing brace
```

**Expected:** HTTP 400 Bad Request

**Validation Criteria:**
- ✅ HTTP 400 error
- ✅ Error message indicates JSON parsing error

---

## Success Criteria Summary

### Phase 1 Complete When:

**Functional Requirements:**
- ✅ All REST API endpoints operational
- ✅ Tunnels created via 10-line API call (vs 50-line manual config)
- ✅ strongSwan config auto-generated correctly
- ✅ XFRM state monitoring works
- ✅ Statistics collection accurate
- ✅ Tunnel deletion cleans up all resources

**Performance Requirements:**
- ✅ Throughput: 8-12 Gbps (kernel XFRM baseline)
- ✅ Latency: 40-60µs average
- ✅ Tunnel creation: <5 seconds
- ✅ API response time: <100ms

**Reliability Requirements:**
- ✅ Zero crashes during 24-hour soak test
- ✅ 100% success rate for tunnel creation (valid inputs)
- ✅ Graceful error handling for invalid inputs
- ✅ No resource leaks (memory, file descriptors)

---

## Troubleshooting Guide

### Issue: Tunnel creation fails with "strongSwan reload failed"

**Symptoms:**
```
[IPsec] strongSwan reload failed: connection refused
```

**Diagnosis:**
```bash
sudo systemctl status strongswan-starter
```

**Resolution:**
```bash
sudo systemctl start strongswan-starter
sudo systemctl enable strongswan-starter
```

---

### Issue: SCTP traffic not flowing over tunnel

**Symptoms:** iperf3 connection timeout

**Diagnosis:**
```bash
# Check XFRM state
sudo ip xfrm state list

# Check XFRM policy
sudo ip xfrm policy list

# Check routing
ip route get 10.1.0.1
```

**Common Causes:**
- SPIs mismatched between endpoints (in/out reversed)
- Selectors don't match traffic (protocol, ports, CIDRs)
- Firewall blocking ESP (protocol 50)
- Keys mismatched

**Resolution:**
```bash
# Verify ESP packets
sudo tcpdump -i eth0 -n esp

# Check firewall
sudo iptables -L -n -v | grep ESP

# Allow ESP
sudo iptables -I INPUT -p esp -j ACCEPT
```

---

### Issue: "Tunnel already exists" but not in list

**Symptoms:** Cannot create tunnel, but GET returns empty

**Diagnosis:**
```bash
# Check loxilb state
curl http://localhost:11111/netlox/v1/config/ipsec/tunnels

# Check filesystem
ls /etc/ipsec.d/loxilb/

# Check strongSwan
sudo ipsec statusall
```

**Resolution:**
```bash
# Manual cleanup
sudo rm /etc/ipsec.d/loxilb/<tunnel>.conf
sudo ipsec reload

# Restart loxilb
sudo pkill loxilb
sudo ./loxilb &
```

---

## Test Execution Checklist

```
Phase 1 Testing - strongSwan API Integration
=============================================

Environment Setup
[ ] VM1 and VM2 configured
[ ] strongSwan installed and running
[ ] loxilb compiled and started
[ ] Network connectivity verified

Test Suite 1: API Basic Functionality
[ ] 1.1 - Get default configuration
[ ] 1.2 - Update global configuration
[ ] 1.3 - List tunnels (empty)

Test Suite 2: Tunnel Creation
[ ] 2.1 - Create basic tunnel
[ ] 2.2 - Invalid parameters rejected
[ ] 2.3 - Duplicate tunnel rejected

Test Suite 3: End-to-End Traffic
[ ] 3.1 - Establish tunnel between endpoints
[ ] 3.2 - Performance baseline measurement

Test Suite 4: Tunnel Management
[ ] 4.1 - List active tunnels
[ ] 4.2 - Get specific tunnel
[ ] 4.3 - Delete tunnel
[ ] 4.4 - Delete non-existent tunnel

Test Suite 5: SA Monitoring
[ ] 5.1 - Query all SAs
[ ] 5.2 - Query specific SA
[ ] 5.3 - Get statistics

Test Suite 6: Stress Testing
[ ] 6.1 - Multiple tunnel creation
[ ] 6.2 - Deletion during traffic
[ ] 6.3 - strongSwan restart

Test Suite 7: Negative Testing
[ ] 7.1 - API server down
[ ] 7.2 - Malformed JSON

Performance Validation
[ ] Throughput: _____ Gbps (target: 8-12)
[ ] Latency: _____ µs (target: 40-60)
[ ] CPU @ 10 Gbps: _____ % (target: <85)

Sign-off
[ ] All tests passed
[ ] Performance meets baseline
[ ] Documentation updated
[ ] Ready for Phase 2

Tester: _______________ Date: ___________
```

---

**Next:** [Phase 2 Testing Guide →](IPSEC_OFFLOAD_TESTING_PHASE2.md)
