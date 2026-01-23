# swagger.yml Updates for IPsec Certificate Management

**Document Version:** 1.0  
**Date:** 2026-01-16  
**File:** `api/swagger.yml`

---

## Summary

Added complete OpenAPI/Swagger 2.0 specifications for IPsec offload APIs including certificate management, tunnel management, and SA management. These additions enable:

1. API documentation in Swagger UI
2. Auto-generation of Go handler stubs via `build_api.sh`
3. Client SDK generation
4. API contract validation

---

## API Endpoints Added (22 endpoints)

### Global Configuration (3 endpoints)
| Path | Method | Summary |
|------|--------|---------|
| `/config/ipsec` | GET | Get current IPsec configuration |
| `/config/ipsec` | POST | Update IPsec global configuration |
| `/status/ipsec` | GET | Get IPsec system status |
| `/config/ipsec/stats` | GET | Get detailed IPsec statistics |

### Certificate Management (8 endpoints)
| Path | Method | Summary |
|------|--------|---------|
| `/config/ipsec/certificates` | POST | Upload device certificate and private key |
| `/config/ipsec/certificates/all` | GET | List all installed certificates |
| `/config/ipsec/certificates/{name}` | GET | Get specific certificate details |
| `/config/ipsec/certificates/{name}` | DELETE | Delete certificate and private key |
| `/config/ipsec/certificates/{name}/validate` | POST | Validate certificate (dry-run) |
| `/config/ipsec/ca-certificates` | POST | Upload CA certificate to trust store |
| `/config/ipsec/ca-certificates/all` | GET | List all CA certificates |
| `/config/ipsec/ca-certificates/{name}` | DELETE | Remove CA certificate |

### Tunnel Management (4 endpoints)
| Path | Method | Summary |
|------|--------|---------|
| `/config/ipsec/tunnels` | POST | Create IPsec tunnel with strongSwan |
| `/config/ipsec/tunnels/all` | GET | List all IPsec tunnels |
| `/config/ipsec/tunnels/{name}` | GET | Get specific tunnel details |
| `/config/ipsec/tunnels/{name}` | DELETE | Delete IPsec tunnel |

### Security Association Management (3 endpoints)
| Path | Method | Summary |
|------|--------|---------|
| `/config/ipsec/sa/all` | GET | List all Security Associations |
| `/config/ipsec/sa/{spi}` | GET | Get specific SA details |
| `/config/ipsec/sa/{spi}` | DELETE | Manually delete SA |

---

## Schema Definitions Added (14 types)

### Configuration Schemas
```yaml
IPsecConfigMod:          # POST /config/ipsec request body
IPsecConfigEntry:        # GET /config/ipsec response
IPsecStatusEntry:        # GET /status/ipsec response
IPsecStatsEntry:         # GET /config/ipsec/stats response
```

### Certificate Management Schemas
```yaml
IPsecCertificateMod:              # POST /config/ipsec/certificates request
IPsecCertificateEntry:            # Certificate info response
IPsecCertificateValidationResult: # POST /certificates/{name}/validate response
IPsecCACertificateMod:            # POST /config/ipsec/ca-certificates request
IPsecCACertificateEntry:          # CA certificate info response
```

### Tunnel Management Schemas
```yaml
IPsecTunnelMod:    # POST /config/ipsec/tunnels request
IPsecTunnelEntry:  # Tunnel info response
```

### Security Association Schemas
```yaml
IPsecSAEntry:      # SA info response
```

---

## Key Schema Details

### IPsecCertificateMod (Certificate Upload)

**Required Fields:**
- `name` (string) - Certificate identifier
- `certificate` (string) - PEM-encoded X.509 certificate
- `private_key` (string) - PEM-encoded private key

**Optional Fields:**
- `passphrase` (string) - For encrypted keys
- `description` (string) - Human-readable description

**Example:**
```json
{
  "name": "loxilb-gw-01",
  "certificate": "-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----",
  "private_key": "-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----",
  "passphrase": "optional-passphrase"
}
```

---

### IPsecCertificateEntry (Certificate Info)

**Fields:**
- `name` (string)
- `subject` (string) - Certificate subject DN
- `issuer` (string) - Certificate issuer DN
- `serial` (string) - Serial number
- `not_before` (string, RFC3339) - Validity start
- `not_after` (string, RFC3339) - Validity end
- `status` (string) - `valid`, `expiring_soon`, `expired`
- `days_until_expiry` (integer)
- `san` (array of strings) - Subject Alternative Names
- `key_usage` (array of strings) - Key usage extensions
- `public_key_algorithm` (string) - e.g., "rsaEncryption"
- `public_key_size` (integer) - Key size in bits
- `fingerprint_sha256` (string) - Certificate fingerprint
- `installed_at` (string, RFC3339)
- `pem` (string) - Full PEM (only in GET /certificates/{name})

**Note:** Private key is NEVER included in responses

---

### IPsecTunnelMod (Tunnel Creation)

**Required Fields:**
- `name` (string)
- `local_addr` (string) - Local IP
- `remote_addr` (string) - Remote IP
- `local_subnet` (string) - Local subnet CIDR
- `remote_subnet` (string) - Remote subnet CIDR
- `auth_mode` (string) - `psk` or `certificate`

**Conditional Fields:**

**For PSK mode:**
- `psk` (string) - Pre-shared key

**For Certificate mode:**
- `certificate_name` (string) - Device certificate name
- `remote_ca_name` (string) - Remote CA certificate name

**Optional Fields:**
- `ike_version` (integer) - Default 2
- `ike_lifetime` (integer) - Seconds
- `ike_proposals` (array of strings) - e.g., ["aes256-sha256-modp2048"]
- `esp_proposals` (array of strings) - e.g., ["aes256gcm128"]
- `sa_lifetime` (integer) - Seconds
- `dpd_enabled` (boolean) - Dead Peer Detection
- `dpd_interval` (integer) - Seconds
- `auto_start` (boolean) - Auto-start on creation
- `fast_path` (boolean) - Enable eBPF fast-path
- `hw_offload` (string) - `auto`, `qat`, `none`

**Example (PSK):**
```json
{
  "name": "n2-tunnel-psk",
  "local_addr": "7.7.7.1",
  "remote_addr": "31.31.31.1",
  "local_subnet": "192.168.1.0/24",
  "remote_subnet": "10.10.10.0/24",
  "auth_mode": "psk",
  "psk": "MySecretKey123",
  "ike_version": 2,
  "auto_start": true
}
```

**Example (Certificate):**
```json
{
  "name": "n2-tunnel-cert",
  "local_addr": "7.7.7.1",
  "remote_addr": "31.31.31.1",
  "local_subnet": "192.168.1.0/24",
  "remote_subnet": "10.10.10.0/24",
  "auth_mode": "certificate",
  "certificate_name": "loxilb-gw-01",
  "remote_ca_name": "telco-root-ca",
  "ike_version": 2,
  "auto_start": true
}
```

---

## Response Codes

### Success Codes
- `200 OK` - GET requests, successful updates/deletes
- `201 Created` - POST certificate/tunnel creation
- `204 No Content` - Successful DELETE (some endpoints)

### Client Error Codes
- `400 Bad Request` - Invalid input, validation failed
- `404 Not Found` - Resource doesn't exist
- `409 Conflict` - Resource already exists or in use

### Server Error Codes
- `500 Internal Server Error` - Server-side failures
- `503 Service Unavailable` - Service not enabled

---

## Error Response Format

All error responses follow loxilb standard:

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

## Next Steps

### 1. Regenerate API Operations
```bash
cd api/
./build_api.sh
```

This will generate Go files in `api/restapi/operations/`:
```
get_config_ipsec.go
post_config_ipsec.go
get_status_ipsec.go
get_config_ipsec_stats.go
post_config_ipsec_certificates.go
get_config_ipsec_certificates_all.go
get_config_ipsec_certificates_name.go
delete_config_ipsec_certificates_name.go
post_config_ipsec_certificates_name_validate.go
post_config_ipsec_ca_certificates.go
get_config_ipsec_ca_certificates_all.go
delete_config_ipsec_ca_certificates_name.go
post_config_ipsec_tunnels.go
get_config_ipsec_tunnels_all.go
get_config_ipsec_tunnels_name.go
delete_config_ipsec_tunnels_name.go
get_config_ipsec_sa_all.go
get_config_ipsec_sa_spi.go
delete_config_ipsec_sa_spi.go
```

### 2. Implement Handlers
Create `api/restapi/handler/ipsec.go` with handler functions:
```go
func ConfigGetIPsec(params operations.GetConfigIpsecParams, principal interface{}) middleware.Responder
func ConfigPostIPsec(params operations.PostConfigIpsecParams, principal interface{}) middleware.Responder
func GetStatusIPsec(params operations.GetStatusIpsecParams, principal interface{}) middleware.Responder
func GetConfigIPsecStats(params operations.GetConfigIpsecStatsParams, principal interface{}) middleware.Responder

// Certificate handlers
func ConfigPostIPsecCertificates(params operations.PostConfigIpsecCertificatesParams, principal interface{}) middleware.Responder
func ConfigGetIPsecCertificatesAll(params operations.GetConfigIpsecCertificatesAllParams, principal interface{}) middleware.Responder
func ConfigGetIPsecCertificatesName(params operations.GetConfigIpsecCertificatesNameParams, principal interface{}) middleware.Responder
func ConfigDeleteIPsecCertificatesName(params operations.DeleteConfigIpsecCertificatesNameParams, principal interface{}) middleware.Responder
func ConfigPostIPsecCertificatesNameValidate(params operations.PostConfigIpsecCertificatesNameValidateParams, principal interface{}) middleware.Responder
func ConfigPostIPsecCACertificates(params operations.PostConfigIpsecCACertificatesParams, principal interface{}) middleware.Responder
func ConfigGetIPsecCACertificatesAll(params operations.GetConfigIpsecCACertificatesAllParams, principal interface{}) middleware.Responder
func ConfigDeleteIPsecCACertificatesName(params operations.DeleteConfigIpsecCACertificatesNameParams, principal interface{}) middleware.Responder

// Tunnel handlers
func ConfigPostIPsecTunnels(params operations.PostConfigIpsecTunnelsParams, principal interface{}) middleware.Responder
func ConfigGetIPsecTunnelsAll(params operations.GetConfigIpsecTunnelsAllParams, principal interface{}) middleware.Responder
func ConfigGetIPsecTunnelsName(params operations.GetConfigIpsecTunnelsNameParams, principal interface{}) middleware.Responder
func ConfigDeleteIPsecTunnelsName(params operations.DeleteConfigIpsecTunnelsNameParams, principal interface{}) middleware.Responder

// SA handlers
func ConfigGetIPsecSAAll(params operations.GetConfigIpsecSAAllParams, principal interface{}) middleware.Responder
func ConfigGetIPsecSASpi(params operations.GetConfigIpsecSASpiParams, principal interface{}) middleware.Responder
func ConfigDeleteIPsecSASpi(params operations.DeleteConfigIpsecSASpiParams, principal interface{}) middleware.Responder
```

### 3. Register Handlers
In `api/restapi/configure_loxilb_rest_api.go`:
```go
// IPsec Configuration
api.GetConfigIpsecHandler = operations.GetConfigIpsecHandlerFunc(handler.ConfigGetIPsec)
api.PostConfigIpsecHandler = operations.PostConfigIpsecHandlerFunc(handler.ConfigPostIPsec)
api.GetStatusIpsecHandler = operations.GetStatusIpsecHandlerFunc(handler.GetStatusIPsec)
api.GetConfigIpsecStatsHandler = operations.GetConfigIpsecStatsHandlerFunc(handler.GetConfigIPsecStats)

// Certificate Management
api.PostConfigIpsecCertificatesHandler = operations.PostConfigIpsecCertificatesHandlerFunc(handler.ConfigPostIPsecCertificates)
api.GetConfigIpsecCertificatesAllHandler = operations.GetConfigIpsecCertificatesAllHandlerFunc(handler.ConfigGetIPsecCertificatesAll)
// ... (and 17 more)
```

### 4. Add Data Models to common/common.go
```go
type IPsecCertificateMod struct {
    Name        string `json:"name"`
    Certificate string `json:"certificate"`
    PrivateKey  string `json:"private_key"`
    Passphrase  string `json:"passphrase,omitempty"`
    Description string `json:"description,omitempty"`
}

type IPsecTunnelMod struct {
    Name            string `json:"name"`
    LocalAddr       string `json:"local_addr"`
    RemoteAddr      string `json:"remote_addr"`
    LocalSubnet     string `json:"local_subnet"`
    RemoteSubnet    string `json:"remote_subnet"`
    AuthMode        string `json:"auth_mode"` // "psk" or "certificate"
    PSK             string `json:"psk,omitempty"`
    CertificateName string `json:"certificate_name,omitempty"`
    RemoteCAName    string `json:"remote_ca_name,omitempty"`
    IKEVersion      int    `json:"ike_version,omitempty"`
    // ... more fields
}
```

### 5. Test API
```bash
# Verify Swagger UI
open http://localhost:11111/swagger-ui/

# Test certificate upload
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -d @test-certificate.json

# Test tunnel creation
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d @test-tunnel.json

# List certificates
curl -X GET http://localhost:11111/netlox/v1/config/ipsec/certificates/all
```

---

## Validation

### Pre-Build Validation
```bash
# Validate swagger.yml syntax
swagger validate api/swagger.yml

# Or use online validator
# https://editor.swagger.io/
```

### Post-Build Validation
```bash
# Build API operations
cd api/
./build_api.sh

# Check for errors
echo $?  # Should be 0

# Verify generated files
ls -l api/restapi/operations/*ipsec*.go | wc -l  # Should be ~22 files
```

---

## Related Documentation

- [IPSEC_OFFLOAD_API.md](IPSEC_OFFLOAD_API.md) - Full API specification
- [IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) - Implementation details
- [CERTIFICATE_MANAGEMENT_ADDITIONS.md](CERTIFICATE_MANAGEMENT_ADDITIONS.md) - Certificate management overview
- [IPSEC_OFFLOAD_TESTING_PHASE1.md](IPSEC_OFFLOAD_TESTING_PHASE1.md) - Test cases

---

## Swagger UI Preview

After running loxilb with the updated swagger.yml, the following will be available:

**Swagger UI:** http://localhost:11111/swagger-ui/

**API Groups:**
1. **IPsec Offload Configuration** - Global settings
2. **IPsec Certificate Management** - Device and CA certificates
3. **IPsec Tunnel Management** - Tunnel CRUD operations
4. **IPsec Security Association Management** - SA monitoring and control

**Interactive Testing:**
- All endpoints have "Try it out" buttons
- Request/response examples included
- Schema validation built-in
- BearerAuth token entry field

---

## Compliance with loxilb Patterns

✅ Base path: `/netlox/v1` (standard)  
✅ Port: `11111` (default)  
✅ List endpoints: `/all` suffix  
✅ BearerAuth: Applied globally  
✅ Error format: Standard `Error` definition  
✅ Naming: `ConfigPost*`, `ConfigGet*`, `ConfigDelete*` pattern  
✅ Response codes: 200/201/204/400/404/409/500/503  

All IPsec APIs follow established loxilb conventions for consistency.
