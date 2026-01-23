# SNI Certificate Management - Minimal REST API

**Document Version:** 2.0 (Minimal API)
**Last Updated:** 2025-11-17
**Target Audience:** API Users, Integration Engineers, DevOps
**Component:** loxilb REST API

---

## Overview

### Design Principles

**Separation of Concerns:**
- **Existing Loadbalancer API** - Manages proxy configuration (IP, port, backends, algorithms) - **UNCHANGED**
- **New SNI API (3 endpoints only)** - Manages SNI certificate mappings for existing proxies

**Minimal Changes:**
- ✅ Only 3 new endpoints under `/api/v1/sni/certificates`
- ✅ No modifications to existing loadbalancer REST API
- ✅ Filesystem-based certificate deployment
- ✅ API only registers/unregisters certificates from filesystem

---

## Workflow

### Complete Setup Workflow

```
Step 1: Configure Loadbalancer (Existing API - Unchanged)
   POST /api/v1/config/loadbalancer
   → Creates proxy listening on IP:port

Step 2: Deploy Certificates (Manual - Filesystem)
   cp cert.crt /opt/loxilb/cert/{hostname}/server.crt
   cp cert.key /opt/loxilb/cert/{hostname}/server.key

Step 3: Register SNI Certificates (New Minimal API)
   POST /api/v1/sni/certificates
   → Loads certificate from filesystem
   → Adds to SNI cert_map for TLS handshake
```

---

## API Endpoints (3 Only)

### 1. Register SNI Certificate

**Add certificate mapping to existing proxy entry**

```http
POST /api/v1/sni/certificates
```

**Request Body:**
```json
{
  "proxy_ip": "192.168.1.100",
  "proxy_port": 443,
  "hostname": "api.example.com",
  "cert_path": "/opt/loxilb/cert/api.example.com"  // Optional, defaults to /opt/loxilb/cert/{hostname}
}
```

**Response:** `200 OK`
```json
{
  "status": "success",
  "message": "Certificate registered for api.example.com on 192.168.1.100:443",
  "certificate_loaded": true,
  "certificate_cn": "api.example.com",
  "certificate_expiry": "2026-01-15T00:00:00Z"
}
```

**Response:** `404 Not Found`
```json
{
  "status": "error",
  "error_code": "PROXY_NOT_FOUND",
  "message": "Proxy entry 192.168.1.100:443 does not exist. Create proxy first using loadbalancer API."
}
```

**Response:** `400 Bad Request`
```json
{
  "status": "error",
  "error_code": "CERT_LOAD_FAILED",
  "message": "Failed to load certificate for api.example.com",
  "details": "Certificate file not found: /opt/loxilb/cert/api.example.com/server.crt"
}
```

**What it does:**
1. Finds existing proxy entry for `192.168.1.100:443`
2. Loads certificate from `/opt/loxilb/cert/api.example.com/server.{crt,key}`
3. Creates SSL_CTX and adds to cert_map
4. **Does NOT modify proxy configuration** (backends, algorithms unchanged)

**Example:**
```bash
curl -X POST http://localhost:8080/api/v1/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "api.example.com"
  }'
```

---

### 2. Unregister SNI Certificate

**Remove certificate mapping from proxy**

```http
DELETE /api/v1/sni/certificates
```

**Request Body:**
```json
{
  "proxy_ip": "192.168.1.100",
  "proxy_port": 443,
  "hostname": "api.example.com"
}
```

**Response:** `200 OK`
```json
{
  "status": "success",
  "message": "Certificate unregistered for api.example.com",
  "certificate_cleanup": true
}
```

**Response:** `404 Not Found`
```json
{
  "status": "error",
  "error_code": "CERTIFICATE_NOT_FOUND",
  "message": "Certificate for api.example.com not registered on 192.168.1.100:443"
}
```

**What it does:**
1. Finds proxy entry for `192.168.1.100:443`
2. Removes hostname from cert_map
3. Frees SSL_CTX for this hostname
4. **Does NOT delete proxy entry** (only removes certificate mapping)

**Example:**
```bash
curl -X DELETE http://localhost:8080/api/v1/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "api.example.com"
  }'
```

---

### 3. List SNI Certificates

**Get all SNI certificate mappings for proxy**

```http
GET /api/v1/sni/certificates
```

**Query Parameters:**
- `proxy_ip` (required): Proxy IP address
- `proxy_port` (required): Proxy port

**Response:** `200 OK`
```json
{
  "proxy_ip": "192.168.1.100",
  "proxy_port": 443,
  "certificates": [
    {
      "hostname": "api.example.com",
      "cert_path": "/opt/loxilb/cert/api.example.com/server.crt",
      "certificate_cn": "api.example.com",
      "certificate_issuer": "LoxiLB CA",
      "expiry_date": "2026-01-15T00:00:00Z",
      "days_until_expiry": 45,
      "fingerprint_sha256": "12:34:56:78:..."
    },
    {
      "hostname": "web.example.com",
      "cert_path": "/opt/loxilb/cert/web.example.com/server.crt",
      "certificate_cn": "web.example.com",
      "certificate_issuer": "Let's Encrypt",
      "expiry_date": "2026-02-20T00:00:00Z",
      "days_until_expiry": 80,
      "fingerprint_sha256": "AB:CD:EF:01:..."
    }
  ],
  "total_certificates": 2
}
```

**Example:**
```bash
curl "http://localhost:8080/api/v1/sni/certificates?proxy_ip=192.168.1.100&proxy_port=443"
```

---

## Complete Workflow Example

### Multi-Tenant HTTPS Setup

```bash
#!/bin/bash
API_BASE="http://localhost:8080/api/v1"

# Step 1: Create proxy using EXISTING loadbalancer API (unchanged)
echo "Step 1: Creating loadbalancer proxy..."
curl -X POST $API_BASE/config/loadbalancer \
  -H "Content-Type: application/json" \
  -d '{
    "vip": "192.168.1.100",
    "port": 443,
    "protocol": "tcp",
    "lbmode": "fullnat",
    "select": 0,
    "endpoints": [
      {"ip": "10.0.0.1", "port": 8080},
      {"ip": "10.0.0.2", "port": 8080}
    ]
  }'

# Step 2: Deploy certificates (manual - filesystem)
echo "Step 2: Deploying certificates to filesystem..."
cp tenant1.crt /opt/loxilb/cert/tenant1.example.com/server.crt
cp tenant1.key /opt/loxilb/cert/tenant1.example.com/server.key

cp tenant2.crt /opt/loxilb/cert/tenant2.example.com/server.crt
cp tenant2.key /opt/loxilb/cert/tenant2.example.com/server.key

# Step 3: Register SNI certificates (new minimal API)
echo "Step 3: Registering SNI certificates..."
curl -X POST $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "tenant1.example.com"
  }'

curl -X POST $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "tenant2.example.com"
  }'

# Step 4: Verify setup
echo "Step 4: Listing SNI certificates..."
curl "$API_BASE/sni/certificates?proxy_ip=192.168.1.100&proxy_port=443"

# Step 5: Test TLS handshake
echo "Step 5: Testing TLS handshake..."
openssl s_client -connect 192.168.1.100:443 -servername tenant1.example.com
openssl s_client -connect 192.168.1.100:443 -servername tenant2.example.com

echo "Setup complete!"
```

---

## Error Codes

| Error Code | HTTP Status | Description |
|------------|-------------|-------------|
| PROXY_NOT_FOUND | 404 | Proxy entry doesn't exist - create using loadbalancer API first |
| CERT_LOAD_FAILED | 400 | Certificate file not found or invalid format |
| CERT_KEY_MISMATCH | 400 | Private key doesn't match certificate |
| CERTIFICATE_NOT_FOUND | 404 | Certificate not registered for this hostname |
| INVALID_HOSTNAME | 400 | Hostname doesn't comply with RFC 1123 |
| INTERNAL_ERROR | 500 | Internal server error |

---

## Integration with Existing API

### Your Existing Loadbalancer API (No Changes)

```bash
# Your existing endpoints - ALL UNCHANGED
POST /api/v1/config/loadbalancer    # Create proxy
GET /api/v1/config/loadbalancer     # List proxies
DELETE /api/v1/config/loadbalancer  # Delete proxy
PATCH /api/v1/config/loadbalancer   # Update proxy
```

**Example existing API call (still works exactly the same):**
```json
POST /api/v1/config/loadbalancer
{
  "vip": "192.168.1.100",
  "port": 443,
  "protocol": "tcp",
  "lbmode": "fullnat",
  "select": 0,
  "endpoints": [
    {"ip": "10.0.0.1", "port": 8080},
    {"ip": "10.0.0.2", "port": 8080}
  ]
}
```

**No SSL/certificate fields needed in loadbalancer API - keep it simple!**

---

## Client Library Examples

### Python Client

```python
#!/usr/bin/env python3
import requests

class LoxiLBSNIClient:
    def __init__(self, base_url="http://localhost:8080/api/v1"):
        self.base_url = base_url

    def register_sni_certificate(self, proxy_ip, proxy_port, hostname, cert_path=None):
        """Register SNI certificate for hostname."""
        payload = {
            "proxy_ip": proxy_ip,
            "proxy_port": proxy_port,
            "hostname": hostname
        }
        if cert_path:
            payload["cert_path"] = cert_path

        response = requests.post(
            f"{self.base_url}/sni/certificates",
            json=payload
        )
        return response.json()

    def unregister_sni_certificate(self, proxy_ip, proxy_port, hostname):
        """Unregister SNI certificate."""
        payload = {
            "proxy_ip": proxy_ip,
            "proxy_port": proxy_port,
            "hostname": hostname
        }
        response = requests.delete(
            f"{self.base_url}/sni/certificates",
            json=payload
        )
        return response.json()

    def list_sni_certificates(self, proxy_ip, proxy_port):
        """List all SNI certificates for proxy."""
        response = requests.get(
            f"{self.base_url}/sni/certificates",
            params={"proxy_ip": proxy_ip, "proxy_port": proxy_port}
        )
        return response.json()

# Usage
if __name__ == "__main__":
    client = LoxiLBSNIClient()

    # Register certificate
    result = client.register_sni_certificate(
        proxy_ip="192.168.1.100",
        proxy_port=443,
        hostname="api.example.com"
    )
    print(f"Certificate registered: {result}")

    # List certificates
    certs = client.list_sni_certificates("192.168.1.100", 443)
    print(f"Registered certificates: {certs}")
```

### Go Client

```go
package main

import (
    "bytes"
    "encoding/json"
    "fmt"
    "net/http"
)

type SNICertRequest struct {
    ProxyIP   string `json:"proxy_ip"`
    ProxyPort int    `json:"proxy_port"`
    Hostname  string `json:"hostname"`
    CertPath  string `json:"cert_path,omitempty"`
}

func RegisterSNICertificate(proxyIP string, proxyPort int, hostname string) error {
    req := SNICertRequest{
        ProxyIP:   proxyIP,
        ProxyPort: proxyPort,
        Hostname:  hostname,
    }

    body, _ := json.Marshal(req)
    resp, err := http.Post(
        "http://localhost:8080/api/v1/sni/certificates",
        "application/json",
        bytes.NewBuffer(body),
    )
    if err != nil {
        return err
    }
    defer resp.Body.Close()

    if resp.StatusCode != http.StatusOK {
        return fmt.Errorf("API error: %s", resp.Status)
    }

    return nil
}

func main() {
    err := RegisterSNICertificate("192.168.1.100", 443, "api.example.com")
    if err != nil {
        fmt.Printf("Error: %v\n", err)
    } else {
        fmt.Println("SNI certificate registered successfully")
    }
}
```

---

## Certificate Rotation

### Automated Certificate Rotation Script

```bash
#!/bin/bash
# rotate_certificate.sh

HOSTNAME="api.example.com"
PROXY_IP="192.168.1.100"
PROXY_PORT=443
CERT_DIR="/opt/loxilb/cert/$HOSTNAME"
API_BASE="http://localhost:8080/api/v1"

# Step 1: Unregister old certificate
echo "Unregistering old certificate..."
curl -X DELETE $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d "{
    \"proxy_ip\": \"$PROXY_IP\",
    \"proxy_port\": $PROXY_PORT,
    \"hostname\": \"$HOSTNAME\"
  }"

# Step 2: Replace certificate files
echo "Replacing certificate files..."
cp new-cert.crt $CERT_DIR/server.crt
cp new-cert.key $CERT_DIR/server.key

# Step 3: Register new certificate
echo "Registering new certificate..."
curl -X POST $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d "{
    \"proxy_ip\": \"$PROXY_IP\",
    \"proxy_port\": $PROXY_PORT,
    \"hostname\": \"$HOSTNAME\"
  }"

# Step 4: Verify
echo "Verifying new certificate..."
openssl s_client -connect $PROXY_IP:$PROXY_PORT \
  -servername $HOSTNAME 2>&1 | openssl x509 -noout -dates

echo "Certificate rotation complete!"
```

---

## Monitoring Expiring Certificates

### Certificate Expiry Check Script

```bash
#!/bin/bash
# check_expiring_certificates.sh

API_BASE="http://localhost:8080/api/v1"
WARN_DAYS=30

# Get all SNI certificates
certs=$(curl -s "$API_BASE/sni/certificates?proxy_ip=192.168.1.100&proxy_port=443")

# Parse and check expiry
echo "$certs" | jq -r '.certificates[] |
  select(.days_until_expiry < '$WARN_DAYS') |
  "\(.hostname): \(.days_until_expiry) days remaining (expires: \(.expiry_date))"'
```

---

## Summary

This minimal API provides SNI certificate management with **zero changes** to your existing loadbalancer API:

✅ **Only 3 endpoints** - Register, unregister, list certificates
✅ **No breaking changes** - Existing loadbalancer API unchanged
✅ **Filesystem-based** - Certificates deployed manually or via config management
✅ **Simple integration** - Easy to add to existing systems
✅ **Clean separation** - Loadbalancer config vs. certificate management

**Workflow:**
1. Configure loadbalancer (existing API)
2. Deploy certificates (filesystem)
3. Register SNI certificates (new minimal API)
4. Done!

**Next Steps:**
1. Implement 3 new API endpoints in Go
2. Add 3 new C functions in sockproxy.c
3. Test with existing loadbalancer configuration
4. Deploy to production