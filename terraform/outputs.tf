output "instance_id" {
  value = aws_instance.app_host.id
}

output "public_ip" {
  value = aws_instance.app_host.public_ip
}

output "app_url" {
  value = "http://${aws_instance.app_host.public_ip}:${var.app_port}"
}

output "ecr_repository_url" {
  value = aws_ecr_repository.app_repo.repository_url
}

output "cloudwatch_log_group" {
  value = aws_cloudwatch_log_group.app_logs.name
}
