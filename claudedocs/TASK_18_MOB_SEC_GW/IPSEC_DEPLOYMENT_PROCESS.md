# IPsec Deployment Process: LoxiLB ↔ Client Integration

**Document Version:** 1.0  
**Date:** 2026-01-16  
**Related:** [Testing Phase 1](IPSEC_OFFLOAD_TESTING_PHASE1.md) | [API Spec](IPSEC_OFFLOAD_API.md)

---

## Overview

This document explains the **practical deployment workflow** between loxilb (5G Security Gateway) and clients (gNodeB/RAN equipment) for IPsec tunnel establishment. We cover:

1. **What information needs to be exchanged**
2. **Who configures what (loxilb vs client)**
3. **Deployment scenarios** (manual, semi-automated, fully automated)
4. **Real-world integration patterns**

---

## Deployment Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                     Management Layer                            │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────────────┐  │
│  │ Kubernetes/  │  │  HashiCorp   │  │   Certificate        │  │
│  │  Helm        │  │   Vault      │  │   Authority (CA)     │  │
│  │ (Orchestrat.)│  │ (Secrets)    │  │  (PKI Management)    │  │
│  └──────┬───────┘  └──────┬───────┘  └──────────┬───────────┘  │
│         │                  │                     │              │
│         │ Provision        │ PSK/Certs           │ Issue Certs  │
│         ▼                  ▼                     ▼              │
└─────────┼──────────────────┼─────────────────────┼──────────────┘
          │                  │                     │
    ┌─────┴──────────────────┴─────────────────────┴─────┐
    │              Coordination Options:                   │
    │  A) Manual (Ops team)                                │
    │  B) Semi-automated (Ansible/Terraform)               │
    │  C) Fully automated (K8s Operator)                   │
    └──────────────┬──────────────────────┬────────────────┘
                   │                      │
        ┌──────────▼──────────┐  ┌────────▼───────────┐
        │   LoxiLB Side       │  │   Client Side      │
        │  (5G Sec Gateway)   │  │  (gNodeB/RAN/AMF)  │
        │                     │  │                    │
        │  - REST API         │  │  - strongSwan CLI  │
        │  - strongSwan       │  │  - Proprietary     │
        │  - IKEv2 responder  │  │  - IKEv2 initiator │
        └──────────┬──────────┘  └────────┬───────────┘
                   │                      │
                   │  IKEv2 Negotiation   │
                   │ ◄───────────────────►│
                   │  (over UDP 500/4500) │
                   │                      │
                   │  ESP Data Flow       │
                   │ ◄═══════════════════►│
                   │  (IP protocol 50)    │
                   └──────────────────────┘
```

---

## Deployment Scenarios

### Scenario 1: Manual PSK-Based Deployment (Simplest)

**Use Case:** Lab testing, small deployments (<10 tunnels)

**Information Exchange:**

| Item | Source | Destination | Method |
|------|--------|-------------|--------|
| **Pre-Shared Key (PSK)** | Ops team | Both sides | Secure channel (manual) |
| **IP Addresses** | Network plan | Both sides | Configuration |
| **Tunnel Subnets** | Network plan | Both sides | Configuration |
| **Crypto Algorithms** | Security policy | Both sides | Configuration |

**Step-by-Step Process:**

#### Phase 1: Pre-Coordination (Ops Team)

```bash
# 1. Generate shared PSK
PSK=$(openssl rand -base64 32)
echo "Generated PSK: $PSK"

# 2. Document tunnel parameters
cat > tunnel_plan.txt << EOF
Tunnel Name: n2-gnb001-loxilb
LoxiLB IP: 7.7.7.1
gNodeB IP: 7.7.7.254
LoxiLB Subnet: 10.0.0.0/24 (AMF pool)
gNodeB Subnet: 192.168.10.0/24 (RAN)
Encryption: aes-gcm-256
PSK: $PSK
EOF

# 3. Share this document securely with both teams
```

#### Phase 2: LoxiLB Configuration (Cloud Team)

```bash
# Configure loxilb via REST API
curl -X POST http://7.7.7.1:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -d '{
    "name": "n2-gnb001-loxilb",
    "mode": "ike",
    "ike_version": 2,
    "local_ip": "7.7.7.1",
    "remote_ip": "7.7.7.254",
    "local_subnet": "10.0.0.0/24",
    "remote_subnet": "192.168.10.0/24",
    "auth_method": "psk",
    "psk": "'$PSK'",
    "ike_proposals": ["aes256-sha256-modp2048"],
    "esp_proposals": ["aes256gcm128"],
    "dpd_enabled": true,
    "auto_start": "add",
    "initiator": false
  }'
```

**Generated strongSwan config** (`/etc/ipsec.d/loxilb/n2-gnb001-loxilb.conf`):
```
conn n2-gnb001-loxilb
    left=7.7.7.1
    leftsubnet=10.0.0.0/24
    right=7.7.7.254
    rightsubnet=192.168.10.0/24
    authby=psk
    ike=aes256-sha256-modp2048!
    esp=aes256gcm128!
    keyexchange=ikev2
    auto=add
    dpdaction=restart
    dpddelay=30s
    type=tunnel
```

**Generated secrets** (`/etc/ipsec.secrets`):
```
7.7.7.1 7.7.7.254 : PSK "<decoded_psk>"
```

#### Phase 3: Client Configuration (RAN Team)

**Option A: Client is strongSwan (Linux-based RAN)**

```bash
# On gNodeB (7.7.7.254)
# /etc/ipsec.conf
conn n2-gnb001-loxilb
    left=7.7.7.254
    leftsubnet=192.168.10.0/24
    right=7.7.7.1
    rightsubnet=10.0.0.0/24
    authby=psk
    ike=aes256-sha256-modp2048!
    esp=aes256gcm128!
    keyexchange=ikev2
    auto=start
    dpdaction=restart
    dpddelay=30s
    type=tunnel

# /etc/ipsec.secrets
7.7.7.254 7.7.7.1 : PSK "<same_psk>"

# Start tunnel (client initiates)
sudo ipsec up n2-gnb001-loxilb
```

**Option B: Client is Proprietary RAN (Ericsson/Nokia/Huawei)**

Vendor-specific configuration (example):
```
# Nokia AirScale - IPsec config via CLI
configure
  security ipsec
    policy n2-loxilb
      local-address 7.7.7.254
      remote-address 7.7.7.1
      local-subnet 192.168.10.0/24
      remote-subnet 10.0.0.0/24
      ike-version v2
      auth-method psk
      psk-value "<psk>"
      ike-proposal aes256-sha256-modp2048
      esp-proposal aes256gcm128
    commit
  exit
  
  interface n2
    tunnel ipsec policy n2-loxilb
    commit
  exit
```

#### Phase 4: Tunnel Establishment

1. **Client initiates IKE_SA_INIT** (UDP 500)
   ```
   gNodeB → LoxiLB: IKE_SA_INIT request
   LoxiLB → gNodeB: IKE_SA_INIT response
   ```

2. **IKE_AUTH exchange** (PSK authentication)
   ```
   gNodeB → LoxiLB: IKE_AUTH request + PSK proof
   LoxiLB → gNodeB: IKE_AUTH response + PSK proof
   ```

3. **CHILD_SA established** (ESP SAs created)
   ```
   Inbound SA: SPI assigned by LoxiLB
   Outbound SA: SPI assigned by gNodeB
   Keys derived from IKE key exchange (not manual!)
   ```

4. **Verification on both sides:**
   ```bash
   # LoxiLB
   curl http://7.7.7.1:11111/netlox/v1/config/ipsec/sa/all
   # Shows 2 SAs (in/out) with auto-generated SPIs
   
   # gNodeB (if strongSwan)
   sudo ipsec status
   # Shows ESTABLISHED tunnel
   ```

**Key Point:** With IKEv2, **SPIs and keys are auto-negotiated**, not manually configured! The API example in Test 2.1 (with manual SPIs) is only for XFRM-only mode (no IKE).

---

### Scenario 2: Certificate-Based Deployment (Production-Grade)

**Use Case:** Production 5G networks, large scale (100+ tunnels)

**Why Certificates?**
- No shared secrets to distribute
- Supports mutual authentication
- Scales better (revocation, renewal)
- Industry standard for telco

**Information Exchange:**

| Item | Source | Destination | Method |
|------|--------|-------------|--------|
| **CA Certificate** | PKI team | Both sides | Secure distribution |
| **Device Certificate** | PKI team | Each device | Provisioning |
| **Private Key** | Generated locally | Each device | Never leaves device |
| **CRL/OCSP URL** | PKI team | Both sides | Certificate metadata |

**Step-by-Step Process:**

#### Phase 1: PKI Setup (Security Team)

```bash
# 1. Create CA (one-time setup)
ipsec pki --gen --type rsa --size 4096 --outform pem > caKey.pem
ipsec pki --self --ca --lifetime 3650 --in caKey.pem \
  --dn "C=US, O=Telco Corp, CN=Telco Root CA" \
  --outform pem > caCert.pem

# 2. Generate certificate for loxilb
ipsec pki --gen --type rsa --size 2048 --outform pem > loxilbKey.pem
ipsec pki --req --type priv --in loxilbKey.pem \
  --dn "C=US, O=Telco Corp, CN=loxilb-gw-01" \
  --san 7.7.7.1 --outform pem > loxilbReq.pem
ipsec pki --issue --cacert caCert.pem --cakey caKey.pem \
  --type pkcs10 --in loxilbReq.pem --serial 01 --lifetime 1095 \
  --outform pem > loxilbCert.pem

# 3. Generate certificate for gNodeB
ipsec pki --gen --type rsa --size 2048 --outform pem > gnbKey.pem
ipsec pki --req --type priv --in gnbKey.pem \
  --dn "C=US, O=Telco Corp, CN=gnb-001" \
  --san 7.7.7.254 --outform pem > gnbReq.pem
ipsec pki --issue --cacert caCert.pem --cakey caKey.pem \
  --type pkcs10 --in gnbReq.pem --serial 02 --lifetime 1095 \
  --outform pem > gnbCert.pem

# 4. Distribute certificates
# - caCert.pem → both sides (public)
# - loxilbCert.pem + loxilbKey.pem → loxilb only
# - gnbCert.pem + gnbKey.pem → gNodeB only
```

#### Phase 2: LoxiLB Configuration (Cloud Team)

```bash
# Install certificates on loxilb
sudo mkdir -p /etc/ipsec.d/cacerts /etc/ipsec.d/certs /etc/ipsec.d/private
sudo cp caCert.pem /etc/ipsec.d/cacerts/
sudo cp loxilbCert.pem /etc/ipsec.d/certs/
sudo cp loxilbKey.pem /etc/ipsec.d/private/
sudo chmod 600 /etc/ipsec.d/private/loxilbKey.pem

# Configure tunnel via API (cert-based)
curl -X POST http://7.7.7.1:11111/netlox/v1/config/ipsec/tunnels \
  -H "Content-Type: application/json" \
  -d '{
    "name": "n2-gnb001-cert",
    "mode": "ike",
    "ike_version": 2,
    "local_ip": "7.7.7.1",
    "remote_ip": "7.7.7.254",
    "local_subnet": "10.0.0.0/24",
    "remote_subnet": "192.168.10.0/24",
    "auth_method": "pubkey",
    "local_cert": "/etc/ipsec.d/certs/loxilbCert.pem",
    "local_key": "/etc/ipsec.d/private/loxilbKey.pem",
    "ca_cert": "/etc/ipsec.d/cacerts/caCert.pem",
    "remote_id": "CN=gnb-001",
    "ike_proposals": ["aes256-sha256-modp2048"],
    "esp_proposals": ["aes256gcm128"],
    "auto_start": "add"
  }'
```

**Generated strongSwan config:**
```
conn n2-gnb001-cert
    left=7.7.7.1
    leftsubnet=10.0.0.0/24
    leftcert=loxilbCert.pem
    leftid="CN=loxilb-gw-01"
    right=7.7.7.254
    rightsubnet=192.168.10.0/24
    rightid="CN=gnb-001"
    authby=pubkey
    ike=aes256-sha256-modp2048!
    esp=aes256gcm128!
    keyexchange=ikev2
    auto=add
    type=tunnel
```

#### Phase 3: Client Configuration (RAN Team)

```bash
# Install certificates on gNodeB
sudo cp caCert.pem /etc/ipsec.d/cacerts/
sudo cp gnbCert.pem /etc/ipsec.d/certs/
sudo cp gnbKey.pem /etc/ipsec.d/private/
sudo chmod 600 /etc/ipsec.d/private/gnbKey.pem

# Configure tunnel (strongSwan)
# /etc/ipsec.conf
conn n2-gnb001-cert
    left=7.7.7.254
    leftsubnet=192.168.10.0/24
    leftcert=gnbCert.pem
    leftid="CN=gnb-001"
    right=7.7.7.1
    rightsubnet=10.0.0.0/24
    rightid="CN=loxilb-gw-01"
    authby=pubkey
    ike=aes256-sha256-modp2048!
    esp=aes256gcm128!
    keyexchange=ikev2
    auto=start
    type=tunnel

# No /etc/ipsec.secrets needed for cert-based auth!

# Start tunnel
sudo ipsec up n2-gnb001-cert
```

#### Phase 4: Advantages of Cert-Based

✅ **No shared secrets** - easier to manage at scale  
✅ **Mutual authentication** - both sides verify identity  
✅ **Revocation support** - CRL/OCSP for compromised certs  
✅ **Automated renewal** - certs expire, trigger renewal workflows  
✅ **Audit trail** - certificate issuance logged

---

### Scenario 3: Kubernetes-Automated Deployment (Cloud-Native)

**Use Case:** 5G core in Kubernetes, 100+ gNodeBs, zero-touch provisioning

**Architecture:**

```yaml
┌─────────────────────────────────────────────────────────┐
│                   Kubernetes Cluster                    │
│  ┌──────────────────────────────────────────────────┐   │
│  │  LoxiLB Deployment (DaemonSet/Deployment)        │   │
│  │  - Pod with loxilb + strongSwan                  │   │
│  │  - ConfigMap: IPsec policies                     │   │
│  │  - Secret: PSKs/Certs                            │   │
│  └──────────────────────────────────────────────────┘   │
│                                                          │
│  ┌──────────────────────────────────────────────────┐   │
│  │  IPsec Operator (Custom Controller)              │   │
│  │  - Watches IPsecTunnel CRD                       │   │
│  │  - Calls loxilb REST API                         │   │
│  │  - Syncs with external vault                     │   │
│  └──────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────┘
```

**Step-by-Step Process:**

#### Phase 1: Define IPsecTunnel CRD

```yaml
# ipsec-tunnel-crd.yaml
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: ipsectunnels.loxilb.io
spec:
  group: loxilb.io
  names:
    kind: IPsecTunnel
    plural: ipsectunnels
    singular: ipsectunnel
  scope: Namespaced
  versions:
  - name: v1
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        type: object
        properties:
          spec:
            type: object
            properties:
              name:
                type: string
              localIP:
                type: string
              remoteIP:
                type: string
              localSubnet:
                type: string
              remoteSubnet:
                type: string
              authMethod:
                type: string
                enum: [psk, cert]
              pskSecretRef:
                type: string
              certSecretRef:
                type: string
```

#### Phase 2: Deploy IPsec Operator

```go
// Simplified operator logic
func (r *IPsecTunnelReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
    var tunnel loxilbv1.IPsecTunnel
    if err := r.Get(ctx, req.NamespacedName, &tunnel); err != nil {
        return ctrl.Result{}, client.IgnoreNotFound(err)
    }
    
    // Fetch PSK from Kubernetes Secret
    var secret corev1.Secret
    if err := r.Get(ctx, types.NamespacedName{
        Name: tunnel.Spec.PskSecretRef,
        Namespace: req.Namespace,
    }, &secret); err != nil {
        return ctrl.Result{}, err
    }
    
    psk := string(secret.Data["psk"])
    
    // Call loxilb API
    tunnelReq := &api.IPsecTunnelRequest{
        Name:         tunnel.Spec.Name,
        LocalIP:      tunnel.Spec.LocalIP,
        RemoteIP:     tunnel.Spec.RemoteIP,
        LocalSubnet:  tunnel.Spec.LocalSubnet,
        RemoteSubnet: tunnel.Spec.RemoteSubnet,
        AuthMethod:   tunnel.Spec.AuthMethod,
        PSK:          psk,
    }
    
    if err := r.LoxilbClient.CreateTunnel(ctx, tunnelReq); err != nil {
        return ctrl.Result{}, err
    }
    
    // Update status
    tunnel.Status.State = "Active"
    return ctrl.Result{}, r.Status().Update(ctx, &tunnel)
}
```

#### Phase 3: Provision Tunnel (Declarative)

```bash
# 1. Store PSK in Kubernetes Secret
kubectl create secret generic gnb001-psk \
  --from-literal=psk="$(openssl rand -base64 32)"

# 2. Create IPsecTunnel resource
kubectl apply -f - <<EOF
apiVersion: loxilb.io/v1
kind: IPsecTunnel
metadata:
  name: n2-gnb001
  namespace: mobile-core
spec:
  name: n2-gnb001-k8s
  localIP: 7.7.7.1
  remoteIP: 7.7.7.254
  localSubnet: 10.0.0.0/24
  remoteSubnet: 192.168.10.0/24
  authMethod: psk
  pskSecretRef: gnb001-psk
EOF

# Operator automatically:
# - Fetches PSK from secret
# - Calls loxilb API
# - Configures strongSwan
# - Reports status
```

#### Phase 4: Client Side (gNodeB)

**Option A: Ansible playbook (semi-automated)**

```yaml
# deploy-gnb-ipsec.yml
- hosts: gnodebs
  vars:
    tunnel_name: n2-gnb001-k8s
    loxilb_ip: 7.7.7.1
    gnb_ip: 7.7.7.254
    psk: "{{ lookup('community.general.hashi_vault', 'secret=mobile/gnb001:psk') }}"
  tasks:
  - name: Configure IPsec tunnel
    template:
      src: ipsec-tunnel.conf.j2
      dest: /etc/ipsec.d/{{ tunnel_name }}.conf
  
  - name: Add PSK to secrets
    lineinfile:
      path: /etc/ipsec.secrets
      line: "{{ gnb_ip }} {{ loxilb_ip }} : PSK \"{{ psk }}\""
      state: present
  
  - name: Reload strongSwan
    command: ipsec reload
  
  - name: Start tunnel
    command: ipsec up {{ tunnel_name }}
```

**Option B: Zero-touch provisioning (TR-069/NETCONF)**

```xml
<!-- NETCONF config push to gNodeB -->
<rpc message-id="1" xmlns="urn:ietf:params:xml:ns:netconf:base:1.0">
  <edit-config>
    <target><running/></target>
    <config>
      <ipsec xmlns="urn:vendor:gnb:ipsec:1.0">
        <tunnel>
          <name>n2-gnb001-k8s</name>
          <local-address>7.7.7.254</local-address>
          <remote-address>7.7.7.1</remote-address>
          <local-subnet>192.168.10.0/24</local-subnet>
          <remote-subnet>10.0.0.0/24</remote-subnet>
          <auth-method>psk</auth-method>
          <psk><!-- Fetched from vault --></psk>
        </tunnel>
      </ipsec>
    </config>
  </edit-config>
</rpc>
```

---

## Configuration Checklist

### LoxiLB Side (What You Configure)

| Parameter | Required | Source | Example |
|-----------|----------|--------|---------|
| **Tunnel Name** | ✅ | Your choice | `n2-gnb001` |
| **Local IP** | ✅ | LoxiLB interface IP | `7.7.7.1` |
| **Remote IP** | ✅ | Client IP | `7.7.7.254` |
| **Local Subnet** | ✅ | Protected network (AMF pool) | `10.0.0.0/24` |
| **Remote Subnet** | ✅ | Client network | `192.168.10.0/24` |
| **Auth Method** | ✅ | PSK or cert | `psk` |
| **PSK** | If PSK | Generated/shared | `base64-string` |
| **Certificates** | If cert | PKI team | Paths to cert files |
| **IKE Proposals** | ✅ | Security policy | `aes256-sha256-modp2048` |
| **ESP Proposals** | ✅ | Security policy | `aes256gcm128` |
| **DPD Enabled** | Optional | Best practice | `true` |
| **Auto Start** | Optional | Who initiates | `add` (responder) |

### Client Side (What Client Configures)

| Parameter | Required | Source | Example |
|-----------|----------|--------|---------|
| **Local IP** | ✅ | Client interface IP | `7.7.7.254` |
| **Remote IP** | ✅ | LoxiLB IP | `7.7.7.1` |
| **Local Subnet** | ✅ | Client network | `192.168.10.0/24` |
| **Remote Subnet** | ✅ | Protected network | `10.0.0.0/24` |
| **Auth Method** | ✅ | Must match loxilb | `psk` |
| **PSK** | If PSK | Same as loxilb | Same `base64-string` |
| **Certificates** | If cert | PKI team | Client cert + key |
| **IKE Proposals** | ✅ | Must match loxilb | `aes256-sha256-modp2048` |
| **ESP Proposals** | ✅ | Must match loxilb | `aes256gcm128` |
| **Auto Start** | Optional | Who initiates | `start` (initiator) |

---

## Information Exchange Requirements

### Mandatory Exchange (Must Match on Both Sides)

1. **IP Addresses**
   - LoxiLB knows: Client IP (`remote_ip`)
   - Client knows: LoxiLB IP (`right`)
   - Source: Network planning documents

2. **Tunnel Subnets**
   - LoxiLB knows: Which traffic to protect (`local_subnet`, `remote_subnet`)
   - Client knows: Same subnets (reversed perspective)
   - Source: Network architecture

3. **Crypto Parameters**
   - IKE proposals (key exchange algorithms)
   - ESP proposals (encryption/auth algorithms)
   - Source: Security policy documents
   - **Must be identical or overlap**

4. **Authentication Material**
   - **PSK Mode:** Same PSK on both sides
   - **Cert Mode:** Mutual trust (CA cert + device certs)
   - Source: PKI team or secure generation
   - **Distribution:** Vault, K8s secrets, manual (secure channel)

### Optional Exchange

5. **Identities** (cert mode)
   - LoxiLB: `leftid` (CN from cert)
   - Client: `rightid` (CN to expect)
   - Used for cert validation

6. **DPD Settings**
   - Dead Peer Detection interval
   - Not critical if defaults match

---

## Common Pitfalls and Solutions

### Pitfall 1: Mismatched Crypto Proposals

**Symptom:** IKE negotiation fails with "NO_PROPOSAL_CHOSEN"

**Cause:**
```
LoxiLB: ike=aes256-sha256-modp2048
Client: ike=aes128-sha1-modp1024
```

**Solution:** Ensure crypto proposals **overlap**. Either:
- Use identical proposals on both sides
- Use multiple proposals: `ike=aes256-sha256-modp2048,aes128-sha256-modp2048`

### Pitfall 2: PSK Mismatch

**Symptom:** IKE_AUTH fails with "AUTHENTICATION_FAILED"

**Cause:** PSK is different on both sides (encoding issue, typo)

**Solution:**
```bash
# Verify PSK is identical (base64 decode and compare)
echo "$PSK" | base64 -d | xxd
```

### Pitfall 3: Subnet Mismatch

**Symptom:** Tunnel establishes but traffic doesn't flow

**Cause:**
```
LoxiLB: leftsubnet=10.0.0.0/24, rightsubnet=192.168.10.0/24
Client: leftsubnet=192.168.11.0/24, rightsubnet=10.0.0.0/24  # Wrong!
```

**Solution:** Double-check subnet definitions match the actual traffic flow

### Pitfall 4: Firewall Blocking

**Symptom:** IKE packets don't reach peer

**Cause:** Firewall drops UDP 500/4500 or ESP (IP protocol 50)

**Solution:**
```bash
# Allow IKE and ESP
sudo iptables -I INPUT -p udp --dport 500 -j ACCEPT
sudo iptables -I INPUT -p udp --dport 4500 -j ACCEPT
sudo iptables -I INPUT -p esp -j ACCEPT
```

---

## Deployment Workflow Summary

### Manual PSK Deployment (Small Scale)

```
1. Ops team generates PSK
2. Ops team configures loxilb via API (with PSK)
3. Ops team shares PSK with RAN team (secure channel)
4. RAN team configures client (with same PSK)
5. Client initiates tunnel
6. IKEv2 negotiates keys (PSK authenticates)
7. Tunnel active
```

**Time:** ~30 minutes per tunnel  
**Scales to:** ~10 tunnels

### Certificate Deployment (Medium Scale)

```
1. PKI team sets up CA (one-time)
2. PKI team issues certs for loxilb + clients
3. Ops team installs certs on loxilb, configures via API
4. RAN team installs certs on clients, configures
5. Client initiates tunnel
6. IKEv2 negotiates keys (certs authenticate)
7. Tunnel active
```

**Time:** ~1 hour setup + 10 minutes per tunnel  
**Scales to:** 100+ tunnels

### Kubernetes Automated (Large Scale)

```
1. DevOps deploys IPsec operator (one-time)
2. Security team provisions secrets in vault
3. NetOps creates IPsecTunnel CRD (declarative)
4. Operator fetches secrets, calls loxilb API
5. Ansible/NETCONF configures client
6. Client initiates tunnel
7. Operator monitors status
```

**Time:** ~1 day setup + 1 minute per tunnel (automated)  
**Scales to:** 1000+ tunnels

---

## Testing the Deployment

After configuring both sides, verify:

```bash
# 1. Check IKE SA established (both sides)
# LoxiLB
curl http://7.7.7.1:11111/netlox/v1/config/ipsec/sa/all | jq '.sas[] | select(.state=="active")'

# Client (if strongSwan)
sudo ipsec status

# 2. Check CHILD SA (ESP) established
# LoxiLB
sudo ip xfrm state
# Should show 2 SAs (inbound/outbound)

# 3. Test traffic flow
# From client
ping 10.0.0.1  # Should work over tunnel

# 4. Verify ESP packets on wire
sudo tcpdump -i eth0 -n esp and host 7.7.7.1
# Should see encrypted ESP packets
```

---

## Conclusion

**Key Takeaways:**

1. **IKEv2 auto-negotiates most parameters** - you don't manually set SPIs/keys
2. **Both sides must agree on:** IPs, subnets, crypto algorithms, authentication
3. **Authentication material is the only secret:** PSK or certificates
4. **Deployment scales from manual (10 tunnels) to automated (1000+ tunnels)**
5. **Client configuration complexity depends on vendor** (open-source vs proprietary)

**For loxilb:**
- REST API simplifies configuration (vs 50-line strongSwan config)
- strongSwan handles IKE negotiation (battle-tested)
- Both PSK and certificate modes supported
- Ready for Kubernetes/cloud-native workflows

---

**Related Documents:**
- [Testing Phase 1](IPSEC_OFFLOAD_TESTING_PHASE1.md) - Detailed test cases
- [API Specification](IPSEC_OFFLOAD_API.md) - REST API details
- [Implementation Plan](IPSEC_OFFLOAD_IMPLEMENTATION_PLAN.md) - Development roadmap
