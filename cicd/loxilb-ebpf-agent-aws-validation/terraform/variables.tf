variable "aws_region" {
  description = "AWS region to deploy resources"
  type        = string
  default     = "ap-northeast-2"
}

variable "key_name" {
  description = "Name of pre-existing AWS key pair for SSH access"
  type        = string
}

variable "key_path" {
  description = "Local path to SSH private key file (e.g. ~/.ssh/aws-netlox.pem)"
  type        = string
}

variable "existing_vpc_id" {
  description = "ID of an existing VPC to deploy into (avoids VpcLimitExceeded)."
  type        = string
  default     = "vpc-0d0dfa8c510dbb920"
}

# subnet_cidr MUST be within the existing VPC CIDR and must not collide with
# any subnet already present in that VPC. Default is 172.31.97.0/24 to avoid
# colliding with cicd/vllm-loxilb-kvcache-aws-small (172.31.96.0/24) if both
# testbeds are run simultaneously.
variable "subnet_cidr" {
  description = "CIDR block for the new /24 subnet (must be within the VPC CIDR and unused)."
  type        = string
  default     = "172.31.97.0/24"
}

# Node private IPs — each must fall within subnet_cidr.
variable "node_ip_llb1" {
  description = "Private IP for the loxilb node (llb1). Must be within subnet_cidr."
  type        = string
  default     = "172.31.97.10"
}

variable "node_ip_client" {
  description = "Private IP for the client node (l3h1). Must be within subnet_cidr."
  type        = string
  default     = "172.31.97.11"
}

variable "node_ip_ep1" {
  description = "Private IP for prefill+agent node (l3ep1). Must be within subnet_cidr."
  type        = string
  default     = "172.31.97.21"
}

variable "node_ip_ep3" {
  description = "Private IP for decode+agent node (l3ep3). Must be within subnet_cidr."
  type        = string
  default     = "172.31.97.31"
}

variable "allowed_ssh_cidr" {
  description = "CIDR block allowed to SSH into the instances (e.g. \"1.2.3.4/32\"). Defaults to 0.0.0.0/0 for testbeds behind NAT where the public IP is not known. Restrict this in production."
  type        = string
  default     = "0.0.0.0/0"
}

variable "vllm_image" {
  description = "vLLM Docker image to pull on GPU nodes (informational — version pinned in user_data/vllm_node.sh)"
  type        = string
  default     = "vllm/vllm-openai:v0.17.0"
}

variable "use_spot" {
  description = "If true, run GPU instances on spot. Saves ~3x cost in ap-northeast-2 at the risk of interruption."
  type        = bool
  default     = false
}

variable "spot_max_price" {
  description = "Maximum spot price per hour (USD) for g5.xlarge. Empty string means use the on-demand price as the cap."
  type        = string
  default     = ""
}
