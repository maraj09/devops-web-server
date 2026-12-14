terraform {
  required_version = ">= 1.6.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.80"
    }
  }

  # Remote state in S3 with DynamoDB locking.
  # Pass bucket/key/region/dynamodb_table during `terraform init -backend-config=...`
  backend "s3" {
    encrypt = true
  }
}

provider "aws" {
  region = var.aws_region

  default_tags {
    tags = {
      Project     = "devops-web-server"
      Environment = var.environment
      ManagedBy   = "terraform"
    }
  }
}
