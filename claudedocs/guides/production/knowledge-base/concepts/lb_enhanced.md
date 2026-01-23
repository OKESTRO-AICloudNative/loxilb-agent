---
title: What is service type external load-balancer in Kubernetes ?
category: knowledge-base
subcategory: concepts
complexity: simple
deployment_mode: external
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: lb.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/lb.md
k8s_distribution: K8s
weknora:
  kb_type: User/Operator KB (Document)
  retrieval_threshold: 0.75
  chunk_size: 1200
  overlap: 250
  tags:
  - knowledge base
  - k8s
  - external
  - simple
  - high-availability
  search_keywords:
  - What is service type external load-balancer in Kubernetes ?
  - What knowledge base
  - What k8s
  - What simple
  - What high-availability
  faq_mappings:
  - question: What is What is service type external load-balancer in Kubernetes ??
    section: What is service type external load-balancer in Kubernetes ?
    answer_summary: 'See section: What is service type external load-balancer in Kubernetes
      ?'
  related_cicd_scenarios:
  - cicd/k3s-ext-ep/
  - cicd/k8s-flannel-incluster-multus/
  - cicd/k8s-calico-ipvs3-ha/
  - cicd/k8s-nat64/
  - cicd/k8s-calico/
---

# What is service type external load-balancer in Kubernetes ?


There are many different types of Kubernetes [services](https://kubernetes.io/docs/concepts/services-networking/service/) like NodePort, ClusterIP etc. However, service type external load-balancer provides a way of exposing your application internally and/or externally in the perspective of the k8s cluster. Usually, Kubernetes CCM provider ensures that a load balancer of some sort is created, deleted and updated in your cloud. For on-prem or edge deployments however, organizations need to provide their own CCM load-balancer functions. MetalLB (initially developed at Google) has been the choice for such cases for long. 

![load_balancer](photos/ExternalLB.png)

But edge services need to support so many exotic protocols in play like GTP, SCTP, SRv6 etc and integrating everything into a seamlessly working solution has been quite difficult. This is an area where loxilb aims to play a pivotal role.

The following is a simple yaml config file which needs to be applied to create a service type load-balancer :

```
 "type": "LoadBalancer"
 {
      "kind": "Service",
      "apiVersion": "v1",
      "metadata": {
        "name": "sample-service"
      },
      "spec": {
        "ports": [{
          "port": 9001,
          "targetPort": 5001
        }],
        "selector": {
          "app": "sample"
        },
        "type": "LoadBalancer"
      }
    }
```

However, if there is no K8s CCM plugin implementing external service load-balancer, such services won't be created and remain in pending state forever.
