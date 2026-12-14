# DevOps Web Server

A small Go web service built and wired up end-to-end: containerization, GitHub Actions CI/CD, Terraform on AWS, local Kubernetes manifests, Prometheus/Grafana/Loki observability, and a Bash health check script.

## What's in Here

- `main.go`, `middleware.go`, `prometheus-metrics.go`, `main_test.go` — Go HTTP server (`/`, `/health`, `/metrics`), JSON logs to stdout, env var config, `SIGTERM` shutdown, and unit tests
- `Dockerfile`, `.dockerignore`, `docker-compose.yml` — multi-stage Alpine build and local compose setup
- `.github/workflows/` — PR checks (`pr-checks.yml`) and `main` build + deploy (`deploy.yml`)
- `terraform/` — EC2, ECR, Security Group, IAM instance profile, CloudWatch logs, S3 remote state
- `k8s/` — Deployment, Service, Ingress, ConfigMap, Secret template, HPA
- `docker-compose.monitoring.yml` & `monitoring/` — Prometheus, Grafana, Loki, Alloy, Node Exporter, cAdvisor
- `scripts/` — `system_health.sh`, systemd service/timer, and cron entry

---

## Architecture

### Code to EC2 (CI/CD)

```mermaid
flowchart LR
    Dev["Commit / PR"] --> PR["PR Workflow: gofmt, go vet, golangci-lint, go test, hadolint, shellcheck, Trivy"]
    Dev --> Main["Push to main"]
    Main --> OIDC["GitHub OIDC -> AWS IAM Role"]
    OIDC --> Build["Build amd64 + arm64 Image"]
    Build --> ECR["Push sha + SemVer to ECR"]
    ECR --> SSM["AWS SSM Run Command on EC2"]
    SSM --> Health{"/health check"}
    Health -- "200 OK" --> Done["Deployed"]
    Health -- "Fail" --> Rollback["Start Previous Image"]
```

### Kubernetes & Observability

```mermaid
flowchart LR
    User["User"] --> Ing["Ingress / port-forward"] --> Svc["Service :80 -> :8080"] --> Pods["2+ Pods (non-root, read-only FS, HPA)"]
    App["Go App (:8080 /metrics & JSON stdout)"] --> Prom["Prometheus (15d)"]
    NE["Node Exporter"] --> Prom
    CA["cAdvisor"] --> Prom
    App --> Alloy["Grafana Alloy"] --> Loki["Loki (7d)"]
    Prom --> Graf["Grafana (:3000)"]
    Loki --> Graf
```

---

## Prerequisites

- Go `1.27+`
- Docker & Docker Compose v2
- Needed only if you run the cloud/cluster steps: Terraform `>= 1.6`, AWS CLI, `kubectl`, `kind` (or `minikube`), `hadolint`, `shellcheck`, `trivy`

---

## Running Locally

### 1. App Only

```bash
docker compose up -d --build
curl http://localhost:8080/
curl http://localhost:8080/health
curl http://localhost:8080/metrics
```

Check the final image size after building:
```bash
docker images devops-web-server
```
> With a static Go binary (`CGO_ENABLED=0`) on `alpine:3.21`, the image comes out around **15–20 MB** (update this note with your exact `docker images` output after building on your machine).

### 2. App + Full Monitoring & Logging Stack

1. Copy `.env.example` to `.env` and change the Grafana password:
   ```bash
   cp .env.example .env
   ```
2. Start the app together with Prometheus, Grafana, Loki, Alloy, Node Exporter, and cAdvisor:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.monitoring.yml up -d --build
   ```
3. Open Grafana at `http://localhost:3000` and sign in with `GF_ADMIN_USER` / `GF_ADMIN_PASSWORD` from `.env`.
   - Only Grafana (`3000`) and the app (`8080`) are exposed on the host; everything else communicates internally over `devops-net`.
4. Under **Dashboards -> DevOps Assessment**, you'll find 3 provisioned dashboards:
   - **Application Overview & Logs** (`monitoring/grafana/dashboards/application.json`)
   - **Host Metrics (Node Exporter)** (`monitoring/grafana/dashboards/host.json`)
   - **Container Metrics (cAdvisor)** (`monitoring/grafana/dashboards/containers.json`)

To tear down the local stack and volumes:
```bash
docker compose -f docker-compose.yml -f docker-compose.monitoring.yml down -v
```

---

## Tests, Health Script, Terraform & Kubernetes

### Unit Tests

```bash
go test -v -race -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

### Linux Health Script (`scripts/system_health.sh`)

```bash
./scripts/system_health.sh --help
./scripts/system_health.sh --disk 80 --cpu 90 --mem 85
./scripts/system_health.sh --json
```

- Logs to `health_log.txt` and rotates at 1 MiB (`.1`, `.2`, `.3`).
- Exit codes: `0` = healthy, `1` = warning, `2` = critical (`>= 95%` or `threshold + 10%`).
- Schedule every 5 minutes via cron (`crontab scripts/system-health.cron`) or systemd:
  ```bash
  sudo cp scripts/system_health.sh /usr/local/bin/system_health.sh
  sudo cp scripts/system-health.service scripts/system-health.timer /etc/systemd/system/
  sudo systemctl enable --now system-health.timer
  ```

### Terraform (AWS)

1. Create an S3 bucket and DynamoDB table (partition key `LockID`) once in AWS for state + locking.
2. Run for staging (swap in `environments/production.tfvars` for prod):
   ```bash
   cd terraform
   terraform init \
     -backend-config="bucket=YOUR_STATE_BUCKET" \
     -backend-config="key=devops-web-server/staging/terraform.tfstate" \
     -backend-config="region=us-east-1" \
     -backend-config="dynamodb_table=YOUR_LOCK_TABLE"

   terraform plan -var-file=environments/staging.tfvars
   terraform apply -var-file=environments/staging.tfvars
   ```
3. Destroy when done testing so you don't get billed:
   ```bash
   terraform destroy -var-file=environments/staging.tfvars
   ```

### Kubernetes (`kind` / `minikube`)

```bash
# Build & load image into kind
docker build -t devops-web-server:1.0.0 .
kind load docker-image devops-web-server:1.0.0

# Create namespace and secret (never commit real secrets to Git)
kubectl apply -f k8s/namespace.yaml
kubectl -n devops-web-server create secret generic app-secrets \
  --from-literal=API_KEY="local-dev-secret"

# Apply manifests and check status
kubectl apply -f k8s/
kubectl -n devops-web-server get pods,svc,ingress,hpa

# Port-forward if you don't have an Ingress controller running
kubectl -n devops-web-server port-forward svc/devops-web-server 8080:80
```

**Zero-downtime rolling update & rollback test:**
Because `k8s/deployment.yaml` sets `maxUnavailable: 0` and uses a `/health` readiness probe, Kubernetes waits until the new pod is healthy before terminating an old pod.
```bash
docker build -t devops-web-server:1.0.1 .
kind load docker-image devops-web-server:1.0.1

kubectl -n devops-web-server set image deployment/devops-web-server app=devops-web-server:1.0.1
kubectl -n devops-web-server rollout status deployment/devops-web-server

kubectl -n devops-web-server rollout undo deployment/devops-web-server
kubectl -n devops-web-server rollout status deployment/devops-web-server
```

**What changes on production EKS?**
- Replace local NGINX Ingress (`devops-app.local`) with the **AWS Load Balancer Controller** (ALB + ACM HTTPS).
- Sync secrets from **AWS Secrets Manager** using External Secrets Operator instead of `kubectl create secret`.
- Add **Karpenter** or **Cluster Autoscaler** so worker nodes scale when HPA adds pods.
- Use **IRSA** (IAM Roles for Service Accounts) so pods get AWS access without sharing node-wide IAM permissions.

---

## CI/CD Secrets & Variables

Set these in GitHub **Settings -> Secrets and variables -> Actions**:

| Kind | Name | What it is |
| :--- | :--- | :--- |
| Secret | `AWS_ROLE_ARN` | IAM Role ARN that trusts GitHub OIDC (`token.actions.githubusercontent.com`) for ECR push + SSM |
| Secret | `EC2_INSTANCE_ID` | EC2 instance ID from `terraform output instance_id` |
| Variable | `AWS_REGION` | AWS region (default `us-east-1`) |
| Variable | `ECR_REPOSITORY` | ECR repo name (default `devops-web-server-production`) |
| Variable | `DEPLOY_ENVIRONMENT` | Value passed as `ENVIRONMENT` (default `production`) |
| Variable | `CLOUDWATCH_LOG_GROUP` | Log group name (default `/devops-web-server/production`) |

---

## Observability Notes

- **Loki label cardinality:** In `monitoring/alloy/config.alloy`, Alloy parses the JSON logs and only promotes `level` (plus `service`/`container`) to Loki labels. Keeping `path` and `status` in the JSON body (queried via `| json`) prevents random 404 URLs from creating thousands of Loki index streams.
- **Alert rules (`monitoring/prometheus/alerts.yml`):**
  - `AppInstanceDown` (`1m`): Confirms 4 failed 15s scrapes so a quick restart doesn't page.
  - `HighHttpErrorRate` (`> 5%` for `2m`): Ignores occasional 404 noise, catches real broken deploys.
  - `HostDiskUsageHigh` (`> 80%` for `5m`): Leaves 20% space to clean logs before the disk locks up.
  - `ContainerMemoryNearLimit` (`> 85%` for `3m`): Warns before Linux OOMKiller kills the container.
- **Node Exporter & cAdvisor mounts:** Node Exporter mounts `/proc`, `/sys`, and `/` read-only (`:ro`) to read host CPU/RAM/disk stats. cAdvisor mounts `/`, `/var/run`, `/sys`, `/var/lib/docker/`, and `/dev/disk/` (`:ro`) with `privileged: true` to read container cgroups and disk usage.

### Troubleshooting Walkthrough: Error Spike on the Application Dashboard

1. Check **HTTP Error Rate** and **HTTP Request Rate** on *Application Overview & Logs* to see whether the spike is `4xx` or `5xx` and which route is failing.
2. Look right next to it at the **Application Logs (Loki)** panel and filter `{service="app", level=~"WARN|ERROR"} | json` to read the exact failing paths and messages.
3. If it's `5xx` or latency (`p95`) jumped too, check the **Container Metrics** and **Host Metrics** dashboards to see if the app container hit its 128 MB memory limit or host CPU/disk spiked.

> **Screenshots / Run Outputs (add after running locally and in AWS):**
> - `docs/screenshots/grafana-application.png`
> - `docs/screenshots/grafana-host.png`
> - `docs/screenshots/grafana-containers.png`
> - `docs/screenshots/ci-deploy.png`
> - `docs/screenshots/terraform-apply.png`
> - `docs/screenshots/k8s-rollout.png`

---

## Design Decisions

- **Alpine vs Distroless:** Picked `alpine:3.21` because BusyBox `wget` is already included for `HEALTHCHECK` without needing extra Go CLI flags, and the image is still tiny (~15–20 MB) and runs as non-root `appuser`.
- **EC2 vs ECS vs EKS:** Used EC2 in Terraform because it stays inside the AWS Free Tier (`t3.micro`) and makes IAM instance profiles and CloudWatch logs straightforward. For multiple services in production, ECS Fargate or EKS would be less OS maintenance.
- **Image tagging:** Every `main` build pushes both `sha-<short>` (exact commit) and `v1.0.<run_number>`, avoiding mutable `latest` tags.
- **Secrets:** No secrets committed to Git — CI uses OIDC, EC2 uses an IAM instance profile, Grafana reads `.env`, and Kubernetes uses `kubectl create secret`.

---

## Deployment & Rollback Strategy

- **EC2:** `deploy.yml` pushes the new image to ECR, saves the currently running image name (`OLD_IMG`) on EC2 via SSM, starts the new container, waits 5s, and hits `http://127.0.0.1:8080/health`. If the health check fails, it removes the bad container and starts `OLD_IMG` again.
- **Kubernetes:** Uses `RollingUpdate` (`maxUnavailable: 0`, `maxSurge: 1`) gated by the `/health` readiness probe, and rolls back with `kubectl -n devops-web-server rollout undo deployment/devops-web-server`.

---

## Security Considerations

- **No static AWS keys:** GitHub Actions uses OIDC (`AWS_ROLE_ARN`); EC2 uses an IAM instance profile scoped to one ECR repo and one CloudWatch log group.
- **Minimal network exposure:** AWS Security Group only opens port `8080` (no SSH port `22`; deploys go through SSM). Locally only Grafana (`3000`) and the app (`8080`) are exposed.
- **Containers & PR gates:** App runs non-root (`UID 10001`), K8s uses `readOnlyRootFilesystem: true`, and PRs fail on `CRITICAL` Trivy CVEs, Hadolint issues, or ShellCheck warnings.

---

## Rough Monthly AWS Cost Estimate (`us-east-1`)

| Resource | Notes | Est. / Month |
| :--- | :--- | :--- |
| EC2 (`t3.micro` or `t3.small`) | 1 instance | ~$7.50 – $15.20 |
| EBS (`gp3` 20 GiB) | Root disk | ~$1.60 |
| ECR + CloudWatch Logs + S3 state | Small image, ~1–2 GB logs | ~$1.15 |
| Data transfer | Light HTTP traffic | ~$0.90 |
| **Total** | | **~$11 – $19 / mo** |

---

## What I Would Improve With More Time

- Put an **ALB with HTTPS (ACM)** in front of EC2 instead of exposing port `8080` directly.
- Hook **Alertmanager** up to Slack or Discord for alert notifications.
- Turn `k8s/` into a **Helm chart** with separate `values-staging.yaml` and `values-production.yaml`.

---

## Note on AI Tools

I used AI assistance to help draft boilerplate configs (Terraform, GitHub Actions YAML, Grafana dashboard JSON, and README structure) and double-check edge cases. I reviewed the Go code, tests, and Bash script line by line and tested what could run locally so I understand and can explain every part.
