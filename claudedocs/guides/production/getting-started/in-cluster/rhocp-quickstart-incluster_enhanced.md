---
title: Quick Start Guide with Redhat OCP 4.16 and LoxiLB in-cluster mode
category: getting-started
subcategory: in-cluster
complexity: medium
deployment_mode: in-cluster
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: rhocp-quickstart-incluster.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/rhocp-quickstart-incluster.md
k8s_distribution: OpenShift
weknora:
  kb_type: User/Operator KB (FAQ + Document)
  retrieval_threshold: 0.7
  chunk_size: 1000
  overlap: 200
  tags:
  - getting started
  - openshift
  - in-cluster
  - medium
  - quick-start
  - high-availability
  search_keywords:
  - Quick Start Guide with Redhat OCP 4.16 and LoxiLB in-cluster mode
  - Deploy Quick
  - Quick getting started
  - Quick openshift
  - Quick medium
  - Quick quick-start
  faq_mappings:
  - question: What is Quick Start Guide with Redhat OCP 4.16 and LoxiLB in-cluster
      mode?
    section: Quick Start Guide with Redhat OCP 4.16 and LoxiLB in-cluster mode
    answer_summary: 'See section: Quick Start Guide with Redhat OCP 4.16 and LoxiLB
      in-cluster mode'
  - question: What is Pre-requisite?
    section: Pre-requisite
    answer_summary: 'See section: Pre-requisite'
  - question: What is Topology   ?
    section: 'Topology   '
    answer_summary: 'See section: Topology   '
  - question: How do I setup redhat openshift container platform (ocp)  4.16?
    section: Setup Redhat OpenShift Container Platform (OCP)  4.16
    answer_summary: 'See section: Setup Redhat OpenShift Container Platform (OCP)  4.16'
  - question: How do I deploying loxilb in ocp?
    section: Deploying loxilb in OCP
    answer_summary: 'See section: Deploying loxilb in OCP'
  - question: How do I deploying kube-loxilb in ocp?
    section: Deploying kube-loxilb in OCP
    answer_summary: 'See section: Deploying kube-loxilb in OCP'
  related_cicd_scenarios:
  - cicd/k3s-incluster/
  - cicd/k3s-flannel-incluster/
  - cicd/k8s-flannel-incluster-multus/
  - cicd/microk8s-incluster/
  - cicd/k3s-calico-incluster/
---

## Quick Start Guide with Redhat OCP 4.16 and LoxiLB in-cluster mode

This guide will explain how to:

* Deploy a single-node Redhat OCP 4.16 cluster
* Run loxilb in-cluster mode
* Expose services with loxilb as provider of serviceLB   

### Pre-requisite

* Single node to run Redhat OCP 4.16 (or later)
* Bastion or Host node to consume the services running in same network subnet as OCP node

### Topology   

For quickly bringing up loxilb with OCP, we will be deploying all components in a single node :   

![image](https://github.com/user-attachments/assets/6b6ff783-33fa-498a-974a-461bb9090b08)

All components of loxilb run as part of the OCP cluster in this scenario. loxilb can be used with various [HA](https://docs.loxilb.io/latest/ha-deploy/) options as well, but skipped here for simplicity.   

## Setup Redhat OpenShift Container Platform (OCP)  4.16

Users can follow the official [documentation](https://docs.redhat.com/en/documentation/openshift_container_platform/4.16/html/installing/installing-on-a-single-node#preparing-to-install-snol) to install a single node OCP cluster

### Deploying loxilb in OCP

Use the following command to get the loxilb manifest:
```
wget https://raw.githubusercontent.com/loxilb-io/kube-loxilb/refs/heads/main/manifest/in-cluster/loxilb-nobgp.yaml
```

Change the contents of loxilb.yaml as following:
```
command: [ "/root/loxilb-io/loxilb/loxilb", "--egr-hooks", "--whitelist=enp0s3" ]
```
As one could guess, this is the name of system interface. This should be the interface which is associated with br-ex of OCP node. To confirm one can open the OCP web console and check under "Networking->NodeNetworkState" :

![image](https://github.com/user-attachments/assets/567e6871-b61f-4c42-ad6d-31fc0882e7b0)


Now apply the loxilb manifest file :
```
oc apply -f loxilb-nobgp.yaml
```

The description of important loxilb args in the manifest file are as follows -    
```
--bgp : Indicates that loxilb will be running with bgp instance and will be advertising the service IP to the external peer or loxilb-peer.
--egr-hooks: It is required for those cases in which workloads can be scheduled in the same nodes as loxilb nodes (most of the cases).
--blacklist=cni[0-9a-z]|veth.|flannel.|cali.|tunl.|vxlan[.]calico: It is mandatory for running in in-cluster mode. As loxilb attaches it's ebpf programs on all the interfaces but since we running it in the default namespace then all the interfaces including CNI interfaces will be exposed and loxilb will attach it's ebpf program in those interfaces which is definitely not desired. So, user needs to mention a regex for  excluding all those interfaces.
--fallback: It is an optional argument and ensures that egress traffic from the cluster to the internet or external destinations defaults to system masquerade rules if no other rules apply. LoxiLB can also be used as a HA capable egress on its own.
```

### Deploying kube-loxilb in OCP
[kube-loxilb](https://github.com/loxilb-io/kube-loxilb) is used as loxilb's operator with Kubernetes. Get the manifest file :
```
wget https://raw.githubusercontent.com/loxilb-io/kube-loxilb/refs/heads/main/manifest/in-cluster/kube-loxilb.yaml
```

Change the contents of kube-loxilb.yaml "args" to the following (leaving others commented) : 
```
        args:
          #- --loxiURL=http://192.168.80.10:11111
          - --cidrPools=defaultPool=192.168.80.100/32
          - --setRoles=0.0.0.0
          #- --setBGP=64512
          #- --listenBGPPort=1791
          #- --monitor
          #- --extBGPPeers=50.50.50.1:65101,51.51.51.1:65102
          #- --setLBMode=1
```
The CIDR is set to any unused IP/subnet in the local network.

Apply the yaml contents :
```
oc apply -f kube-loxilb.yaml
```

## Spawn a test pod and create a LB service
```
cat << EOF | oc apply -f -
apiVersion: v1
kind: Service
metadata:
  name: tcp-lb-onearm
  annotations:
    loxilb.io/liveness: "yes"
    loxilb.io/lbmode: "onearm"
spec:
  externalTrafficPolicy: Local
  loadBalancerClass: loxilb.io/loxilb
  selector:
    what: tcp-onearm-test
  ports:
    - port: 55002
      targetPort: 80 
  type: LoadBalancer
---
apiVersion: v1
kind: Pod
metadata:
  name: tcp-onearm-test
  labels:
    what: tcp-onearm-test
spec:
  containers:
    - name: tcp-onearm-test
      image: ghcr.io/loxilb-io/nginx:stable
      ports:
        - containerPort: 80
EOF
```
For detailed explanation of various annotations, please check [this](https://docs.loxilb.io/latest/kube-loxilb/#how-to-deploy-kube-loxilb) guide.

## Check the status
### Check Kubernetes services status :
```
$ oc get svc
NAME            TYPE           CLUSTER-IP    EXTERNAL-IP          PORT(S)           AGE
kubernetes      ClusterIP      10.245.0.1    <none>               443/TCP           31m
tcp-lb-onearm   LoadBalancer   10.245.2.83   llb-192.168.80.100   55002:32057/TCP   45s
```
### Check create LB rules in loxilb pod :
```
$ oc get pods -A |grep loxilb-lb
kube-system    loxilb-lb-sws2g                  1/1     Running   0          4m14s

$ oc exec -it -n kube-system loxilb-lb-sws2g  -- loxicmd get lb -o wide
|     EXT IP     | SEC IPS | HOST | PORT  | PROTO |         NAME          | MARK | SEL |  MODE  |    ENDPOINT    | EPORT | WEIGHT | STATE  | COUNTERS |
|----------------|---------|------|-------|-------|-----------------------|------|-----|--------|----------------|-------|--------|--------|----------|
| 192.168.80.100 |         |      | 55002 | tcp   | default_tcp-lb-onearm |    0 | rr  | onearm | 192.168.80.250 | 31640 |      1 | active | 11:818   |
```

## Connect from host/client
```
$ curl http://192.168.80.100:55002
<!DOCTYPE html>
<html>
<head>
<title>Welcome to nginx!</title>
<style>
html { color-scheme: light dark; }
body { width: 35em; margin: 0 auto;
font-family: Tahoma, Verdana, Arial, sans-serif; }
</style>
</head>
<body>
<h1>Welcome to nginx!</h1>
<p>If you see this page, the nginx web server is successfully installed and
working. Further configuration is required.</p>

<p>For online documentation and support please refer to
<a href="http://nginx.org/">nginx.org</a>.<br/>
Commercial support is available at
<a href="http://nginx.com/">nginx.com</a>.</p>

<p><em>Thank you for using nginx.</em></p>
</body>
</html>

```
