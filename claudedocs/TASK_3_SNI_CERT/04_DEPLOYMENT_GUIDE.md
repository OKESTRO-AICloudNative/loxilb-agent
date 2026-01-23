# SNI-Based Multi-Certificate Support - Deployment and Operations Guide

**Document Version:** 1.0
**Last Updated:** 2025-11-17
**Target Audience:** DevOps, SRE, Operations Teams
**Component:** loxilb-ebpf

---

## Table of Contents

1. [Deployment Overview](#deployment-overview)
2. [Pre-Deployment Checklist](#pre-deployment-checklist)
3. [Certificate Preparation](#certificate-preparation)
4. [Installation Steps](#installation-steps)
5. [Configuration Management](#configuration-management)
6. [Monitoring and Alerting](#monitoring-and-alerting)
7. [Troubleshooting](#troubleshooting)
8. [Backup and Recovery](#backup-and-recovery)
9. [Security Best Practices](#security-best-practices)
10. [Performance Tuning](#performance-tuning)

---

## Deployment Overview

### Architecture Diagram

```
┌────────────────────────────────────────────────────────────┐
│ Clients (HTTPS)                                            │
│  - Modern browsers                                         │
│  - Mobile apps                                             │
│  - API consumers                                           │
└──────────────────┬─────────────────────────────────────────┘
                   │ TLS ClientHello + SNI Extension
                   ▼
┌────────────────────────────────────────────────────────────┐
│ LoxiLB Load Balancer (192.168.1.100:443)                   │
│  ┌──────────────────────────────────────────────────────┐  │
│  │ SNI Callback                                         │  │
│  │  - Extract hostname from TLS handshake               │  │
│  │  - Lookup certificate in cert_map                    │  │
│  │  - Select appropriate SSL_CTX                        │  │
│  └──────────────────────────────────────────────────────┘  │
│  ┌──────────────────────────────────────────────────────┐  │
│  │ Certificate Map (cert_map)                           │  │
│  │  api.example.com  → SSL_CTX_1                        │  │
│  │  web.example.com  → SSL_CTX_2                        │  │
│  │  app.example.com  → SSL_CTX_3                        │  │
│  │  default          → SSL_CTX_0                        │  │
│  └──────────────────────────────────────────────────────┘  │
└──────────────────┬─────────────────────────────────────────┘
                   │ HTTPS → HTTP (Full Proxy Mode)
                   ▼
┌────────────────────────────────────────────────────────────┐
│ Backend Services                                           │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐      │
│  │ API Servers  │  │ Web Servers  │  │ App Servers  │      │
│  │ 10.0.0.1:8080│  │ 10.0.1.1:9000│  │ 10.0.2.1:8000│      │
│  │ 10.0.0.2:8080│  │ 10.0.1.2:9000│  │ 10.0.2.2:8000│      │
│  └──────────────┘  └──────────────┘  └──────────────┘      │
└────────────────────────────────────────────────────────────┘
```

### Deployment Models

**Model 1: Standalone Deployment**
- Single loxilb instance
- Suitable for: Development, testing, small production
- Pros: Simple setup, low resource usage
- Cons: Single point of failure

**Model 2: High Availability (Active-Passive)**
- Two loxilb instances with failover
- Suitable for: Production with moderate traffic
- Pros: Automatic failover, high availability
- Cons: Resource duplication, requires orchestration

**Model 3: Kubernetes In-Cluster**
- LoxiLB deployed as Kubernetes service
- Suitable for: Cloud-native applications
- Pros: Native Kubernetes integration, auto-scaling
- Cons: Complexity, requires Kubernetes knowledge

**Model 4: Edge Load Balancer**
- LoxiLB at network edge (external to Kubernetes)
- Suitable for: Multi-cluster, hybrid cloud
- Pros: Centralized management, cross-cluster LB
- Cons: Network configuration complexity

---

## Pre-Deployment Checklist

### Infrastructure Requirements

**Hardware:**
- ✅ CPU: 4+ cores (for production workloads)
- ✅ RAM: 8GB+ (16GB recommended)
- ✅ Disk: 50GB+ SSD (for logs and certificates)
- ✅ Network: 10 Gbps+ (for high-throughput scenarios)

**Software:**
- ✅ Linux Kernel: 4.19+ (for eBPF support)
- ✅ OpenSSL: 1.1.1+ (for SNI and TLS 1.2+)
- ✅ Docker: 20.10+ (if using containers)
- ✅ Kubernetes: 1.20+ (if deploying in-cluster)

**Network:**
- ✅ Public IP address or VIP for load balancer
- ✅ DNS configured for all hostnames
- ✅ Firewall rules allowing TCP 443 (HTTPS)
- ✅ Network connectivity to backend services

### Certificate Requirements

**Certificate Files:**
- ✅ PEM-formatted certificates (`.crt` or `.pem`)
- ✅ PEM-formatted private keys (`.key` or `.pem`)
- ✅ Certificate chain (intermediate CAs) if applicable
- ✅ Permissions: `chmod 600` for private keys

**Certificate Validation:**
- ✅ Certificate CN/SAN matches hostname
- ✅ Certificate not expired (check `not_after`)
- ✅ Private key matches certificate
- ✅ Certificate chain complete and valid

**Validation Command:**
```bash
# Verify certificate
openssl x509 -in /opt/loxilb/cert/api.example.com/server.crt -noout -text

# Verify private key matches certificate
openssl x509 -noout -modulus -in server.crt | openssl md5
openssl rsa -noout -modulus -in server.key | openssl md5
# (MD5 hashes should match)

# Check certificate expiry
openssl x509 -in server.crt -noout -dates
```

### DNS Configuration

**Required DNS Records:**
```
api.example.com.  IN  A  192.168.1.100
web.example.com.  IN  A  192.168.1.100
app.example.com.  IN  A  192.168.1.100
```

**Validation:**
```bash
dig api.example.com +short
# Should return: 192.168.1.100

nslookup web.example.com
# Should resolve to correct IP
```

---

## Certificate Preparation

### Directory Structure Setup

```bash
#!/bin/bash
# setup_certificate_directories.sh

CERT_BASE="/opt/loxilb/cert"
HOSTNAMES=("api.example.com" "web.example.com" "app.example.com")

# Create base directory
mkdir -p "$CERT_BASE"
chmod 755 "$CERT_BASE"

# Create directories for each hostname
for hostname in "${HOSTNAMES[@]}"; do
  mkdir -p "$CERT_BASE/$hostname"
  chmod 755 "$CERT_BASE/$hostname"
  echo "Created directory: $CERT_BASE/$hostname"
done

# Create default certificate directory
mkdir -p "$CERT_BASE/default"

echo "Certificate directory structure ready!"
```

**Expected Result:**
```
/opt/loxilb/cert/
├── api.example.com/
├── web.example.com/
├── app.example.com/
└── default/
```

### Certificate Generation (Development)

**Self-Signed Certificates (Testing Only):**

```bash
#!/bin/bash
# generate_self_signed_cert.sh

HOSTNAME=$1
CERT_DIR="/opt/loxilb/cert/$HOSTNAME"

if [ -z "$HOSTNAME" ]; then
  echo "Usage: $0 <hostname>"
  exit 1
fi

mkdir -p "$CERT_DIR"

# Generate private key
openssl genrsa -out "$CERT_DIR/server.key" 2048

# Generate self-signed certificate (valid for 1 year)
openssl req -new -x509 \
  -key "$CERT_DIR/server.key" \
  -out "$CERT_DIR/server.crt" \
  -days 365 \
  -subj "/CN=$HOSTNAME/O=LoxiLB Dev/C=US"

# Set permissions
chmod 600 "$CERT_DIR/server.key"
chmod 644 "$CERT_DIR/server.crt"

echo "Self-signed certificate created for $HOSTNAME"
openssl x509 -in "$CERT_DIR/server.crt" -noout -dates
```

**Usage:**
```bash
./generate_self_signed_cert.sh api.example.com
./generate_self_signed_cert.sh web.example.com
./generate_self_signed_cert.sh app.example.com
```

### Production Certificate Installation

**Let's Encrypt with Certbot:**

```bash
#!/bin/bash
# install_letsencrypt_cert.sh

HOSTNAME=$1
EMAIL="admin@example.com"
CERT_DIR="/opt/loxilb/cert/$HOSTNAME"

# Install certbot if not already installed
apt-get update && apt-get install -y certbot

# Obtain certificate (requires DNS validation or HTTP challenge)
certbot certonly --standalone -d "$HOSTNAME" --email "$EMAIL" --agree-tos -n

# Copy certificates to loxilb directory
mkdir -p "$CERT_DIR"
cp "/etc/letsencrypt/live/$HOSTNAME/fullchain.pem" "$CERT_DIR/server.crt"
cp "/etc/letsencrypt/live/$HOSTNAME/privkey.pem" "$CERT_DIR/server.key"

# Set permissions
chmod 600 "$CERT_DIR/server.key"
chmod 644 "$CERT_DIR/server.crt"

echo "Let's Encrypt certificate installed for $HOSTNAME"
```

**Certificate Renewal (Cron Job):**
```bash
# Add to crontab: Renew certificates daily at 2 AM
0 2 * * * /usr/bin/certbot renew --quiet && /usr/local/bin/reload_loxilb_certificates.sh
```

---

## Installation Steps

### Step 1: Install LoxiLB

**Docker Deployment:**
```bash
# Pull latest loxilb image with SNI support
docker pull ghcr.io/loxilb-io/loxilb:latest

# Run loxilb container
docker run -d \
  --name loxilb \
  --privileged \
  --network host \
  -v /opt/loxilb/cert:/opt/loxilb/cert:ro \
  -v /sys/fs/bpf:/sys/fs/bpf \
  -e LOXILB_API_PORT=8080 \
  ghcr.io/loxilb-io/loxilb:latest
```

**Bare Metal Deployment:**
```bash
# Clone repository
git clone https://github.com/loxilb-io/loxilb-enterprise.git
cd loxilb-enterprise

# Build with SNI support
make build

# Start loxilb
sudo ./loxilb --api-port=8080 --cert-dir=/opt/loxilb/cert
```

**Kubernetes Deployment:**
```yaml
# loxilb-deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: loxilb
  namespace: kube-system
spec:
  replicas: 1
  selector:
    matchLabels:
      app: loxilb
  template:
    metadata:
      labels:
        app: loxilb
    spec:
      containers:
      - name: loxilb
        image: ghcr.io/loxilb-io/loxilb:latest
        imagePullPolicy: Always
        securityContext:
          privileged: true
        ports:
        - containerPort: 8080
          name: api
        - containerPort: 443
          name: https
        volumeMounts:
        - name: certificates
          mountPath: /opt/loxilb/cert
          readOnly: true
        - name: bpf-fs
          mountPath: /sys/fs/bpf
        env:
        - name: LOXILB_API_PORT
          value: "8080"
      volumes:
      - name: certificates
        configMap:
          name: loxilb-certificates
      - name: bpf-fs
        hostPath:
          path: /sys/fs/bpf
          type: DirectoryOrCreate
```

### Step 2: Configure Services (Minimal API Approach)

**3-Step Workflow:**

**Step 2.1: Create Proxy using Existing Loadbalancer API (UNCHANGED)**

```bash
#!/bin/bash
# configure_loadbalancer.sh

API_BASE="http://localhost:8080/api/v1"

# Create proxy entry (NO certificate loading - existing API unchanged)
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

echo "Proxy configured!"
```

**Step 2.2: Deploy Certificates to Filesystem (MANUAL)**

```bash
#!/bin/bash
# deploy_certificates.sh

CERT_DIR="/opt/loxilb/cert"

# Deploy api.example.com certificate
mkdir -p "$CERT_DIR/api.example.com"
cp certificates/api.example.com.crt "$CERT_DIR/api.example.com/server.crt"
cp certificates/api.example.com.key "$CERT_DIR/api.example.com/server.key"
chmod 600 "$CERT_DIR/api.example.com/server.key"

# Deploy web.example.com certificate
mkdir -p "$CERT_DIR/web.example.com"
cp certificates/web.example.com.crt "$CERT_DIR/web.example.com/server.crt"
cp certificates/web.example.com.key "$CERT_DIR/web.example.com/server.key"
chmod 600 "$CERT_DIR/web.example.com/server.key"

# Deploy app.example.com certificate
mkdir -p "$CERT_DIR/app.example.com"
cp certificates/app.example.com.crt "$CERT_DIR/app.example.com/server.crt"
cp certificates/app.example.com.key "$CERT_DIR/app.example.com/server.key"
chmod 600 "$CERT_DIR/app.example.com/server.key"

echo "Certificates deployed!"
```

**Step 2.3: Register SNI Certificates using Minimal API (NEW)**

```bash
#!/bin/bash
# register_sni_certificates.sh

API_BASE="http://localhost:8080/api/v1"

# Register api.example.com certificate
curl -X POST $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "api.example.com"
  }'

# Register web.example.com certificate
curl -X POST $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "web.example.com"
  }'

# Register app.example.com certificate
curl -X POST $API_BASE/sni/certificates \
  -H "Content-Type: application/json" \
  -d '{
    "proxy_ip": "192.168.1.100",
    "proxy_port": 443,
    "hostname": "app.example.com"
  }'

echo "SNI certificates registered!"

# Verify registration
curl "http://localhost:8080/api/v1/sni/certificates?proxy_ip=192.168.1.100&proxy_port=443" | jq
```

**Complete Workflow Script:**

```bash
#!/bin/bash
# complete_deployment.sh

set -e  # Exit on error

echo "Step 1: Creating proxy entry..."
./configure_loadbalancer.sh

echo "Step 2: Deploying certificates..."
./deploy_certificates.sh

echo "Step 3: Registering SNI certificates..."
./register_sni_certificates.sh

echo "✓ Deployment complete!"
```

**Using Kubernetes CRD (if available):**
```yaml
apiVersion: loxilb.io/v1
kind: LoxiLBProxy
metadata:
  name: multi-tenant-https
spec:
  xip: "192.168.1.100"
  xport: 443
  protocol: tcp
  sslEnabled: true
  hosts:
    - hostname: "api.example.com"
      endpoints:
        - ip: "10.0.0.1"
          port: 8080
        - ip: "10.0.0.2"
          port: 8080
    - hostname: "web.example.com"
      endpoints:
        - ip: "10.0.1.1"
          port: 9000
        - ip: "10.0.1.2"
          port: 9000
```

### Step 3: Verify Deployment

**Health Check:**
```bash
# Check loxilb API is running
curl http://localhost:8080/health

# Expected: {"status": "healthy"}
```

**Certificate Validation:**
```bash
# Test each hostname
for hostname in api.example.com web.example.com app.example.com; do
  echo "Testing $hostname..."

  # Extract certificate CN
  CN=$(echo | openssl s_client -connect 192.168.1.100:443 \
    -servername "$hostname" 2>&1 | \
    openssl x509 -noout -subject | \
    grep -oP 'CN\s*=\s*\K[^,]+')

  if [ "$CN" == "$hostname" ]; then
    echo "✓ $hostname: Certificate OK"
  else
    echo "✗ $hostname: Certificate mismatch (got: $CN)"
  fi
done
```

---

## Configuration Management

### Infrastructure as Code (Terraform)

**Example Terraform Configuration:**

```hcl
# loxilb_https_proxy.tf

resource "loxilb_proxy" "api_service" {
  xip         = "192.168.1.100"
  xport       = 443
  protocol    = "tcp"
  host_url    = "api.example.com"
  have_ssl    = true
  proxy_mode  = 1
  select      = 0

  endpoints = [
    {
      xip   = "10.0.0.1"
      xport = 8080
    },
    {
      xip   = "10.0.0.2"
      xport = 8080
    }
  ]
}

resource "loxilb_proxy" "web_service" {
  xip         = "192.168.1.100"
  xport       = 443
  host_url    = "web.example.com"
  have_ssl    = true

  endpoints = [
    {
      xip   = "10.0.1.1"
      xport = 9000
    },
    {
      xip   = "10.0.1.2"
      xport = 9000
    }
  ]
}
```

### Ansible Playbook

**Example Ansible Deployment:**

```yaml
# deploy_loxilb_https.yml
---
- name: Deploy LoxiLB with SNI certificates
  hosts: loadbalancers
  become: yes
  tasks:
    - name: Create certificate directories
      file:
        path: "/opt/loxilb/cert/{{ item }}"
        state: directory
        mode: '0755'
      loop:
        - api.example.com
        - web.example.com
        - app.example.com

    - name: Copy certificates
      copy:
        src: "certificates/{{ item }}/server.crt"
        dest: "/opt/loxilb/cert/{{ item }}/server.crt"
        mode: '0644'
      loop:
        - api.example.com
        - web.example.com
        - app.example.com

    - name: Copy private keys
      copy:
        src: "certificates/{{ item }}/server.key"
        dest: "/opt/loxilb/cert/{{ item }}/server.key"
        mode: '0600'
      loop:
        - api.example.com
        - web.example.com
        - app.example.com

    - name: Deploy loxilb container
      docker_container:
        name: loxilb
        image: ghcr.io/loxilb-io/loxilb:latest
        privileged: yes
        network_mode: host
        volumes:
          - /opt/loxilb/cert:/opt/loxilb/cert:ro
          - /sys/fs/bpf:/sys/fs/bpf
        env:
          LOXILB_API_PORT: "8080"

    - name: Configure proxy services
      uri:
        url: "http://localhost:8080/api/v1/proxy"
        method: POST
        body_format: json
        body:
          xip: "192.168.1.100"
          xport: 443
          host_url: "{{ item.hostname }}"
          have_ssl: true
          n_eps: "{{ item.endpoints | length }}"
          eps: "{{ item.endpoints }}"
      loop:
        - hostname: api.example.com
          endpoints:
            - {xip: "10.0.0.1", xport: 8080}
            - {xip: "10.0.0.2", xport: 8080}
        - hostname: web.example.com
          endpoints:
            - {xip: "10.0.1.1", xport: 9000}
            - {xip: "10.0.1.2", xport: 9000}
```

---

## Monitoring and Alerting

### Metrics to Monitor

**Certificate Metrics:**
- Certificate expiry (days until expiration)
- Certificate load failures
- Certificate refresh operations
- SNI callback invocations

**Performance Metrics:**
- TLS handshake latency
- SNI lookup latency
- Connection success/failure rate
- Active SSL connections per hostname

**Resource Metrics:**
- Memory usage (SSL_CTX overhead)
- CPU usage (crypto operations)
- File descriptor usage

### Prometheus Integration

**Metrics Endpoint:**
```
http://localhost:8080/metrics
```

**Example Prometheus Configuration:**

```yaml
# prometheus.yml
scrape_configs:
  - job_name: 'loxilb'
    static_configs:
      - targets: ['192.168.1.100:8080']
    metrics_path: /metrics
    scrape_interval: 30s
```

**Key Metrics:**
```prometheus
# Certificate expiry (days)
loxilb_certificate_expiry_days{hostname="api.example.com"} 45

# SNI lookups
loxilb_sni_lookups_total{hostname="api.example.com"} 15234

# SNI hits (certificate found)
loxilb_sni_hits_total{hostname="api.example.com"} 15200

# SNI misses (certificate not found, default used)
loxilb_sni_misses_total{hostname="unknown.example.com"} 34

# TLS handshake latency
loxilb_tls_handshake_duration_seconds{hostname="api.example.com",quantile="0.99"} 0.015
```

### Alert Rules

**Prometheus Alert Rules:**

```yaml
# loxilb_alerts.yml
groups:
  - name: loxilb_certificates
    rules:
      # Certificate expiring soon
      - alert: CertificateExpiringSoon
        expr: loxilb_certificate_expiry_days < 30
        for: 1h
        labels:
          severity: warning
        annotations:
          summary: "Certificate expiring soon for {{ $labels.hostname }}"
          description: "Certificate for {{ $labels.hostname }} expires in {{ $value }} days"

      # Certificate expired
      - alert: CertificateExpired
        expr: loxilb_certificate_expiry_days < 0
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "Certificate EXPIRED for {{ $labels.hostname }}"
          description: "Certificate for {{ $labels.hostname }} has expired!"

      # High SNI miss rate
      - alert: HighSNIMissRate
        expr: rate(loxilb_sni_misses_total[5m]) > 10
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "High SNI miss rate detected"
          description: "More than 10 SNI misses per minute, check hostname configuration"

      # TLS handshake latency high
      - alert: TLSHandshakeLatencyHigh
        expr: loxilb_tls_handshake_duration_seconds{quantile="0.99"} > 0.050
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "TLS handshake latency high for {{ $labels.hostname }}"
          description: "P99 TLS handshake latency is {{ $value }}s (threshold: 50ms)"
```

### Grafana Dashboard

**Sample Dashboard JSON:**

```json
{
  "dashboard": {
    "title": "LoxiLB SNI Certificates",
    "panels": [
      {
        "title": "Certificate Expiry",
        "targets": [
          {
            "expr": "loxilb_certificate_expiry_days",
            "legendFormat": "{{hostname}}"
          }
        ],
        "type": "graph"
      },
      {
        "title": "SNI Hit Rate",
        "targets": [
          {
            "expr": "rate(loxilb_sni_hits_total[5m])",
            "legendFormat": "{{hostname}}"
          }
        ],
        "type": "graph"
      },
      {
        "title": "TLS Handshake Latency (P99)",
        "targets": [
          {
            "expr": "loxilb_tls_handshake_duration_seconds{quantile=\"0.99\"}",
            "legendFormat": "{{hostname}}"
          }
        ],
        "type": "graph"
      }
    ]
  }
}
```

---

## Troubleshooting

### Common Issues and Solutions

#### Issue 1: Certificate Not Loading

**Symptoms:**
- Error in logs: "Failed to load certificate for api.example.com"
- Clients receive default certificate instead of hostname-specific

**Diagnosis:**
```bash
# Check certificate files exist
ls -la /opt/loxilb/cert/api.example.com/

# Expected output:
# -rw-r--r-- 1 root root 1234 Nov 17 10:00 server.crt
# -rw------- 1 root root 5678 Nov 17 10:00 server.key

# Verify certificate validity
openssl x509 -in /opt/loxilb/cert/api.example.com/server.crt -noout -text

# Check private key matches
openssl rsa -in /opt/loxilb/cert/api.example.com/server.key -check
```

**Solutions:**
1. **Missing Files:** Copy certificate and key to correct directory
2. **Wrong Permissions:** `chmod 644 server.crt && chmod 600 server.key`
3. **Invalid Format:** Convert certificate to PEM format
4. **Key Mismatch:** Regenerate CSR with correct key

#### Issue 2: Wrong Certificate Returned

**Symptoms:**
- Client connects to api.example.com but receives web.example.com certificate
- TLS verification fails

**Diagnosis:**
```bash
# Test SNI explicitly
echo | openssl s_client -connect 192.168.1.100:443 \
  -servername api.example.com -showcerts 2>&1 | \
  grep "subject="

# Expected: subject=CN=api.example.com
```

**Solutions:**
1. **SNI Not Sent:** Client must send SNI extension (check client configuration)
2. **Hostname Spelling:** Verify exact hostname match (case-sensitive)
3. **Certificate Not in Map:** Check loxilb logs for certificate loading

#### Issue 3: High TLS Handshake Latency

**Symptoms:**
- Slow HTTPS connections
- P99 latency > 50ms

**Diagnosis:**
```bash
# Measure handshake latency
time echo | openssl s_client -connect 192.168.1.100:443 \
  -servername api.example.com

# Check CPU usage
top -p $(pgrep loxilb)

# Check certificate chain length
openssl s_client -connect 192.168.1.100:443 \
  -servername api.example.com -showcerts 2>&1 | \
  grep -c "BEGIN CERTIFICATE"
```

**Solutions:**
1. **Long Certificate Chain:** Use shorter chain (root + intermediate only)
2. **CPU Throttling:** Increase CPU allocation
3. **Disk I/O:** Move certificates to faster storage (SSD)
4. **kTLS Disabled:** Verify kTLS enabled (reduces CPU overhead)

#### Issue 4: Memory Leak

**Symptoms:**
- loxilb memory usage increases over time
- Eventually OOM killed

**Diagnosis:**
```bash
# Monitor memory usage
watch -n 5 'ps aux | grep loxilb'

# Run with valgrind (development only)
valgrind --leak-check=full --log-file=valgrind.log ./loxilb

# Check for unclosed SSL_CTX
lsof -p $(pgrep loxilb) | grep -c SSL
```

**Solutions:**
1. **Missing Cleanup:** Verify `proxy_cleanup_ssl_certs()` called on deletion
2. **Certificate Reload Loop:** Check for repeated add/delete operations
3. **Update Code:** Ensure latest version with memory leak fixes

### Debug Logging

**Enable Debug Logging:**
```bash
# Set log level to debug
export LOXILB_LOG_LEVEL=debug

# Restart loxilb
docker restart loxilb

# Watch logs
docker logs -f loxilb | grep -i "sni\|certificate"
```

**Key Log Messages:**
```
INFO: Loaded SSL certificates for hostname 'api.example.com'
DEBUG: SNI: Selected certificate for hostname 'api.example.com'
DEBUG: SNI: No certificate for hostname 'unknown.example.com', using default
ERROR: Failed to load certificate for hostname 'test.example.com': File not found
```

---

## Backup and Recovery

### Backup Strategy

**What to Backup:**
1. Certificate files (`/opt/loxilb/cert/`)
2. loxilb configuration (API state, database if applicable)
3. Private keys (encrypted backup!)

**Backup Script:**

```bash
#!/bin/bash
# backup_loxilb.sh

BACKUP_DIR="/backup/loxilb"
TIMESTAMP=$(date +%Y%m%d_%H%M%S)
BACKUP_FILE="$BACKUP_DIR/loxilb_backup_$TIMESTAMP.tar.gz.enc"

# Create backup directory
mkdir -p "$BACKUP_DIR"

# Backup certificates and configuration
tar czf - /opt/loxilb/cert /etc/loxilb | \
  openssl enc -aes-256-cbc -salt -pbkdf2 -out "$BACKUP_FILE"

# Set permissions
chmod 600 "$BACKUP_FILE"

echo "Backup created: $BACKUP_FILE"

# Cleanup old backups (keep last 30 days)
find "$BACKUP_DIR" -name "loxilb_backup_*.tar.gz.enc" -mtime +30 -delete
```

**Schedule Backups (Cron):**
```bash
# Daily backup at 3 AM
0 3 * * * /usr/local/bin/backup_loxilb.sh
```

### Recovery Procedure

**Step 1: Restore Certificates**
```bash
# Decrypt and extract backup
openssl enc -aes-256-cbc -d -pbkdf2 -in backup_file.tar.gz.enc | \
  tar xzf - -C /

# Verify restored files
ls -la /opt/loxilb/cert/
```

**Step 2: Restart LoxiLB**
```bash
docker restart loxilb
# or
systemctl restart loxilb
```

**Step 3: Verify Services**
```bash
# Re-apply configuration if needed
./configure_services.sh

# Test each hostname
for hostname in api.example.com web.example.com; do
  curl -k --resolve "$hostname:443:192.168.1.100" https://$hostname/health
done
```

---

## Security Best Practices

### Certificate Security

**1. Private Key Protection:**
```bash
# Correct permissions
chmod 600 /opt/loxilb/cert/*/server.key
chown root:root /opt/loxilb/cert/*/server.key

# Use encrypted keys (requires passphrase)
openssl rsa -aes256 -in server.key -out server.key.enc
```

**2. Certificate Rotation:**
- Rotate certificates every 90 days (Let's Encrypt default)
- Automate rotation with certbot or ACME client
- Test rotation in staging environment first

**3. Strong Ciphers:**
```c
// In proxy_server_ssl_ctx_init()
SSL_CTX_set_cipher_list(ctx,
  "ECDHE-RSA-AES128-GCM-SHA256:"
  "ECDHE-ECDSA-AES128-GCM-SHA256:"
  "ECDHE-RSA-AES256-GCM-SHA384");

// Disable weak protocols
SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
```

**4. OCSP Stapling (Future Enhancement):**
```c
// Enable OCSP stapling for certificate validation
SSL_CTX_set_tlsext_status_type(ctx, TLSEXT_STATUSTYPE_ocsp);
```

### Access Control

**1. API Authentication:**
```bash
# Enable JWT authentication
export LOXILB_API_AUTH=enabled
export LOXILB_JWT_SECRET="your-secret-key"
```

**2. Firewall Rules:**
```bash
# Only allow HTTPS from internet
iptables -A INPUT -p tcp --dport 443 -j ACCEPT

# Only allow API access from management network
iptables -A INPUT -p tcp --dport 8080 -s 10.0.0.0/24 -j ACCEPT
iptables -A INPUT -p tcp --dport 8080 -j DROP
```

**3. Audit Logging:**
```bash
# Enable audit logs
export LOXILB_AUDIT_LOG=enabled
export LOXILB_AUDIT_LOG_PATH=/var/log/loxilb/audit.log

# Log format: timestamp, user, action, resource
# 2025-11-17T10:30:00Z admin ADD_CERTIFICATE api.example.com
```

---

## Performance Tuning

### System Tuning

**1. Kernel Parameters:**
```bash
# /etc/sysctl.conf

# Increase file descriptors
fs.file-max = 100000

# Increase connection backlog
net.core.somaxconn = 4096
net.ipv4.tcp_max_syn_backlog = 8192

# Enable TCP fast open
net.ipv4.tcp_fastopen = 3

# Optimize TCP for low latency
net.ipv4.tcp_low_latency = 1

# Apply changes
sysctl -p
```

**2. File Descriptor Limits:**
```bash
# /etc/security/limits.conf
root soft nofile 100000
root hard nofile 100000
loxilb soft nofile 100000
loxilb hard nofile 100000

# Verify
ulimit -n
```

**3. CPU Affinity:**
```bash
# Pin loxilb to specific CPUs
taskset -c 0-3 ./loxilb

# For Docker
docker run --cpuset-cpus="0-3" loxilb
```

### SSL/TLS Optimization

**1. kTLS Offload (Already Enabled):**
- Offloads crypto operations to kernel
- Reduces CPU usage by 30-50%
- Already configured in `proxy_server_ssl_ctx_init()`

**2. Session Resumption:**
```c
// Enable SSL session caching
SSL_CTX_set_session_cache_mode(ctx, SSL_SESS_CACHE_SERVER);
SSL_CTX_sess_set_cache_size(ctx, 10000);
SSL_CTX_set_timeout(ctx, 300);
```

**3. Certificate Chain Optimization:**
- Use short certificate chains (root + intermediate only)
- Remove unnecessary intermediate certificates
- Use certificate compression (if supported by client)

---

## Summary

This operations guide provides comprehensive deployment and management procedures for SNI-based multi-certificate load balancing:

✅ **Complete deployment checklist** - Infrastructure, certificates, DNS
✅ **Multiple deployment models** - Standalone, HA, Kubernetes, Edge
✅ **Configuration management** - Terraform, Ansible examples
✅ **Monitoring and alerting** - Prometheus metrics, Grafana dashboards
✅ **Troubleshooting guides** - Common issues and solutions
✅ **Security best practices** - Certificate protection, access control
✅ **Performance tuning** - System and SSL/TLS optimization

**Quick Start Checklist:**
- [ ] Install loxilb with SNI support
- [ ] Prepare certificates in `/opt/loxilb/cert/{hostname}/`
- [ ] Configure DNS for all hostnames
- [ ] Add services via REST API
- [ ] Verify certificate selection with `openssl s_client`
- [ ] Set up monitoring (Prometheus + Grafana)
- [ ] Configure backups
- [ ] Test failover scenarios

**Next Steps:**
1. Deploy in staging environment
2. Test all scenarios from test plan
3. Conduct performance benchmarks
4. Set up production monitoring
5. Schedule certificate rotation
6. Document runbooks for on-call team