---
title: LoxiLB system requirements
category: knowledge-base
subcategory: operations
complexity: simple
deployment_mode: deployment
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: requirements.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/requirements.md
k8s_distribution: K8s
weknora:
  kb_type: User/Operator KB (Document)
  retrieval_threshold: 0.75
  chunk_size: 1200
  overlap: 250
  tags:
  - knowledge base
  - k8s
  - deployment
  - simple
  search_keywords:
  - LoxiLB system requirements
  - Setup LoxiLB
  - LoxiLB knowledge base
  - LoxiLB k8s
  - LoxiLB deployment
  - LoxiLB simple
  faq_mappings:
  - question: What is LoxiLB system requirements?
    section: LoxiLB system requirements
    answer_summary: 'See section: LoxiLB system requirements'
  - question: What is Host OS requirements  ?
    section: 'Host OS requirements  '
    answer_summary: 'See section: Host OS requirements  '
  - question: What is Kernel Requirements  ?
    section: 'Kernel Requirements  '
    answer_summary: 'See section: Kernel Requirements  '
  - question: What is Compatible Kubernetes Versions  ?
    section: 'Compatible Kubernetes Versions  '
    answer_summary: 'See section: Compatible Kubernetes Versions  '
  - question: What is Hardware Requirements  ?
    section: 'Hardware Requirements  '
    answer_summary: 'See section: Hardware Requirements  '
  related_cicd_scenarios:
  - cicd/k8s-flannel-incluster-multus/
  - cicd/k8s-calico-ipvs3-ha/
  - cicd/k8s-nat64/
  - cicd/k8s-calico/
  - cicd/microk8s-incluster/
---

## LoxiLB system requirements

To run loxilb, we need to have the following -

### Host OS requirements  

To install LoxiLB software packages, you need the 64-bit version of one of these OS versions:  

* Ubuntu 20.04(LTS)   
* Ubuntu 22.04(LTS)
* Ubuntu 24.04
* Amazon Linux
* Fedora 36   
* RockyOS  
* Enterprise Redhat9
* Windows Server(Planned)  

### Kernel Requirements  

* Linux Kernel Version >= 5.15.x
* Windows (Planned)  

### Compatible Kubernetes Versions  

* Kubernetes >= 1.19  (k0s, k3s, k8s, eks, gke, openshift, kind etc)   

### Hardware Requirements  

* None as long as above criteria are met  (2vcpu/2GB should be enough for starters) 
