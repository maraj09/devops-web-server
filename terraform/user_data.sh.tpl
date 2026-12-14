#!/usr/bin/env bash
set -euo pipefail

dnf update -y
dnf install -y docker
systemctl enable docker
systemctl start docker

# Log into ECR using the EC2 IAM instance profile (no static AWS keys)
REGISTRY=$(echo "${ecr_repo_url}" | cut -d/ -f1)
aws ecr get-login-password --region "${aws_region}" | docker login --username AWS --password-stdin "$REGISTRY"

IMAGE="${ecr_repo_url}:${app_image_tag}"

# Start container if the initial tag is in ECR; otherwise CI/CD deploys on next push
if docker pull "$IMAGE"; then
  docker run -d \
    --name devops-web-server \
    --restart unless-stopped \
    -p "${app_port}:${app_port}" \
    -e PORT="${app_port}" \
    -e LOG_LEVEL="info" \
    -e ENVIRONMENT="${environment}" \
    -e APP_VERSION="${app_image_tag}" \
    --log-driver=awslogs \
    --log-opt awslogs-region="${aws_region}" \
    --log-opt awslogs-group="${log_group_name}" \
    "$IMAGE"
fi
