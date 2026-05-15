output "llb1_public_ip" {
  description = "Public IP of the loxilb node (llb1)"
  value       = aws_instance.llb1.public_ip
}

output "client_public_ip" {
  description = "Public IP of the client node (l3h1)"
  value       = aws_instance.l3h1.public_ip
}

output "ep1_public_ip" {
  description = "Public IP of prefill+agent node (l3ep1)"
  value       = aws_instance.l3ep1.public_ip
}

output "ep3_public_ip" {
  description = "Public IP of decode+agent node (l3ep3)"
  value       = aws_instance.l3ep3.public_ip
}

output "llb1_private_ip" {
  description = "Private IP of the loxilb node (llb1)"
  value       = aws_instance.llb1.private_ip
}

output "client_private_ip" {
  description = "Private IP of the client node (l3h1)"
  value       = aws_instance.l3h1.private_ip
}

output "ep1_private_ip" {
  description = "Private IP of prefill+agent node (l3ep1)"
  value       = aws_instance.l3ep1.private_ip
}

output "ep3_private_ip" {
  description = "Private IP of decode+agent node (l3ep3)"
  value       = aws_instance.l3ep3.private_ip
}

output "vpc_id" {
  description = "ID of the testbed VPC"
  value       = data.aws_vpc.agent_vpc.id
}

output "security_group_id" {
  description = "ID of the testbed security group"
  value       = aws_security_group.agent_sg.id
}

output "key_path" {
  description = "Local path to SSH private key file"
  value       = var.key_path
  sensitive   = true
}
