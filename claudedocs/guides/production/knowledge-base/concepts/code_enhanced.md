---
title: 'loxilb is organized as below:'
category: knowledge-base
subcategory: concepts
complexity: simple
deployment_mode: deployment
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: code.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/code.md
weknora:
  kb_type: User/Operator KB (Document)
  retrieval_threshold: 0.75
  chunk_size: 1200
  overlap: 250
  tags:
  - knowledge base
  - kubernetes
  - deployment
  - simple
  search_keywords:
  - 'loxilb is organized as below:'
  - loxilb knowledge base
  - loxilb kubernetes
  - loxilb deployment
  - loxilb simple
  faq_mappings:
  - question: What is loxilb is organized as below:?
    section: 'loxilb is organized as below:'
    answer_summary: 'See section: loxilb is organized as below:'
  - question: What is api?
    section: api
    answer_summary: 'See section: api'
  - question: What is common?
    section: common
    answer_summary: 'See section: common'
  - question: What is loxinet?
    section: loxinet
    answer_summary: 'See section: loxinet'
  - question: What is ebpf?
    section: ebpf
    answer_summary: 'See section: ebpf'
  - question: What is options?
    section: options
    answer_summary: 'See section: options'
  related_cicd_scenarios: []
---

# loxilb is organized as below:
```
├── api
│  ├── certification
│  ├── cmd
│  │  ├── loxilb-rest-api-server
│  ├── models
│  ├── restapi
│      ├── handler
│      ├── operations
├── common
├── ebpf
│  ├── common
│  ├── headers
│  │  ├── linux
│  ├── kernel
│  ├── libbpf
│  │  ├── include
│  │  │  ├── asm
│  │  │  ├── linux
│  │  │  ├── uapi
│  │  │      ├── linux
│  │  ├── scripts
│  │  ├── src
│  │  │  ├── build
│  │  │  │  ├── usr
│  │  │  │      ├── include
│  │  │  │      │  ├── bpf
│  │  │  │      ├── lib64
│  │  │  │          ├── pkgconfig
│  │  │  ├── sharedobjs
│  │  │  ├── staticobjs
│  │  ├── travis-ci
│  │      ├── managers
│  │      ├── vmtest
│  │          ├── configs
│  │              ├── blacklist
│  │              ├── whitelist
│  ├── utils
├── loxinet
├── options
├── loxilib
```

## api
This directory contains source code to host api server to handle CCM configuration requests.

## common
Common api to configure which are exposed by loxinet are defined in this directory.

## loxinet
This module implements the glue layer or the middle layer between eBPF datapath module and api modules. 
It defines functions for configuring networking and load balancing rules in the eBPF datapath.

## ebpf
This directory contains source code for loxilb eBPF datapath.

## options
This directory contains files for managing the command line options.

## loxilib
[This package contains common routines for logging, statistics and other utilities.
](https://github.com/loxilb-io/loxilib)

