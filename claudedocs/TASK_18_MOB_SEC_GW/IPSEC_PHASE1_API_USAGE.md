# IPsec Phase 1 API Validation

This directory contains validation tests for the IPsec strongSwan integration REST API (Phase 1).

## Overview

Phase 1 provides a REST API layer to simplify IPsec tunnel configuration, reducing manual strongSwan configuration from ~50 lines to ~10 lines of API calls.

## Prerequisites

- **strongSwan installed**: `apt-get install strongswan` or `yum install strongswan`
- **loxilb running**: The loxilb service must be active on port 11111 (default)
- **curl**: For API testing
- **Network connectivity**: For testing tunnel establishment (optional)

## Quick Start

### 1. Start loxilb

```bash
cd /path/to/loxilb-enterprise
sudo ./loxilb
```

### 2. Run validation tests

```bash
cd cicd/ipsec-phase1
chmod +x validation.sh
./validation.sh
```

## IPsec Configuration Options Explained

This section provides detailed explanations of all IPsec tunnel configuration parameters available through the REST API.

### Basic Tunnel Parameters

#### `name` (required, string)
- **Description**: Unique identifier for the tunnel
- **Example**: `"llb1-to-llb2"`, `"aws-vpn-tunnel-1"`
- **Guidelines**: Use descriptive names that indicate endpoints or purpose. Alphanumeric with hyphens recommended.

#### `localIp` (required, string)
- **Description**: IP address of the local endpoint (this node)
- **Example**: `"7.7.7.1"`
- **Guidelines**: Must be a routable IP address. This is the source IP for IKE negotiation.

#### `remoteIp` (required, string)
- **Description**: IP address of the remote peer (other end of tunnel)
- **Example**: `"7.7.7.2"`
- **Guidelines**: Must be reachable from local node. This is the destination for IKE packets.

#### `localId` (optional, string)
- **Description**: Identity used during IKE authentication (left peer identifier)
- **Example**: `"7.7.7.1"`, `"site-a@company.com"`, `"CN=vpn-server1"`
- **When to use**: 
  - For PSK: Can be IP address or FQDN
  - For certificates: Should match certificate CN or subjectAltName
- **Default**: Uses `localIp` if not specified

#### `remoteId` (optional, string)
- **Description**: Expected identity of remote peer during IKE authentication
- **Example**: `"7.7.7.2"`, `"site-b@company.com"`
- **When to use**: Useful for identifying peers when multiple tunnels share same IP
- **Default**: Uses `remoteIp` if not specified

---

### Authentication Options

#### `authMode` (required, string)
- **Description**: Authentication method for the tunnel
- **Options**: 
  - `"psk"` - Pre-Shared Key (symmetric secret)
  - `"cert"` - Certificate-based (PKI)
- **When to use**:
  - **PSK**: Simpler setup, good for site-to-site VPNs with known peers
  - **Cert**: More scalable, better for many peers or compliance requirements

#### `psk` (required if authMode="psk", string)
- **Description**: Pre-shared secret key for authentication
- **Example**: `"loxilb@1234!"`, `"MySecurePassword123!@#"`
- **Guidelines**:
  - Use strong passwords (20+ characters recommended)
  - Include uppercase, lowercase, numbers, and symbols
  - Never reuse keys across tunnels
  - Rotate periodically (every 90 days)
- **Security note**: This is transmitted in API calls; ensure HTTPS in production

#### `certName` (required if authMode="cert", string)
- **Description**: Name of certificate to use (must be pre-uploaded via `/config/ipsec/certificates`)
- **Example**: `"vpn-server-cert"`
- **When to use**: For certificate-based authentication with PKI infrastructure

---

### IKE (Phase 1) Parameters

IKE Phase 1 establishes the secure channel for negotiation. These parameters define cryptographic algorithms.

#### `ikeVersion` (optional, string)
- **Description**: IKE protocol version
- **Options**: `"ikev1"`, `"ikev2"`
- **Default**: `"ikev2"`
- **When to use**:
  - **IKEv2**: Default choice; faster, more efficient, better NAT traversal
  - **IKEv1**: Only for legacy devices that don't support IKEv2
- **Recommendation**: Always use IKEv2 unless compatibility requires IKEv1

#### `ikeEncryption` (optional, string)
- **Description**: Encryption algorithm for IKE phase 1
- **Options**: `"aes128"`, `"aes192"`, `"aes256"`, `"3des"`, `"aes128gcm16"`, `"aes256gcm16"`
- **Default**: `"aes256"`
- **When to use**:
  - **aes256**: Best security (recommended for most use cases)
  - **aes128**: Slightly faster, still secure for most applications
  - **aes256gcm16**: Combined encryption+auth (AEAD), most efficient
  - **3des**: Legacy only, avoid if possible
- **Performance impact**: AES-GCM > AES-256 > AES-128 (speed), reversed for security margin

#### `ikeIntegrity` (optional, string)
- **Description**: Authentication/integrity algorithm for IKE phase 1
- **Options**: `"sha1"`, `"sha256"`, `"sha384"`, `"sha512"`, `"md5"`
- **Default**: `"sha256"`
- **When to use**:
  - **sha256**: Standard choice for modern deployments
  - **sha384/sha512**: Higher security for sensitive data
  - **sha1**: Legacy compatibility only (being deprecated)
  - **md5**: Avoid (insecure)
- **Recommendation**: Use sha256 minimum; sha384+ for high-security environments

#### `ikeDhGroup` (optional, string)
- **Description**: Diffie-Hellman group for key exchange (Perfect Forward Secrecy)
- **Options**: `"modp768"`, `"modp1024"`, `"modp1536"`, `"modp2048"`, `"modp3072"`, `"modp4096"`, `"ecp256"`, `"ecp384"`, `"ecp521"`
- **Default**: `"modp2048"`
- **When to use**:
  - **modp2048**: Standard for most VPNs (good security/performance balance)
  - **modp4096**: High-security environments (government, financial)
  - **ecp256/384**: Elliptic curve (faster with same security as larger modp)
  - **modp1024**: Legacy only (not recommended)
- **Performance**: Larger groups = more secure but slower key exchange

#### `ikeLifetime` (optional, integer)
- **Description**: Lifetime of IKE SA in seconds before rekeying
- **Example**: `28800` (8 hours), `86400` (24 hours)
- **Default**: `28800` (8 hours)
- **Range**: 300-86400 recommended
- **When to use**:
  - **Shorter (1-4 hours)**: High-security environments requiring frequent key rotation
  - **Medium (8-12 hours)**: Standard enterprise VPNs
  - **Longer (24 hours)**: Stable site-to-site links with lower security requirements
- **Trade-off**: Shorter = more secure but more rekeying overhead

---

### ESP (Phase 2) Parameters

ESP Phase 2 encrypts actual data traffic. These parameters define data plane encryption.

#### `espEncryption` (optional, string)
- **Description**: Encryption algorithm for ESP (actual data)
- **Options**: Same as `ikeEncryption`
- **Default**: `"aes128"`
- **When to use**:
  - **aes128**: Default choice; fast and secure for data plane
  - **aes256**: Higher security, slight performance cost
  - **aes128gcm16**: Best performance with hardware acceleration
- **Note**: Data plane is more performance-sensitive than control plane

#### `espIntegrity` (optional, string)
- **Description**: Authentication/integrity for ESP packets
- **Options**: Same as `ikeIntegrity`
- **Default**: `"sha256"`
- **When to use**: Match your IKE integrity setting for consistency

#### `espLifetime` (optional, integer)
- **Description**: Lifetime of ESP SA in seconds before rekeying
- **Example**: `3600` (1 hour), `7200` (2 hours)
- **Default**: `3600` (1 hour)
- **Range**: 300-28800 recommended
- **When to use**:
  - **Shorter (30-60 min)**: High-throughput tunnels (rekey before hitting packet limits)
  - **Medium (1-2 hours)**: Standard VPNs
  - **Longer (4-8 hours)**: Low-traffic tunnels
- **Best practice**: ESP lifetime should be shorter than IKE lifetime

---

### Traffic Selectors

Traffic selectors define what traffic should go through the tunnel.

#### `selector.srcCidr` (optional, string)
- **Description**: Source IP range that should be encrypted
- **Example**: `"192.168.1.0/24"`, `"10.0.0.0/8"`, `"0.0.0.0/0"`
- **Default**: `"0.0.0.0/0"` (all traffic)
- **When to use**:
  - **Specific subnet**: For split-tunnel VPNs (only some traffic encrypted)
  - **0.0.0.0/0**: Full tunnel VPN (all traffic encrypted)
- **Example**: If local network is 192.168.1.0/24, use that as srcCidr

#### `selector.dstCidr` (optional, string)
- **Description**: Destination IP range that should be encrypted
- **Example**: `"192.168.2.0/24"`, `"172.16.0.0/12"`
- **Default**: `"0.0.0.0/0"` (all destinations)
- **When to use**:
  - **Specific subnet**: When remote network has specific range
  - **0.0.0.0/0**: When all traffic should go through tunnel
- **Example**: If remote network is 172.16.0.0/12, use that as dstCidr

#### `selector.protocol` (optional, integer)
- **Description**: IP protocol number to match (0 = all)
- **Example**: `0` (all), `6` (TCP), `17` (UDP), `1` (ICMP)
- **Default**: `0` (all protocols)
- **When to use**: Rarely needed; only for protocol-specific tunnels

#### `selector.srcPort` / `selector.dstPort` (optional, integer)
- **Description**: Source/destination port to match (0 = all)
- **Default**: `0` (all ports)
- **When to use**: Very rare; only for port-specific tunnels

---

### Dead Peer Detection (DPD)

DPD detects if remote peer has failed and triggers automatic recovery.

#### `dpd.action` (optional, string)
- **Description**: Action to take when peer is detected as dead
- **Options**: 
  - `"restart"` - Restart tunnel immediately
  - `"clear"` - Clear tunnel and wait for peer to reconnect
  - `"hold"` - Keep tunnel in failed state (manual intervention)
- **Default**: `"restart"`
- **When to use**:
  - **restart**: Most common; automatic recovery (recommended)
  - **clear**: When you want peer to initiate reconnection
  - **hold**: For troubleshooting/debugging only

#### `dpd.delay` (optional, integer)
- **Description**: Seconds between DPD keepalive messages
- **Example**: `10`, `30`, `60`
- **Default**: `30`
- **Range**: 10-300 recommended
- **When to use**:
  - **10-15 seconds**: Critical tunnels requiring fast failover
  - **30 seconds**: Standard VPNs
  - **60+ seconds**: Stable links to reduce overhead
- **Trade-off**: Lower = faster failure detection but more traffic

#### `dpd.timeout` (optional, integer)
- **Description**: Seconds to wait for DPD response before declaring peer dead
- **Example**: `30`, `120`, `300`
- **Default**: `120`
- **Range**: Should be 2-10x dpd.delay
- **Formula**: `timeout = delay * (number_of_retries + 1)`
- **Example**: delay=30, timeout=120 = 3 retries

---

### Advanced VTI Options

These parameters configure Virtual Tunnel Interface (VTI) behavior.

#### `mark` (optional, integer)
- **Description**: Firewall mark for VTI interface matching
- **Example**: `100`, `200`, `300`
- **Default**: `0` (no mark)
- **When to use**: 
  - Required when using VTI interfaces (route-based VPN)
  - Must match VTI interface configuration: `ip link add vti100 type vti key 100`
  - Each tunnel needs unique mark if using multiple VTI interfaces
- **Best practice**: Use same number for VTI name (vti100 → mark=100)

#### `tunnelMode` (optional, string)
- **Description**: IPsec operating mode
- **Options**: 
  - `"tunnel"` - Encapsulates entire IP packet (most common)
  - `"transport"` - Only encrypts payload (same src/dst IPs)
- **Default**: `"tunnel"`
- **When to use**:
  - **tunnel**: Almost always; standard VPN mode
  - **transport**: Only for host-to-host communication (rare)

#### `installPolicy` (optional, boolean)
- **Description**: Whether to install IPsec policies (SPD entries)
- **Default**: `true`
- **When to use**:
  - **true**: Standard VPN (policy-based or route-based)
  - **false**: Only when using VTI with policy disabled (route-based only)
- **Note**: For VTI, set to `true` AND disable policy on interface: `sysctl -w net.ipv4.conf.vti100.disable_policy=1`

#### `compress` (optional, boolean)
- **Description**: Enable IP compression (IPComp)
- **Default**: `false`
- **When to use**:
  - **false**: Default; modern links have sufficient bandwidth
  - **true**: Low-bandwidth links (satellite, 3G/4G) where compression helps
- **Note**: Both peers must support and enable compression

#### `mobike` (optional, boolean)
- **Description**: Enable IKEv2 Mobility and Multihoming (MOBIKE)
- **Default**: `false`
- **When to use**:
  - **false**: Fixed network endpoints
  - **true**: Mobile clients or multi-WAN scenarios where IP addresses change
- **Example**: Laptops roaming between WiFi/cellular, or SD-WAN with link failover

#### `rekey` (optional, boolean)
- **Description**: Automatically rekey SAs before they expire
- **Default**: `true`
- **When to use**:
  - **true**: Always (recommended); prevents tunnel interruption
  - **false**: Only for testing/debugging
- **Behavior**: Starts rekeying at 90% of lifetime

#### `reauth` (optional, boolean)
- **Description**: Re-authenticate (full IKE exchange) instead of rekey
- **Default**: `false`
- **When to use**:
  - **false**: Standard rekeying (faster, seamless)
  - **true**: When security policy requires fresh authentication
- **Note**: Reauth is slower than rekey but more secure

---

### Complete Configuration Example

```json
{
  "name": "production-vpn",
  "localIp": "7.7.7.1",
  "remoteIp": "7.7.7.2",
  "authMode": "psk",
  "psk": "MyStr0ngP@ssw0rd!2024",
  "localId": "site-a@company.com",
  "remoteId": "site-b@company.com",
  
  "ikeVersion": "ikev2",
  "ikeEncryption": "aes256",
  "ikeIntegrity": "sha256",
  "ikeDhGroup": "modp2048",
  "ikeLifetime": 28800,
  
  "espEncryption": "aes128",
  "espIntegrity": "sha256",
  "espLifetime": 3600,
  
  "selector": {
    "srcCidr": "0.0.0.0/0",
    "dstCidr": "0.0.0.0/0",
    "protocol": 0,
    "srcPort": 0,
    "dstPort": 0
  },
  
  "dpd": {
    "action": "restart",
    "delay": 10,
    "timeout": 30
  },
  
  "mark": 100,
  "tunnelMode": "tunnel",
  "installPolicy": true,
  "compress": false,
  "mobike": false,
  "rekey": true,
  "reauth": false
}
```

---

## Test Scenarios

The validation script tests the following API operations:

### Configuration Management
- **GET /config/ipsec** - Get global IPsec configuration
- **POST /config/ipsec** - Update global configuration (fast path, hw offload, MTU)

### Tunnel Management
- **POST /config/ipsec/tunnels** - Create IPsec tunnel (PSK authentication)
- **GET /config/ipsec/tunnels/all** - List all tunnels
- **GET /config/ipsec/tunnels/{name}** - Get specific tunnel details
- **DELETE /config/ipsec/tunnels/{name}** - Delete tunnel

### Security Associations & Statistics
- **GET /config/ipsec/sas/all** - List Security Associations (stub for now)
- **GET /config/ipsec/stats** - Get IPsec statistics
- **DELETE /config/ipsec/stats** - Reset statistics counters

### Certificate Management
- **POST /config/ipsec/certificates/validate** - Validate certificate/key pair
- **GET /config/ipsec/certificates/all** - List installed certificates
- **GET /config/ipsec/ca-certificates/all** - List CA certificates

## Expected Results

All tests should pass with HTTP 200 responses:

```
Testing: GET /config/ipsec ... PASS (HTTP 200)
Testing: POST /config/ipsec (update config) ... PASS (HTTP 200)
Testing: POST /config/ipsec/tunnels (create PSK tunnel) ... PASS (HTTP 200)
Testing: GET /config/ipsec/tunnels/all ... PASS (HTTP 200)
...
All tests passed!
```

## Verifying strongSwan Configuration

After creating a tunnel, verify the generated configuration:

```bash
# Check ipsec.conf
cat /etc/ipsec.conf

# Check ipsec.secrets (PSK authentication)
sudo cat /etc/ipsec.secrets

# Check strongSwan status
sudo ipsec status
```

Expected `/etc/ipsec.conf` output:

```
# strongSwan configuration generated by loxilb
# DO NOT EDIT MANUALLY - changes will be overwritten

config setup
    charondebug="ike 2, knl 2, cfg 2"
    uniqueids=no

conn test-tunnel-psk
    keyexchange=ikev2
    left=10.0.0.1
    right=10.0.0.2
    leftid=left@example.com
    rightid=right@example.com
    leftsubnet=192.168.1.0/24
    rightsubnet=192.168.2.0/24
    authby=secret
    ike=aes256-sha256-modp2048!
    esp=aes256-sha256!
    ikelifetime=28800s
    lifetime=3600s
    dpdaction=restart
    dpddelay=30s
    dpdtimeout=120s
    auto=start
    closeaction=restart
```

## Testing with Real Tunnels

To test actual tunnel establishment, you need two nodes:

### Node 1 (10.0.0.1):

```bash
# Create tunnel
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "tunnel-to-node2",
    "local_ip": "10.0.0.1",
    "remote_ip": "10.0.0.2",
    "auth_mode": "psk",
    "psk": "sharedsecret123",
    "selector": {
      "src_cidr": "192.168.1.0/24",
      "dst_cidr": "192.168.2.0/24"
    }
  }'

# Check tunnel status
curl http://localhost:11111/netlox/v1/config/ipsec/tunnels/tunnel-to-node2
```

### Node 2 (10.0.0.2):

```bash
# Create tunnel (mirror configuration)
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "tunnel-to-node1",
    "local_ip": "10.0.0.2",
    "remote_ip": "10.0.0.1",
    "auth_mode": "psk",
    "psk": "sharedsecret123",
    "selector": {
      "src_cidr": "192.168.2.0/24",
      "dst_cidr": "192.168.1.0/24"
    }
  }'
```

### Verify tunnel establishment:

```bash
# Check strongSwan status
sudo ipsec status

# Expected output:
# Security Associations (1 up, 0 connecting):
# tunnel-to-node2[1]: ESTABLISHED 10 seconds ago, 10.0.0.1[left@example.com]...10.0.0.2[right@example.com]

# Test connectivity
ping -I 192.168.1.1 192.168.2.1
```

## Certificate-Based Authentication

To test certificate authentication:

### 1. Generate test certificates

```bash
# Generate CA certificate
openssl req -x509 -newkey rsa:4096 -days 365 -nodes -keyout ca-key.pem \
  -out ca-cert.pem -subj "/CN=Test CA"

# Generate host certificate
openssl req -newkey rsa:4096 -nodes -keyout host-key.pem \
  -out host-csr.pem -subj "/CN=host1.example.com"

# Sign host certificate with CA
openssl x509 -req -in host-csr.pem -days 365 -CA ca-cert.pem \
  -CAkey ca-key.pem -CAcreateserial -out host-cert.pem
```

### 2. Upload CA certificate

```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/ca-certificates \
  -H "Content-Type: application/json" \
  -d "{
    \"name\": \"test-ca\",
    \"certificate\": \"$(cat ca-cert.pem | tr '\n' '~' | sed 's/~/\\n/g')\",
    \"description\": \"Test CA certificate\"
  }"
```

### 3. Upload host certificate

```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/certificates \
  -H "Content-Type: application/json" \
  -d "{
    \"name\": \"host1-cert\",
    \"certificate\": \"$(cat host-cert.pem | tr '\n' '~' | sed 's/~/\\n/g')\",
    \"private_key\": \"$(cat host-key.pem | tr '\n' '~' | sed 's/~/\\n/g')\"
  }"
```

### 4. Create certificate-based tunnel

```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "cert-tunnel",
    "local_ip": "10.0.0.1",
    "remote_ip": "10.0.0.2",
    "auth_mode": "cert",
    "cert_name": "host1-cert",
    "ca_cert_name": "test-ca"
  }'
```

## Troubleshooting

### Issue: Tests fail with "Connection refused"

**Solution**: Ensure loxilb is running:

```bash
sudo ./loxilb
# Or check if already running:
ps aux | grep loxilb
```

### Issue: Tunnel creation succeeds but strongSwan reload fails

**Solution**: Check strongSwan installation:

```bash
# Install strongSwan
sudo apt-get install strongswan  # Ubuntu/Debian
sudo yum install strongswan      # CentOS/RHEL

# Verify installation
which ipsec
ipsec version
```

### Issue: Tunnels show as "down" even after creation

**Current Limitation**: Phase 1 only implements the control plane (API + strongSwan config generation). SA state monitoring via XFRM is deferred to later implementation. The `state` field will show "down" until XFRM monitoring is implemented.

**Workaround**: Check strongSwan status directly:

```bash
sudo ipsec status
```

### Issue: Certificate validation fails

**Common Causes**:
- Certificate/key mismatch
- Invalid PEM format
- Expired certificates
- Wrong key algorithm

**Debug**:

```bash
# Validate certificate manually
openssl x509 -in cert.pem -text -noout

# Verify key matches certificate
openssl x509 -noout -modulus -in cert.pem | openssl md5
openssl rsa -noout -modulus -in key.pem | openssl md5
# (MD5 hashes should match)
```

## API Documentation

Full API specification available at:
- Swagger UI: http://localhost:11111/swagger.yml (when loxilb is running)
- Source: `api/swagger.yml`

## Phase 1 Limitations

### Deferred to Phase 2 (XFRM Monitoring)

The following features are implemented as stubs and will be completed in Phase 2:

1. **Security Association Monitoring**
   - `/config/ipsec/sas/all` - Currently returns empty array
   - Real SA data from Linux kernel XFRM subsystem pending

2. **Runtime Statistics**
   - `/config/ipsec/stats` - Returns basic tunnel counts only
   - Detailed SA stats (bytes/packets, errors) pending XFRM integration

3. **Tunnel State Detection**
   - Tunnel `state` field always shows "down"
   - Automatic state updates from kernel pending

4. **Real-time Updates**
   - No automatic notification when SAs establish/expire
   - Polling-based status updates pending

### Implemented in Phase 1

- ✅ strongSwan configuration generation (ipsec.conf, ipsec.secrets)
- ✅ PSK and certificate-based authentication
- ✅ Tunnel CRUD operations (Create, Read, Update, Delete)
- ✅ Certificate management with validation
- ✅ CA certificate management
- ✅ IKE/ESP algorithm configuration
- ✅ Traffic selector (subnet) configuration
- ✅ Dead Peer Detection (DPD) configuration
- ✅ Automatic strongSwan reload

## Next Steps

After validating Phase 1:

1. **Test with real network traffic**: Set up two loxilb nodes and verify tunnel connectivity
2. **Performance testing**: Measure throughput and latency through IPsec tunnels
3. **Integration with Kubernetes**: Test with 5G/6G UPF deployments
4. **Phase 2 planning**: Implement XFRM monitoring for SA state and statistics

## Related Documentation

- **Implementation Plan**: `claudedocs/TASK_18_MOB_SEC_GW/IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md`
- **Architecture**: `claudedocs/TASK_18_MOB_SEC_GW/ARCHITECTURE.md`
- **API Specification**: `claudedocs/TASK_18_MOB_SEC_GW/API.md`
- **Status Report**: `IPSEC_PHASE1_STATUS.md`

---

**Last Updated**: January 2025
**Phase**: 1 - strongSwan API Integration (Control Plane)
**Status**: API Layer Complete, XFRM Monitoring Deferred
