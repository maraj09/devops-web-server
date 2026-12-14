# Default VPC, subnet, and latest Amazon Linux 2023 AMI
data "aws_vpc" "default" {
  default = true
}

data "aws_subnets" "default" {
  filter {
    name   = "vpc-id"
    values = [data.aws_vpc.default.id]
  }
}

data "aws_ami" "al2023" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023*-x86_64"]
  }
}

# 1. ECR repository to store Docker images
resource "aws_ecr_repository" "app_repo" {
  name = "${var.ecr_repository_name}-${var.environment}"

  image_scanning_configuration {
    scan_on_push = true
  }
}

# 2. CloudWatch Log Group with defined retention period
resource "aws_cloudwatch_log_group" "app_logs" {
  name              = "/devops-web-server/${var.environment}"
  retention_in_days = var.log_retention_days
}

# 3. Security group exposing only the app port (no SSH; we use AWS SSM)
resource "aws_security_group" "app_sg" {
  name        = "devops-web-server-${var.environment}-sg"
  description = "Allow HTTP traffic on app port only"
  vpc_id      = data.aws_vpc.default.id

  ingress {
    from_port   = var.app_port
    to_port     = var.app_port
    protocol    = "tcp"
    cidr_blocks = [var.allowed_cidr]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

# 4. Least-privilege IAM role & instance profile for EC2
resource "aws_iam_role" "ec2_role" {
  name = "devops-web-server-${var.environment}-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "ec2.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_iam_role_policy_attachment" "ssm_core" {
  role       = aws_iam_role.ec2_role.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_role_policy" "ecr_and_logs" {
  name = "devops-web-server-${var.environment}-ecr-logs"
  role = aws_iam_role.ec2_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["ecr:GetAuthorizationToken"]
        Resource = "*"
      },
      {
        Effect = "Allow"
        Action = [
          "ecr:BatchCheckLayerAvailability",
          "ecr:GetDownloadUrlForLayer",
          "ecr:BatchGetImage"
        ]
        Resource = aws_ecr_repository.app_repo.arn
      },
      {
        Effect = "Allow"
        Action = [
          "logs:CreateLogStream",
          "logs:PutLogEvents"
        ]
        Resource = "${aws_cloudwatch_log_group.app_logs.arn}:*"
      }
    ]
  })
}

resource "aws_iam_instance_profile" "ec2_profile" {
  name = "devops-web-server-${var.environment}-profile"
  role = aws_iam_role.ec2_role.name
}

# 5. EC2 instance running Docker + the app container
resource "aws_instance" "app_host" {
  ami                         = data.aws_ami.al2023.id
  instance_type               = var.instance_type
  subnet_id                   = data.aws_subnets.default.ids[0]
  vpc_security_group_ids      = [aws_security_group.app_sg.id]
  iam_instance_profile        = aws_iam_instance_profile.ec2_profile.name
  associate_public_ip_address = true

  user_data = templatefile("${path.module}/user_data.sh.tpl", {
    aws_region     = var.aws_region
    ecr_repo_url   = aws_ecr_repository.app_repo.repository_url
    app_image_tag  = var.app_image_tag
    app_port       = var.app_port
    environment    = var.environment
    log_group_name = aws_cloudwatch_log_group.app_logs.name
  })

  tags = {
    Name = "devops-web-server-${var.environment}"
  }
}
