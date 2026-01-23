# LoxiLB Knowledge Agent - Usage Guide

**Version**: 1.0
**Last Updated**: 2025-12-28
**Status**: Production Ready

---

## Overview

The LoxiLB Knowledge Agent (`/loxilb:knowledge`) transforms CICD test scenarios into professional Cisco-style user documentation. It automates the extraction of network topology, configuration procedures, and testing steps from automation scripts, generating comprehensive guides accessible to operators and developers.

### Key Capabilities

✅ **Automatic Topology Extraction**: Generates network diagrams from Vagrantfile and Docker configurations
✅ **Configuration Transformation**: Converts shell automation into step-by-step user procedures
✅ **3rd Party Tool Integration**: Documents goBGP, BIRD, keepalived, IPSec, K3s, K8s, CNI tools
✅ **Professional Quality**: Cisco-style 8-section documentation structure
✅ **Troubleshooting Generation**: Creates common issues with diagnosis and solutions
✅ **Batch Processing**: Generate documentation for multiple scenarios

---

## Quick Start

### Basic Usage

Generate documentation for a single CICD scenario:

```bash
# Navigate to loxilb-enterprise directory
cd /Users/gongseoghwan/go/src/loxilb-enterprise

# Generate documentation for simple TCP load balancing scenario
/loxilb:knowledge tcplb

# Expected output:
# - Analyzes cicd/tcplb/config.sh, validation.sh
# - Generates claudedocs/guides/tcplb_guide.md (30-40KB)
# - Includes topology, procedures, verification, troubleshooting
```

### Validation

The pilot validation has already generated example documentation:

```bash
# View generated example
cat claudedocs/pilot_docs/tcplb_guide.md

# Validation summary available
cat claudedocs/Documentation_Generation_Validation_Summary.md
```

---

## Command Reference

### Syntax

```bash
/loxilb:knowledge <scenario-name> [options]
```

### Parameters

| Parameter | Type | Description | Example |
|-----------|------|-------------|---------|
| `<scenario-name>` | Required | CICD scenario directory name | `tcplb`, `k3s-flannel-incluster` |
| `--format` | Optional | Output format type | `cisco`, `quick-start`, `troubleshooting` |
| `--output` | Optional | Custom output path | `claudedocs/guides/custom/` |
| `--batch` | Optional | Batch process scenarios | `simple`, `medium`, `complex`, `all` |

### Examples

#### Single Scenario Documentation

```bash
# Simple scenario (Docker-based)
/loxilb:knowledge tcplb

# Medium scenario (K3s with BGP)
/loxilb:knowledge k3s-flannel-incluster

# Complex scenario (K8s with IPSec HA)
/loxilb:knowledge k8s-calico-ipsec-ha
```

#### Format Variations

```bash
# Full Cisco-style guide (default)
/loxilb:knowledge tcplb --format cisco

# Quick-start guide only
/loxilb:knowledge tcplb --format quick-start

# Troubleshooting guide only
/loxilb:knowledge tcplb --format troubleshooting
```

#### Batch Processing

```bash
# Generate docs for all simple scenarios
/loxilb:knowledge --batch simple

# Generate docs for all medium scenarios
/loxilb:knowledge --batch medium

# Generate docs for all complex scenarios
/loxilb:knowledge --batch complex

# Generate docs for ALL scenarios (140+)
/loxilb:knowledge --batch all
```

#### Custom Output Location

```bash
# Output to specific directory
/loxilb:knowledge tcplb --output /path/to/output/

# Output to pilot_docs
/loxilb:knowledge udplb --output claudedocs/pilot_docs/
```

---

## Documentation Structure

All generated documentation follows the Cisco-style 8-section template:

### Section 1: Overview
- Scenario purpose and use case
- Complexity classification (Simple/Medium/Complex)
- Prerequisites summary
- Key features demonstrated

### Section 2: Network Topology
- ASCII or PNG diagram
- Node function table with roles and IPs
- IP address allocation tables
- Service configuration summary

### Section 3: Prerequisites
- Hardware/system requirements
- Software installation procedures
- Version specifications
- Network requirements

### Section 4: Configuration Procedures
- Step-by-step deployment instructions
- Detailed explanations of automation
- Verification commands per step
- Expected outputs

### Section 5: Verification Steps
- Automated testing procedures (from validation.sh)
- Manual testing procedures
- Multiple test scenarios
- Result interpretation

### Section 6: Troubleshooting
- Common issues with symptom-diagnosis-solution format
- Debug command reference
- Log locations
- Recovery procedures

### Section 7: Advanced Configuration
- Customization examples
- Performance tuning options
- Production optimizations
- Extension points

### Section 8: Appendix
- Configuration file reference
- Command reference (loxicmd, kubectl, etc.)
- Helper function documentation
- Additional resources

---

## Workflow Examples

### Workflow 1: Document Existing Scenario

**Scenario**: You want user documentation for the `tcplb` test scenario.

```bash
# Step 1: Generate documentation
/loxilb:knowledge tcplb

# Agent performs:
# 1. Reads cicd/tcplb/config.sh (infrastructure automation)
# 2. Reads cicd/tcplb/validation.sh (test procedures)
# 3. Extracts topology: 1 LB, 1 client, 3 backends
# 4. Extracts 4 VIP configurations
# 5. Generates 8-section Cisco-style guide
# 6. Outputs to claudedocs/guides/tcplb_guide.md

# Step 2: Review generated documentation
cat claudedocs/guides/tcplb_guide.md

# Step 3: Verify quality
# - Check topology diagram completeness
# - Verify all IPs documented
# - Confirm troubleshooting section present
# - Validate verification steps included
```

### Workflow 2: Document New Feature

**Scenario**: New QUIC load balancing feature added with test scenario `cicd/udplb-quic-new/`.

```bash
# After feature implementation:

# Step 1: Ensure CICD scenario exists
ls cicd/udplb-quic-new/
# Expected: config.sh, validation.sh

# Step 2: Generate documentation
/loxilb:knowledge udplb-quic-new

# Step 3: Review and publish
cat claudedocs/guides/udplb-quic-new_guide.md

# Step 4: (Optional) Generate quick-start separately
/loxilb:knowledge udplb-quic-new --format quick-start

# Result:
# - claudedocs/guides/udplb-quic-new_guide.md (full guide)
# - claudedocs/guides/udplb-quic-new_quick_start.md (condensed)
```

### Workflow 3: Batch Documentation Generation

**Scenario**: Generate documentation for all simple scenarios (20+ scenarios).

```bash
# Step 1: List simple scenarios
ls -d cicd/tcp* cicd/udp* cicd/sctp* | head -20

# Step 2: Batch generate
/loxilb:knowledge --batch simple

# Agent performs:
# 1. Scans cicd/ directory
# 2. Classifies scenarios by complexity
# 3. Filters for "simple" complexity
# 4. Generates documentation for each
# 5. Reports progress and results

# Step 3: Review batch results
ls -lh claudedocs/guides/

# Expected output:
# tcplb_guide.md
# udplb_guide.md
# sctplb_guide.md
# ... (20+ guides)

# Step 4: Verify quality metrics
cat claudedocs/guides/batch_summary.md
# - Total scenarios processed: 20
# - Average doc size: 35KB
# - Average examples per doc: 25
# - Success rate: 100%
```

### Workflow 4: Update Existing Documentation

**Scenario**: CICD scenario `k3s-flannel-incluster` was updated with new features.

```bash
# Step 1: Check existing documentation
ls -lh cicd/k3s-flannel-incluster/k3s-flannel-incluster.md
# - 42KB existing documentation

# Step 2: Regenerate documentation
/loxilb:knowledge k3s-flannel-incluster

# Step 3: Compare changes
diff cicd/k3s-flannel-incluster/k3s-flannel-incluster.md \
     claudedocs/guides/k3s-flannel-incluster_guide.md

# Step 4: Review and replace
mv claudedocs/guides/k3s-flannel-incluster_guide.md \
   cicd/k3s-flannel-incluster/k3s-flannel-incluster.md
```

---

## Integration with WeKnora

The Knowledge Agent generates documentation optimized for WeKnora RAG integration:

### Knowledge Base Mapping

```yaml
Simple_Scenarios:
  knowledge_base: "User/Operator KB (FAQ + Document)"
  conversation_strategy: "Quick response"
  retrieval_threshold: 0.7
  examples:
    - tcplb
    - udplb
    - sctplb

Medium_Scenarios:
  knowledge_base: "User/Operator KB (Document)"
  conversation_strategy: "Standard response with examples"
  retrieval_threshold: 0.6
  examples:
    - k3s-flannel-incluster
    - k3s-calico

Complex_Scenarios:
  knowledge_base: "Enterprise Features KB (Document)"
  conversation_strategy: "Rich response with context"
  retrieval_threshold: 0.5
  examples:
    - k8s-calico-ipsec-ha
    - cluster-intKA
```

### Metadata Generation

Each generated document includes metadata for WeKnora:

```yaml
---
scenario: "tcplb"
complexity: "simple"
protocols: ["TCP"]
tools: ["Docker", "LoxiLB"]
deployment_time: "5-10 minutes"
kb_type: "User/Operator"
conversation_strategy: "Quick response"
validated_on: "Ubuntu 22.04"
version: "1.0"
---
```

---

## Quality Assurance

### Automated Quality Checks

The Knowledge Agent performs automatic quality validation:

```yaml
Completeness_Checks:
  - 8/8 sections present
  - Topology diagram included
  - All IPs documented
  - All services documented
  - Verification steps present
  - Troubleshooting scenarios present

Accuracy_Checks:
  - IPs match config.sh exactly
  - VIPs match create_lb_rule() calls
  - Tool configs from actual files
  - No generic placeholders

Professional_Quality:
  - Consistent formatting
  - Code blocks properly formatted
  - Tables aligned
  - No TODO or placeholder text
```

### Quality Metrics Target

```yaml
documentation_size:
  simple: ">30KB"
  medium: ">40KB"
  complex: ">60KB"

code_examples:
  simple: ">20 examples"
  medium: ">30 examples"
  complex: ">50 examples"

troubleshooting:
  min_scenarios: 3
  format: "symptom → diagnosis → solution"

verification_steps:
  min_count: 5
  format: "command + expected output"
```

### Manual Review Checklist

After generation, review documentation for:

- [ ] Network topology is accurate and complete
- [ ] All IP addresses match source files
- [ ] All configuration steps are clear and verified
- [ ] Troubleshooting covers common real issues
- [ ] 3rd party tools properly explained
- [ ] Code examples have expected outputs
- [ ] Professional tone and formatting
- [ ] No broken links or references

---

## Troubleshooting

### Issue 1: Scenario Not Found

**Symptoms**:
```
Error: Scenario 'xyz' not found in cicd/ directory
```

**Solution**:
```bash
# List available scenarios
ls -d cicd/*/

# Verify scenario name
ls cicd/tcplb/
# Expected: config.sh, validation.sh

# Use correct scenario name
/loxilb:knowledge tcplb
```

### Issue 2: Incomplete Documentation Generated

**Symptoms**:
```
Generated documentation missing sections
Size smaller than expected
```

**Diagnosis**:
```bash
# Check scenario has required files
ls cicd/tcplb/
# Required: config.sh, validation.sh

# Check files are not empty
wc -l cicd/tcplb/config.sh
wc -l cicd/tcplb/validation.sh
```

**Solution**:
```bash
# If scenario is incomplete, escalate to CI/CD-Agent
/loxilb:cicd "review tcplb scenario completeness"

# If scenario is complete, regenerate with verbose mode
/loxilb:knowledge tcplb --verbose
```

### Issue 3: Tool Documentation Missing

**Symptoms**:
```
3rd party tool (goBGP, IPSec, etc.) not documented
Generic placeholder instead of actual config
```

**Diagnosis**:
```bash
# Check if tool config files exist in scenario
ls cicd/k3s-flannel-incluster/
# Look for: bird.conf, ipsec.conf, gobgp.yaml, etc.

# Check tool reference exists
grep -i "gobgp" claudedocs/LoxiLB_3rdParty_Tools_Reference.md
```

**Solution**:
```bash
# If tool config missing in scenario, escalate to CI/CD-Agent
# If tool reference missing, update LoxiLB_3rdParty_Tools_Reference.md

# Regenerate documentation after fixes
/loxilb:knowledge k3s-flannel-incluster
```

---

## Best Practices

### 1. Pre-Generation Validation

Before generating documentation:

```bash
# Verify scenario structure
ls cicd/tcplb/
# Required: config.sh, validation.sh
# Optional: Vagrantfile, *.yaml, *.conf

# Verify scenario can run
cd cicd/tcplb
./config.sh
./validation.sh
./rmconfig.sh
cd ../..
```

### 2. Post-Generation Review

After generating documentation:

```bash
# Check documentation size (quality indicator)
ls -lh claudedocs/guides/tcplb_guide.md
# Simple: ~30-40KB
# Medium: ~40-60KB
# Complex: ~60-100KB

# Verify section completeness
grep "^##" claudedocs/guides/tcplb_guide.md
# Expected: 8 main sections

# Check for placeholders or TODOs
grep -i "TODO\|placeholder\|XXX" claudedocs/guides/tcplb_guide.md
# Expected: No matches
```

### 3. Batch Processing Strategy

For large-scale documentation generation:

```bash
# Phase 1: Simple scenarios (quick validation)
/loxilb:knowledge --batch simple
# Review results before proceeding

# Phase 2: Medium scenarios (thorough review)
/loxilb:knowledge --batch medium
# Spot-check 3-5 generated docs for quality

# Phase 3: Complex scenarios (careful validation)
/loxilb:knowledge --batch complex
# Review all generated docs for accuracy
```

### 4. Continuous Documentation

Integrate documentation generation into development workflow:

```bash
# After implementing new feature:
1. Create CICD scenario: /loxilb:cicd "create test for feature X"
2. Validate scenario: cd cicd/feature-x && ./validation.sh
3. Generate docs: /loxilb:knowledge feature-x
4. Review and commit both scenario and documentation
```

---

## Advanced Usage

### Custom Documentation Templates

Extend or customize documentation templates:

```bash
# Create custom template in claudedocs/templates/
# Reference custom template
/loxilb:knowledge tcplb --template custom-template.md
```

### Integration with CI/CD Pipeline

Automate documentation generation on scenario changes:

```yaml
# .github/workflows/docs-generation.yml
name: Generate Documentation

on:
  push:
    paths:
      - 'cicd/*/config.sh'
      - 'cicd/*/validation.sh'

jobs:
  generate-docs:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Generate Documentation
        run: |
          /loxilb:knowledge --batch all
      - name: Commit Documentation
        run: |
          git add claudedocs/guides/
          git commit -m "docs: auto-generate CICD documentation"
          git push
```

### Multi-Format Export

Generate documentation in multiple formats:

```bash
# Generate all formats
/loxilb:knowledge tcplb --format cisco
/loxilb:knowledge tcplb --format quick-start
/loxilb:knowledge tcplb --format troubleshooting

# Results:
# - tcplb_guide.md (full Cisco-style guide)
# - tcplb_quick_start.md (condensed setup guide)
# - tcplb_troubleshooting.md (troubleshooting only)
```

---

## Appendix

### A. Scenario Complexity Classification

```yaml
Simple_Scenarios:
  characteristics:
    - Docker-based (no VMs)
    - <10 containers
    - Single protocol
    - No 3rd party tools
  examples: [tcplb, udplb, sctplb]
  doc_size: "30-40KB"

Medium_Scenarios:
  characteristics:
    - K3s or simple K8s
    - 5-10 nodes
    - 1-2 3rd party tools (BGP, CNI)
    - Multi-protocol
  examples: [k3s-flannel-incluster, k3s-calico]
  doc_size: "40-60KB"

Complex_Scenarios:
  characteristics:
    - Full K8s cluster
    - 10+ nodes
    - 3+ 3rd party tools (BGP, IPSec, HA, etc.)
    - Enterprise features
  examples: [k8s-calico-ipsec-ha, cluster-intKA]
  doc_size: "60-100KB"
```

### B. Output File Naming Conventions

```
claudedocs/guides/<scenario-name>_guide.md           # Full Cisco-style guide
claudedocs/guides/<scenario-name>_quick_start.md     # Quick-start guide
claudedocs/guides/<scenario-name>_troubleshooting.md # Troubleshooting guide
claudedocs/guides/batch_summary.md                   # Batch processing summary
```

### C. Related Documentation

- **Agent Design**: `/Users/gongseoghwan/.claude/agent-loxilb-knowledge.md`
- **Command Reference**: `/Users/gongseoghwan/.claude/commands/loxilb/knowledge.md`
- **3rd Party Tools**: `/Users/gongseoghwan/go/src/loxilb-enterprise/claudedocs/LoxiLB_3rdParty_Tools_Reference.md`
- **Design Document**: `/Users/gongseoghwan/go/src/loxilb-enterprise/claudedocs/LoxiLB_Knowledge_Agent_Design.md`
- **Validation Summary**: `/Users/gongseoghwan/go/src/loxilb-enterprise/claudedocs/Documentation_Generation_Validation_Summary.md`

---

**Document Version**: 1.0
**Last Updated**: 2025-12-28
**Status**: Production Ready
**Contact**: LoxiLB Documentation Team
