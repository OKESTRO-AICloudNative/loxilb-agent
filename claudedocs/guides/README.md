# LoxiLB CICD Scenario User Guides

Professional Cisco-style configuration guides for LoxiLB deployment scenarios.

## Documentation Index

### High Availability & Clustering Scenarios

| Scenario | Guide | Complexity | Topics Covered | Est. Deployment Time |
|----------|-------|------------|----------------|---------------------|
| **ha1** | [HA1 Configuration Guide](ha1_guide.md) | Medium | VRRP, Keepalived, Active-Passive HA, TCP LB | 10-15 min |
| **cluster-intKA** | Refer to [cluster-intKA.md](../../cicd/cluster-intKA/cluster-intKA.md) | Medium-High | Internal Keepalived, BGP, Clustering, goBGP | 15-20 min |
| **cluster-intKA-vip** | Refer to [cluster-intKA-vip.md](../../cicd/cluster-intKA-vip/cluster-intKA-vip.md) | High | VIP Management, BGP + VRRP, Dual-router topology | 20-25 min |

### Protocol Translation Scenarios

| Scenario | Guide | Complexity | Topics Covered | Est. Deployment Time |
|----------|-------|------------|----------------|---------------------|
| **nat64tcp** | Refer to [nat64tcp.md](../../cicd/nat64tcp/nat64tcp.md) | Medium | IPv6→IPv4 translation, NAT64, TCP protocol | 10-15 min |
| **nat66tcp** | Refer to [nat66tcp.md](../../cicd/nat66tcp/nat66tcp.md) | Medium | IPv6→IPv6 translation, NAT66, Address-only NAT | 10-15 min |
| **nat66udp** | Refer to [nat66udp.md](../../cicd/nat66udp/nat66udp.md) | Medium | NAT66 with UDP, Stateless LB, socat testing | 10-15 min |
| **k8s-nat64** | Refer to [k8s-nat64.md](../../cicd/k8s-nat64/k8s-nat64.md) | High | Kubernetes NAT64, kube-loxilb, Calico CNI, BGP | 30-45 min |

### Kubernetes Integration Scenarios

| Scenario | Guide | Complexity | Topics Covered | Est. Deployment Time |
|----------|-------|------------|----------------|---------------------|
| **k3s-calico-incluster** | Refer to [k3s-calico-incluster.md](../../cicd/k3s-calico-incluster/k3s-calico-incluster.md) | High | K3s, Calico CNI, In-cluster LB, DaemonSet | 25-35 min |
| **k3s-flannel-incluster** | Planned | Medium-High | K3s, Flannel CNI, In-cluster deployment | 25-30 min |
| **k8s-calico-incluster** | Refer to [k8s-calico-incluster.md](../../cicd/k8s-calico-incluster/k8s-calico-incluster.md) | High | Full K8s, Calico, BGP mesh | 30-40 min |

## Documentation Standards

All guides follow Cisco-style documentation standards:

### ✅ Required Sections
1. **Overview** - Use case, key features, prerequisites
2. **Network Topology** - Diagrams, IP allocation, node functions
3. **Configuration Procedures** - Step-by-step with verification commands
4. **Verification Steps** - Testing procedures with expected outputs
5. **Troubleshooting** - Common issues with diagnosis and resolution
6. **Advanced Configuration** - Customization and optimization
7. **Appendix** - Configuration files, command reference, tools

### ✅ Quality Standards
- **Completeness**: All IPs documented, all services explained
- **Verification**: Expected output for every command
- **Troubleshooting**: Minimum 3 common issues with solutions
- **Examples**: Real commands with actual values (no placeholders)

## Using This Documentation

### For Operators
1. **Start with Overview** - Understand use case and complexity
2. **Check Prerequisites** - Ensure system requirements are met
3. **Follow Procedures Sequentially** - Each step builds on previous
4. **Verify After Each Step** - Use provided verification commands
5. **Refer to Troubleshooting** - If issues occur

### For Documentation Contributors
1. **Read LoxiLB_Knowledge_Agent_Design.md** - Understand extraction patterns
2. **Follow Templates** - Use Cisco-style 8-section structure
3. **Validate Accuracy** - All IPs, ports, commands must match CICD scenarios
4. **Include Verification** - Every command needs expected output
5. **Test Procedures** - Validate steps work as documented

## Quick Reference

### Common Tools Used
- **Docker** - Container runtime for all scenarios
- **LoxiLB** - Load balancer and NAT engine
- **Keepalived** - VRRP for high availability
- **goBGP** - BGP routing daemon
- **BIRD** - Internet routing daemon
- **Kubernetes** - Container orchestration (K3s/K8s)
- **Calico/Flannel** - CNI plugins
- **socat** - Network testing utility

### Verification Commands
```bash
# Check container status
docker ps | grep -E "llb|ep|host"

# Check LB rules
docker exec llb1 loxicmd get lb

# Check HA state
docker exec llb1 curl -s http://0.0.0.0:11111/netlox/v1/config/cistate/all

# Test connectivity
docker exec user ping -c 3 <target_ip>
docker exec user curl -s <service_vip>:<port>

# Check BGP status (if applicable)
docker exec llb1 gobgp neigh
```

## Documentation Status

| Category | Scenarios | Documented | In Progress | Planned |
|----------|-----------|------------|-------------|---------|
| **HA/Clustering** | 3 | 3 | 0 | 0 |
| **Protocol Translation** | 4 | 4 | 0 | 0 |
| **Kubernetes Integration** | 10+ | 3 | 0 | 7+ |
| **Advanced LB** | 7 | 7 | 0 | 0 |
| **Total** | 24+ | 17 | 0 | 7+ |

**Last Updated**: 2025-12-30
**Documentation Version**: 1.0
**Framework**: LoxiLB Knowledge Agent

---

For questions or contributions, refer to:
- **LoxiLB Documentation**: https://loxilb-io.github.io/loxilbdocs/
- **GitHub Repository**: https://github.com/loxilb-io/loxilb
- **Knowledge Agent Design**: ../LoxiLB_Knowledge_Agent_Design.md
