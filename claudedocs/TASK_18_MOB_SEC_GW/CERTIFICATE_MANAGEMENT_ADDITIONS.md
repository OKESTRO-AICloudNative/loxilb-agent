# Certificate Management Additions - Summary

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Purpose:** Document certificate management infrastructure added for production IPsec deployment

---

## Overview

Added comprehensive certificate/PEM key management APIs and validation logic to support **Scenario 2: Certificate-Based Deployment (Production-Grade)** from the deployment guide.

### Why Certificate Management is Critical

- **Production Scale:** 100+ tunnels require PKI, not manual PSK distribution
- **Security:** Mutual authentication, certificate revocation (CRL/OCSP)
- **Automation:** Certificates can be auto-generated and distributed
- **Compliance:** Many telco/5G deployments mandate certificate-based security

---

## Files Updated

### 1. IPSEC_OFFLOAD_API.md

**Added Section 2: Certificate Management** (lines 119-378)

**New REST API Endpoints:**

| Endpoint | Method | Purpose |
|----------|--------|---------|
| `/config/ipsec/certificates` | POST | Upload device certificate and private key |
| `/config/ipsec/certificates/all` | GET | List all installed certificates |
| `/config/ipsec/certificates/{name}` | GET | Get specific certificate details |
| `/config/ipsec/certificates/{name}` | DELETE | Remove certificate |
| `/config/ipsec/certificates/{name}/validate` | POST | Validate certificate (dry-run) |
| `/config/ipsec/ca-certificates` | POST | Upload CA certificate to trust store |
| `/config/ipsec/ca-certificates/all` | GET | List CA certificates |
| `/config/ipsec/ca-certificates/{name}` | DELETE | Remove CA certificate |

**Certificate Validation Performed:**
1. PEM format validation (certificate and private key)
2. Key-certificate match verification (RSA/ECDSA public key comparison)
3. Certificate expiration check
4. Certificate chain validation (against CA trust store)
5. Key strength validation (minimum 2048-bit RSA)
6. Key usage verification (digitalSignature, keyEncipherment required)

**Security Features:**
- Private keys NEVER returned in GET responses
- Private keys stored with 0600 permissions
- Certificates stored in `/etc/ipsec.d/certs/`
- Private keys in `/etc/ipsec.d/private/`
- CA certificates in `/etc/ipsec.d/cacerts/`
- Admin role required for certificate operations

**Updated Tunnel API:**
- Added `auth_mode` field: `"psk"` or `"certificate"`
- Added `certificate_name` field for certificate-based tunnels
- Added `remote_ca_name` field for peer CA validation
- Certificate validation on tunnel creation
- Auto-generated strongSwan config with `leftcert`/`rightca`

---

### 2. IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md

**Phase 1 Additions:**

**Swagger/OpenAPI (Section 1.1):**
- Added certificate management endpoint definitions
- Added CA certificate endpoint definitions
- New data models: `IPsecCertificateEntry`, `IPsecCACertificateEntry`

**Handler Functions (Section 1.2):**
```go
// New handlers added to api/restapi/handler/ipsec.go
- ConfigPostIPsecCertificate()       // Upload cert/key
- ConfigGetIPsecCertificates()       // List certs
- ConfigGetIPsecCertificate()        // Get cert details
- ConfigDeleteIPsecCertificate()     // Delete cert
- ConfigPostIPsecCertificateValidate() // Validate cert
- ConfigPostIPsecCACertificate()     // Upload CA
- ConfigGetIPsecCACertificates()     // List CAs
- ConfigDeleteIPsecCACertificate()   // Delete CA
```

**Data Structures (Section 1.3):**
```go
// Added to pkg/loxinet/ipsec.go
type IPsecH struct {
    // ... existing fields
    certificates   map[string]*IPsecCertificate
    caCertificates map[string]*IPsecCACertificate
    certsPath      string // /etc/ipsec.d/certs/
    privateKeysPath string // /etc/ipsec.d/private/
    cacertsPath    string // /etc/ipsec.d/cacerts/
}

type IPsecCertificate struct {
    Name         string
    PEM          string
    Subject      string
    Issuer       string
    Serial       string
    NotBefore    time.Time
    NotAfter     time.Time
    SAN          []string
    KeyUsage     []string
    KeyAlgorithm string
    KeySize      int
    Fingerprint  string
    InstalledAt  time.Time
}

type IPsecCACertificate struct {
    Name        string
    PEM         string
    Subject     string
    NotBefore   time.Time
    NotAfter    time.Time
    IsCA        bool
    InstalledAt time.Time
}
```

**Certificate Validation Logic (Section 1.3):**
```go
// New functions in pkg/loxinet/ipsec.go
func (mh *loxiNetH) NetIPsecCertificateAdd(*cmn.IPsecCertificateMod) (int, error)
func (mh *loxiNetH) NetIPsecCertificateGet(name string) (*IPsecCertificate, error)
func (mh *loxiNetH) NetIPsecCertificateDel(name string) (int, error)
func (mh *loxiNetH) NetIPsecCertificateValidate(*cmn.IPsecCertificateMod) (int, error)
func (mh *loxiNetH) NetIPsecCACertificateAdd(*cmn.IPsecCACertificateMod) (int, error)
func (mh *loxiNetH) NetIPsecCACertificateDel(name string) (int, error)

// Certificate validation helpers
func verifyCertKeyMatch(cert *x509.Certificate, privKey crypto.PrivateKey) error
func validateCertExpiry(cert *x509.Certificate) error
func validateKeyStrength(cert *x509.Certificate) error
func extractSAN(cert *x509.Certificate) []string
func extractKeyUsage(cert *x509.Certificate) []string
```

**Tunnel Creation with Certificate Mode:**
```go
// Updated NetIPsecTunnelAdd() in Section 1.3
func (mh *loxiNetH) NetIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) (int, error) {
    // ... existing validation
    
    // Certificate mode validation
    if tm.AuthMode == "certificate" {
        // Verify certificate exists
        cert, exists := mh.ipsec.certificates[tm.CertificateName]
        if !exists {
            return IPsecErrCertNotFound, fmt.Errorf("certificate not found")
        }
        
        // Verify not expired
        if time.Now().After(cert.NotAfter) {
            return IPsecErrCertExpired, fmt.Errorf("certificate expired")
        }
        
        // Verify CA exists
        if _, exists := mh.ipsec.caCertificates[tm.RemoteCAName]; !exists {
            return IPsecErrCANotFound, fmt.Errorf("CA certificate not found")
        }
    }
    
    // Generate strongSwan config with certificate or PSK
    if err := generateStrongSwanConfig(tm, mh.ipsec); err != nil {
        return IPsecErrConfigGen, err
    }
    
    // ... rest of tunnel creation
}

// Certificate-based strongSwan config generation
func generateStrongSwanConfig(tm *cmn.IPsecTunnelMod, ipsec *IPsecH) error {
    if tm.AuthMode == "certificate" {
        caCert := ipsec.caCertificates[tm.RemoteCAName]
        configTmpl = `
conn {{.Name}}
    left={{.LocalIP}}
    leftsubnet={{.LocalSubnet}}
    leftcert={{.CertificateName}}.pem
    right={{.RemoteIP}}
    rightsubnet={{.RemoteSubnet}}
    rightca="{{.CASubject}}"
    auto=start
    keyexchange=ikev2
`
        // ... template execution
    } else {
        // PSK mode config
    }
}
```

---

### 3. IPSEC_OFFLOAD_TESTING_PHASE1.md

**Added Test Suite 2: Certificate Management** (lines 193-485)

**New Test Cases:**

| Test | Purpose | HTTP Code |
|------|---------|-----------|
| 2.1 | Upload certificate and private key | 201 Created |
| 2.2 | Certificate validation errors | 400 Bad Request |
| 2.2.1 | Invalid PEM format | 400 |
| 2.2.2 | Key-certificate mismatch | 400 |
| 2.2.3 | Expired certificate | 400 |
| 2.3 | List certificates (GET /all) | 200 OK |
| 2.4 | Get specific certificate | 200 OK |
| 2.5 | Delete certificate | 200 OK |
| 2.6 | Cannot delete certificate in use | 409 Conflict |

**Test Suite 3 Updates:**

- Test 3.4: Create tunnel with certificate authentication
- Test 3.5: Certificate validation on tunnel creation
  - 3.5.1: Certificate not found → 404
  - 3.5.2: Expired certificate → 400
  - 3.5.3: CA certificate not found → 404

**Test Validation:**
- Certificate files created with correct permissions
- strongSwan config uses `leftcert` and `rightca`
- Private keys never returned in GET responses
- strongSwan successfully loads certificates
- Certificates validated before tunnel creation

---

## Common Data Models (common/common.go)

**New Structs to Add:**

```go
// IPsecCertificateMod - certificate upload request
type IPsecCertificateMod struct {
    Name           string `json:"name"`
    CertificatePEM string `json:"certificate"`
    PrivateKeyPEM  string `json:"private_key"`
    Passphrase     string `json:"passphrase,omitempty"`
    Description    string `json:"description,omitempty"`
}

// IPsecCertificateEntry - certificate info response
type IPsecCertificateEntry struct {
    Name            string    `json:"name"`
    Subject         string    `json:"subject"`
    Issuer          string    `json:"issuer"`
    Serial          string    `json:"serial"`
    NotBefore       time.Time `json:"not_before"`
    NotAfter        time.Time `json:"not_after"`
    Status          string    `json:"status"` // "valid", "expiring_soon", "expired"
    DaysUntilExpiry int       `json:"days_until_expiry"`
    SAN             []string  `json:"san,omitempty"`
    KeyUsage        []string  `json:"key_usage"`
    KeyAlgorithm    string    `json:"public_key_algorithm"`
    KeySize         int       `json:"public_key_size"`
    Fingerprint     string    `json:"fingerprint_sha256"`
    InstalledAt     time.Time `json:"installed_at"`
    PEM             string    `json:"pem,omitempty"` // Only in GET /certificates/{name}
}

// IPsecCACertificateMod - CA certificate upload request
type IPsecCACertificateMod struct {
    Name        string `json:"name"`
    Certificate string `json:"certificate"`
}

// IPsecCACertificateEntry - CA certificate info response
type IPsecCACertificateEntry struct {
    Name        string    `json:"name"`
    Subject     string    `json:"subject"`
    NotBefore   time.Time `json:"not_before"`
    NotAfter    time.Time `json:"not_after"`
    IsCA        bool      `json:"is_ca"`
    InstalledAt time.Time `json:"installed_at"`
}

// IPsecTunnelMod - updated with certificate fields
type IPsecTunnelMod struct {
    Name            string `json:"name"`
    LocalIP         string `json:"local_addr"`
    RemoteIP        string `json:"remote_addr"`
    LocalSubnet     string `json:"local_subnet"`
    RemoteSubnet    string `json:"remote_subnet"`
    
    // Authentication (PSK or certificate)
    AuthMode        string `json:"auth_mode"` // "psk" or "certificate"
    PSK             string `json:"psk,omitempty"` // For PSK mode
    CertificateName string `json:"certificate_name,omitempty"` // For cert mode
    RemoteCAName    string `json:"remote_ca_name,omitempty"` // For cert mode
    
    // ... rest of fields
}
```

---

## Error Codes (common/common.go)

**New Error Codes:**

```go
const (
    // ... existing IPsec errors
    
    // Certificate Management Errors
    IPsecErrInvalidCert    = (EbpfErrBase + 2100)
    IPsecErrInvalidKey     = (EbpfErrBase + 2101)
    IPsecErrKeyMismatch    = (EbpfErrBase + 2102)
    IPsecErrCertExpired    = (EbpfErrBase + 2103)
    IPsecErrWeakKey        = (EbpfErrBase + 2104)
    IPsecErrCertNotFound   = (EbpfErrBase + 2105)
    IPsecErrCANotFound     = (EbpfErrBase + 2106)
    IPsecErrCertInUse      = (EbpfErrBase + 2107)
    IPsecErrFileWrite      = (EbpfErrBase + 2108)
)
```

---

## API Request/Response Examples

### Upload Certificate

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -d '{
    "name": "loxilb-gw-01",
    "certificate": "-----BEGIN CERTIFICATE-----\nMIIDXTCC...\n-----END CERTIFICATE-----",
    "private_key": "-----BEGIN PRIVATE KEY-----\nMIIEvQ...\n-----END PRIVATE KEY-----"
  }'
```

**Response (201 Created):**
```json
{
  "status": "success",
  "message": "Certificate installed successfully",
  "certificate": {
    "name": "loxilb-gw-01",
    "subject": "CN=loxilb-gw-01, O=Telco Corp, C=US",
    "issuer": "CN=Telco Root CA, O=Telco Corp, C=US",
    "not_after": "2029-01-01T00:00:00Z",
    "days_until_expiry": 1080
  }
}
```

### Create Certificate-Based Tunnel

**Request:**
```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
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
  }'
```

**Generated strongSwan Config:**
```
conn n2-tunnel-cert
    left=7.7.7.1
    leftsubnet=192.168.1.0/24
    leftcert=loxilb-gw-01.pem
    right=31.31.31.1
    rightsubnet=10.10.10.0/24
    rightca="CN=Telco Root CA, O=Telco Corp, C=US"
    auto=start
    keyexchange=ikev2
    type=tunnel
```

---

## Implementation Checklist

### Phase 1a: Certificate Upload and Storage
- [ ] Add certificate management endpoints to swagger.yml
- [ ] Implement handler functions in api/restapi/handler/ipsec.go
- [ ] Add IPsecCertificate/IPsecCACertificate structs to pkg/loxinet/ipsec.go
- [ ] Implement NetIPsecCertificateAdd() with full validation
- [ ] Implement NetIPsecCACertificateAdd()
- [ ] Create /etc/ipsec.d/ directory structure on init
- [ ] Test: Upload certificate with openssl-generated test certs

### Phase 1b: Certificate Validation
- [ ] Implement verifyCertKeyMatch() for RSA/ECDSA
- [ ] Implement validateCertExpiry()
- [ ] Implement validateKeyStrength() (min 2048-bit)
- [ ] Implement extractSAN() and extractKeyUsage()
- [ ] Add certificate chain validation (against CA store)
- [ ] Test: Invalid PEM, key mismatch, expired cert rejection

### Phase 1c: Certificate-Based Tunnel Creation
- [ ] Update NetIPsecTunnelAdd() to support auth_mode
- [ ] Add certificate validation in tunnel creation
- [ ] Update generateStrongSwanConfig() for certificate mode
- [ ] Test leftcert/rightca strongSwan config generation
- [ ] Verify strongSwan loads certificates correctly
- [ ] Test: Create tunnel with certificate auth

### Phase 1d: Certificate Lifecycle
- [ ] Implement NetIPsecCertificateGet() and NetIPsecCertificates()
- [ ] Implement NetIPsecCertificateDel() with "in use" check
- [ ] Add certificate status monitoring (expiry warnings)
- [ ] Test: List, get, delete certificates
- [ ] Test: Cannot delete certificate in use by tunnel

---

## Security Considerations

1. **Private Key Protection:**
   - Store with 0600 permissions (root only)
   - Never return in GET responses
   - Consider HSM integration (Phase 3+)

2. **Certificate Validation:**
   - Always validate before storage
   - Check expiry before tunnel creation
   - Verify key-certificate match
   - Validate key strength (≥2048 bits)

3. **Access Control:**
   - Require admin role for certificate operations
   - Audit log all certificate uploads/deletions
   - Rate limit certificate operations

4. **File System Security:**
   - Use strongSwan standard paths (/etc/ipsec.d/)
   - Set restrictive directory permissions
   - Validate file paths (prevent directory traversal)

---

## Next Steps

1. **Implement Phase 1a-1d** (certificate management infrastructure)
2. **Add integration tests** with strongSwan in CICD
3. **Document PKI setup** for production deployments
4. **Add certificate monitoring** (expiry warnings, auto-renewal hooks)
5. **Consider CRL/OCSP** support (Phase 2+)
6. **HSM integration** for private key storage (Phase 3+)

---

## Related Documentation

- [IPSEC_OFFLOAD_API.md](IPSEC_OFFLOAD_API.md) - Full API specification with certificate endpoints
- [IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) - Implementation details
- [IPSEC_OFFLOAD_TESTING_PHASE1.md](IPSEC_OFFLOAD_TESTING_PHASE1.md) - Certificate management test cases
- [IPSEC_DEPLOYMENT_PROCESS.md](IPSEC_DEPLOYMENT_PROCESS.md) - Scenario 2 (Certificate-Based Deployment)
