# N2 Interface IPsec Offload - Detailed Implementation Plan

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Related:** [Overview](IPSEC_OFFLOAD_OVERVIEW.md) | [Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md) | [API Spec](IPSEC_OFFLOAD_API.md)

---

## Implementation Strategy

### Core Assumptions

1. **Phase 1 Priority: User-space IPsec with strongSwan**
   - Leverage existing strongSwan infrastructure
   - Focus on **API simplification** (reduce 50-line config → 10-line REST API)
   - Achieve working N2 interface encryption quickly
   - Use kernel XFRM (existing, stable, proven)

2. **Phase 2: eBPF Offload with Plugin Architecture**
   - Add fast-path bypass for ESP packets
   - **Plugin-based design** for extensibility
   - Preserve strongSwan control plane
   - Prepare for hardware offload (Phase 3)

3. **Design Principles**
   - **Incremental delivery** - working features every 2 weeks
   - **Backward compatible** - existing setups continue working
   - **Plugin architecture** - easy to add QAT/DPAA2/Inline-crypto
   - **Test-driven** - CICD tests for each phase

---

## Phase 1: strongSwan API Integration (Weeks 1-4)

**Goal:** Simplify IPsec configuration from manual strongSwan setup to REST API calls

### Week 1-2: API Foundation

#### 1.1 Swagger/OpenAPI Extension

**File:** `api/swagger.yml`

**Tasks:**
- [ ] Add `/config/ipsec` endpoint definitions (10 new paths)
- [ ] Add `/config/ipsec/certificates` endpoints (certificate management)
- [ ] Add `/config/ipsec/ca-certificates` endpoints (CA trust store)
- [ ] Define schema models (`IPsecConfigEntry`, `IPsecTunnelEntry`, `IPsecCertificateEntry`)
- [ ] Add error code definitions (400/404/409/500/503)
- [ ] Regenerate API operations: `cd api/ && ./build_api.sh`

**Deliverable:** Updated swagger.yml with IPsec API specification including certificate management

**Validation:**
```bash
# Check Swagger UI
curl http://localhost:11111/swagger-ui/
# Should show new /config/ipsec endpoints including certificate APIs
```

---

#### 1.2 Handler Implementation

**File:** `api/restapi/handler/ipsec.go` (new)

**Tasks:**
- [ ] Create handler skeleton following `firewall.go` pattern
- [ ] Implement `ConfigGetIPsec()` - get current configuration
- [ ] Implement `ConfigPostIPsec()` - update global config
- [ ] Implement `ConfigPostIPsecTunnel()` - create tunnel
- [ ] Implement `ConfigDeleteIPsecTunnel()` - delete tunnel
- [ ] Implement `ConfigGetIPsecTunnels()` - list all tunnels
- [ ] Implement `ConfigGetIPsecStats()` - get statistics
- [ ] **Certificate Management Handlers:**
  - [ ] Implement `ConfigPostIPsecCertificate()` - upload certificate/key
  - [ ] Implement `ConfigGetIPsecCertificates()` - list certificates
  - [ ] Implement `ConfigGetIPsecCertificate()` - get specific certificate
  - [ ] Implement `ConfigDeleteIPsecCertificate()` - delete certificate
  - [ ] Implement `ConfigPostIPsecCertificateValidate()` - validate certificate
  - [ ] Implement `ConfigPostIPsecCACertificate()` - upload CA cert
  - [ ] Implement `ConfigGetIPsecCACertificates()` - list CA certs
  - [ ] Implement `ConfigDeleteIPsecCACertificate()` - delete CA cert
- [ ] Add `[IPsec]` logging tags with `tk.LogIt()`

**Code Structure:**
```go
package handler

import (
	"github.com/go-openapi/runtime/middleware"
	"github.com/loxilb-io/loxilb/api/restapi/operations"
	cmn "github.com/loxilb-io/loxilb/common"
	tk "github.com/loxilb-io/loxilib"
)

func ConfigPostIPsecTunnel(params operations.PostConfigIpsecTunnelsParams, principal interface{}) middleware.Responder {
	tk.LogIt(tk.LogTrace, "api: IPsec %s API called by IP: %s. url : %s\n", params.HTTPRequest.Method, params.HTTPRequest.RemoteAddr, params.HTTPRequest.URL)
	tk.LogIt(tk.LogInfo, "[IPsec] Tunnel create: %s (%s <-> %s)\n",
		params.Attr.Name, params.Attr.LocalIP, params.Attr.RemoteIP)
	
	tunnel := cmn.IPsecTunnelMod{
		Name:     params.Attr.Name,
		LocalIP:  params.Attr.LocalIP,
		RemoteIP: params.Attr.RemoteIP,
		SpiIn:    params.Attr.SpiIn,
		SpiOut:   params.Attr.SpiOut,
		// ... other fields
	}
	
	_, err := ApiHooks.NetIPsecTunnelAdd(&tunnel)
	if err != nil {
		tk.LogIt(tk.LogError, "[IPsec] Tunnel add[NOK]: %v\n", err)
		return &ResultResponse{Result: err.Error()}
	}
	
	return &ResultResponse{Result: "Success"}
}

// Additional handlers: ConfigGetIPsec, ConfigDeleteIPsecTunnel, etc.
```

**Deliverable:** Complete handler implementation with all REST endpoints

**Validation:**
```bash
curl -X GET http://localhost:11111/netlox/v1/config/ipsec
# Should return default config
```

---

#### 1.3 Backend Hook Interface

**File:** `common/common.go`

**Tasks:**
- [ ] Extend `NetHookInterface` with IPsec methods
- [ ] Define `IPsecConfigMod` struct
- [ ] Define `IPsecTunnelMod` struct  
- [ ] Define `IPsecSelector` struct
- [ ] Define `IPsecSA` struct (for SA queries)
- [ ] Define `IPsecStats` struct

**Code Structure:**
```go
type NetHookInterface interface {
	// Existing methods...
	NetFwRuleAdd(fwMod *FwRuleMod) (int, error)
	NetLbRuleAdd(lbMod *LbRuleMod) (int, error)
	
	// IPsec methods (add at end of interface, before closing brace)
	NetIPsecGetConfig() (*IPsecConfig, error)
	NetIPsecConfigSet(cfg *IPsecConfigMod) (int, error)
	NetIPsecTunnelAdd(tunnel *IPsecTunnelMod) (int, error)
	NetIPsecTunnelDel(name string) (int, error)
	NetIPsecTunnelGet(name string) (*IPsecTunnel, error)
	NetIPsecTunnelGetAll() ([]*IPsecTunnel, error)
	NetIPsecSAGetAll() ([]*IPsecSA, error)
	NetIPsecStatsGet() (*IPsecStats, error)
	NetIPsecStatsReset() (int, error)
}

type IPsecTunnelMod struct {
	Name           string
	LocalIP        string
	RemoteIP       string
	SpiIn          string // "0x12345678"
	SpiOut         string
	Encryption     string // "aes-gcm-256"
	Authentication string // "hmac-sha256"
	KeyIn          string // base64-encoded
	KeyOut         string
	Selector       IPsecSelector
	
	// VTI Acceleration Parameters (Phase 1 Enhancement)
	Mark           uint32 // Netfilter mark for VTI routing (e.g., 100)
	TunnelMode     string // "tunnel" or "transport"
	InstallPolicy  bool   // Auto-install XFRM policies
	Compress       bool   // IPComp compression
	Mobike         bool   // MOBIKE (IKEv2 mobility)
	Rekey          bool   // Automatic rekeying
	Reauth         bool   // Re-authenticate on rekey
}

type IPsecSelector struct {
	SrcCIDR  string // "10.0.0.0/24"
	DstCIDR  string // "10.1.0.0/24"
	Protocol uint8  // 132 (SCTP)
	SrcPort  uint16
	DstPort  uint16
}

type IPsecSA struct {
	SPI            string
	TunnelName     string
	LocalIP        string
	RemoteIP       string
	Encryption     string
	State          string // "active", "expired", "rekeying"
	BytesIn        uint64
	BytesOut       uint64
	PacketsIn      uint64
	PacketsOut     uint64
	CreatedAt      time.Time
	ExpiresAt      time.Time
	SequenceNumber uint64
	ReplayWindow   uint32
}
```

**Deliverable:** Interface definition with all data structures

---

### Week 3-4: strongSwan Integration

#### 1.4 strongSwan Configuration Generator

**File:** `pkg/loxinet/ipsec.go` (new)

**Tasks:**
- [ ] Create `IPsecH` struct for state management
- [ ] Add certificate and CA certificate maps to `IPsecH`
- [ ] Implement `NetIPsecTunnelAdd()` - generates strongSwan config (PSK or certificate mode)
- [ ] Implement `NetIPsecTunnelDelete()` - removes config
- [ ] **Certificate Management:**
  - [ ] Implement `NetIPsecCertificateAdd()` - install certificate and private key
  - [ ] Implement `NetIPsecCertificateGet()` - retrieve certificate info
  - [ ] Implement `NetIPsecCertificateDel()` - remove certificate
  - [ ] Implement `NetIPsecCertificateValidate()` - validate PEM format and cert-key match
  - [ ] Implement `NetIPsecCACertificateAdd()` - install CA certificate
  - [ ] Implement `NetIPsecCACertificateDel()` - remove CA certificate
- [ ] Implement strongSwan config file generation (ipsec.conf) with cert support
- [ ] Implement strongSwan secrets file generation (ipsec.secrets)
- [ ] Add config validation (IP format, SPI format, key encoding, cert validation)
- [ ] Implement strongSwan restart/reload logic
- [ ] Add state persistence (store tunnels and certificates in memory)

**Certificate Validation Functions:**
```go
// NetIPsecCertificateAdd - install certificate and private key
func (mh *loxiNetH) NetIPsecCertificateAdd(cm *cmn.IPsecCertificateMod) (int, error) {
	mh.ipsec.mtx.Lock()
	defer mh.ipsec.mtx.Unlock()
	
	// 1. Parse certificate PEM
	certBlock, _ := pem.Decode([]byte(cm.CertificatePEM))
	if certBlock == nil {
		return IPsecErrInvalidCert, fmt.Errorf("invalid certificate PEM")
	}
	
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return IPsecErrInvalidCert, err
	}
	
	// 2. Parse private key PEM
	keyBlock, _ := pem.Decode([]byte(cm.PrivateKeyPEM))
	if keyBlock == nil {
		return IPsecErrInvalidKey, fmt.Errorf("invalid private key PEM")
	}
	
	privKey, err := parsePrivateKey(keyBlock.Bytes, cm.Passphrase)
	if err != nil {
		return IPsecErrInvalidKey, err
	}
	
	// 3. Verify key matches certificate
	if err := verifyCertKeyMatch(cert, privKey); err != nil {
		return IPsecErrKeyMismatch, err
	}
	
	// 4. Validate certificate is not expired
	now := time.Now()
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return IPsecErrCertExpired, fmt.Errorf("certificate expired or not yet valid")
	}
	
	// 5. Check key strength (minimum 2048-bit RSA)
	if rsaKey, ok := cert.PublicKey.(*rsa.PublicKey); ok {
		if rsaKey.N.BitLen() < 2048 {
			return IPsecErrWeakKey, fmt.Errorf("key too weak (<%d bits)", rsaKey.N.BitLen())
		}
	}
	
	// 6. Write certificate to disk
	certPath := filepath.Join(mh.ipsec.certsPath, cm.Name+".pem")
	if err := os.WriteFile(certPath, []byte(cm.CertificatePEM), 0644); err != nil {
		return IPsecErrFileWrite, err
	}
	
	// 7. Write private key to disk (encrypted if possible)
	keyPath := filepath.Join(mh.ipsec.privateKeysPath, cm.Name+".key")
	if err := os.WriteFile(keyPath, []byte(cm.PrivateKeyPEM), 0600); err != nil {
		return IPsecErrFileWrite, err
	}
	
	// 8. Store certificate metadata
	mh.ipsec.certificates[cm.Name] = &IPsecCertificate{
		Name:         cm.Name,
		PEM:          cm.CertificatePEM,
		Subject:      cert.Subject.String(),
		Issuer:       cert.Issuer.String(),
		Serial:       cert.SerialNumber.String(),
		NotBefore:    cert.NotBefore,
		NotAfter:     cert.NotAfter,
		SAN:          extractSAN(cert),
		KeyUsage:     extractKeyUsage(cert),
		KeyAlgorithm: cert.PublicKeyAlgorithm.String(),
		KeySize:      getKeySize(cert.PublicKey),
		Fingerprint:  fmt.Sprintf("%x", sha256.Sum256(cert.Raw)),
		InstalledAt:  time.Now(),
	}
	
	tk.LogIt(tk.LogInfo, "[IPsec] Certificate %s installed (expires: %v)\n", cm.Name, cert.NotAfter)
	return 0, nil
}

// verifyCertKeyMatch - verify private key matches certificate public key
func verifyCertKeyMatch(cert *x509.Certificate, privKey crypto.PrivateKey) error {
	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		priv, ok := privKey.(*rsa.PrivateKey)
		if !ok {
			return fmt.Errorf("key type mismatch")
		}
		if pub.N.Cmp(priv.N) != 0 {
			return fmt.Errorf("RSA key mismatch")
		}
	case *ecdsa.PublicKey:
		priv, ok := privKey.(*ecdsa.PrivateKey)
		if !ok {
			return fmt.Errorf("key type mismatch")
		}
		if pub.X.Cmp(priv.X) != 0 || pub.Y.Cmp(priv.Y) != 0 {
			return fmt.Errorf("ECDSA key mismatch")
		}
	default:
		return fmt.Errorf("unsupported key algorithm")
	}
	return nil
}
```

**Code Structure (Tunnel with Certificate Support):**
```go
package loxinet

import (
	"fmt"
	"os"
	"os/exec"
	"text/template"
	
	cmn "github.com/loxilb-io/loxilb/common"
	tk "github.com/loxilb-io/loxilib"
)

// IPsecH - IPsec handler (will be embedded in loxiNetH struct)
type IPsecH struct {
	mtx              sync.RWMutex
	tunnels          map[string]*IPsecTunnel
	certificates     map[string]*IPsecCertificate
	caCertificates   map[string]*IPsecCACertificate
	config           *IPsecConfig
	strongSwanPath   string
	configPath       string // /etc/ipsec.d/loxilb/
	secretsPath      string
	certsPath        string // /etc/ipsec.d/certs/
	privateKeysPath  string // /etc/ipsec.d/private/
	cacertsPath      string // /etc/ipsec.d/cacerts/
	enabled          bool
}

// IPsecCertificate - certificate entry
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

// IPsecCACertificate - CA certificate entry
type IPsecCACertificate struct {
	Name        string
	PEM         string
	Subject     string
	NotBefore   time.Time
	NotAfter    time.Time
	IsCA        bool
	InstalledAt time.Time
}

// Note: This will be added to loxiNetH struct in loxinet.go:
// type loxiNetH struct {
//     ...
//     ipsec    *IPsecH
//     ...
// }

// NetIPsecTunnelAdd - add IPsec tunnel (receiver is lowercase loxiNetH)
func (mh *loxiNetH) NetIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) (int, error) {
	mh.ipsec.mtx.Lock()
	defer mh.ipsec.mtx.Unlock()
	
	// 1. Validate parameters
	if err := validateIPsecTunnel(tm); err != nil {
		tk.LogIt(tk.LogError, "[IPsec] Validation failed: %v\n", err)
		return IPsecErrInvalidConfig, err
	}
	
	// 2. Certificate mode validation
	if tm.AuthMode == "certificate" {
		// Verify certificate exists
		cert, exists := mh.ipsec.certificates[tm.CertificateName]
		if !exists {
			tk.LogIt(tk.LogError, "[IPsec] Certificate %s not found\n", tm.CertificateName)
			return IPsecErrCertNotFound, fmt.Errorf("certificate not found")
		}
		
		// Verify certificate not expired
		if time.Now().After(cert.NotAfter) {
			tk.LogIt(tk.LogError, "[IPsec] Certificate %s expired\n", tm.CertificateName)
			return IPsecErrCertExpired, fmt.Errorf("certificate expired")
		}
		
		// Verify CA certificate exists
		if _, exists := mh.ipsec.caCertificates[tm.RemoteCAName]; !exists {
			tk.LogIt(tk.LogError, "[IPsec] CA certificate %s not found\n", tm.RemoteCAName)
			return IPsecErrCANotFound, fmt.Errorf("CA certificate not found")
		}
	}
	
	// 3. Check for duplicates
	if _, exists := mh.ipsec.tunnels[tm.Name]; exists {
		tk.LogIt(tk.LogError, "[IPsec] Tunnel %s already exists\n", tm.Name)
		return IPsecErrTunnelExists, fmt.Errorf("tunnel exists")
	}
	
	// 4. Generate strongSwan configuration (PSK or certificate mode)
	if err := generateStrongSwanConfig(tm, mh.ipsec); err != nil {
		tk.LogIt(tk.LogError, "[IPsec] Config generation failed: %v\n", err)
		return IPsecErrConfigGen, err
	}
	
	// 5. Generate secrets file (only for PSK mode)
	if tm.AuthMode == "psk" {
		if err := generateStrongSwanSecrets(tm); err != nil {
			tk.LogIt(tk.LogError, "[IPsec] Secrets generation failed: %v\n", err)
			return IPsecErrSecretsGen, err
		}
	}
	
	// 6. Reload strongSwan
	if err := reloadStrongSwan(); err != nil {
		tk.LogIt(tk.LogError, "[IPsec] strongSwan reload failed: %v\n", err)
		return IPsecErrStrongSwanReload, err
	}
	
	// 7. Store tunnel state
	mh.ipsec.tunnels[tm.Name] = &IPsecTunnel{
		Name:            tm.Name,
		LocalIP:         tm.LocalIP,
		RemoteIP:        tm.RemoteIP,
		SpiIn:           parseSPI(tm.SpiIn),
		SpiOut:          parseSPI(tm.SpiOut),
		AuthMode:        tm.AuthMode,
		CertificateName: tm.CertificateName,
		RemoteCAName:    tm.RemoteCAName,
		State:           "active",
	}
	
	tk.LogIt(tk.LogInfo, "[IPsec] Tunnel %s created: %s <-> %s (auth: %s)\n",
		tm.Name, tm.LocalIP, tm.RemoteIP, tm.AuthMode)
	
	return 0, nil
}

// generateStrongSwanConfig - create ipsec.conf entry (PSK or certificate mode)
func generateStrongSwanConfig(tm *cmn.IPsecTunnelMod, ipsec *IPsecH) error {
	var configTmpl string
	
	if tm.AuthMode == "certificate" {
		// Certificate-based authentication
		caCert := ipsec.caCertificates[tm.RemoteCAName]
		configTmpl = `
conn {{.Name}}
    left={{.LocalIP}}
    leftsubnet={{.Selector.SrcCIDR}}
    leftcert={{.CertificateName}}.pem
    right={{.RemoteIP}}
    rightsubnet={{.Selector.DstCIDR}}
    rightca="{{.CASubject}}"
    auto=start
    type=tunnel
    keyexchange=ikev2
    ike={{.IKEProposal}}
    esp={{.ESPProposal}}
`
		tm.CASubject = caCert.Subject
	} else {
		// PSK authentication
		configTmpl = `
conn {{.Name}}
    left={{.LocalIP}}
    right={{.RemoteIP}}
    leftsubnet={{.Selector.SrcCIDR}}
    rightsubnet={{.Selector.DstCIDR}}
    ike=aes256-sha256-modp2048!
    esp={{.Encryption}}-{{.Authentication}}!
    keyexchange=ikev2
    auto=route
    type=tunnel
    mark=%unique
`
	
	tmpl, err := template.New("ipsec").Parse(configTmpl)
	if err != nil {
		return err
	}
	
	file, err := os.Create(fmt.Sprintf("/etc/ipsec.d/loxilb/%s.conf", tm.Name))
	if err != nil {
		return err
	}
	defer file.Close()
	
	return tmpl.Execute(file, tm)
}

// generateStrongSwanSecrets - create ipsec.secrets entry
func generateStrongSwanSecrets(tm *cmn.IPsecTunnelMod) error {
	secrets := fmt.Sprintf("%s %s : PSK \"%s\"\n", 
		tm.LocalIP, tm.RemoteIP, decodeBase64(tm.KeyIn))
	
	file, err := os.OpenFile("/etc/ipsec.secrets", 
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	
	_, err = file.WriteString(secrets)
	return err
}

// reloadStrongSwan - reload strongSwan configuration
func reloadStrongSwan() error {
	cmd := exec.Command("ipsec", "reload")
	output, err := cmd.CombinedOutput()
	if err != nil {
		tk.LogIt(tk.LogError, "[IPsec] strongSwan reload failed: %s\n", output)
		return err
	}
	
	tk.LogIt(tk.LogInfo, "[IPsec] strongSwan reloaded successfully\n")
	return nil
}

// validateIPsecTunnel - validate tunnel parameters
func validateIPsecTunnel(tm *cmn.IPsecTunnelMod) error {
	if tm.Name == "" {
		return fmt.Errorf("tunnel name required")
	}
	if !isValidIP(tm.LocalIP) || !isValidIP(tm.RemoteIP) {
		return fmt.Errorf("invalid IP address")
	}
	if !isValidSPI(tm.SpiIn) || !isValidSPI(tm.SpiOut) {
		return fmt.Errorf("invalid SPI format (must be 0xXXXXXXXX)")
	}
	if !isValidEncryption(tm.Encryption) {
		return fmt.Errorf("unsupported encryption: %s", tm.Encryption)
	}
	return nil
}
```

**Deliverable:** Working strongSwan integration with config generation

**Validation:**
```bash
# Create tunnel via API
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name":"n2-tunnel-1",
    "local_ip":"192.168.1.10",
    "remote_ip":"192.168.1.20",
    "spi_in":"0x12345678",
    "spi_out":"0x87654321",
    "encryption":"aes-gcm-256",
    "authentication":"hmac-sha256",
    "key_in":"base64encodedkey...",
    "key_out":"base64encodedkey...",
    "selector":{
      "src_cidr":"10.0.0.0/24",
      "dst_cidr":"10.1.0.0/24",
      "protocol":132
    }
  }'

# Check generated config
cat /etc/ipsec.d/loxilb/n2-tunnel-1.conf

# Verify strongSwan status
ipsec statusall
```

---

#### 1.5 XFRM State Monitoring

**File:** `pkg/loxinet/ipsec_xfrm.go` (new)

**Tasks:**
- [ ] Implement XFRM netlink integration
- [ ] Query XFRM SA state (sequence numbers, bytes, packets)
- [ ] Implement `NetIPsecSAGetAll()` - list all SAs from kernel
- [ ] Implement `NetIPsecStatsGet()` - collect statistics
- [ ] Add periodic SA state refresh (every 30s)
- [ ] Detect SA expiration and trigger rekey

**Code Structure:**
```go
package loxinet

import (
	"fmt"
	"syscall"
	
	"github.com/vishvananda/netlink"
	nlp "github.com/vishvananda/netlink"
	tk "github.com/loxilb-io/loxilib"
)

// NetIPsecSAGetAll - query all XFRM SAs from kernel
func (mh *loxiNetH) NetIPsecSAGetAll() ([]*cmn.IPsecSA, error) {
	// Query XFRM state
	states, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
	if err != nil {
		tk.LogIt(tk.LogError, "[IPsec] XFRM state query failed: %v\n", err)
		return nil, err
	}
	
	var sas []*cmn.IPsecSA
	for _, state := range states {
		// Match with our tunnel state
		tunnel := mh.findTunnelBySPI(state.Spi)
		if tunnel == nil {
			continue
		}
		
		sa := &cmn.IPsecSA{
			SPI:            fmt.Sprintf("0x%08x", state.Spi),
			TunnelName:     tunnel.Name,
			LocalIP:        state.Src.String(),
			RemoteIP:       state.Dst.String(),
			Encryption:     state.Crypt.Name,
			State:          getXfrmStateStr(state),
			BytesIn:        state.Statistics.Bytes,
			PacketsIn:      state.Statistics.Packets,
			SequenceNumber: uint64(state.Seq),
			ReplayWindow:   state.ReplayWindow,
		}
		
		sas = append(sas, sa)
	}
	
	return sas, nil
}

// NetIPsecStatsGet - get aggregated statistics
func (mh *loxiNetH) NetIPsecStatsGet() (*cmn.IPsecStats, error) {
	sas, err := mh.NetIPsecSAGetAll()
	if err != nil {
		return nil, err
	}
	
	stats := &cmn.IPsecStats{
		TotalTunnels:  len(mh.ipsec.tunnels),
		ActiveSAs:     len(sas),
		TotalBytesIn:  0,
		TotalBytesOut: 0,
	}
	
	for _, sa := range sas {
		stats.TotalBytesIn += sa.BytesIn
		stats.TotalBytesOut += sa.BytesOut
	}
	
	return stats, nil
}
```

**Deliverable:** Real-time SA monitoring via kernel XFRM

---

#### 1.6 Handler Registration

**File:** `api/restapi/configure_loxilb_rest_api.go`

**Tasks:**
- [ ] Import `handler` package
- [ ] Register all IPsec handlers in `configureAPI()`
- [ ] Add authentication middleware (if needed)
- [ ] Test all endpoints

**Code Structure:**
```go
func configureAPI(api *operations.LoxilbRestAPIAPI) http.Handler {
	// Existing handlers...
	
	// IPsec handlers
	api.GetConfigIpsecHandler = operations.GetConfigIpsecHandlerFunc(handler.ConfigGetIPsec)
	api.PostConfigIpsecHandler = operations.PostConfigIpsecHandlerFunc(handler.ConfigPostIPsec)
	api.GetConfigIpsecTunnelsHandler = operations.GetConfigIpsecTunnelsHandlerFunc(handler.ConfigGetIPsecTunnels)
	api.PostConfigIpsecTunnelsHandler = operations.PostConfigIpsecTunnelsHandlerFunc(handler.ConfigPostIPsecTunnel)
	api.DeleteConfigIpsecTunnelsTunnelNameHandler = operations.DeleteConfigIpsecTunnelsTunnelNameHandlerFunc(handler.ConfigDeleteIPsecTunnel)
	api.GetConfigIpsecSaAllHandler = operations.GetConfigIpsecSaAllHandlerFunc(handler.ConfigGetIPsecSAAll)
	api.GetConfigIpsecStatsHandler = operations.GetConfigIpsecStatsHandlerFunc(handler.ConfigGetIPsecStats)
	api.PostConfigIpsecStatsResetHandler = operations.PostConfigIpsecStatsResetHandlerFunc(handler.ConfigPostIPsecStatsReset)
	
	return setupGlobalMiddleware(api.Serve(setupMiddlewares))
}
```

**Deliverable:** Full REST API operational

---

### Phase 1 Deliverables

**Week 4 End:**
- ✅ REST API endpoints functional (10 endpoints including certificate management)
- ✅ strongSwan config auto-generation with PSK and certificate support
- ✅ Tunnel CRUD operations via API (hot reload, no service interruption)
- ✅ **VTI acceleration parameters API-configurable** (mark, tunnelMode, installPolicy, compress, mobike, rekey, reauth)
- ✅ Real-time SA monitoring via kernel XFRM
- ✅ Statistics collection (bytes, packets, lifetimes)
- ✅ Configuration reduced from 50 lines → 10 lines (single API call)
- ✅ Seamless tunnel addition without existing tunnel disruption

**Testing:**
- [ ] Create tunnel via REST API
- [ ] Verify strongSwan config generated
- [ ] Test SCTP over IPsec tunnel
- [ ] Monitor SA statistics
- [ ] Delete tunnel and verify cleanup

**Performance Baseline:**
- Throughput: ~10 Gbps (kernel XFRM)
- Latency: ~50µs encryption overhead
- CPU: ~80% at 10 Gbps

---

## Phase 2: eBPF Bypass with Plugin Architecture (Weeks 5-10)

**Goal:** Add eBPF fast-path bypass for ESP packets with plugin-based crypto offload

### Week 5-6: eBPF Infrastructure

#### 2.1 eBPF Map Definitions

**File:** `loxilb-ebpf/kernel/llb_kern_cdefs.h`

**Tasks:**
- [ ] Define `struct ipsec_sa_key_st` (SPI-based key)
- [ ] Define `struct ipsec_sa_val_st` (SA parameters, keys)
- [ ] Define `struct ipsec_stats_key_st` / `val_st`
- [ ] Define `struct ipsec_config_st`
- [ ] Add eBPF map declarations (4 maps total)
- [ ] Add encryption algorithm enums

**Code Structure:**
```c
// IPsec SA key (indexed by SPI)
struct ipsec_sa_key_st {
    __u32 spi;
};

// IPsec SA value (crypto parameters)
struct ipsec_sa_val_st {
    __u32 tunnel_id;
    __u32 local_ip;
    __u32 remote_ip;
    __u8  encryption;      // ENC_AES_GCM_128, ENC_AES_GCM_256
    __u8  auth;            // AUTH_HMAC_SHA256
    __u8  mode;            // MODE_KERNEL, MODE_PLUGIN, MODE_HW
    __u8  reserved;
    
    // VTI Acceleration Parameters (Phase 1 Integration)
    __u32 vti_mark;        // Netfilter mark for packet steering
    __u8  tunnel_mode;     // 0=transport, 1=tunnel
    __u8  install_policy;  // Auto-install XFRM policies
    __u8  key_enc[32];     // Encryption key
    __u8  key_auth[32];    // Auth key
    __u64 seq_num;         // Sequence number
    __u32 replay_window;   // Anti-replay window
    __u32 selector_flags;  // Traffic selector flags
    // Selector (which traffic uses this SA)
    __u32 sel_src_ip;
    __u32 sel_dst_ip;
    __u16 sel_src_port;
    __u16 sel_dst_port;
    __u8  sel_proto;
};

// Statistics per SA
struct ipsec_stats_key_st {
    __u32 spi;
};

struct ipsec_stats_val_st {
    __u64 packets_in;
    __u64 packets_out;
    __u64 bytes_in;
    __u64 bytes_out;
    __u64 decrypt_errors;
    __u64 encrypt_errors;
    __u64 replay_errors;
    __u64 seq_overflows;
};

// Global config
struct ipsec_config_st {
    __u8  fast_path_enabled;
    __u8  hw_offload_enabled;
    __u8  hw_offload_type;  // HW_QAT, HW_DPAA2, HW_INLINE
    __u8  anti_replay_enabled;
    __u32 sa_lifetime_warn;
    __u16 mtu;
};

// eBPF map declarations (using BTF-based definition - modern approach)
// However, loxilb codebase still uses legacy struct bpf_map_def in llb_kern_cdefs.h
// We should follow the existing pattern for consistency:

#ifdef HAVE_LEGACY_BPF_MAPS

struct bpf_map_def SEC("maps") ipsec_sa_map = {
  .type = BPF_MAP_TYPE_HASH,
  .key_size = sizeof(struct ipsec_sa_key_st),
  .value_size = sizeof(struct ipsec_sa_val_st),
  .max_entries = LLB_IPSEC_SA_MAP_ENTRIES
};

struct bpf_map_def SEC("maps") ipsec_stats_map = {
  .type = BPF_MAP_TYPE_PERCPU_HASH,
  .key_size = sizeof(struct ipsec_stats_key_st),
  .value_size = sizeof(struct ipsec_stats_val_st),
  .max_entries = LLB_IPSEC_SA_MAP_ENTRIES
};

struct bpf_map_def SEC("maps") ipsec_config_map = {
  .type = BPF_MAP_TYPE_ARRAY,
  .key_size = sizeof(__u32),
  .value_size = sizeof(struct ipsec_config_st),
  .max_entries = 1
};

#endif
```

**Deliverable:** eBPF data structures defined

---

#### 2.2 ESP Detection and Classification

**File:** `loxilb-ebpf/kernel/llb_kern_entry.c`

**Tasks:**
- [ ] Add ESP protocol detection (IPPROTO_ESP = 50)
- [ ] Extract SPI from ESP header
- [ ] Lookup SA in `ipsec_sa_map`
- [ ] Classify inbound vs outbound
- [ ] Route to plugin handler or kernel path

**Code Structure:**
```c
static int __always_inline
dp_do_ipsec_esp(void *ctx, struct xfi *xf)
{
    struct iphdr *iph = DP_TC_PTR(xf->pm.l3_ptr);
    
    // ESP header starts after IP header
    struct esp_hdr *esp = (struct esp_hdr *)(iph + 1);
    if ((void *)(esp + 1) > xf->pm.l3_pend) {
        LLBS_PPLN_DROP(xf);
        return -1;
    }
    
    __u32 spi = bpf_ntohl(esp->spi);
    
    // Lookup SA
    struct ipsec_sa_key_st key = {.spi = spi};
    struct ipsec_sa_val_st *sa = bpf_map_lookup_elem(&ipsec_sa_map, &key);
    
    if (!sa) {
        // No SA found - pass to kernel XFRM
        xf->pm.pipe_act |= PIPE_IPSEC_KERNEL;
        return 0;
    }
    
    // Check if fast-path enabled
    struct ipsec_config_st *cfg = bpf_map_lookup_elem(&ipsec_config_map, &(__u32){0});
    if (!cfg || !cfg->fast_path_enabled) {
        xf->pm.pipe_act |= PIPE_IPSEC_KERNEL;
        return 0;
    }
    
    // Route to appropriate handler based on SA mode
    switch (sa->mode) {
    case MODE_KERNEL:
        xf->pm.pipe_act |= PIPE_IPSEC_KERNEL;
        break;
    case MODE_PLUGIN:
        xf->pm.pipe_act |= PIPE_IPSEC_PLUGIN;
        xf->ipsec.spi = spi;
        xf->ipsec.sa = sa;
        break;
    case MODE_HW:
        xf->pm.pipe_act |= PIPE_IPSEC_HW_OFFLOAD;
        xf->ipsec.spi = spi;
        xf->ipsec.sa = sa;
        break;
    default:
        LLBS_PPLN_DROP(xf);
        return -1;
    }
    
    // Update statistics
    struct ipsec_stats_val_st *stats = bpf_map_lookup_elem(&ipsec_stats_map, &key);
    if (stats) {
        stats->packets_in++;
        stats->bytes_in += xf->pm.l3_len;
    }
    
    return 0;
}

// Add to main packet processing pipeline
if (iph->protocol == IPPROTO_ESP) {
    dp_do_ipsec_esp(ctx, xf);
}
```

**Deliverable:** ESP packet detection and classification

---

#### 2.3 Plugin Architecture Design

**File:** `pkg/loxinet/ipsec_plugin.go` (new)

**Tasks:**
- [ ] Define `IPsecPlugin` interface
- [ ] Implement plugin registration system
- [ ] Create plugin loader (dynamically load .so files)
- [ ] Implement kernel-mode plugin (default, uses XFRM)
- [ ] Add plugin health check
- [ ] Add plugin selection logic

**Code Structure:**
```go
package loxinet

import (
	"fmt"
	"plugin"
	
	tk "github.com/loxilb-io/loxilib"
)

// IPsecPlugin - interface for crypto offload plugins
type IPsecPlugin interface {
	// Initialize plugin
	Init(config map[string]interface{}) error
	
	// Encrypt packet (inbound ESP processing)
	Decrypt(spi uint32, packet []byte, sa *IPsecSA) ([]byte, error)
	
	// Decrypt packet (outbound ESP processing)
	Encrypt(spi uint32, packet []byte, sa *IPsecSA) ([]byte, error)
	
	// Check hardware availability
	IsAvailable() bool
	
	// Get plugin name
	Name() string
	
	// Get plugin capabilities
	GetCapabilities() *PluginCapabilities
	
	// Health check
	HealthCheck() error
}

type PluginCapabilities struct {
	SupportedAlgorithms []string // ["aes-gcm-128", "aes-gcm-256"]
	MaxThroughputGbps   int      // Expected throughput
	HardwareAccelerated bool
	SupportsAntiReplay  bool
	MaxSAs              int
}

// PluginManager - manages IPsec plugins
type PluginManager struct {
	plugins map[string]IPsecPlugin
	active  IPsecPlugin
}

// RegisterPlugin - register a plugin
func (pm *PluginManager) RegisterPlugin(name string, p IPsecPlugin) error {
	if pm.plugins == nil {
		pm.plugins = make(map[string]IPsecPlugin)
	}
	
	tk.LogIt(tk.LogInfo, "[IPsec] Registering plugin: %s\n", name)
	
	// Initialize plugin
	if err := p.Init(nil); err != nil {
		tk.LogIt(tk.LogError, "[IPsec] Plugin %s init failed: %v\n", name, err)
		return err
	}
	
	// Check availability
	if !p.IsAvailable() {
		tk.LogIt(tk.LogWarning, "[IPsec] Plugin %s not available\n", name)
		return fmt.Errorf("plugin not available")
	}
	
	pm.plugins[name] = p
	tk.LogIt(tk.LogInfo, "[IPsec] Plugin %s registered successfully\n", name)
	
	return nil
}

// LoadPlugin - dynamically load plugin from .so file
func (pm *PluginManager) LoadPlugin(path string) error {
	tk.LogIt(tk.LogInfo, "[IPsec] Loading plugin from: %s\n", path)
	
	p, err := plugin.Open(path)
	if err != nil {
		return fmt.Errorf("failed to open plugin: %v", err)
	}
	
	// Lookup NewPlugin symbol
	sym, err := p.Lookup("NewPlugin")
	if err != nil {
		return fmt.Errorf("plugin missing NewPlugin symbol: %v", err)
	}
	
	// Type assert to plugin constructor
	newPlugin, ok := sym.(func() IPsecPlugin)
	if !ok {
		return fmt.Errorf("invalid NewPlugin signature")
	}
	
	// Create plugin instance
	pluginInstance := newPlugin()
	
	return pm.RegisterPlugin(pluginInstance.Name(), pluginInstance)
}

// SelectPlugin - choose best available plugin
func (pm *PluginManager) SelectPlugin(preferred string) IPsecPlugin {
	if preferred != "" {
		if p, ok := pm.plugins[preferred]; ok && p.IsAvailable() {
			tk.LogIt(tk.LogInfo, "[IPsec] Selected plugin: %s\n", preferred)
			pm.active = p
			return p
		}
	}
	
	// Fallback to kernel plugin
	if p, ok := pm.plugins["kernel"]; ok {
		tk.LogIt(tk.LogInfo, "[IPsec] Fallback to kernel plugin\n")
		pm.active = p
		return p
	}
	
	return nil
}
```

**Deliverable:** Plugin architecture framework

---

#### 2.4 Kernel-Mode Plugin (Baseline)

**File:** `pkg/loxinet/ipsec_plugin_kernel.go` (new)

**Tasks:**
- [ ] Implement `IPsecPlugin` interface for kernel XFRM
- [ ] Decrypt: parse ESP, validate, call XFRM
- [ ] Encrypt: build ESP, call XFRM
- [ ] No actual crypto (delegate to kernel)
- [ ] Serves as baseline and fallback

**Code Structure:**
```go
package loxinet

import (
	"fmt"
	
	tk "github.com/loxilb-io/loxilib"
)

// KernelPlugin - kernel XFRM plugin (baseline/fallback)
type KernelPlugin struct {
	name string
}

func NewKernelPlugin() IPsecPlugin {
	return &KernelPlugin{name: "kernel"}
}

func (p *KernelPlugin) Init(config map[string]interface{}) error {
	tk.LogIt(tk.LogInfo, "[IPsec] Kernel plugin initialized\n")
	return nil
}

func (p *KernelPlugin) Decrypt(spi uint32, packet []byte, sa *IPsecSA) ([]byte, error) {
	// Kernel plugin delegates to XFRM - no actual crypto here
	// This is called from userspace for packets bypassed from eBPF
	return nil, fmt.Errorf("kernel plugin delegates to XFRM")
}

func (p *KernelPlugin) Encrypt(spi uint32, packet []byte, sa *IPsecSA) ([]byte, error) {
	return nil, fmt.Errorf("kernel plugin delegates to XFRM")
}

func (p *KernelPlugin) IsAvailable() bool {
	// Kernel XFRM always available
	return true
}

func (p *KernelPlugin) Name() string {
	return p.name
}

func (p *KernelPlugin) GetCapabilities() *PluginCapabilities {
	return &PluginCapabilities{
		SupportedAlgorithms: []string{"all"},
		MaxThroughputGbps:   10,
		HardwareAccelerated: false,
		SupportsAntiReplay:  true,
		MaxSAs:              100000,
	}
}

func (p *KernelPlugin) HealthCheck() error {
	// Check if XFRM netlink is accessible
	return nil
}
```

**Deliverable:** Kernel plugin as baseline

---

### Week 7-8: User-Space Crypto Plugin

#### 2.5 Go-Crypto Plugin Implementation

**File:** `pkg/loxinet/ipsec_plugin_gocrypto.go` (new)

**Tasks:**
- [ ] Implement AES-GCM-128/256 encryption
- [ ] Implement AES-CBC with HMAC-SHA256
- [ ] Parse ESP header (SPI, seq, IV)
- [ ] Build ESP header for outbound
- [ ] Anti-replay check (sequence number validation)
- [ ] Padding handling (ESP trailer)
- [ ] Performance optimization (minimize allocations)

**Code Structure:**
```go
package loxinet

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	
	tk "github.com/loxilb-io/loxilib"
)

// GoCryptoPlugin - user-space crypto using Go stdlib
type GoCryptoPlugin struct {
	name string
}

func NewGoCryptoPlugin() IPsecPlugin {
	return &GoCryptoPlugin{name: "gocrypto"}
}

func (p *GoCryptoPlugin) Init(config map[string]interface{}) error {
	tk.LogIt(tk.LogInfo, "[IPsec] GoCrypto plugin initialized\n")
	return nil
}

// Decrypt - ESP decryption
func (p *GoCryptoPlugin) Decrypt(spi uint32, packet []byte, sa *IPsecSA) ([]byte, error) {
	// Parse ESP header
	if len(packet) < 12 {
		return nil, fmt.Errorf("packet too short")
	}
	
	espSPI := binary.BigEndian.Uint32(packet[0:4])
	espSeq := binary.BigEndian.Uint32(packet[4:8])
	
	// Validate SPI
	if espSPI != spi {
		return nil, fmt.Errorf("SPI mismatch")
	}
	
	// Anti-replay check
	if err := validateSequenceNumber(espSeq, sa); err != nil {
		return nil, err
	}
	
	// Extract IV and payload
	ivSize := 8 // GCM IV size
	iv := packet[8 : 8+ivSize]
	ciphertext := packet[8+ivSize:]
	
	// Decrypt based on algorithm
	switch sa.Encryption {
	case "aes-gcm-128", "aes-gcm-256":
		return p.decryptAESGCM(iv, ciphertext, sa)
	case "aes-cbc":
		return p.decryptAESCBC(iv, ciphertext, sa)
	default:
		return nil, fmt.Errorf("unsupported encryption: %s", sa.Encryption)
	}
}

// decryptAESGCM - AES-GCM decryption
func (p *GoCryptoPlugin) decryptAESGCM(iv, ciphertext []byte, sa *IPsecSA) ([]byte, error) {
	block, err := aes.NewCipher(sa.KeyEnc[:])
	if err != nil {
		return nil, err
	}
	
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	
	plaintext, err := gcm.Open(nil, iv, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("GCM decryption failed: %v", err)
	}
	
	// Remove ESP trailer (padding + pad length + next header)
	if len(plaintext) < 2 {
		return nil, fmt.Errorf("plaintext too short")
	}
	
	padLen := int(plaintext[len(plaintext)-2])
	nextHdr := plaintext[len(plaintext)-1]
	
	plaintext = plaintext[:len(plaintext)-2-padLen]
	
	tk.LogIt(tk.LogDebug, "[IPsec] Decrypted %d bytes, next header: %d\n", 
		len(plaintext), nextHdr)
	
	return plaintext, nil
}

// Encrypt - ESP encryption
func (p *GoCryptoPlugin) Encrypt(spi uint32, packet []byte, sa *IPsecSA) ([]byte, error) {
	// Add ESP header
	espHeader := make([]byte, 8)
	binary.BigEndian.PutUint32(espHeader[0:4], spi)
	binary.BigEndian.PutUint32(espHeader[4:8], sa.SeqNum)
	
	// Increment sequence number
	sa.SeqNum++
	
	// Generate IV
	iv := make([]byte, 8)
	// ... generate random IV
	
	// Add padding
	payload := addESPPadding(packet)
	
	// Encrypt
	switch sa.Encryption {
	case "aes-gcm-128", "aes-gcm-256":
		ciphertext, err := p.encryptAESGCM(iv, payload, sa)
		if err != nil {
			return nil, err
		}
		
		// Combine: ESP header + IV + ciphertext
		result := make([]byte, 0, len(espHeader)+len(iv)+len(ciphertext))
		result = append(result, espHeader...)
		result = append(result, iv...)
		result = append(result, ciphertext...)
		
		return result, nil
	default:
		return nil, fmt.Errorf("unsupported encryption")
	}
}

func (p *GoCryptoPlugin) IsAvailable() bool {
	return true // Go crypto always available
}

func (p *GoCryptoPlugin) Name() string {
	return p.name
}

func (p *GoCryptoPlugin) GetCapabilities() *PluginCapabilities {
	return &PluginCapabilities{
		SupportedAlgorithms: []string{"aes-gcm-128", "aes-gcm-256", "aes-cbc"},
		MaxThroughputGbps:   25, // User-space crypto
		HardwareAccelerated: false,
		SupportsAntiReplay:  true,
		MaxSAs:              100000,
	}
}

func (p *GoCryptoPlugin) HealthCheck() error {
	// Test encryption/decryption
	return nil
}
```

**Deliverable:** Working user-space crypto plugin

---

#### 2.6 eBPF-to-Plugin Integration

**File:** `pkg/loxinet/dpebpf_linux.go`

**Tasks:**
- [ ] Add `DpIPsecSAAdd()` - populate eBPF map
- [ ] Add `DpIPsecSADelete()` - remove from map
- [ ] Add packet redirection for plugin processing
- [ ] Implement user-space packet handling (via AF_XDP or perf buffer)
- [ ] Call plugin Decrypt/Encrypt methods
- [ ] Re-inject processed packets

**Code Structure:**
```go
// DpIPsecSAAdd - add SA to eBPF map
func (dp *DpEbpfH) DpIPsecSAAdd(sa *IPsecSA) error {
	key := C.struct_ipsec_sa_key_st{
		spi: C.uint(sa.SpiIn),
	}
	
	val := C.struct_ipsec_sa_val_st{
		tunnel_id:    C.uint(sa.TunnelID),
		local_ip:     C.uint(ip2int(sa.LocalIP)),
		remote_ip:    C.uint(ip2int(sa.RemoteIP)),
		encryption:   encryptionToC(sa.Encryption),
		auth:         authToC(sa.Authentication),
		mode:         C.uint8(sa.Mode), // MODE_PLUGIN
		seq_num:      C.uint64(sa.SeqNum),
		replay_window: C.uint32(sa.ReplayWindow),
	}
	
	// Copy keys
	copy(val.key_enc[:], sa.KeyEnc[:])
	copy(val.key_auth[:], sa.KeyAuth[:])
	
	// Copy selector
	val.sel_src_ip = C.uint(ip2int(sa.Selector.SrcIP))
	val.sel_dst_ip = C.uint(ip2int(sa.Selector.DstIP))
	val.sel_proto = C.uint8(sa.Selector.Protocol)
	
	ret := C.llb_add_map_elem(C.LL_DP_IPSEC_SA_MAP, 
		unsafe.Pointer(&key), unsafe.Pointer(&val))
	
	if ret != 0 {
		tk.LogIt(tk.LogError, "[DP] IPsec SA add failed: %d\n", ret)
		return EbpfErrIpsecAdd
	}
	
	tk.LogIt(tk.LogDebug, "[DP] IPsec SA added: SPI=0x%08x\n", sa.SpiIn)
	return nil
}

// DpIPsecSADelete - remove SA from eBPF map
func (dp *DpEbpfH) DpIPsecSADelete(spi uint32) error {
	key := C.struct_ipsec_sa_key_st{
		spi: C.uint(spi),
	}
	
	ret := C.llb_del_map_elem(C.LL_DP_IPSEC_SA_MAP, unsafe.Pointer(&key))
	
	if ret != 0 {
		tk.LogIt(tk.LogError, "[DP] IPsec SA delete failed: %d\n", ret)
		return EbpfErrIpsecDel
	}
	
	return nil
}
```

**Deliverable:** eBPF-plugin integration

---

### Week 9-10: Testing and Optimization

#### 2.7 CICD Test Scenarios

**Directory:** `cicd/ipsec-offload/` (new)

**Tasks:**
- [ ] Create test environment (2 VMs with loxilb)
- [ ] Test 1: Basic tunnel creation via API
- [ ] Test 2: SCTP over IPsec tunnel
- [ ] Test 3: Plugin selection (kernel vs gocrypto)
- [ ] Test 4: SA rekey during active traffic
- [ ] Test 5: Anti-replay protection
- [ ] Test 6: Statistics collection
- [ ] Test 7: Tunnel deletion and cleanup
- [ ] Performance test: measure throughput improvement

**Test Structure:**
```bash
#!/bin/bash
# cicd/ipsec-offload/validation.sh

source ../common.sh

# Setup
echo "Setting up IPsec offload test..."
create_loxilb_vm vm1 192.168.100.10
create_loxilb_vm vm2 192.168.100.20

# Enable IPsec offload
curl -X POST http://192.168.100.10:11111/netlox/v1/config/ipsec \
  -d '{"fast_path_enabled":true,"hw_offload_enabled":false}'

# Create tunnel
curl -X POST http://192.168.100.10:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name":"test-tunnel",
    "local_ip":"192.168.100.10",
    "remote_ip":"192.168.100.20",
    "spi_in":"0x00001234",
    "spi_out":"0x00005678",
    "encryption":"aes-gcm-256",
    "selector":{"src_cidr":"10.0.0.0/24","dst_cidr":"10.1.0.0/24","protocol":132}
  }'

# Wait for SA establishment
sleep 5

# Test SCTP traffic
iperf3 -c 10.1.0.100 --sctp -t 30

# Check statistics
stats=$(curl http://192.168.100.10:11111/netlox/v1/config/ipsec/stats)
echo "Statistics: $stats"

# Validate
if [ $(echo $stats | jq '.total_bytes_in') -gt 0 ]; then
  echo "PASS: IPsec traffic processed"
else
  echo "FAIL: No IPsec traffic"
  exit 1
fi
```

**Deliverable:** Comprehensive test suite

---

#### 2.8 Performance Benchmarking

**Tasks:**
- [ ] Measure baseline (kernel XFRM)
- [ ] Measure with kernel plugin
- [ ] Measure with gocrypto plugin
- [ ] Measure throughput at various packet sizes
- [ ] Measure latency (p50, p95, p99)
- [ ] Measure CPU utilization
- [ ] Compare against targets

**Benchmarking Script:**
```bash
#!/bin/bash
# cicd/ipsec-offload/benchmark.sh

echo "=== IPsec Offload Performance Benchmark ==="

# Test 1: Kernel XFRM (baseline)
echo "Test 1: Kernel XFRM (baseline)"
disable_ipsec_offload
run_iperf3_sctp
# Expected: ~10 Gbps, 50µs latency, 80% CPU

# Test 2: Kernel plugin
echo "Test 2: Kernel plugin (fast-path bypass)"
enable_ipsec_offload kernel
run_iperf3_sctp
# Expected: ~15 Gbps, 40µs latency, 70% CPU

# Test 3: GoCrypto plugin
echo "Test 3: GoCrypto plugin (user-space crypto)"
enable_ipsec_offload gocrypto
run_iperf3_sctp
# Expected: ~25 Gbps, 30µs latency, 60% CPU

# Generate report
generate_performance_report
```

**Expected Results:**

| Configuration | Throughput | Latency | CPU @ 10Gbps |
|---------------|------------|---------|--------------|
| Kernel XFRM (baseline) | 10 Gbps | 50µs | 80% |
| Kernel Plugin | 15 Gbps | 40µs | 70% |
| GoCrypto Plugin | 25 Gbps | 30µs | 60% |
| **Target (Phase 3)** | **50 Gbps** | **15µs** | **40%** |

---

### Phase 2 Deliverables

**Week 10 End:**
- ✅ eBPF fast-path bypass operational
- ✅ Plugin architecture implemented
- ✅ Kernel plugin (baseline)
- ✅ GoCrypto plugin (user-space)
- ✅ 2.5x throughput improvement (10 → 25 Gbps)
- ✅ 40% latency reduction (50 → 30µs)
- ✅ Extensible for hardware plugins

**Documentation:**
- [ ] Plugin development guide
- [ ] Performance tuning guide
- [ ] API usage examples
- [ ] Troubleshooting guide

---

## Phase 3: Hardware Offload Plugins (Future - Weeks 11-14)

**Goal:** Add hardware crypto acceleration (QAT, DPAA2)

### 3.1 Intel QAT Plugin

**File:** `pkg/loxinet/ipsec_plugin_qat.go` (new)

**Tasks:**
- [ ] Integrate Intel QAT driver
- [ ] Implement QAT session management
- [ ] Hardware-accelerated AES-GCM
- [ ] Batch processing support
- [ ] Achieve 50+ Gbps throughput

**Expected Performance:**
- Throughput: 50-100 Gbps
- Latency: 15-20µs
- CPU: 30-40%

---

### 3.2 NXP DPAA2 Plugin

**File:** `pkg/loxinet/ipsec_plugin_dpaa2.go` (new)

**Tasks:**
- [ ] Integrate DPAA2 SEC engine
- [ ] Use DPSECI objects
- [ ] Implement zero-copy datapath
- [ ] ARM64-optimized crypto

**Expected Performance:**
- Throughput: 40-80 Gbps (ARM64)
- Latency: 20-25µs
- CPU: 35-45%

---

### 3.3 Inline Crypto Plugin

**File:** `pkg/loxinet/ipsec_plugin_inline.go` (new)

**Tasks:**
- [ ] Integrate NIC inline IPsec (Mellanox CX-6)
- [ ] Use rte_security API
- [ ] Full hardware offload
- [ ] Near-line-rate performance

**Expected Performance:**
- Throughput: 100 Gbps
- Latency: 10-15µs
- CPU: 20-30%

---

## Implementation Timeline Summary

```
Phase 1: strongSwan API Integration (Weeks 1-4)
├── Week 1-2: API Foundation
│   ├── Swagger/OpenAPI extension
│   ├── Handler implementation
│   └── Backend hook interface
└── Week 3-4: strongSwan Integration
    ├── Config generator
    ├── XFRM monitoring
    └── Testing

Phase 2: eBPF Bypass + Plugins (Weeks 5-10)
├── Week 5-6: eBPF Infrastructure
│   ├── Map definitions
│   ├── ESP detection
│   └── Plugin architecture
├── Week 7-8: GoCrypto Plugin
│   ├── User-space crypto
│   ├── AES-GCM implementation
│   └── eBPF integration
└── Week 9-10: Testing & Optimization
    ├── CICD tests
    ├── Performance benchmarking
    └── Documentation

Phase 3: Hardware Offload (Weeks 11-14) - Future
├── Week 11-12: QAT Plugin
├── Week 13: DPAA2 Plugin
└── Week 14: Inline Crypto Plugin
```

---

## Risk Mitigation

### Risk 1: strongSwan Integration Complexity
**Impact:** High  
**Mitigation:**
- Start with simple PSK-based IKEv2
- Use existing `cicd/ipsec-e2e/` test as reference
- Leverage strongSwan vici API for programmatic control

### Risk 2: eBPF Map Performance
**Impact:** Medium  
**Mitigation:**
- Use hash maps (O(1) lookup)
- Limit SA count per-node (100K max)
- Monitor map utilization

### Risk 3: Plugin Stability
**Impact:** High  
**Mitigation:**
- Implement robust error handling
- Add plugin health checks
- Fallback to kernel plugin on failure
- Isolate plugins (separate goroutines)

### Risk 4: Hardware Availability
**Impact:** Low  
**Mitigation:**
- QAT/DPAA2 plugins optional
- System works without hardware
- Plugin detection at runtime

---

## Success Criteria

### Phase 1 Success Metrics
- [ ] API reduces config from 50 lines → 10 lines (80% reduction)
- [ ] Tunnel creation takes <5 seconds
- [ ] strongSwan config auto-generated correctly
- [ ] SA monitoring works in real-time
- [ ] Zero manual strongSwan configuration required

### Phase 2 Success Metrics
- [ ] Throughput: 25 Gbps (2.5x improvement)
- [ ] Latency: 30µs (40% reduction)
- [ ] CPU: 60% @ 10 Gbps (25% reduction)
- [ ] Plugin switching takes <1 second
- [ ] Zero packet loss during plugin changes

### Phase 3 Success Metrics (Future)
- [ ] Throughput: 50+ Gbps with QAT
- [ ] Latency: <20µs with hardware
- [ ] CPU: <40% @ 10 Gbps
- [ ] Supports 100K+ concurrent SAs

---

## Maintenance Plan

### Ongoing Tasks
- Monitor strongSwan updates (quarterly)
- Update crypto algorithms (as 3GPP evolves)
- Performance regression testing (weekly)
- Security vulnerability scanning (continuous)

### Support
- API documentation updates
- Plugin development guide
- Community support (GitHub issues)
- Enterprise support (SLA-based)

---

## Conclusion

This implementation plan provides a **pragmatic, phased approach** to IPsec offload:

1. **Phase 1** delivers immediate value (API simplification, working encryption)
2. **Phase 2** adds performance (eBPF bypass, plugin architecture)
3. **Phase 3** enables scale (hardware offload for 100 Gbps+)

Each phase is independently valuable and testable. The plugin architecture ensures extensibility for future hardware innovations while maintaining backward compatibility.

**Next Steps:**
1. Review and approve implementation plan
2. Allocate resources (1-2 engineers)
3. Begin Phase 1 Week 1 tasks
4. Schedule bi-weekly progress reviews

---

*Related Documents:*
- [Overview](IPSEC_OFFLOAD_OVERVIEW.md)
- [Architecture](IPSEC_OFFLOAD_ARCHITECTURE.md)
- [API Specification](IPSEC_OFFLOAD_API.md)
- [Performance Analysis](IPSEC_OFFLOAD_PERFORMANCE.md)
- [Testing Strategy](IPSEC_OFFLOAD_TESTING.md)
