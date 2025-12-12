# VendorShield — Production Deployment Guide

This document describes how to deploy the VendorShield platform to AWS using
ECS Fargate (API), Lambda (crawlers), ClickHouse on EC2, ElastiCache (Redis),
RDS PostgreSQL, and S3.

---

## Architecture overview

```
Internet
   │
   ▼
[ALB] ──────────────────────────────────────────────────────────┐
   │                                                            │
   ▼                                                            │
[ECS Fargate — API]                                             │
   │  vendorshield/api:latest                                   │
   ├── /api/v1/vendors, /scores, /alerts                        │
   └── /api/v1/ingest  ←── [Lambda crawlers] (HMAC-signed)     │
                                                                │
[RDS PostgreSQL 16]          [ClickHouse on EC2]               │
[ElastiCache Redis 7]        [S3 — crawler state / breach IDs] │
└──────────────────────────────────────────────────────────────-┘
```

---

## Prerequisites

| Tool          | Version   |
|---------------|-----------|
| AWS CLI       | ≥ 2.15    |
| Terraform     | ≥ 1.7     |
| Docker        | ≥ 25      |
| Go            | 1.22      |
| Node.js       | 20 LTS    |

AWS credentials must have permissions for ECS, ECR, RDS, ElastiCache,
Lambda, IAM, S3, SSM, EventBridge, and CloudWatch.

---

## 1. Build and push Docker images

### API image

```bash
# Set variables
export AWS_ACCOUNT_ID=$(aws sts get-caller-identity --query Account --output text)
export AWS_REGION=us-east-1
export ECR_REPO="${AWS_ACCOUNT_ID}.dkr.ecr.${AWS_REGION}.amazonaws.com/vendorshield-api"
export GIT_SHA=$(git rev-parse --short HEAD)

# Authenticate with ECR
aws ecr get-login-password --region $AWS_REGION \
  | docker login --username AWS --password-stdin "${AWS_ACCOUNT_ID}.dkr.ecr.${AWS_REGION}.amazonaws.com"

# Build and push
docker build \
  -f backend/Dockerfile \
  --build-arg VERSION=${GIT_SHA} \
  --build-arg BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ) \
  -t "${ECR_REPO}:${GIT_SHA}" \
  -t "${ECR_REPO}:latest" \
  backend/

docker push "${ECR_REPO}:${GIT_SHA}"
docker push "${ECR_REPO}:latest"
```

### Frontend image

```bash
export FRONTEND_REPO="${AWS_ACCOUNT_ID}.dkr.ecr.${AWS_REGION}.amazonaws.com/vendorshield-frontend"

docker build \
  -f frontend/Dockerfile \
  --build-arg VITE_API_BASE_URL=https://api.vendorshield.example.com \
  -t "${FRONTEND_REPO}:${GIT_SHA}" \
  -t "${FRONTEND_REPO}:latest" \
  frontend/

docker push "${FRONTEND_REPO}:${GIT_SHA}"
docker push "${FRONTEND_REPO}:latest"
```

---

## 2. Database setup

### PostgreSQL (RDS)

```sql
-- Run migrations via golang-migrate
migrate \
  -path backend/migrations/postgres \
  -database "${DATABASE_URL}" \
  up
```

For initial admin user setup, the seed migration (`000002`) inserts a
placeholder admin with a bcrypt-hashed temporary password. **Change it
immediately** via the API or directly in the database:

```sql
UPDATE users
SET password_hash = '<new bcrypt hash>'
WHERE email = 'admin@vendorshield.local';
```

### ClickHouse (EC2)

```sql
-- Run ClickHouse migrations
migrate \
  -path backend/migrations/clickhouse \
  -database "clickhouse://localhost:9000/vendorshield?x-multi-statement=true" \
  up
```

Recommended EC2 instance: `r6i.2xlarge` (64 GB RAM) with GP3 EBS at 3000 IOPS.
Enable [ClickHouse keeper](https://clickhouse.com/docs/en/guides/sre/keeper/clickhouse-keeper)
for replication in production.

---

## 3. Environment variables (ECS Task Definition)

Store all secrets in AWS SSM Parameter Store as SecureString, then reference
them in the ECS task definition via `valueFrom`.

| Parameter name                       | Type         | Required |
|--------------------------------------|--------------|----------|
| `/vendorshield/prod/DATABASE_URL`    | SecureString | Yes      |
| `/vendorshield/prod/CLICKHOUSE_DSN`  | SecureString | Yes      |
| `/vendorshield/prod/REDIS_URL`       | SecureString | Yes      |
| `/vendorshield/prod/API_SECRET`      | SecureString | Yes      |
| `/vendorshield/prod/CRAWLER_INGEST_SECRET` | SecureString | Yes |
| `/vendorshield/prod/NVD_API_KEY`     | SecureString | No       |
| `/vendorshield/prod/SLACK_WEBHOOK_URL` | SecureString | No     |

Non-secret variables (e.g., `APP_ENV=production`, `LOG_LEVEL=info`,
`API_PORT=8080`) can be set as plain environment in the task definition.

---

## 4. ECS Fargate task definition (excerpt)

```json
{
  "family": "vendorshield-api",
  "networkMode": "awsvpc",
  "requiresCompatibilities": ["FARGATE"],
  "cpu": "512",
  "memory": "1024",
  "containerDefinitions": [
    {
      "name": "api",
      "image": "<ECR_REPO>:latest",
      "portMappings": [{"containerPort": 8080}],
      "secrets": [
        {"name": "DATABASE_URL",     "valueFrom": "/vendorshield/prod/DATABASE_URL"},
        {"name": "CLICKHOUSE_DSN",   "valueFrom": "/vendorshield/prod/CLICKHOUSE_DSN"},
        {"name": "REDIS_URL",        "valueFrom": "/vendorshield/prod/REDIS_URL"},
        {"name": "API_SECRET",       "valueFrom": "/vendorshield/prod/API_SECRET"},
        {"name": "CRAWLER_INGEST_SECRET", "valueFrom": "/vendorshield/prod/CRAWLER_INGEST_SECRET"}
      ],
      "environment": [
        {"name": "APP_ENV",   "value": "production"},
        {"name": "LOG_LEVEL", "value": "info"}
      ],
      "logConfiguration": {
        "logDriver": "awslogs",
        "options": {
          "awslogs-group": "/ecs/vendorshield-api",
          "awslogs-region": "us-east-1",
          "awslogs-stream-prefix": "api"
        }
      },
      "healthCheck": {
        "command": ["CMD-SHELL", "curl -f http://localhost:8080/api/v1/health || exit 1"],
        "interval": 30,
        "timeout": 5,
        "retries": 3,
        "startPeriod": 15
      }
    }
  ]
}
```

---

## 5. Lambda crawler deployment

Each crawler is packaged as a zip with its Python dependencies:

```bash
cd crawlers/nvd
pip install -r requirements.txt -t ./dist/
cp handler.py ./dist/
cp -r ../lib ./dist/lib/
cd dist && zip -r ../nvd-crawler.zip . && cd ..

aws lambda update-function-code \
  --function-name vendorshield-nvd-crawler \
  --zip-file fileb://nvd-crawler.zip \
  --region us-east-1
```

Lambda event schedule (EventBridge):

| Crawler | Schedule    | Description                          |
|---------|-------------|--------------------------------------|
| NVD     | `rate(6 hours)` | Poll NVD CVE 2.0 API             |
| SSL     | `rate(1 day)`   | Check SSL cert validity/expiry   |
| DNS     | `rate(1 hour)`  | Check DNS record changes         |
| Breach  | `rate(12 hours)`| Poll HIBP + breach RSS feeds     |

---

## 6. Health checks and runbooks

### Liveness check

```
GET /api/v1/health
→ 200 OK {"status":"ok","version":"..."}
```

### Readiness check

```
GET /api/v1/ready
→ 200 OK {"postgres":"ok","redis":"ok"}
→ 503 if any dependency is down
```

### Common runbook: high risk score alert flood

1. Check ClickHouse for the triggering vendor's recent scan results:
   ```sql
   SELECT * FROM scan_results
   WHERE vendor_id = '<uuid>'
   ORDER BY scanned_at DESC
   LIMIT 20;
   ```
2. If caused by a false-positive NVD match, update vendor product keywords
   in SSM: `/vendorshield/vendors`.
3. Temporarily disable the alert policy via `PUT /api/v1/alerts/policies/{id}`
   with `{"is_enabled": false}`.

---

## 7. Rolling deployments

ECS uses rolling updates with a minimum healthy percent of 100% and maximum
of 200%. To deploy:

```bash
aws ecs update-service \
  --cluster vendorshield-prod \
  --service vendorshield-api \
  --force-new-deployment \
  --region us-east-1
```

Monitor with:

```bash
aws ecs wait services-stable \
  --cluster vendorshield-prod \
  --services vendorshield-api
```

---

## 8. Monitoring

- **CloudWatch**: ECS task CPU/memory, ALB 5xx rates, Lambda errors
- **ClickHouse system tables**: `system.query_log` for slow queries
- **Redis**: `INFO stats` for eviction rate and keyspace hits
- **Structured logs**: JSON logs from zap, searchable in CloudWatch Insights

Key CloudWatch alarms to configure:
- ECS CPU > 80% for 5 min → scale out
- ALB HTTP 5xx rate > 1% → PagerDuty page
- Lambda error rate > 5% → Slack alert
- RDS FreeStorageSpace < 10 GB → Slack alert
