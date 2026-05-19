terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region = var.aws_region
}

# --------------------------------------------------------------------------
# AMIs (Canonical)
#
# ubuntu_24_04 — for GPU nodes (ep1/ep3): NVIDIA driver + CUDA work fine on
#   kernel 6.17. Ubuntu 24.04 noble hvm-ssd-gp3 path.
#
# ubuntu_22_04 — for loxilb node (llb1): loxilb-enterprise:latest eBPF
#   programs (tc_packet_func_slow) are rejected by kernel ≥6.17 BPF verifier
#   (E2BIG — complexity limit). Ubuntu 22.04 ships kernel 5.15 which is
#   compatible. See /memories/repo/loxilb-compat-notes.md.
# --------------------------------------------------------------------------

data "aws_ami" "ubuntu_24_04" {
  most_recent = true
  owners      = ["099720109477"] # Canonical

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-server-*"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
}

data "aws_ami" "ubuntu_22_04" {
  most_recent = true
  owners      = ["099720109477"] # Canonical

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-amd64-server-*"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }

  filter {
    name   = "architecture"
    values = ["x86_64"]
  }
}

# --------------------------------------------------------------------------
# Networking: reuse the existing MainVPC, create a fresh /24 inside it.
# The default subnet (172.31.97.0/24) is chosen to NOT collide with the
# kvcache testbed's 172.31.96.0/24 — both can run simultaneously.
# --------------------------------------------------------------------------

data "aws_vpc" "agent_vpc" {
  id = var.existing_vpc_id
}

data "aws_internet_gateway" "agent_igw" {
  filter {
    name   = "attachment.vpc-id"
    values = [data.aws_vpc.agent_vpc.id]
  }
}

resource "aws_subnet" "agent_subnet" {
  vpc_id                  = data.aws_vpc.agent_vpc.id
  cidr_block              = var.subnet_cidr
  availability_zone       = "${var.aws_region}a"
  map_public_ip_on_launch = true

  tags = {
    Name = "loxilb-ebpf-agent-subnet"
  }
}

resource "aws_route_table" "agent_rt" {
  vpc_id = data.aws_vpc.agent_vpc.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = data.aws_internet_gateway.agent_igw.id
  }

  tags = {
    Name = "loxilb-ebpf-agent-rt"
  }
}

resource "aws_route_table_association" "agent_rta" {
  subnet_id      = aws_subnet.agent_subnet.id
  route_table_id = aws_route_table.agent_rt.id
}

# --------------------------------------------------------------------------
# Placement Group + Security Group
# --------------------------------------------------------------------------

resource "aws_placement_group" "agent_pg" {
  name     = "loxilb-ebpf-agent-pg"
  strategy = "cluster"

  tags = {
    Name = "loxilb-ebpf-agent-pg"
  }
}

resource "aws_security_group" "agent_sg" {
  name        = "loxilb-ebpf-agent-sg"
  description = "loxilb-ebpf-agent testbed: SSH from allowed CIDRs, all intra-VPC"
  vpc_id      = data.aws_vpc.agent_vpc.id

  ingress {
    description = "SSH"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = [var.allowed_ssh_cidr]
  }

  # All intra-VPC traffic:
  #   vLLM serving      : :8100 (prefill), :8200 (decode)
  #   NIXL              : :5600
  #   loxilb LB         : :9000-9001
  #   loxilb REST API   : :11111
  #   agent Prometheus  : :9090
  #   agent gRPC        : :50051
  #   agent MCP         : :8888 (optional)
  #   agent health      : (mux on :9090: /healthz, /readyz)
  ingress {
    description = "Intra-VPC all protocols"
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = [data.aws_vpc.agent_vpc.cidr_block]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = {
    Name = "loxilb-ebpf-agent-sg"
  }
}

# --------------------------------------------------------------------------
# Common locals
# --------------------------------------------------------------------------

locals {
  spot_options = var.use_spot ? {
    market_type = "spot"
    spot_options = {
      max_price                      = var.spot_max_price
      spot_instance_type             = "one-time"
      instance_interruption_behavior = "terminate"
    }
  } : null
}

# --------------------------------------------------------------------------
# loxilb node (llb1) — production loxilb container
# --------------------------------------------------------------------------

resource "aws_instance" "llb1" {
  # Ubuntu 22.04 (kernel 5.15): loxilb-enterprise eBPF programs fail on kernel
  # ≥6.17 with E2BIG from BPF verifier. Keep llb1 on 22.04 until loxilb-
  # enterprise ships a kernel-6.17-compatible image.
  ami                         = data.aws_ami.ubuntu_22_04.id
  instance_type               = "t3.medium"
  key_name                    = var.key_name
  subnet_id                   = aws_subnet.agent_subnet.id
  private_ip                  = var.node_ip_llb1
  vpc_security_group_ids      = [aws_security_group.agent_sg.id]
  associate_public_ip_address = true
  user_data                   = file("user_data/loxilb.sh")

  root_block_device {
    volume_size           = 30
    volume_type           = "gp3"
    encrypted             = true
    delete_on_termination = true
  }

  tags = {
    Name    = "llb1"
    Testbed = "loxilb-ebpf-agent-validation"
  }
}

# --------------------------------------------------------------------------
# Client node (l3h1) — request driver + gpu-burn launcher
# --------------------------------------------------------------------------

resource "aws_instance" "l3h1" {
  ami                         = data.aws_ami.ubuntu_24_04.id
  instance_type               = "t3.small"
  key_name                    = var.key_name
  subnet_id                   = aws_subnet.agent_subnet.id
  private_ip                  = var.node_ip_client
  vpc_security_group_ids      = [aws_security_group.agent_sg.id]
  associate_public_ip_address = true
  user_data                   = file("user_data/client.sh")

  root_block_device {
    volume_size           = 30
    volume_type           = "gp3"
    encrypted             = true
    delete_on_termination = true
  }

  tags = {
    Name    = "l3h1"
    Testbed = "loxilb-ebpf-agent-validation"
  }
}

# --------------------------------------------------------------------------
# GPU node l3ep1 — vLLM prefill + loxilb-ebpf-agent
# --------------------------------------------------------------------------

resource "aws_instance" "l3ep1" {
  ami                         = data.aws_ami.ubuntu_24_04.id
  instance_type               = "g5.xlarge"
  key_name                    = var.key_name
  subnet_id                   = aws_subnet.agent_subnet.id
  private_ip                  = var.node_ip_ep1
  vpc_security_group_ids      = [aws_security_group.agent_sg.id]
  placement_group             = aws_placement_group.agent_pg.name
  associate_public_ip_address = true
  user_data                   = file("user_data/vllm_node.sh")

  # Spot pricing toggle (use_spot variable). Defaults to on-demand.
  dynamic "instance_market_options" {
    for_each = var.use_spot ? [1] : []
    content {
      market_type = "spot"
      spot_options {
        max_price                      = var.spot_max_price != "" ? var.spot_max_price : null
        spot_instance_type             = "one-time"
        instance_interruption_behavior = "terminate"
      }
    }
  }

  root_block_device {
    volume_size           = 100
    volume_type           = "gp3"
    encrypted             = true
    delete_on_termination = true
  }

  tags = {
    Name    = "l3ep1"
    Role    = "prefill+agent"
    Testbed = "loxilb-ebpf-agent-validation"
  }
}

# --------------------------------------------------------------------------
# GPU node l3ep3 — vLLM decode + loxilb-ebpf-agent
# --------------------------------------------------------------------------

resource "aws_instance" "l3ep3" {
  ami                         = data.aws_ami.ubuntu_24_04.id
  instance_type               = "g5.xlarge"
  key_name                    = var.key_name
  subnet_id                   = aws_subnet.agent_subnet.id
  private_ip                  = var.node_ip_ep3
  vpc_security_group_ids      = [aws_security_group.agent_sg.id]
  placement_group             = aws_placement_group.agent_pg.name
  associate_public_ip_address = true
  user_data                   = file("user_data/vllm_node.sh")

  dynamic "instance_market_options" {
    for_each = var.use_spot ? [1] : []
    content {
      market_type = "spot"
      spot_options {
        max_price                      = var.spot_max_price != "" ? var.spot_max_price : null
        spot_instance_type             = "one-time"
        instance_interruption_behavior = "terminate"
      }
    }
  }

  root_block_device {
    volume_size           = 100
    volume_type           = "gp3"
    encrypted             = true
    delete_on_termination = true
  }

  tags = {
    Name    = "l3ep3"
    Role    = "decode+agent"
    Testbed = "loxilb-ebpf-agent-validation"
  }
}
