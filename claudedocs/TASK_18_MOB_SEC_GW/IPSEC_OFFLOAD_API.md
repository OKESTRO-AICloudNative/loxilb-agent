# N2 Interface IPsec Offload - API Specification

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Related:** [Overview](IPSEC_OFFLOAD_OVERVIEW.md) | [Implementation](IPSEC_OFFLOAD_IMPLEMENTATION.md)

---

## REST API Endpoints

### Base URL

```
http://<loxilb-ip>:11111/netlox/v1/config/ipsec
```

**Note:** All loxilb REST APIs use the standard base path `/netlox/v1` and default port `11111` (configurable).

**Authentication:** Most endpoints require Bearer token authentication (BearerAuth) unless explicitly marked with `security: []`.

---

## 1. Global Configuration

### GET /config/ipsec

Get current IPsec configuration.

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec
```

**Response:**
```json
{
  "fast_path_enabled": true,
  "hw_offload_enabled": true,
  "hw_offload_type": "qat",
  "anti_replay_enabled": true,
  "sa_lifetime_warn_seconds": 300,
  "seq_overflow_action": "rekey",
  "mtu": 1500,
  "supported_algorithms": [
    "aes-gcm-128",
    "aes-gcm-256",
    "aes-cbc",
    "hmac-sha256"
  ],
  "hw_capabilities": {
    "qat_available": true,
    "qat_devices": 2,
    "dpaa2_available": false
  }
}
```

**Response Codes:**
- `200 OK` - Configuration retrieved
- `500 Internal Server Error` - Failed to read configuration

---

### POST /config/ipsec

Update IPsec configuration.

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -H "Content-Type: application/json" \
  -d '{
    "fast_path_enabled": true,
    "hw_offload_enabled": true,
    "anti_replay_enabled": true,
    "sa_lifetime_warn_seconds": 600
  }'
```

**Request Body:**
```json
{
  "fast_path_enabled": true,
  "hw_offload_enabled": true,
  "hw_offload_type": "qat",
  "anti_replay_enabled": true,
  "sa_lifetime_warn_seconds": 600,
  "seq_overflow_action": "rekey",
  "mtu": 1500
}
```

**Response:**
```json
{
  "status": "success",
  "message": "IPsec configuration updated",
  "config": {
    "fast_path_enabled": true,
    "hw_offload_enabled": true,
    "hw_offload_type": "qat",
    "anti_replay_enabled": true,
    "sa_lifetime_warn_seconds": 600,
    "seq_overflow_action": "rekey",
    "mtu": 1500
  }
}
```

**Response Codes:**
- `200 OK` - Configuration updated
- `400 Bad Request` - Invalid configuration
- `500 Internal Server Error` - Update failed

---

## 2. Certificate Management

**Purpose:** Manage X.509 certificates and private keys for certificate-based IPsec authentication.

**Security Notes:**
- Private keys are NEVER returned in GET responses
- Keys stored encrypted at rest (using system keyring or HSM)
- Certificate validation performed before storage
- Access requires elevated permissions (admin role)

### POST /config/ipsec/certificates

Upload a certificate and private key for IPsec authentication.

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -d '{
    "name": "loxilb-gw-01",
    "certificate": "-----BEGIN CERTIFICATE-----\nMIIDXTCC...\n-----END CERTIFICATE-----",
    "private_key": "-----BEGIN PRIVATE KEY-----\nMIIEvQ...\n-----END PRIVATE KEY-----",
    "passphrase": "optional-key-passphrase"
  }'
```

**Request Body:**
```json
{
  "name": "loxilb-gw-01",
  "certificate": "<PEM-encoded certificate>",
  "private_key": "<PEM-encoded private key>",
  "passphrase": "optional passphrase for encrypted key",
  "description": "Main gateway certificate"
}
```

**Response:**
```json
{
  "status": "success",
  "message": "Certificate installed successfully",
  "certificate": {
    "name": "loxilb-gw-01",
    "subject": "CN=loxilb-gw-01, O=Telco Corp, C=US",
    "issuer": "CN=Telco Root CA, O=Telco Corp, C=US",
    "serial": "01:23:45:67:89:ab:cd:ef",
    "not_before": "2026-01-01T00:00:00Z",
    "not_after": "2029-01-01T00:00:00Z",
    "san": ["7.7.7.1", "loxilb-gw-01.example.com"],
    "key_usage": ["digitalSignature", "keyEncipherment"],
    "installed_at": "2026-01-16T10:30:00Z"
  }
}
```

**Validation Performed:**
1. Certificate PEM format validation
2. Private key PEM format validation
3. Key-certificate match verification
4. Certificate expiration check
5. Certificate chain validation (if CA certs present)
6. Key strength validation (minimum 2048-bit RSA)

**Response Codes:**
- `201 Created` - Certificate installed
- `400 Bad Request` - Invalid PEM format or validation failed
- `409 Conflict` - Certificate name already exists
- `500 Internal Server Error` - Installation failed

**Error Examples:**
```json
{
  "error": {
    "code": "CERT_VALIDATION_FAILED",
    "message": "Certificate expired on 2025-12-31T23:59:59Z",
    "details": {
      "field": "certificate",
      "reason": "expired"
    }
  }
}
```

---

### GET /config/ipsec/certificates/all

List all installed certificates (without private keys).

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/all
```

**Response:**
```json
{
  "certificates": [
    {
      "name": "loxilb-gw-01",
      "subject": "CN=loxilb-gw-01, O=Telco Corp, C=US",
      "issuer": "CN=Telco Root CA, O=Telco Corp, C=US",
      "serial": "01:23:45:67:89:ab:cd:ef",
      "not_before": "2026-01-01T00:00:00Z",
      "not_after": "2029-01-01T00:00:00Z",
      "status": "valid",
      "days_until_expiry": 1080,
      "san": ["7.7.7.1", "loxilb-gw-01.example.com"],
      "installed_at": "2026-01-16T10:30:00Z"
    },
    {
      "name": "loxilb-gw-02",
      "subject": "CN=loxilb-gw-02, O=Telco Corp, C=US",
      "status": "expiring_soon",
      "days_until_expiry": 25,
      "not_after": "2026-02-10T00:00:00Z"
    }
  ]
}
```

**Response Codes:**
- `200 OK` - Certificates listed
- `500 Internal Server Error` - Query failed

---

### GET /config/ipsec/certificates/{name}

Get details of a specific certificate.

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/loxilb-gw-01
```

**Response:**
```json
{
  "name": "loxilb-gw-01",
  "subject": "CN=loxilb-gw-01, O=Telco Corp, C=US",
  "issuer": "CN=Telco Root CA, O=Telco Corp, C=US",
  "serial": "01:23:45:67:89:ab:cd:ef",
  "not_before": "2026-01-01T00:00:00Z",
  "not_after": "2029-01-01T00:00:00Z",
  "status": "valid",
  "days_until_expiry": 1080,
  "san": ["7.7.7.1", "loxilb-gw-01.example.com"],
  "key_usage": ["digitalSignature", "keyEncipherment"],
  "extended_key_usage": ["serverAuth", "clientAuth"],
  "signature_algorithm": "sha256WithRSAEncryption",
  "public_key_algorithm": "rsaEncryption",
  "public_key_size": 2048,
  "fingerprint_sha256": "ab:cd:ef:01:23:45:67:89:...",
  "installed_at": "2026-01-16T10:30:00Z",
  "pem": "-----BEGIN CERTIFICATE-----\nMIIDXTCC...\n-----END CERTIFICATE-----"
}
```

**Response Codes:**
- `200 OK` - Certificate details returned
- `404 Not Found` - Certificate not found

---

### DELETE /config/ipsec/certificates/{name}

Delete a certificate and its private key.

**Request:**
```bash
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/certificates/loxilb-gw-01
```

**Response:**
```json
{
  "status": "success",
  "message": "Certificate loxilb-gw-01 deleted"
}
```

**Validation:**
- Cannot delete if certificate is in use by active tunnels
- Must first remove tunnels or update them to use different certificate

**Response Codes:**
- `200 OK` - Certificate deleted
- `404 Not Found` - Certificate not found
- `409 Conflict` - Certificate in use by active tunnels

---

### POST /config/ipsec/certificates/{name}/validate

Validate certificate without installing (dry-run).

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates/test-cert/validate \
  -H "Content-Type: application/json" \
  -d '{
    "certificate": "<PEM-encoded certificate>",
    "private_key": "<PEM-encoded private key>"
  }'
```

**Response:**
```json
{
  "valid": true,
  "checks": {
    "pem_format": "passed",
    "key_certificate_match": "passed",
    "expiration": "passed",
    "key_strength": "passed",
    "chain_validation": "passed"
  },
  "warnings": [
    "Certificate expires in 45 days"
  ],
  "certificate_info": {
    "subject": "CN=test-cert",
    "not_after": "2026-03-01T00:00:00Z"
  }
}
```

**Response Codes:**
- `200 OK` - Validation complete (check `valid` field)
- `400 Bad Request` - Invalid PEM format

---

### POST /config/ipsec/ca-certificates

Upload a CA certificate to the trust store.

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/ca-certificates \
  -H "Content-Type: application/json" \
  -d '{
    "name": "telco-root-ca",
    "certificate": "-----BEGIN CERTIFICATE-----\nMIIDZTCC...\n-----END CERTIFICATE-----"
  }'
```

**Response:**
```json
{
  "status": "success",
  "message": "CA certificate installed",
  "ca_certificate": {
    "name": "telco-root-ca",
    "subject": "CN=Telco Root CA, O=Telco Corp, C=US",
    "not_after": "2036-01-01T00:00:00Z",
    "is_ca": true,
    "installed_at": "2026-01-16T10:30:00Z"
  }
}
```

**Response Codes:**
- `201 Created` - CA certificate installed
- `400 Bad Request` - Invalid certificate or not a CA certificate

---

### GET /config/ipsec/ca-certificates/all

List all CA certificates in trust store.

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/ca-certificates/all
```

**Response:**
```json
{
  "ca_certificates": [
    {
      "name": "telco-root-ca",
      "subject": "CN=Telco Root CA, O=Telco Corp, C=US",
      "not_after": "2036-01-01T00:00:00Z",
      "installed_at": "2026-01-16T10:30:00Z"
    }
  ]
}
```

---

### DELETE /config/ipsec/ca-certificates/{name}

Remove a CA certificate from trust store.

**Request:**
```bash
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/ca-certificates/telco-root-ca
```

**Response Codes:**
- `200 OK` - CA certificate removed
- `409 Conflict` - CA certificate in use by existing device certificates

---

## 3. Status and Monitoring

### GET /status/ipsec

Get overall IPsec system status.

**Note:** Status endpoints use `/status/*` prefix in loxilb (see `/status/device`, `/status/process`).

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/status/ipsec
```

**Response:**
```json
{
  "enabled": true,
  "fast_path_enabled": true,
  "hw_offload_enabled": true,
  "hw_offload_type": "qat",
  "total_sas": 1542,
  "active_sas": 1540,
  "rekeying_sas": 2,
  "expired_sas": 0,
  "fast_path_hits": 15420000,
  "slow_path_hits": 1542,
  "fast_path_ratio": 0.9999,
  "total_throughput_gbps": 45.2,
  "avg_latency_us": 5.3,
  "p99_latency_us": 12.8,
  "uptime_seconds": 86400,
  "last_sync_time": "2026-01-16T10:30:00Z"
}
```

**Response Codes:**
- `200 OK` - Status retrieved
- `500 Internal Server Error` - Failed to read status

---

### GET /config/ipsec/stats

Get detailed IPsec statistics.

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/stats
```

**Response:**
```json
{
  "global": {
    "rx_packets": 150000000,
    "rx_bytes": 192000000000,
    "tx_packets": 150000000,
    "tx_bytes": 192000000000,
    "rx_errors": 42,
    "tx_errors": 15,
    "rx_dropped": 128,
    "tx_dropped": 5
  },
  "fast_path": {
    "hits": 15420000,
    "misses": 1542,
    "hit_rate": 0.9999
  },
  "hardware": {
    "qat_offload_hits": 14000000,
    "qat_offload_errors": 5,
    "cpu_decrypt": 1420000
  },
  "security": {
    "replay_errors": 42,
    "auth_errors": 0,
    "decrypt_errors": 0,
    "sequence_overflows": 0
  },
  "performance": {
    "avg_decrypt_latency_us": 5.3,
    "p50_decrypt_latency_us": 4.8,
    "p99_decrypt_latency_us": 12.8,
    "p999_decrypt_latency_us": 25.0
  }
}
```

**Response Codes:**
- `200 OK` - Statistics retrieved
- `500 Internal Server Error` - Failed to read statistics

---

## 3. Security Association Management

### GET /config/ipsec/sa/all

List all Security Associations.

**Note:** loxilb uses `/all` suffix for list endpoints (e.g., `/config/firewall/all`, `/config/loadbalancer/all`).

**Request:**
```bash
curl -X GET "http://localhost:11111/netlox/v1/config/ipsec/sa/all?state=active&limit=100"
```

**Query Parameters:**
- `state` (optional): Filter by state (`active`, `rekeying`, `expired`)
- `direction` (optional): Filter by direction (`inbound`, `outbound`)
- `limit` (optional): Max number of results (default: 100)
- `offset` (optional): Pagination offset (default: 0)

**Response:**
```json
{
  "total": 1542,
  "returned": 100,
  "offset": 0,
  "sas": [
    {
      "spi": "0x12345678",
      "dst_addr": "7.7.7.254",
      "src_addr": "7.7.7.1",
      "direction": "inbound",
      "state": "active",
      "mode": "tunnel",
      "enc_algorithm": "aes-gcm-256",
      "auth_algorithm": "hmac-sha256",
      "fast_path": true,
      "hw_offload": "qat",
      "install_time": "2026-01-16T08:00:00Z",
      "lifetime_seconds": 3600,
      "remaining_seconds": 2847,
      "packets": 1000000,
      "bytes": 1280000000,
      "errors": 0
    }
  ]
}
```

**Response Codes:**
- `200 OK` - SAs retrieved
- `400 Bad Request` - Invalid query parameters
- `500 Internal Server Error` - Query failed

---

### GET /config/ipsec/sa/{spi}

Get details of a specific Security Association.

**Request:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/sa/0x12345678
```

**Response:**
```json
{
  "spi": "0x12345678",
  "dst_addr": "7.7.7.254",
  "src_addr": "7.7.7.1",
  "direction": "inbound",
  "state": "active",
  "mode": "tunnel",
  "enc_algorithm": "aes-gcm-256",
  "enc_key_length": 256,
  "auth_algorithm": "hmac-sha256",
  "auth_key_length": 256,
  "icv_length": 16,
  "fast_path": true,
  "hw_offload": "qat",
  "hw_ctx_id": 42,
  "install_time": "2026-01-16T08:00:00Z",
  "lifetime_seconds": 3600,
  "remaining_seconds": 2847,
  "last_seen": "2026-01-16T10:30:00Z",
  "sequence_number": 1000000,
  "replay_window": "0xFFFFFFFFFFFFFFFF",
  "statistics": {
    "rx_packets": 1000000,
    "rx_bytes": 1280000000,
    "tx_packets": 0,
    "tx_bytes": 0,
    "rx_errors": 0,
    "tx_errors": 0,
    "rx_dropped": 0,
    "tx_dropped": 0,
    "replay_errors": 0,
    "auth_errors": 0,
    "decrypt_errors": 0,
    "fast_path_hits": 1000000,
    "slow_path_hits": 0,
    "hw_offload_hits": 950000
  }
}
```

**Response Codes:**
- `200 OK` - SA retrieved
- `404 Not Found` - SPI does not exist
- `500 Internal Server Error` - Query failed

---

### DELETE /config/ipsec/sa/{spi}

Manually delete a Security Association.

**Request:**
```bash
curl -X DELETE http://localhost:11111/netlox/v1/config/ipsec/sa/0x12345678
```

**Response:**
```json
{
  "status": "success",
  "message": "SA deleted",
  "spi": "0x12345678"
}
```

**Response Codes:**
- `200 OK` - SA deleted
- `404 Not Found` - SPI does not exist
- `500 Internal Server Error` - Deletion failed

---

## 4. Tunnel Management (Simplified API)

### POST /config/ipsec/tunnels

Create a new IPsec tunnel with auto-configuration.

**Note:** Using plural `/tunnels` to match loxilb conventions (e.g., `/config/loadbalancer`, `/config/firewall`).

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-tunnel-1",
    "local_addr": "7.7.7.1",
    "remote_addr": "7.7.7.254",
    "local_subnet": "192.168.10.0/24",
    "remote_subnet": "192.168.20.0/24",
    "auth_mode": "psk",
    "psk": "MySecretPreSharedKey",
    "ike_lifetime": 28800,
    "sa_lifetime": 3600,
    "dpd_enabled": true,
    "auto_start": true
  }'
```

**Request Body Schema (PSK Authentication):**
```json
{
  "name": "n2-tunnel-1",
  "local_addr": "7.7.7.1",
  "remote_addr": "7.7.7.254",
  "local_subnet": "192.168.10.0/24",
  "remote_subnet": "192.168.20.0/24",
  "auth_mode": "psk",
  "psk": "MySecretPreSharedKey",
  "ike_version": 2,
  "ike_lifetime": 28800,
  "ike_proposals": [
    "aes256-sha256-modp2048"
  ],
  "esp_proposals": [
    "aes256gcm128"
  ],
  "sa_lifetime": 3600,
  "dpd_enabled": true,
  "dpd_interval": 30,
  "auto_start": true,
  "fast_path": true,
  "hw_offload": "auto"
}
```

**Request Body Schema (Certificate Authentication):**
```json
{
  "name": "n2-tunnel-2",
  "local_addr": "7.7.7.1",
  "remote_addr": "31.31.31.1",
  "local_subnet": "192.168.1.0/24",
  "remote_subnet": "10.10.10.0/24",
  "auth_mode": "certificate",
  "certificate_name": "loxilb-gw-01",
  "remote_ca_name": "telco-root-ca",
  "ike_version": 2,
  "ike_lifetime": 28800,
  "sa_lifetime": 3600,
  "dpd_enabled": true,
  "auto_start": true,
  "fast_path": true,
  "hw_offload": "auto"
}
```

**Authentication Modes:**

| Mode | Required Fields | Use Case |
|------|----------------|----------|
| `psk` | `psk` | Testing, small deployments (10-50 tunnels) |
| `certificate` | `certificate_name`, `remote_ca_name` | Production, large scale (100+ tunnels) |

**Certificate Mode Validation:**
When `auth_mode: "certificate"`:
1. Verify `certificate_name` exists in certificate store (`GET /config/ipsec/certificates/{name}`)
2. Verify certificate is valid (not expired)
3. Verify `remote_ca_name` exists in CA trust store (`GET /config/ipsec/ca-certificates/{name}`)
4. Verify certificate has required key usage (digitalSignature, keyEncipherment)
5. Generate strongSwan configuration with certificate paths

**Generated strongSwan Config (Certificate):**
```conf
conn n2-tunnel-2
    left=7.7.7.1
    leftsubnet=192.168.1.0/24
    leftcert=loxilb-gw-01.pem
    right=31.31.31.1
    rightsubnet=10.10.10.0/24
    rightca=\"CN=Telco Root CA, O=Telco Corp, C=US\"
    auto=start
```

**Request Body (All Fields):**
```json
{
  "name": "n2-tunnel-1",
  "local_addr": "7.7.7.1",
  "remote_addr": "7.7.7.254",
  "local_subnet": "192.168.10.0/24",
  "remote_subnet": "192.168.20.0/24",
  "psk": "MySecretPreSharedKey",
  "ike_version": 2,
  "ike_lifetime": 28800,
  "ike_proposals": [
    "aes256-sha256-modp2048"
  ],
  "esp_proposals": [
    "aes256gcm128"
  ],
  "sa_lifetime": 3600,
  "dpd_enabled": true,
  "dpd_interval": 30,
  "auto_start": true,
  "fast_path": true,
  "hw_offload": "auto"
}
```

**Response:**
```json
{
  "status": "success",
  "message": "IPsec tunnel created and started",
  "tunnel": {
    "name": "n2-tunnel-1",
    "id": "tunnel-123",
    "local_addr": "7.7.7.1",
    "remote_addr": "7.7.7.254",
    "state": "connected",
    "vti_interface": "vti100",
    "inbound_spi": "0x12345678",
    "outbound_spi": "0x87654321",
    "created_at": "2026-01-16T10:30:00Z"
  }
}
```

**Response Codes:**
- `201 Created` - Tunnel created
- `400 Bad Request` - Invalid configuration
- `409 Conflict` - Tunnel already exists
- `500 Internal Server Error` - Creation failed

---

### GET /ipsec/tunnel

List all IPsec tunnels.

**Request:**
```bash
curl -X GET http://localhost:8080/ipsec/tunnel
```

**Response:**
```json
{
  "total": 5,
  "tunnels": [
    {
      "name": "n2-tunnel-1",
      "id": "tunnel-123",
      "local_addr": "7.7.7.1",
      "remote_addr": "7.7.7.254",
      "state": "connected",
      "vti_interface": "vti100",
      "inbound_spi": "0x12345678",
      "outbound_spi": "0x87654321",
      "uptime_seconds": 3600,
      "rx_bytes": 1280000000,
      "tx_bytes": 1280000000
    }
  ]
}
```

**Response Codes:**
- `200 OK` - Tunnels retrieved
- `500 Internal Server Error` - Query failed

---

### GET /ipsec/tunnel/{name}

Get details of a specific tunnel.

**Request:**
```bash
curl -X GET http://localhost:8080/ipsec/tunnel/n2-tunnel-1
```

**Response:**
```json
{
  "name": "n2-tunnel-1",
  "id": "tunnel-123",
  "local_addr": "7.7.7.1",
  "remote_addr": "7.7.7.254",
  "local_subnet": "192.168.10.0/24",
  "remote_subnet": "192.168.20.0/24",
  "state": "connected",
  "vti_interface": "vti100",
  "inbound_sa": {
    "spi": "0x12345678",
    "state": "active",
    "packets": 1000000
  },
  "outbound_sa": {
    "spi": "0x87654321",
    "state": "active",
    "packets": 1000000
  },
  "ike_state": "established",
  "dpd_state": "alive",
  "last_dpd": "2026-01-16T10:29:30Z",
  "config": {
    "ike_version": 2,
    "ike_lifetime": 28800,
    "sa_lifetime": 3600,
    "fast_path": true,
    "hw_offload": "qat"
  },
  "created_at": "2026-01-16T08:00:00Z",
  "uptime_seconds": 9000
}
```

**Response Codes:**
- `200 OK` - Tunnel retrieved
- `404 Not Found` - Tunnel does not exist
- `500 Internal Server Error` - Query failed

---

### DELETE /ipsec/tunnel/{name}

Delete an IPsec tunnel.

**Request:**
```bash
curl -X DELETE http://localhost:8080/ipsec/tunnel/n2-tunnel-1
```

**Response:**
```json
{
  "status": "success",
  "message": "IPsec tunnel deleted",
  "tunnel_name": "n2-tunnel-1"
}
```

**Response Codes:**
- `200 OK` - Tunnel deleted
- `404 Not Found` - Tunnel does not exist
- `500 Internal Server Error` - Deletion failed

---

## 5. Command-Line Interface (loxicmd)

### Create Tunnel

```bash
loxicmd create ipsec-tunnel n2-tunnel-1 \
  --local=7.7.7.1 \
  --remote=7.7.7.254 \
  --local-subnet=192.168.10.0/24 \
  --remote-subnet=192.168.20.0/24 \
  --psk="MySecretKey" \
  --auto-start \
  --fast-path \
  --hw-offload=auto
```

### List Tunnels

```bash
loxicmd get ipsec-tunnel

# Output:
NAME          STATE       LOCAL         REMOTE        UPTIME
n2-tunnel-1   connected   7.7.7.1       7.7.7.254     2h15m
n2-tunnel-2   connected   8.8.8.1       8.8.8.254     1h30m
```

### Get Tunnel Details

```bash
loxicmd get ipsec-tunnel n2-tunnel-1 -o json

# Output: (JSON format)
```

### Delete Tunnel

```bash
loxicmd delete ipsec-tunnel n2-tunnel-1
```

### Get IPsec Status

```bash
loxicmd get ipsec-status

# Output:
IPsec Offload: Enabled
Fast-Path: Enabled
HW Offload: QAT
Total SAs: 1542
Active SAs: 1540
Fast-Path Hits: 15420000 (99.99%)
Throughput: 45.2 Gbps
Avg Latency: 5.3 µs
```

### Get SA List

```bash
loxicmd get ipsec-sa

# Output:
SPI         STATE    DIRECTION  FAST-PATH  HW-OFFLOAD  PACKETS
0x12345678  active   inbound    yes        qat         1000000
0x87654321  active   outbound   yes        qat         1000000
0xAABBCCDD  rekeying inbound    yes        qat         500000
```

### Get SA Details

```bash
loxicmd get ipsec-sa 0x12345678 -o yaml

# Output: (YAML format)
```

---

## 6. WebSocket API (Real-time Updates)

### Connect to WebSocket

```javascript
const ws = new WebSocket('ws://localhost:8080/ipsec/ws');

ws.onopen = () => {
  console.log('Connected to IPsec updates');
  
  // Subscribe to events
  ws.send(JSON.stringify({
    action: 'subscribe',
    events: ['sa_added', 'sa_deleted', 'sa_rekeying', 'stats_update']
  }));
};

ws.onmessage = (event) => {
  const data = JSON.parse(event.data);
  console.log('Event:', data);
};
```

### Event Types

**1. SA Added:**
```json
{
  "event": "sa_added",
  "timestamp": "2026-01-16T10:30:00Z",
  "data": {
    "spi": "0x12345678",
    "dst_addr": "7.7.7.254",
    "direction": "inbound",
    "fast_path": true
  }
}
```

**2. SA Deleted:**
```json
{
  "event": "sa_deleted",
  "timestamp": "2026-01-16T10:30:00Z",
  "data": {
    "spi": "0x12345678",
    "reason": "expired"
  }
}
```

**3. SA Rekeying:**
```json
{
  "event": "sa_rekeying",
  "timestamp": "2026-01-16T10:30:00Z",
  "data": {
    "old_spi": "0x12345678",
    "new_spi": "0x23456789",
    "overlap_seconds": 30
  }
}
```

**4. Statistics Update (every 5 seconds):**
```json
{
  "event": "stats_update",
  "timestamp": "2026-01-16T10:30:05Z",
  "data": {
    "throughput_gbps": 45.2,
    "avg_latency_us": 5.3,
    "fast_path_hits": 15420000,
    "active_sas": 1540
  }
}
```

---

## 7. OpenAPI/Swagger Specification

The full OpenAPI 3.0 specification is available at:

```
http://localhost:8080/ipsec/swagger.yaml
```

Import into Swagger UI:
```
http://localhost:8080/swagger-ui/
```

---

## 8. Error Codes

| HTTP Code | Error Code | Description |
|-----------|-----------|-------------|
| 400 | `IPSEC_ERR_INVALID_CONFIG` | Invalid configuration parameters |
| 404 | `IPSEC_ERR_SA_NOT_FOUND` | SPI does not exist |
| 404 | `IPSEC_ERR_TUNNEL_NOT_FOUND` | Tunnel does not exist |
| 409 | `IPSEC_ERR_TUNNEL_EXISTS` | Tunnel already exists |
| 500 | `IPSEC_ERR_EBPF_MAP` | eBPF map operation failed |
| 500 | `IPSEC_ERR_NETLINK` | NETLINK/XFRM error |
| 500 | `IPSEC_ERR_HW_OFFLOAD` | Hardware offload error |
| 503 | `IPSEC_ERR_NOT_ENABLED` | IPsec offload not enabled |

**Error Response Format:**
```json
{
  "error": {
    "code": "IPSEC_ERR_SA_NOT_FOUND",
    "message": "Security Association with SPI 0x12345678 not found",
    "details": {
      "spi": "0x12345678",
      "suggestions": [
        "Check if SA was deleted",
        "Verify SPI format (must be hex with 0x prefix)"
      ]
    }
  }
}
```

---

## 9. API Implementation Plan

### 9.1 Swagger/OpenAPI Extension

**File:** `api/swagger.yml`

Add new IPsec paths after existing security endpoints (line ~600):

```yaml
#----------------------------------------------
# IPsec Offload Configuration
#----------------------------------------------
  '/config/ipsec':
    get:
      summary: Get IPsec offload configuration
      tags:
        - ipsec
    post:
      summary: Update IPsec offload configuration
      tags:
        - ipsec
    
  '/config/ipsec/tunnels':
    get:
      summary: List all IPsec tunnels
      tags:
        - ipsec
    post:
      summary: Create IPsec tunnel
      tags:
        - ipsec
    delete:
      summary: Delete all IPsec tunnels
      tags:
        - ipsec

  '/config/ipsec/tunnels/{tunnel_name}':
    get:
      summary: Get specific tunnel
      tags:
        - ipsec
    delete:
      summary: Delete tunnel
      tags:
        - ipsec

  '/config/ipsec/sa/all':
    get:
      summary: Get all Security Associations
      tags:
        - ipsec

  '/config/ipsec/sa/{spi}':
    get:
      summary: Get SA by SPI
      tags:
        - ipsec
    delete:
      summary: Delete SA
      tags:
        - ipsec

  '/config/ipsec/stats':
    get:
      summary: Get IPsec statistics
      tags:
        - ipsec

  '/config/ipsec/stats/reset':
    post:
      summary: Reset statistics
      tags:
        - ipsec
```

**Schema Definitions** (add to `definitions:` section):

```yaml
  IPsecConfigEntry:
    type: object
    required:
      - fast_path_enabled
    properties:
      fast_path_enabled:
        type: boolean
      hw_offload_enabled:
        type: boolean
      hw_offload_type:
        type: string
        enum: [qat, dpaa2, none]
      anti_replay_enabled:
        type: boolean
      sa_lifetime_warn_seconds:
        type: integer
      seq_overflow_action:
        type: string
        enum: [rekey, drop]
      mtu:
        type: integer

  IPsecTunnelEntry:
    type: object
    required:
      - name
      - local_ip
      - remote_ip
    properties:
      name:
        type: string
      local_ip:
        type: string
      remote_ip:
        type: string
      spi_in:
        type: string
        pattern: '^0x[0-9a-fA-F]{1,8}$'
      spi_out:
        type: string
      encryption:
        type: string
        enum: [aes-gcm-128, aes-gcm-256, aes-cbc]
      authentication:
        type: string
        enum: [hmac-sha256, hmac-sha384, hmac-sha512]
      key_in:
        type: string
        format: base64
      key_out:
        type: string
        format: base64
      selector:
        $ref: '#/definitions/IPsecSelector'

  IPsecSelector:
    type: object
    properties:
      src_cidr:
        type: string
      dst_cidr:
        type: string
      protocol:
        type: integer
      src_port:
        type: integer
      dst_port:
        type: integer
```

---

### 9.2 Handler Implementation Pattern

**File:** `api/restapi/handler/ipsec.go` (new file)

Follow existing handler patterns (firewall.go, loadbalancer.go):

```go
/*
 * Copyright (c) 2022 NetLOX Inc
 * Licensed under the Apache License, Version 2.0
 */
package handler

import (
	"github.com/go-openapi/runtime/middleware"
	"github.com/loxilb-io/loxilb/api/models"
	"github.com/loxilb-io/loxilb/api/restapi/operations"
	cmn "github.com/loxilb-io/loxilb/common"
	tk "github.com/loxilb-io/loxilib"
)

// ConfigGetIPsec - GET /config/ipsec
func ConfigGetIPsec(params operations.GetConfigIpsecParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: IPsec GET called by %s\n", params.HTTPRequest.RemoteAddr)
	
	cfg, err := ApiHooks.NetIPsecGetConfig()
	if err != nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}
	
	return operations.NewGetConfigIpsecOK().WithPayload(cfg)
}

// ConfigPostIPsec - POST /config/ipsec
func ConfigPostIPsec(params operations.PostConfigIpsecParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: IPsec POST called by %s\n", params.HTTPRequest.RemoteAddr)
	
	config := cmn.IPsecConfigMod{
		FastPathEnabled:       params.Attr.FastPathEnabled,
		HwOffloadEnabled:      params.Attr.HwOffloadEnabled,
		HwOffloadType:         params.Attr.HwOffloadType,
		AntiReplayEnabled:     params.Attr.AntiReplayEnabled,
		SaLifetimeWarnSeconds: uint32(params.Attr.SaLifetimeWarnSeconds),
		SeqOverflowAction:     params.Attr.SeqOverflowAction,
		Mtu:                   uint16(params.Attr.Mtu),
	}
	
	_, err := ApiHooks.NetIPsecConfigSet(&config)
	if err != nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}
	
	return &ResultResponse{Result: "Success"}
}

// ConfigPostIPsecTunnel - POST /config/ipsec/tunnels
func ConfigPostIPsecTunnel(params operations.PostConfigIpsecTunnelsParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogInfo, "[IPsec] Tunnel create: %s (%s <-> %s)\n",
		params.Attr.Name, params.Attr.LocalIP, params.Attr.RemoteIP)
	
	tunnel := cmn.IPsecTunnelMod{
		Name:           params.Attr.Name,
		LocalIP:        params.Attr.LocalIP,
		RemoteIP:       params.Attr.RemoteIP,
		SpiIn:          params.Attr.SpiIn,
		SpiOut:         params.Attr.SpiOut,
		Encryption:     params.Attr.Encryption,
		Authentication: params.Attr.Authentication,
		KeyIn:          params.Attr.KeyIn,
		KeyOut:         params.Attr.KeyOut,
		// Selector fields...
	}
	
	_, err := ApiHooks.NetIPsecTunnelAdd(&tunnel)
	if err != nil {
		return &ErrorResponse{Payload: ResultErrorResponseErrorMessage(err.Error())}
	}
	
	return &ResultResponse{Result: "Success"}
}

// Additional handlers: ConfigGetIPsecTunnels, ConfigDeleteIPsecTunnel,
// ConfigGetIPsecSA, ConfigGetIPsecStats, etc.
```

**Key Pattern Elements:**
- Use `ApiHooks` interface for backend communication
- Follow `tk.LogIt()` logging conventions
- Return `&ResultResponse{Result: "Success"}` on success
- Return `&ErrorResponse{Payload: ...}` on error
- Add `[IPsec]` tag for log filtering

---

### 9.3 Operation File Structure

Operations auto-generated by `build_api.sh` from swagger.yml:

```
api/restapi/operations/
├── get_config_ipsec.go
├── get_config_ipsec_parameters.go
├── get_config_ipsec_responses.go
├── get_config_ipsec_urlbuilder.go
├── post_config_ipsec.go
├── post_config_ipsec_parameters.go
├── post_config_ipsec_responses.go
├── post_config_ipsec_tunnels.go
├── get_config_ipsec_tunnels_all.go
├── delete_config_ipsec_tunnels_tunnel_name.go
├── get_config_ipsec_sa_all.go
├── get_config_ipsec_sa_spi.go
├── delete_config_ipsec_sa_spi.go
├── get_config_ipsec_stats.go
└── post_config_ipsec_stats_reset.go
```

**Regeneration Command:**
```bash
cd api/
./build_api.sh
```

---

### 9.4 Backend Hook Interface

**File:** `common/common.go`

Extend `NetHookInterface`:

```go
type NetHookInterface interface {
	// Existing methods...
	NetFwRuleAdd(fwMod *FwRuleMod) (int, error)
	NetLbRuleAdd(lbMod *LbRuleMod) (int, error)
	
	// New IPsec methods
	NetIPsecGetConfig() (*IPsecConfig, error)
	NetIPsecConfigSet(cfg *IPsecConfigMod) (int, error)
	NetIPsecTunnelAdd(tunnel *IPsecTunnelMod) (int, error)
	NetIPsecTunnelDelete(name string) (int, error)
	NetIPsecTunnelGet(name string) (*IPsecTunnel, error)
	NetIPsecTunnelGetAll() ([]*IPsecTunnel, error)
	NetIPsecSAGet(spi string) (*IPsecSA, error)
	NetIPsecSAGetAll() ([]*IPsecSA, error)
	NetIPsecSADelete(spi string) (int, error)
	NetIPsecStatsGet() (*IPsecStats, error)
	NetIPsecStatsReset() (int, error)
}

// Data structures
type IPsecConfigMod struct {
	FastPathEnabled       bool
	HwOffloadEnabled      bool
	HwOffloadType         string
	AntiReplayEnabled     bool
	SaLifetimeWarnSeconds uint32
	SeqOverflowAction     string
	Mtu                   uint16
}

type IPsecTunnelMod struct {
	Name           string
	LocalIP        string
	RemoteIP       string
	SpiIn          string
	SpiOut         string
	Encryption     string
	Authentication string
	KeyIn          string
	KeyOut         string
	Selector       IPsecSelector
}

type IPsecSelector struct {
	SrcCIDR  string
	DstCIDR  string
	Protocol uint8
	SrcPort  uint16
	DstPort  uint16
}
```

---

### 9.5 Backend Implementation

**File:** `pkg/loxinet/ipsec.go` (new file)

```go
package loxinet

import (
	cmn "github.com/loxilb-io/loxilb/common"
	tk "github.com/loxilb-io/loxilib"
)

// NetIPsecGetConfig - retrieve IPsec configuration
func (mh *LoxinetH) NetIPsecGetConfig() (*cmn.IPsecConfig, error) {
	mh.mtx.RLock()
	defer mh.mtx.RUnlock()
	
	return &cmn.IPsecConfig{
		FastPathEnabled:   mh.ipsec.fastPathEnabled,
		HwOffloadEnabled:  mh.ipsec.hwOffloadEnabled,
		HwOffloadType:     mh.ipsec.hwOffloadType,
		// ... other fields
	}, nil
}

// NetIPsecTunnelAdd - add IPsec tunnel
func (mh *LoxinetH) NetIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) (int, error) {
	mh.mtx.Lock()
	defer mh.mtx.Unlock()
	
	// 1. Validate tunnel parameters
	if err := validateIPsecTunnel(tm); err != nil {
		return IPsecErrInvalidConfig, err
	}
	
	// 2. Check duplicate
	if _, exists := mh.ipsec.tunnels[tm.Name]; exists {
		return IPsecErrTunnelExists, fmt.Errorf("tunnel %s exists", tm.Name)
	}
	
	// 3. Parse SPI
	spiIn, err := parseSPI(tm.SpiIn)
	if err != nil {
		return IPsecErrInvalidSPI, err
	}
	
	// 4. Add to eBPF map
	if err := mh.dp.DpIPsecTunnelAdd(tm); err != nil {
		return IPsecErrEbpfMap, err
	}
	
	// 5. Store in local state
	mh.ipsec.tunnels[tm.Name] = &IPsecTunnel{
		Name:     tm.Name,
		LocalIP:  tm.LocalIP,
		RemoteIP: tm.RemoteIP,
		SpiIn:    spiIn,
		// ... other fields
	}
	
	tk.LogIt(tk.LogInfo, "[IPsec] Tunnel %s added: %s <-> %s\n", 
		tm.Name, tm.LocalIP, tm.RemoteIP)
	
	return 0, nil
}

// Additional methods: NetIPsecTunnelDelete, NetIPsecSAGet, etc.
```

---

### 9.6 eBPF Datapath Integration

**File:** `pkg/loxinet/dpebpf_linux.go`

Add wrapper functions for eBPF map operations:

```go
// DpIPsecTunnelAdd - add tunnel to eBPF
func (dp *DpEbpfH) DpIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) error {
	key := C.struct_ipsec_sa_key_st{
		spi: C.uint(parseSPI(tm.SpiIn)),
	}
	
	dat := C.struct_ipsec_sa_val_st{
		tunnel_id:    C.uint(getTunnelID(tm.Name)),
		local_ip:     ipToC(tm.LocalIP),
		remote_ip:    ipToC(tm.RemoteIP),
		encryption:   encryptionToC(tm.Encryption),
		// ... copy keys, selectors
	}
	
	ret := C.llb_add_map_elem(C.LL_DP_IPSEC_SA_MAP, 
		unsafe.Pointer(&key), unsafe.Pointer(&dat))
	
	if ret != 0 {
		tk.LogIt(tk.LogError, "[DP] IPsec SA add failed: %d\n", ret)
		return EbpfErrIpsecAdd
	}
	
	return nil
}

// DpIPsecTunnelDelete, DpIPsecSAGet, DpIPsecStatsGet...
```

---

### 9.7 Registration in API Server

**File:** `api/restapi/configure_loxilb_rest_api.go`

Register handlers (around line 200):

```go
func configureAPI(api *operations.LoxilbRestAPIAPI) http.Handler {
	// Existing handlers...
	api.PostConfigFirewallHandler = operations.PostConfigFirewallHandlerFunc(handler.ConfigPostFW)
	api.GetConfigLoadbalancerAllHandler = operations.GetConfigLoadbalancerAllHandlerFunc(handler.ConfigGetLoadbalancerAll)
	
	// IPsec handlers
	api.GetConfigIpsecHandler = operations.GetConfigIpsecHandlerFunc(handler.ConfigGetIPsec)
	api.PostConfigIpsecHandler = operations.PostConfigIpsecHandlerFunc(handler.ConfigPostIPsec)
	api.GetConfigIpsecTunnelsHandler = operations.GetConfigIpsecTunnelsHandlerFunc(handler.ConfigGetIPsecTunnels)
	api.PostConfigIpsecTunnelsHandler = operations.PostConfigIpsecTunnelsHandlerFunc(handler.ConfigPostIPsecTunnel)
	api.DeleteConfigIpsecTunnelsTunnelNameHandler = operations.DeleteConfigIpsecTunnelsTunnelNameHandlerFunc(handler.ConfigDeleteIPsecTunnel)
	api.GetConfigIpsecSaAllHandler = operations.GetConfigIpsecSaAllHandlerFunc(handler.ConfigGetIPsecSAAll)
	api.GetConfigIpsecSaSpiHandler = operations.GetConfigIpsecSaSpiHandlerFunc(handler.ConfigGetIPsecSA)
	api.DeleteConfigIpsecSaSpiHandler = operations.DeleteConfigIpsecSaSpiHandlerFunc(handler.ConfigDeleteIPsecSA)
	api.GetConfigIpsecStatsHandler = operations.GetConfigIpsecStatsHandlerFunc(handler.ConfigGetIPsecStats)
	api.PostConfigIpsecStatsResetHandler = operations.PostConfigIpsecStatsResetHandlerFunc(handler.ConfigPostIPsecStatsReset)
	
	return setupGlobalMiddleware(api.Serve(setupMiddlewares))
}
```

---

### 9.8 Build and Test Workflow

**Build Steps:**

```bash
# 1. Update swagger.yml with IPsec definitions
vim api/swagger.yml

# 2. Regenerate API operations
cd api/
./build_api.sh

# 3. Create handler file
vim api/restapi/handler/ipsec.go

# 4. Update common interface
vim common/common.go

# 5. Implement backend logic
vim pkg/loxinet/ipsec.go

# 6. Add eBPF wrappers
vim pkg/loxinet/dpebpf_linux.go

# 7. Register handlers
vim api/restapi/configure_loxilb_rest_api.go

# 8. Build
make build

# 9. Run loxilb
sudo ./loxilb

# 10. Test API
curl -X GET http://localhost:11111/netlox/v1/config/ipsec
```

**Testing:**

```bash
# Enable IPsec offload
curl -X POST http://localhost:11111/netlox/v1/config/ipsec \
  -H "Content-Type: application/json" \
  -d '{"fast_path_enabled":true,"hw_offload_enabled":true}'

# Create tunnel
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name":"n2-tunnel-1",
    "local_ip":"192.168.1.10",
    "remote_ip":"192.168.1.20",
    "spi_in":"0x12345678",
    "spi_out":"0x87654321",
    "encryption":"aes-gcm-256",
    "authentication":"hmac-sha256"
  }'

# Get statistics
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/stats
```

---

### 9.9 Implementation Phases

**Phase 1: Basic API Structure (Week 1-2)**
- Extend swagger.yml
- Generate operation files
- Create handler skeleton
- Basic GET/POST endpoints

**Phase 2: Backend Integration (Week 3-4)**
- Implement `NetIPsecXXX` methods in loxinet
- Add eBPF map wrappers in dpebpf_linux.go
- Tunnel management logic

**Phase 3: Statistics & Monitoring (Week 5-6)**
- Stats collection
- WebSocket streaming
- Real-time updates

**Phase 4: Testing & Validation (Week 7-8)**
- Unit tests for handlers
- Integration tests with strongSwan
- Performance benchmarks

---

### 9.10 Error Handling Pattern

Follow existing error codes:

```go
// pkg/loxinet/ipsec.go
const (
	IPsecErrBase = 5000 + iota
	IPsecErrInvalidConfig
	IPsecErrTunnelExists
	IPsecErrTunnelNotFound
	IPsecErrSANotFound
	IPsecErrInvalidSPI
	IPsecErrEbpfMap
	IPsecErrNetlink
	IPsecErrHwOffload
	IPsecErrNotEnabled
)

func validateIPsecTunnel(tm *cmn.IPsecTunnelMod) error {
	if tm.Name == "" {
		return fmt.Errorf("tunnel name required")
	}
	if !isValidIP(tm.LocalIP) || !isValidIP(tm.RemoteIP) {
		return fmt.Errorf("invalid IP address")
	}
	if !isValidSPI(tm.SpiIn) || !isValidSPI(tm.SpiOut) {
		return fmt.Errorf("invalid SPI format")
	}
	return nil
}
```

---

## See Also

- **[Certificate Management](CERTIFICATE_MANAGEMENT_ADDITIONS.md)** - Certificate infrastructure implementation details
- **[Deployment Process](IPSEC_DEPLOYMENT_PROCESS.md)** - Production deployment workflows (PSK, Certificate, K8s)
- **[Swagger Updates](SWAGGER_YML_UPDATES.md)** - OpenAPI specification additions
- **[Testing Phase 1](IPSEC_OFFLOAD_TESTING_PHASE1.md)** - API test cases and validation
- **[Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md)** - Backend implementation tasks

---

*Return to: [Documentation Index →](IPSEC_OFFLOAD_INDEX.md)*
