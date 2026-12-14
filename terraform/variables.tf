variable "aws_region" {
  description = "AWS region"
  type        = string
  default     = "us-east-1"
}

variable "environment" {
  description = "Environment name (staging or production)"
  type        = string

  validation {
    condition     = contains(["staging", "production"], var.environment)
    error_message = "Must be staging or production."
  }
}

variable "instance_type" {
  description = "EC2 instance size"
  type        = string
  default     = "t3.micro"
}

variable "app_port" {
  description = "Port the web app listens on"
  type        = number
  default     = 8080
}

variable "allowed_cidr" {
  description = "CIDR allowed to reach the app port"
  type        = string
  default     = "0.0.0.0/0"
}

variable "ecr_repository_name" {
  description = "Base name for the ECR repository"
  type        = string
  default     = "devops-web-server"
}

variable "app_image_tag" {
  description = "Initial image tag to start on EC2 boot"
  type        = string
  default     = "v1.0.0"
}

variable "log_retention_days" {
  description = "CloudWatch Logs retention in days"
  type        = number
  default     = 14
}
