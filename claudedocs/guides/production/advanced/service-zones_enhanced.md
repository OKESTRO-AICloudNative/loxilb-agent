---
title: Service-Group zoning in loxilb
category: advanced
subcategory: ''
complexity: complex
deployment_mode: deployment
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: service-zones.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/service-zones.md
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
  search_keywords:
  - Service-Group zoning in loxilb
  - Deploy Service-Group
  - Setup Service-Group
  - Service-Group advanced
  - Service-Group k8s
  - Service-Group deployment
  - Service-Group complex
  faq_mappings:
  - question: What is Service-Group zoning in loxilb?
    section: Service-Group zoning in loxilb
    answer_summary: 'See section: Service-Group zoning in loxilb'
  - question: What is Overall topology   ?
    section: 'Overall topology   '
    answer_summary: 'See section: Overall topology   '
  - question: How to deploy kube-loxilb for zones ?
    section: How to deploy kube-loxilb for zones ?
    answer_summary: 'See section: How to deploy kube-loxilb for zones ?'
  - question: What is sudo kubectl get pods -A?
    section: sudo kubectl get pods -A
    answer_summary: 'See section: sudo kubectl get pods -A'
  - question: How to deploy services for zones ?
    section: How to deploy services for zones ?
    answer_summary: 'See section: How to deploy services for zones ?'
  - question: How to deploy zones for loxilb in-cluster mode ?
    section: How to deploy zones for loxilb in-cluster mode ?
    answer_summary: 'See section: How to deploy zones for loxilb in-cluster mode ?'
  related_cicd_scenarios:
  - cicd/k8s-flannel-incluster-multus/
  - cicd/k8s-calico-ipvs3-ha/
  - cicd/k8s-nat64/
  - cicd/k8s-calico/
  - cicd/microk8s-incluster/
---

## Service-Group zoning in loxilb

[kube-loxilb](https://github.com/loxilb-io/kube-loxilb) is used to deploy loxilb with Kubernetes. By default a kube-loxilb instance does not differentiate the services in any way and uses a set-of loxilb instances to setup rules related to these services. But there are potential scenarios where grouping of services is necessary. It might be beneficial for increasing capacity, uptime and security of the cluster services.    

### Overall topology   

For implementing service-groups with zones, the overall topology including all components should be similar to the following :   

![loxilb topology](photos/loxilb-zone.png)   

The overall concept is to run multiple sets of kube-loxilb each for a separate zone. Each set of kube-loxilb communicates with a particular set of designated loxilb instances dedicated for that zone. Finally when the services are created, we need to mention which zone we want to place them in using special loxilb annotation. 

## How to deploy kube-loxilb for zones ?

* The manifest files for deploying kube-loxilb for zones need to mention the zone they cater to. For example:

kube-loxilb-south.yml
```
        args:
            - --loxiURL=http://12.12.12.1:11111
            - --externalCIDR=123.123.123.1/24
            - --zone=south
```

kube-loxilb-north.yml
```
        args:
            - --loxiURL=http://12.12.12.2:11111
            - --externalCIDR=124.124.124.1/24
            - --zone=north
```

* Complete kube-loxilb manifests for zones can be found [here](https://github.com/loxilb-io/kube-loxilb/tree/main/manifest/zones) which can be further modified as per user need

* After deployment, you can find multiple sets of kube-loxilb running as follows :

```
# sudo kubectl get pods -A
NAMESPACE     NAME                                      READY   STATUS    RESTARTS   AGE
kube-system   coredns-6799fbcd5-6w52r                   1/1     Running   0          11h
kube-system   local-path-provisioner-6c86858495-gkqgc   1/1     Running   0          11h
kube-system   metrics-server-67c658944b-vgjqd           1/1     Running   0          11h
default       udp-test                                  1/1     Running   0          11h
kube-system   kube-loxilb-south-596fb8957b-7xg2k        1/1     Running   0          11h
kube-system   kube-loxilb-north-5887f5d848-f86jv        1/1     Running   0          10h
```

## How to deploy services for zones ?

* The manifest files for services need to have annotation related to zone they will be served by. For example, we need to specify "loxilb.io/zoneselect" annotation :

```
apiVersion: v1
kind: Service
metadata:
  name: nginx-lb1
  annotations:
    loxilb.io/lbmode: "fullnat"
    loxilb.io/probetimeout: "10"
    loxilb.io/proberetries: "2"
    loxilb.io/zoneselect: "north"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: nginx-test
  ports:
    - port: 55002
      targetPort: 80 
  type: LoadBalancer
---
apiVersion: v1
kind: Pod
metadata:
  name: nginx-test
  labels:
    what: nginx-test
spec:
  containers:
    - name: nginx-test
      image: nginx:stable
      ports:
        - containerPort: 80
```

* Example services manifests for zones can be found [here](https://github.com/loxilb-io/kube-loxilb/tree/main/manifest/zones) which can be further modified as per user need

### How to deploy zones for loxilb in-cluster mode ?

In in-cluster [mode](https://www.loxilb.io/post/k8s-nuances-of-in-cluster-external-service-lb-with-loxilb), loxilb instances also run inside K8s cluster. In this mode, for zoning to work we need to label the nodes where loxilb instances are running as per the zoning needs. For the above example, we would need to add nodes labels as following :

```
kubectl label node worker1 loxilb.io/zonelabel=north
kubectl label node worker2 loxilb.io/zonelabel=south
````

After the labeling, loxilb instance running in worker1 will serve availability zone "north" while loxilb instance running in worker2 will serve availability zone "south".   
