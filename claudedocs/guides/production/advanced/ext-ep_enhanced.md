---
title: What is Service?
category: advanced
subcategory: ''
complexity: complex
deployment_mode: deployment
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: ext-ep.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/ext-ep.md
k8s_distribution: K8s
weknora:
  kb_type: Enterprise Features KB
  retrieval_threshold: 0.8
  chunk_size: 1500
  overlap: 300
  tags:
  - advanced
  - k8s
  - deployment
  - complex
  - high-availability
  search_keywords:
  - What is Service?
  - What advanced
  - What k8s
  - What deployment
  - What complex
  - What high-availability
  faq_mappings:
  - question: What is What is Service??
    section: What is Service?
    answer_summary: 'See section: What is Service?'
  - question: What is What is an Endpoint??
    section: What is an Endpoint?
    answer_summary: 'See section: What is an Endpoint?'
  - question: What is Service with External Endpoint ?
    section: 'Service with External Endpoint '
    answer_summary: 'See section: Service with External Endpoint '
  related_cicd_scenarios:
  - cicd/k8s-flannel-incluster-multus/
  - cicd/k8s-calico-ipvs3-ha/
  - cicd/k8s-nat64/
  - cicd/k8s-calico/
  - cicd/microk8s-incluster/
---

In Kubernetes, there are two key concepts - <b><i>Service and Endpoint</b></i>.

## What is Service?
A <b><i>"Service"</i></b> is a method that exposes an application running in one or more pods.

## What is an Endpoint?
An <b><i>"Endpoint"</b></i> defines a list of network endpoints(IP address and port), typically referenced by a Service to define which Pods the traffic can be sent to.

When we create a service in Kubernetes, usually we do not have to worry about the Endpoints' management as it is taken care by Kubernetes itself. But, sometimes not all the services run in a single cluster, some of them are hosted in other cluster(s) e.g. DB, storage, web services, trancoder etc. 

When endpoints are outside of the Kubernetes cluster, Endpoint objects can still be used to define and manage those external endpoints. This scenario is common when Kubernetes services need to interact with external systems, APIs, or services located outside of the cluster. Here's a practical example:

Suppose you have a Kubernetes cluster hosting a microservices-based application, and one of the services needs to communicate with an external database hosted outside of the cluster. In this case, you can use an Endpoint object to define the external database endpoint within Kubernetes.
In that case, your cloud-native apps needs to connect to the external services with external endpoints.

![External Endpoint](photos/ext-ep-gen.png)

## Service with External Endpoint 
You can create an external service with loxilb as well. For this, You can simply create an Endpoint Object and then create a service using this endpoint object:

![External Endpoint with LoxiLB](photos/ext-ep.png)

<b>endpoint.yml</b>
```
apiVersion: v1
kind: Endpoints
metadata:
  name: ext-tcp-lb
subsets:
  - addresses:
    - ip: 192.168.82.2
    ports:
    - port: 80
```

Create endpoint object:
```
$ kubectl apply -f endpoint.yml
```

View endpoints:
```
$ kubectl get ep
NAME         ENDPOINTS         AGE
kubernetes   10.0.2.15:6443    16m
ext-tcp-lb   192.168.82.2:80   16m
```

<b>service.yml</b>
```
apiVersion: v1
kind: Service
metadata:
  name: ext-tcp-lb
spec:
 loadBalancerClass: loxilb.io/loxilb
 type: LoadBalancer 
 ports:
    - protocol: TCP
      port: 8000
      targetPort: 80
```

Create Service:
```
$ kubectl apply -f service.yml
```

View Service:
```
NAME         TYPE           CLUSTER-IP      EXTERNAL-IP      PORT(S)           AGE
kubernetes   ClusterIP      10.43.0.1       <none>           443/TCP           16m
ext-tcp-lb   LoadBalancer   10.43.164.108   llb-20.20.20.1   8000:30355/TCP    15m
```
