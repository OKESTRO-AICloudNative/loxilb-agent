# SSL/TLS Certificate Management Commands

**Category:** SSL/TLS and Certificate Management  
**Command Prefix:** `sni`

---

## Command Summary

| Command | Description |
|---------|-------------|
| [`create sni`](#create-sni) | Register SNI certificate globally |
| [`get sni`](#get-sni) | List all SNI certificates |
| [`delete sni`](#delete-sni) | Unregister SNI certificate |

---

## Overview

LoxiLB provides a **global certificate store** for SSL/TLS certificates that can be shared across all load balancer rules. This design allows:

- **Single certificate registration** for multiple services
- **Hostname-based certificate lookup** during TLS handshake
- **Centralized certificate management**
- **Automatic certificate reloading** without service disruption

### Architecture

```
┌─────────────────────────────────────────────────────┐
│           Global SNI Certificate Store              │
├─────────────────────────────────────────────────────┤
│  api.example.com  → /opt/loxilb/cert/api.example.  │
│  web.example.com  → /opt/loxilb/cert/web.example.  │
│  app.example.com  → /opt/loxilb/cert/app.example.  │
└─────────────────────────────────────────────────────┘
                         ▲
                         │
                         │ (SNI lookup)
                         │
┌────────────────────────┴─────────────────────────────┐
│           Load Balancer Rules                        │
├──────────────────────────────────────────────────────┤
│  LB 1: --host=api.example.com --security=https      │
│  LB 2: --host=web.example.com --security=https      │
│  LB 3: --host=api.example.com --security=e2ehttps   │
└──────────────────────────────────────────────────────┘
```

---

## create sni

Register an SNI (Server Name Indication) certificate in the global certificate store.

### Syntax

```bash
loxicmd create sni <HOSTNAME> [--cert-path=<PATH>]
```

### Parameters

#### Required Parameters

##### `<HOSTNAME>`
**Description:** Fully qualified domain name for the certificate  
**Format:** Domain name (e.g., `api.example.com`, `*.example.com`)  
**Usage:** Must match the Common Name (CN) or Subject Alternative Name (SAN) in the certificate

**Examples:**
- `api.example.com` - Specific hostname
- `www.example.com` - Web server
- `*.example.com` - Wildcard certificate (not recommended for production)

#### Optional Parameters

##### `--cert-path=<PATH>`
**Description:** Custom directory containing certificate files  
**Default:** `/opt/loxilb/cert/<hostname>/`  
**Format:** Absolute path to directory

**Required Files in Certificate Directory:**
- `server.crt` - Certificate file (PEM format)
- `server.key` - Private key file (PEM format, unencrypted)

**Optional Files:**
- `ca.crt` - CA certificate chain (for client verification)

### Certificate File Requirements

#### Certificate Format (server.crt)

```
-----BEGIN CERTIFICATE-----
MIIDXTCCAkWgAwIBAgIJAKJ... (Base64 encoded certificate)
-----END CERTIFICATE-----
```

**Requirements:**
- PEM format
- X.509 certificate
- Valid hostname in CN or SAN
- Not expired
- Complete certificate chain (if intermediate CAs exist)

#### Private Key Format (server.key)

```
-----BEGIN PRIVATE KEY-----
MIIEvQIBADANBgkqhkiG9w0BAQ... (Base64 encoded key)
-----END PRIVATE KEY-----
```

**Requirements:**
- PEM format
- RSA, ECDSA, or Ed25519 key
- **Unencrypted** (no passphrase)
- Matches the certificate public key
- Recommended: 2048-bit RSA or 256-bit ECDSA

### Certificate Deployment Workflow

#### Method 1: Default Path

```bash
# 1. Create certificate directory
sudo mkdir -p /opt/loxilb/cert/api.example.com

# 2. Copy certificate files
sudo cp server.crt /opt/loxilb/cert/api.example.com/
sudo cp server.key /opt/loxilb/cert/api.example.com/

# 3. Set permissions
sudo chmod 600 /opt/loxilb/cert/api.example.com/server.key
sudo chmod 644 /opt/loxilb/cert/api.example.com/server.crt

# 4. Register certificate
loxicmd create sni api.example.com
```

#### Method 2: Custom Path

```bash
# 1. Create custom certificate directory
sudo mkdir -p /custom/certs/api.example.com

# 2. Copy certificate files
sudo cp server.crt /custom/certs/api.example.com/
sudo cp server.key /custom/certs/api.example.com/

# 3. Register with custom path
loxicmd create sni api.example.com --cert-path=/custom/certs/api.example.com/
```

### Examples

#### Example 1: Register Certificate (Default Path)

```bash
loxicmd create sni api.example.com
```

**Expected Output:**
```
Debug: response.StatusCode: 200
success
```

**Certificate Location:**
```
/opt/loxilb/cert/api.example.com/
├── server.crt
└── server.key
```

#### Example 2: Register with Custom Path

```bash
loxicmd create sni web.example.com --cert-path=/etc/ssl/web/
```

**Certificate Location:**
```
/etc/ssl/web/
├── server.crt
└── server.key
```

#### Example 3: Multiple Certificates

```bash
# Register multiple hostnames
loxicmd create sni api.example.com
loxicmd create sni web.example.com
loxicmd create sni admin.example.com
loxicmd create sni *.staging.example.com
```

**Description:** Register certificates for different services.

#### Example 4: Wildcard Certificate

```bash
loxicmd create sni "*.example.com"
```

**Note:** Quotes required for shell wildcard protection.

### Integration with Load Balancers

Once a certificate is registered, load balancer rules automatically use it based on the `--host` parameter:

```bash
# 1. Register certificate
loxicmd create sni api.example.com

# 2. Create HTTPS load balancer
loxicmd create lb 192.168.0.200 \
  --tcp=443:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --security=https \
  --host=api.example.com \
  --mode=fullproxy
```

**Certificate Lookup:** When a client connects with SNI `api.example.com`, LoxiLB automatically uses the registered certificate.

### Certificate Sharing

Multiple load balancer rules can share the same certificate:

```bash
# Register once
loxicmd create sni api.example.com

# Use in multiple rules
loxicmd create lb 192.168.0.200 --tcp=443:8080 --host=api.example.com --security=https --mode=fullproxy
loxicmd create lb 192.168.0.201 --tcp=443:9090 --host=api.example.com --security=https --mode=fullproxy
```

---

## get sni

Display all registered SNI certificates in the global certificate store.

### Syntax

```bash
loxicmd get sni [-o {wide|json}]
```

### Output Fields

#### Default Table Output

| Field | Description |
|-------|-------------|
| HOSTNAME | Certificate hostname |
| CERT-PATH | Certificate directory path |
| REF-COUNT | Number of LB rules using this certificate |
| STATUS | Certificate status (valid/expired/invalid) |

#### Wide Output (`-o wide`)

Additional fields:
| Field | Description |
|-------|-------------|
| ISSUER | Certificate issuer |
| VALID-FROM | Certificate start date |
| VALID-TO | Certificate expiration date |
| SERIAL | Certificate serial number |

### Examples

#### Example 1: List All Certificates

```bash
$ loxicmd get sni

HOSTNAME          CERT-PATH                              REF-COUNT  STATUS
api.example.com   /opt/loxilb/cert/api.example.com      2          valid
web.example.com   /opt/loxilb/cert/web.example.com      1          valid
*.example.com     /opt/loxilb/cert/*.example.com        0          valid
```

#### Example 2: Wide Output

```bash
$ loxicmd get sni -o wide

HOSTNAME          CERT-PATH                          REF-COUNT  STATUS  VALID-TO
api.example.com   /opt/loxilb/cert/api.example.com  2          valid   2025-12-31
web.example.com   /opt/loxilb/cert/web.example.com  1          valid   2026-01-15
*.example.com     /opt/loxilb/cert/*.example.com    0          valid   2025-06-30
```

#### Example 3: JSON Output

```bash
$ loxicmd get sni -o json

{
  "certificates": [
    {
      "hostname": "api.example.com",
      "certPath": "/opt/loxilb/cert/api.example.com",
      "refCount": 2,
      "status": "valid",
      "validFrom": "2024-01-01T00:00:00Z",
      "validTo": "2025-12-31T23:59:59Z",
      "issuer": "Let's Encrypt Authority X3",
      "serial": "03A1B2C3D4E5F6"
    }
  ],
  "totalCertificates": 1
}
```

### Monitoring Certificate Expiration

```bash
# Check certificates expiring soon
loxicmd get sni -o json | jq '.certificates[] | select(.validTo < "2025-02-01") | .hostname'
```

---

## delete sni

Unregister an SNI certificate from the global certificate store.

### Syntax

```bash
loxicmd delete sni <HOSTNAME>
```

### Parameters

##### `<HOSTNAME>`
**Description:** Hostname of certificate to remove  
**Format:** Same as used in `create sni`

### Behavior

- **Certificate files are NOT deleted** from filesystem
- Only removes registration from LoxiLB
- Load balancer rules using this certificate will fail TLS handshake
- REF-COUNT must be 0 (no active load balancers using it)

### Examples

#### Example 1: Remove Certificate

```bash
loxicmd delete sni api.example.com
```

**Expected Output:**
```
Debug: response.StatusCode: 200
success
```

#### Example 2: Remove with Active References

```bash
$ loxicmd delete sni api.example.com
Error: Cannot delete certificate: 2 load balancer rules are using it
```

**Solution:** Delete or modify load balancer rules first:
```bash
# Delete load balancers using the certificate
loxicmd delete lb 192.168.0.200 443 tcp --host=api.example.com

# Then delete certificate
loxicmd delete sni api.example.com
```

#### Example 3: Batch Removal

```bash
# Remove multiple certificates
for hostname in api.example.com web.example.com admin.example.com; do
  loxicmd delete sni $hostname
done
```

---

## Certificate Management Best Practices

### 1. Certificate Organization

```bash
# Recommended directory structure
/opt/loxilb/cert/
├── api.example.com/
│   ├── server.crt
│   ├── server.key
│   └── ca.crt (optional)
├── web.example.com/
│   ├── server.crt
│   └── server.key
└── *.example.com/
    ├── server.crt
    └── server.key
```

### 2. Secure Key Permissions

```bash
# Restrict private key access
sudo chmod 600 /opt/loxilb/cert/*/server.key
sudo chown loxilb:loxilb /opt/loxilb/cert/*/server.key

# Public certificate can be world-readable
sudo chmod 644 /opt/loxilb/cert/*/server.crt
```

### 3. Certificate Renewal Workflow

```bash
#!/bin/bash
# Certificate renewal script

HOSTNAME="api.example.com"
CERT_DIR="/opt/loxilb/cert/${HOSTNAME}"

# 1. Obtain new certificate (example with certbot)
certbot renew --cert-name ${HOSTNAME}

# 2. Copy new certificate files
cp /etc/letsencrypt/live/${HOSTNAME}/fullchain.pem ${CERT_DIR}/server.crt
cp /etc/letsencrypt/live/${HOSTNAME}/privkey.pem ${CERT_DIR}/server.key

# 3. Set permissions
chmod 600 ${CERT_DIR}/server.key
chmod 644 ${CERT_DIR}/server.crt

# 4. Reload certificate in LoxiLB (graceful)
loxicmd delete sni ${HOSTNAME}
loxicmd create sni ${HOSTNAME}

# Note: Active connections are NOT interrupted
```

### 4. Monitoring Expiration

```bash
# Check certificate expiration
openssl x509 -in /opt/loxilb/cert/api.example.com/server.crt -noout -enddate

# Alert if certificate expires within 30 days
EXPIRE_DATE=$(openssl x509 -in server.crt -noout -enddate | cut -d= -f2)
EXPIRE_EPOCH=$(date -d "$EXPIRE_DATE" +%s)
NOW_EPOCH=$(date +%s)
DAYS_LEFT=$(( ($EXPIRE_EPOCH - $NOW_EPOCH) / 86400 ))

if [ $DAYS_LEFT -lt 30 ]; then
  echo "WARNING: Certificate expires in $DAYS_LEFT days"
fi
```

### 5. Wildcard vs Specific Certificates

**Wildcard Certificate:**
```bash
# Pros: Covers all subdomains
# Cons: Security risk if compromised, not recommended for production
loxicmd create sni "*.example.com"
```

**Specific Certificates:**
```bash
# Pros: Better security, audit trail, granular control
# Cons: More certificates to manage
loxicmd create sni api.example.com
loxicmd create sni web.example.com
loxicmd create sni admin.example.com
```

**Recommendation:** Use specific certificates for production environments.

---

## Certificate Verification

### Verify Certificate Installation

```bash
# 1. Check certificate file
openssl x509 -in /opt/loxilb/cert/api.example.com/server.crt -text -noout

# 2. Check private key
openssl rsa -in /opt/loxilb/cert/api.example.com/server.key -check

# 3. Verify key matches certificate
CERT_MD5=$(openssl x509 -noout -modulus -in server.crt | openssl md5)
KEY_MD5=$(openssl rsa -noout -modulus -in server.key | openssl md5)
[ "$CERT_MD5" == "$KEY_MD5" ] && echo "Certificate and key match" || echo "MISMATCH!"

# 4. Test TLS handshake
openssl s_client -connect api.example.com:443 -servername api.example.com
```

### Common Issues

#### Issue 1: Certificate Not Found

```bash
$ loxicmd create sni api.example.com
Error: Certificate files not found in /opt/loxilb/cert/api.example.com/
```

**Solution:**
```bash
# Verify files exist
ls -la /opt/loxilb/cert/api.example.com/
# Should show server.crt and server.key
```

#### Issue 2: Permission Denied

```bash
$ loxicmd create sni api.example.com
Error: Cannot read certificate file: Permission denied
```

**Solution:**
```bash
# Fix permissions
sudo chmod 644 /opt/loxilb/cert/api.example.com/server.crt
sudo chmod 600 /opt/loxilb/cert/api.example.com/server.key
sudo chown loxilb:loxilb /opt/loxilb/cert/api.example.com/*
```

#### Issue 3: Encrypted Private Key

```bash
$ loxicmd create sni api.example.com
Error: Private key is encrypted with passphrase
```

**Solution:**
```bash
# Remove passphrase from private key
openssl rsa -in server.key -out server_nopass.key
mv server_nopass.key server.key
chmod 600 server.key
```

#### Issue 4: Certificate Expired

```bash
$ loxicmd get sni
HOSTNAME          STATUS
api.example.com   expired
```

**Solution:**
```bash
# Renew certificate
# ... (use your CA's renewal process)

# Update in LoxiLB
loxicmd delete sni api.example.com
loxicmd create sni api.example.com
```

---

## Let's Encrypt Integration

### Automated Certificate Management with Certbot

```bash
#!/bin/bash
# /usr/local/bin/loxilb-certbot-hook.sh

# This script is called by certbot after certificate renewal

RENEWED_DOMAINS="$RENEWED_DOMAINS"

for domain in $RENEWED_DOMAINS; do
  CERT_DIR="/opt/loxilb/cert/${domain}"
  
  # Create directory if it doesn't exist
  mkdir -p "$CERT_DIR"
  
  # Copy new certificate files
  cp /etc/letsencrypt/live/${domain}/fullchain.pem ${CERT_DIR}/server.crt
  cp /etc/letsencrypt/live/${domain}/privkey.pem ${CERT_DIR}/server.key
  
  # Set permissions
  chmod 644 ${CERT_DIR}/server.crt
  chmod 600 ${CERT_DIR}/server.key
  chown loxilb:loxilb ${CERT_DIR}/*
  
  # Reload in LoxiLB
  /usr/local/bin/loxicmd delete sni ${domain} 2>/dev/null
  /usr/local/bin/loxicmd create sni ${domain}
  
  logger "LoxiLB: Reloaded certificate for ${domain}"
done
```

**Certbot Configuration:**
```bash
# Add to certbot renewal configuration
# /etc/letsencrypt/renewal/api.example.com.conf

[renewalparams]
renew_hook = /usr/local/bin/loxilb-certbot-hook.sh
```

---

## Complete HTTPS Setup Example

```bash
# Step 1: Obtain SSL certificate
sudo certbot certonly --standalone -d api.example.com

# Step 2: Copy certificate to LoxiLB directory
sudo mkdir -p /opt/loxilb/cert/api.example.com
sudo cp /etc/letsencrypt/live/api.example.com/fullchain.pem \
     /opt/loxilb/cert/api.example.com/server.crt
sudo cp /etc/letsencrypt/live/api.example.com/privkey.pem \
     /opt/loxilb/cert/api.example.com/server.key

# Step 3: Set permissions
sudo chmod 644 /opt/loxilb/cert/api.example.com/server.crt
sudo chmod 600 /opt/loxilb/cert/api.example.com/server.key
sudo chown -R loxilb:loxilb /opt/loxilb/cert/

# Step 4: Register certificate in LoxiLB
loxicmd create sni api.example.com

# Step 5: Verify registration
loxicmd get sni

# Step 6: Create HTTPS load balancer
loxicmd create lb 192.168.0.200 \
  --tcp=443:8080 \
  --endpoints=10.0.0.1:1,10.0.0.2:1 \
  --security=https \
  --host=api.example.com \
  --mode=fullproxy

# Step 7: Test HTTPS connection
curl -v https://api.example.com
```

---

## Related Commands

- [`create lb --security`](./02_LOADBALANCER_COMMANDS.md#--securityhttpse2ehttpsnone) - Configure SSL/TLS for load balancers
- [`create lb --host`](./02_LOADBALANCER_COMMANDS.md#--hosthostname) - Virtual host routing with SNI
- [`create lb --mode=fullproxy`](./02_LOADBALANCER_COMMANDS.md#--modeonearmfullnatdsrfullproxyhostonearm) - Required for SSL termination

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `create sni` | POST | `/sni/certificates` |
| `get sni` | GET | `/sni/certificates` |
| `delete sni` | DELETE | `/sni/certificates` |

---

**[← Back: Network Commands](./04_NETWORK_COMMANDS.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Tracing Commands →](./06_TRACING_COMMANDS.md)**
