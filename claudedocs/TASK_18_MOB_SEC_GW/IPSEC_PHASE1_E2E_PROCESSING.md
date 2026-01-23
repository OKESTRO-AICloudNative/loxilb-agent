# Phase 1 IPsec: Control Plane + Data Plane Deep Dive

Let me explain the complete architecture and packet flow for Phase 1 implementation with VTI:

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────────┐
│                         CONTROL PLANE                           │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  ┌──────────────┐   REST API    ┌─────────────────────────┐     │
│  │   User/K8s   │──────────────>│  loxilb API Handler     │     │
│  │  Orchestrator│               │  (api/restapi/handler/  │     │
│  └──────────────┘               │   ipsec.go)             │     │
│                                 └────────┬────────────────┘     │
│                                          │                      │
│                                          v                      │
│                           ┌───────────────────────────┐         │
│                           │  IPsec Configuration      │         │
│                           │  Manager                  │         │
│                           │  (pkg/loxinet/ipsec.go)   │         │
│                           └───────────┬───────────────┘         │
│                                       │                         │
│                    ┌──────────────────┼──────────────────┐      │
│                    │                  │                  │      │
│                    v                  v                  v      │
│         ┌──────────────────┐  ┌──────────────┐  ┌──────────┐    │
│         │ Generate Config  │  │   Generate   │  │  Reload  │    │
│         │   ipsec.conf     │  │ ipsec.secrets│  │strongSwan│    │
│         └──────────────────┘  └──────────────┘  └──────────┘    │
│                    │                  │                  │      │
│                    └──────────────────┼──────────────────┘      │
│                                       │                         │
│                                       v                         │
│                           ┌───────────────────────────┐         │
│                           │      strongSwan           │         │
│                           │   (IKE Daemon - charon)   │         │
│                           └───────────┬───────────────┘         │
│                                       │                         │
│                                       │ IKE Protocol            │
│                                       │ (UDP 500/4500)          │
│                                       v                         │
│                           ┌───────────────────────────┐         │
│                           │   Kernel XFRM/Netkey      │         │
│                           │   (Install SAs & SPs)     │         │
│                           └───────────────────────────┘         │
└─────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────┐
│                          DATA PLANE                             │
├─────────────────────────────────────────────────────────────────┤
│                                                                 │
│  Application Traffic                                            │
│         │                                                       │
│         v                                                       │
│  ┌─────────────┐                                                │
│  │  Routing    │  route lookup: 192.168.10.200/32               │
│  │  Decision   │  -> via 77.77.77.1 dev vti100                  │
│  └──────┬──────┘                                                │
│         │                                                       │
│         v                                                       │
│  ┌─────────────┐                                                │
│  │ VTI Device  │  Virtual Tunnel Interface                      │
│  │  (vti100)   │  - No encryption here!                         │
│  └──────┬──────┘  - Just marks packets with key=100             │
│         │          - Disables policy lookup on interface        │
│         v                                                       │
│  ┌─────────────────────────────────────────────────────┐        │
│  │         Kernel XFRM Policy Database                 │        │
│  │  (Installed by strongSwan based on ipsec.conf)      │        │
│  │                                                     │        │
│  │  Policy: src=0.0.0.0/0 dst=0.0.0.0/0 mark=100       │        │
│  │  Action: encrypt with SA (SPI=0x12345678)           │        │
│  └────────────────────┬────────────────────────────────┘        │
│                       │                                         │
│                       v                                         │
│  ┌─────────────────────────────────────────────────────┐        │
│  │         Kernel XFRM State Database (SAs)            │        │
│  │                                                     │        │
│  │  SA: SPI=0x12345678                                 │        │
│  │      src=7.7.7.1 dst=7.7.7.2                        │        │
│  │      ESP: AES-GCM-128, key=<negotiated>             │        │
│  │      Sequence: 12345                                │        │
│  └────────────────────┬────────────────────────────────┘        │
│                       │                                         │
│                       v                                         │
│  ┌─────────────────────────────────────────────────────┐        │
│  │    ESP Encapsulation (Kernel Crypto)                │        │
│  │  - Add ESP header (SPI, sequence)                   │        │
│  │  - Encrypt payload with AES-GCM                     │        │
│  │  - Add ESP trailer (padding, next header)           │        │
│  │  - Add authentication tag                           │        │
│  └────────────────────┬────────────────────────────────┘        │
│                       │                                         │
│                       v                                         │
│  ┌─────────────────────────────────────────────────────┐        │
│  │        IP Encapsulation                             │        │
│  │  Outer IP: src=7.7.7.1 dst=7.7.7.2 proto=ESP        │        │
│  │  ESP Payload: [encrypted original packet]           │        │
│  └────────────────────┬────────────────────────────────┘        │
│                       │                                         │
│                       v                                         │
│              Send to physical interface                         │
│              (to remote peer 7.7.7.2)                           │
│                                                                 │
└─────────────────────────────────────────────────────────────────┘
```

## Detailed Step-by-Step Flow

### **Phase 1: Control Plane Setup (One-time configuration)**

#### Step 1: REST API Call (User → loxilb)

```bash
curl -X POST http://localhost:11111/netlox/v1/config/ipsec/tunnels \
  -d '{
    "name": "llb1-to-llb2",
    "localIp": "7.7.7.1",
    "remoteIp": "7.7.7.2",
    "authMode": "psk",
    "psk": "loxilb@1234!",
    ...
  }'
```

**What happens:**
- Request hits `api/restapi/handler/ipsec.go::ConfigPostIPsecTunnels()`
- Handler converts API model to `cmn.IPsecTunnelMod`
- Calls `ApiHooks.NetIPsecTunnelAdd(&tunnelMod)`

#### Step 2: loxilb Generates strongSwan Config

**File: `pkg/loxinet/ipsec.go::NetIPsecTunnelAdd()`**

```go
func (h *IPsecH) NetIPsecTunnelAdd(tm *cmn.IPsecTunnelMod) (int, error) {
    // 1. Validate parameters
    h.validateTunnelMod(tm)
    
    // 2. Store in memory
    h.tunnels[tm.Name] = &cmn.IPsecTunnel{...}
    
    // 3. Generate /etc/ipsec.conf
    h.generateStrongSwanConfig()
    
    // 4. Generate /etc/ipsec.secrets (PSK)
    h.generateStrongSwanSecrets(...)
    
    // 5. Reload strongSwan
    h.reloadStrongSwan() // runs: ipsec reload
}
```

**Generated ipsec.conf:**
```conf
conn llb1-to-llb2
    keyexchange=ikev2
    left=7.7.7.1
    right=7.7.7.2
    leftsubnet=0.0.0.0/0
    rightsubnet=0.0.0.0/0
    authby=secret
    ike=aes256-sha256-modp2048!
    esp=aes128-sha256!
    ikelifetime=28800s
    lifetime=3600s
    dpdaction=restart
    dpddelay=10s
    auto=start
    mark=100          # <-- VTI mark matching
```

**Generated ipsec.secrets:**
```
7.7.7.1 7.7.7.2 : PSK "loxilb@1234!"
```

#### Step 3: strongSwan IKE Negotiation

**strongSwan charon daemon:**

1. **Reads config files** (ipsec.conf, ipsec.secrets)
2. **Initiates IKE** (because `auto=start`)
3. **IKE_SA_INIT** (Phase 1):
   - Exchange DH keys
   - Negotiate encryption/auth algorithms
   - Authenticate with PSK
4. **IKE_AUTH** (Phase 2):
   - Create IPsec SA (Security Association)
   - Negotiate ESP parameters
   - Exchange traffic selectors
5. **Install SAs into kernel XFRM** via netlink:

```c
// strongSwan internally calls:
netlink_add_sa(
    spi = 0x12345678,
    src = 7.7.7.1,
    dst = 7.7.7.2,
    proto = ESP,
    mode = TUNNEL,
    encryption = ENCR_AES_GCM_16,
    key = <negotiated_key>,
    mark = 100  // Matches VTI
);

netlink_add_policy(
    src = 0.0.0.0/0,
    dst = 0.0.0.0/0,
    mark = 100,
    action = USE_SA (spi=0x12345678)
);
```

**Kernel XFRM now has:**
- **SA (State)**: Crypto parameters for encryption
- **SP (Policy)**: What traffic to encrypt

---

### **Phase 2: Data Plane - Packet Processing (Every packet)**

#### Scenario: Client `lh1 (192.168.10.175)` → Server `rh1 (192.168.10.10)` via IPsec

**Outbound Flow (Encryption):**

```
┌─────────────────────────────────────────────────────────────────┐
│ Step 1: Application sends packet                                │
├─────────────────────────────────────────────────────────────────┤
│ Source: 192.168.10.175:12345                                    │
│ Dest:   192.168.10.10:8080                                      │
│ Proto:  TCP                                                     │
│ Payload: "GET / HTTP/1.1\r\n..."                                │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 2: Routing Decision (on llb1)                              │
├─────────────────────────────────────────────────────────────────┤
│ # ip route show                                                 │
│ 192.168.10.10/32 via 77.77.77.1 dev vti100                      │
│                                                                 │
│ Kernel: "Destination 192.168.10.10 → send via vti100"           │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 3: VTI Interface Processing                                │
├─────────────────────────────────────────────────────────────────┤
│ VTI device (vti100) receives packet                             │
│                                                                 │
│ What VTI does:                                                  │
│ 1. Mark packet with key=100  (skb->mark = 100)                  │
│ 2. Set tunnel endpoints: src=7.7.7.1, dst=7.7.7.2               │
│ 3. Disable policy checking on interface                         │
│    (net.ipv4.conf.vti100.disable_policy=1)                      │
│                                                                 │
│ VTI does NOT encrypt! It's just a routing interface!            │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 4: XFRM Policy Lookup                                      │
├─────────────────────────────────────────────────────────────────┤
│ Kernel: "Packet has mark=100, check XFRM policies"              │
│                                                                 │
│ Policy match:                                                   │
│   src=0.0.0.0/0 dst=0.0.0.0/0 mark=100                          │
│   action=USE_SA spi=0x12345678                                  │
│                                                                 │
│ Decision: "Encrypt with SA 0x12345678"                          │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 5: XFRM State (SA) Lookup                                  │
├─────────────────────────────────────────────────────────────────┤
│ Find SA with SPI=0x12345678:                                    │
│   src=7.7.7.1 dst=7.7.7.2                                       │
│   proto=ESP                                                     │
│   encryption=AES-GCM-128                                        │
│   key=<32-byte key from IKE>                                    │
│   sequence=12345                                                │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 6: ESP Encapsulation (Kernel Crypto)                       │
├─────────────────────────────────────────────────────────────────┤
│ Original packet:                                                │
│ ┌──────────┬─────────┬──────────────────────┐                   │
│ │ IP Header│TCP Hdr  │   TCP Payload        │                   │
│ │ 20 bytes │ 20 bytes│   1000 bytes         │                   │
│ └──────────┴─────────┴──────────────────────┘                   │
│                                                                 │
│ ESP Encapsulation:                                              │
│ ┌────────────────────────────────────────────────────────┐      │
│ │ Outer IP Header                                        │      │
│ │  src=7.7.7.1 dst=7.7.7.2 proto=ESP(50)                 │      │
│ ├────────────────────────────────────────────────────────┤      │
│ │ ESP Header                                             │      │
│ │  SPI=0x12345678  Sequence=12345                        │      │
│ ├────────────────────────────────────────────────────────┤      │
│ │ IV (Initialization Vector) - 16 bytes                  │      │
│ ├────────────────────────────────────────────────────────┤      │
│ │ Encrypted Payload (AES-GCM)                            │      │
│ │  [Original IP + TCP + Data + ESP Trailer]              │      │
│ │  (encrypted with negotiated key)                       │      │
│ ├────────────────────────────────────────────────────────┤      │
│ │ ICV (Integrity Check Value) - 16 bytes                 │      │
│ │  (Authentication tag from GCM mode)                    │      │
│ └────────────────────────────────────────────────────────┘      │
│                                                                 │
│ Encryption done by kernel crypto API (AES-NI on x86)            │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 7: Send Encrypted Packet                                   │
├─────────────────────────────────────────────────────────────────┤
│ Route lookup for outer IP (7.7.7.2):                            │
│   → via physical interface (e.g., eth0)                         │
│   → forward to 7.7.7.2                                          │
│                                                                 │
│ Packet leaves llb1 on wire                                      │
└─────────────────────────────────────────────────────────────────┘
```

**Inbound Flow (Decryption on llb2):**

```
┌─────────────────────────────────────────────────────────────────┐
│ Step 1: Receive ESP Packet                                      │
├─────────────────────────────────────────────────────────────────┤
│ Physical interface (eth0) receives:                             │
│   Outer IP: src=7.7.7.1 dst=7.7.7.2 proto=ESP                   │
│   ESP: SPI=0xABCDEF12 (different SPI for reverse direction)     │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 2: XFRM Input Processing                                   │
├─────────────────────────────────────────────────────────────────┤
│ Kernel: "ESP packet received, lookup SA by SPI"                 │
│                                                                 │
│ Find SA:                                                        │
│   SPI=0xABCDEF12                                                │
│   src=7.7.7.1 dst=7.7.7.2 (inbound direction)                   │
│   decryption=AES-GCM-128                                        │
│   key=<from IKE negotiation>                                    │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 3: ESP Decapsulation & Decryption                          │
├─────────────────────────────────────────────────────────────────┤
│ 1. Verify ICV (authentication tag) → OK                         │
│ 2. Check anti-replay (sequence number) → OK                     │
│ 3. Decrypt payload with AES-GCM                                 │
│ 4. Extract original packet:                                     │
│    IP: src=192.168.10.175 dst=192.168.10.10                     │
│    TCP: sport=12345 dport=8080                                  │
│    Data: "GET / HTTP/1.1..."                                    │
│ 5. Set mark=100 on decrypted packet                             │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 4: VTI Interface Receipt                                   │
├─────────────────────────────────────────────────────────────────┤
│ Decrypted packet delivered to vti100 (because mark=100)         │
│                                                                 │
│ VTI marks packet as "from tunnel"                               │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 5: Routing Decision                                        │
├─────────────────────────────────────────────────────────────────┤
│ Destination: 192.168.10.10                                      │
│ Route: 192.168.10.10/24 dev ellb2rh1 (direct)                   │
│                                                                 │
│ Forward to rh1 (192.168.10.10)                                  │
└─────────────────────────────────────────────────────────────────┘
         │
         v
┌─────────────────────────────────────────────────────────────────┐
│ Step 6: Deliver to Server                                       │
├─────────────────────────────────────────────────────────────────┤
│ Packet arrives at rh1:8080                                      │
│   Source: 192.168.10.175:12345                                  │
│   Dest: 192.168.10.10:8080                                      │
│   Data: "GET / HTTP/1.1..."                                     │
│                                                                 │
│ Application processes request (never knew about IPsec!)         │
└─────────────────────────────────────────────────────────────────┘
```

---

## Key Roles Explained

### **1. loxilb's Role (Control Plane Only in Phase 1)**

```
┌─────────────────────────────────────────────────────────┐
│ loxilb in Phase 1 = "Configuration Manager"             │
├─────────────────────────────────────────────────────────┤
│ • Provides REST API (user-friendly)                     │
│ • Translates API calls → strongSwan config files        │
│ • Manages tunnel lifecycle (create/delete/update)       │
│ • Monitors tunnel status (query XFRM state)             │
│ • Does NOT touch data plane packets!                    │
└─────────────────────────────────────────────────────────┘
```

### **2. strongSwan's Role (IKE Daemon)**

```
┌─────────────────────────────────────────────────────────┐
│ strongSwan = "Key Manager & Negotiator"                 │
├─────────────────────────────────────────────────────────┤
│ • Performs IKE negotiation (Phase 1 & 2)                │
│ • Authenticates peers (PSK or certificates)             │
│ • Derives encryption keys (DH, PRF)                     │
│ • Installs SAs into kernel XFRM                         │
│ • Monitors SAs (rekey before expiration, DPD)           │
│ • Does NOT process data plane packets!                  │
└─────────────────────────────────────────────────────────┘
```

### **3. Kernel XFRM's Role (Data Plane)**

```
┌─────────────────────────────────────────────────────────┐
│ Kernel XFRM = "Packet Processor & Crypto Engine"        │
├─────────────────────────────────────────────────────────┤
│ • Stores SAs (encryption keys, algorithms)              │
│ • Stores SPs (policies: what to encrypt)                │
│ • Intercepts packets matching policies                  │
│ • Encrypts/decrypts ESP packets                         │
│ • Anti-replay protection                                │
│ • All data plane work happens here!                     │
└─────────────────────────────────────────────────────────┘
```

### **4. VTI's Role (Routing Helper)**

```
┌─────────────────────────────────────────────────────────┐
│ VTI = "Smart Routing Interface"                         │
├─────────────────────────────────────────────────────────┤
│ • Virtual interface (like tun/tap, but for IPsec)       │
│ • Provides clear routing path for encrypted traffic     │
│ • Marks packets for XFRM (mark=100)                     │
│ • Simplifies policy configuration                       │
│ • Makes IPsec tunnels "look like" network interfaces    │
│ • Does NOT encrypt! Just routes + marks                 │
└─────────────────────────────────────────────────────────┘
```

**VTI vs Policy-Based IPsec:**

```
With VTI (Route-Based):
  ip route add 192.168.10.10 via 77.77.77.1 dev vti100
  → Easy! Just routing

Without VTI (Policy-Based):
  Need complex XFRM policies for every subnet combination
  → Hard to manage with many subnets
```

---

## Why This Architecture?

### Separation of Concerns

1. **loxilb** = API & Management (easy to use)
2. **strongSwan** = Cryptographic protocol (battle-tested)
3. **Kernel XFRM** = Fast data plane (hardware accelerated)
4. **VTI** = Clean routing model (admin-friendly)

### Phase 1 Limitations

```
┌─────────────────────────────────────────────────────────┐
│ What Phase 1 Does NOT Do:                               │
├─────────────────────────────────────────────────────────┤
│ ❌ eBPF bypass (all packets go through kernel)          │
│ ❌ User-space crypto (uses kernel crypto only)          │
│ ❌ Hardware offload (no QAT/DPAA2)                      │
│ ❌ Custom crypto plugins                                │
│                                                         │
│ Phase 1 = Pure kernel path (proven, stable, but slower) │
└─────────────────────────────────────────────────────────┘
```

### Phase 2 Will Add

```
┌─────────────────────────────────────────────────────────┐
│ eBPF detects ESP packets → redirect to user-space       │
│ Plugin processes crypto → bypass kernel                 │
│ 2-3x throughput improvement                             │
└─────────────────────────────────────────────────────────┘
```

---

## Summary

**Control Plane:** `User → loxilb API → strongSwan config → IKE negotiation → Kernel XFRM SAs`

**Data Plane:** `App → Routing → VTI (mark) → XFRM Policy → XFRM SA (encrypt) → ESP packet → Wire`

**loxilb's Job:** Make IPsec configuration easy (API instead of manual files)

**VTI's Job:** Make IPsec tunnels routable (like normal network interfaces)

**strongSwan's Job:** Negotiate keys securely (IKE protocol)

**Kernel's Job:** Encrypt/decrypt every packet fast (XFRM + crypto API)
