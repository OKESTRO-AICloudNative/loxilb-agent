---
title: loxilb - How to build/run
category: knowledge-base
subcategory: operations
complexity: simple
deployment_mode: deployment
last_updated: '2025-12-30'
version: '1.0'
source_type: production
original_file: run.md
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/run.md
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
  - loxilb - How to build/run
  - Setup loxilb
  - loxilb knowledge base
  - loxilb kubernetes
  - loxilb deployment
  - loxilb simple
  faq_mappings:
  - question: loxilb - How to build/run
    section: loxilb - How to build/run
    answer_summary: 'See section: loxilb - How to build/run'
  - question: What is 1. Build from code and run (difficult)?
    section: 1. Build from code and run (difficult)
    answer_summary: 'See section: 1. Build from code and run (difficult)'
  - question: What is 2. Build and run using docker (easy)?
    section: 2. Build and run using docker (easy)
    answer_summary: 'See section: 2. Build and run using docker (easy)'
  - question: What is 3. Running in Kubernetes   ?
    section: '3. Running in Kubernetes   '
    answer_summary: 'See section: 3. Running in Kubernetes   '
  related_cicd_scenarios: []
---

# loxilb - How to build/run

## 1. Build from code and run (difficult)

* Install GoLang > v1.17

```
wget https://go.dev/dl/go1.22.0.linux-amd64.tar.gz && sudo tar -xzf go1.22.0.linux-amd64.tar.gz --directory /usr/local/
export PATH="${PATH}:/usr/local/go/bin"
```
For arm64, use the command below:
```
wget https://go.dev/dl/go1.22.0.linux-arm64.tar.gz && sudo tar -xzf go1.22.0.linux-arm64.tar.gz --directory /usr/local/
export PATH="${PATH}:/usr/local/go/bin"
```

* Install standard packages
```
sudo apt install -y clang llvm libelf-dev gcc-multilib libpcap-dev vim net-tools linux-tools-$(uname -r) elfutils dwarves git libbsd-dev bridge-utils wget unzip build-essential bison flex iproute2 curl
```
For arm64, use the command below:
```
 apt-get install -y clang llvm libelf-dev libpcap-dev vim net-tools ca-certificates elfutils dwarves git libbsd-dev bridge-utils wget unzip build-essential bison flex sudo iproute2 pkg-config tcpdump iputils-ping curl bash-completion
```
* Install Openssl 3
```
wget https://github.com/openssl/openssl/releases/download/openssl-3.3.1/openssl-3.3.1.tar.gz   
tar -xvzf openssl-3.3.1.tar.gz   
cd openssl-3.3.1
./Configure enable-ktls '-Wl,-rpath,$(LIBRPATH)' --prefix=/usr/local/build   
make -j$(nproc)
sudo make install_dev install_modules
cd -   
sudo cp -a /usr/local/build/include/openssl /usr/include/   
sudo bash -c "if [ -d /usr/local/build/lib64  ] ; then mv /usr/local/build/lib64  /usr/local/build/lib; fi"   
sudo cp -fr /usr/local/build/lib/* /usr/lib/   
sudo ldconfig   
rm -fr openssl-3.3.1*   
```

* Install ngtcp2
```
git clone https://github.com/ngtcp2/ngtcp2.git
cd ngtcp2
autoreconf -fi
./configure --prefix=/usr/local/build --enable-lib-only
make -j$(nproc)
sudo make install
cd ..
```

* Install nghttp3
```
git clone https://github.com/ngtcp2/nghttp3.git
cd nghttp3
autoreconf -fi
./configure --prefix=/usr/local/build --enable-lib-only
make -j$(nproc)
sudo make install
cd ..
```

* Build and run loxilb 
```
git clone --recurse-submodules https://github.com/loxilb-io/loxilb.git
cd loxilb
./loxilb-ebpf/utils/mkllb_bpffs.sh
make
sudo ./loxilb 
```
* Build and use loxicmd 

```
git clone https://github.com/loxilb-io/loxicmd.git
cd loxicmd
go get .
make
sudo cp -f loxicmd /usr/local/sbin/
```
loxicmd usage guide can be found [here](https://loxilb-io.github.io/loxilbdocs/cmd/)

## 2. Build and run using docker (easy)

Build the docker image    
```
git clone --recurse-submodules https://github.com/loxilb-io/loxilb.git
cd loxilb
make docker
```

This would create the docker image ```ghcr.io/loxilb-io/loxilb:latest``` locally. One can then run loxilb in standalone mode by following guide [here](https://github.com/loxilb-io/loxilbdocs/blob/main/docs/standalone.md)


## 3. Running in Kubernetes   
* For running in K8s environment, kindly follow [kube-loxilb](https://loxilb-io.github.io/loxilbdocs/kube-loxilb/) guide     

