---
title: 'Load-balancer algorithms in loxilb '
category: knowledge-base
subcategory: concepts
complexity: simple
deployment_mode: deployment
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: lb-algo.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/lb-algo.md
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
  - 'Load-balancer algorithms in loxilb '
  - Configure Load-balancer
  - Load-balancer knowledge base
  - Load-balancer kubernetes
  - Load-balancer deployment
  - Load-balancer simple
  faq_mappings:
  - question: What is Load-balancer algorithms in loxilb ?
    section: 'Load-balancer algorithms in loxilb '
    answer_summary: 'See section: Load-balancer algorithms in loxilb '
  - question: What is 1. Round-Robin (rr)?
    section: 1. Round-Robin (rr)
    answer_summary: 'See section: 1. Round-Robin (rr)'
  - question: What is 2. Weighted round-robin (wrr)?
    section: 2. Weighted round-robin (wrr)
    answer_summary: 'See section: 2. Weighted round-robin (wrr)'
  - question: What is 3. Persistence (persist)  ?
    section: '3. Persistence (persist)  '
    answer_summary: 'See section: 3. Persistence (persist)  '
  - question: What is 4. Flow-hash (hash)?
    section: 4. Flow-hash (hash)
    answer_summary: 'See section: 4. Flow-hash (hash)'
  - question: What is 5. Least-Connections (lc)?
    section: 5. Least-Connections (lc)
    answer_summary: 'See section: 5. Least-Connections (lc)'
  related_cicd_scenarios: []
---

## Load-balancer algorithms in loxilb 

loxilb implements a variety of algortihms to achieve load-balancing and distribute incoming traffic to the server end-points 

### 1. Round-Robin (rr)

This is default algo used by loxilb. In this mode, loxilb selects the end-points configured for a service in simple round-robin fashion for each new incoming connection

![round](photos/rr-algo.png)    

### 2. Weighted round-robin (wrr)

In this mode, loxilb selects the end-points as per weight(in terms of percentage of overall traffic connections) associated with the end-points of a service. For example, if we have three end-points, we can have 70%, 10% and 20% distribution.    

![weighted](photos/wrr-algo.png)

### 3. Persistence (persist)  

In this mode, every client (sourceIP) will always get connected to a particular end-point. In essence there is no real load-balancing involved but it can be useful for applications which require client session-affinity e.g FTP which requires two connections with the end-point.   

![persistent](photos/persist-algo.png)

### 4. Flow-hash (hash)

In this mode, loxilb will select the end-point based on 5-tuple hash on incoming traffic. This 5-tuple consists of SourceIP, SourcePort, DestinationIP, DestinationPort and IP protocol number. Please note that in this mode connections from same client can also get mapped to different end-points since SourcePort is usually selected randomly by operating systems resulting in a different hash value.  

![hash](photos/hash-algo.png)

### 5. Least-Connections (lc)

In this mode, loxilb will select end-point which has the least active connections (or least loaded) at a given point of time.   

![lc](photos/lc-algo.png)





