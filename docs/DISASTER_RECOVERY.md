# VendorShield — Disaster Recovery Runbook

**Last reviewed:** March 2026  
**RTO target:** 4 hours (production), 24 hours (staging)  
**RPO target:** 1 hour (production — RDS automated backups every hour)

---

## 1. Severity classification

| Severity | Definition                                                    | Response SLA |
|----------|---------------------------------------------------------------|--------------|
| P1       | Complete API unavailability or data corruption                | 30 min       |
| P2       | Degraded scoring / stale data > 2 h, partial unavailability  | 2 h          |
| P3       | Single component failure with automatic fallback active       | 8 h          |
| P4       | Non-production or cosmetic issue                              | 48 h         |

---

## 2. Architecture failure domains

```
┌──────────────────┐    ┌──────────────────┐    ┌──────────────────┐
│  ALB (multi-AZ)  │    │  ECS Fargate     │    │  Lambda crawlers │
│  Auto-fails over │    │  2+ tasks, 2 AZs │    │  independent     │
└────────┬─────────┘    └────────┬─────────┘    └────────┬─────────┘
         │                       │                        │
         ▼                       ▼                        ▼
┌──────────────────┐    ┌──────────────────┐    ┌──────────────────┐
│  RDS Multi-AZ    │    │  ElastiCache     │    │  S3 (11 9s)      │
│  Auto-failover   │    │  2 nodes         │    │  crawler state   │
│  ~60 s           │    │                  │    │                  │
└──────────────────┘    └──────────────────┘    └──────────────────┘
         │
         ▼
┌──────────────────┐
│  ClickHouse EC2  │   ← Single point of failure (see §7)
│  r6i.2xlarge     │
│  daily snapshot  │
└──────────────────┘
```

---

## 3. Runbook: API is down (P1)

### 3.1 Check ECS service health

```bash
# Check task count and recent events
aws ecs describe-services \
  --cluster vendorshield-production-cluster \
  --services vendorshield-api \
  --query 'services[0].{desired:desiredCount,running:runningCount,events:events[:5]}'

# Check failing tasks
aws ecs list-tasks \
  --cluster vendorshield-production-cluster \
  --service-name vendorshield-api \
  --desired-status STOPPED \
  --query 'taskArns' | \
  xargs aws ecs describe-tasks \
    --cluster vendorshield-production-cluster \
    --tasks \
  --query 'tasks[].{task:taskArn,stopped:stoppedReason,exit:containers[0].exitCode}'
```

### 3.2 Check ALB target health

```bash
TG_ARN=$(aws elbv2 describe-target-groups \
  --names vendorshield-api-tg \
  --query 'TargetGroups[0].TargetGroupArn' --output text)

aws elbv2 describe-target-health --target-group-arn "$TG_ARN"
```

### 3.3 Force new deployment (resolves stale tasks)

```bash
aws ecs update-service \
  --cluster vendorshield-production-cluster \
  --service vendorshield-api \
  --force-new-deployment

aws ecs wait services-stable \
  --cluster vendorshield-production-cluster \
  --services vendorshield-api
```

### 3.4 Roll back to previous task definition

```bash
# List recent task definitions
aws ecs list-task-definitions \
  --family-prefix vendorshield-api \
  --sort DESC \
  --query 'taskDefinitionArns[:5]'

# Roll back to N-1
PREV_TASK_DEF="vendorshield-api:$(( $(aws ecs describe-task-definition \
  --task-definition vendorshield-api \
  --query 'taskDefinition.revision' --output text) - 1 ))"

aws ecs update-service \
  --cluster vendorshield-production-cluster \
  --service vendorshield-api \
  --task-definition "$PREV_TASK_DEF"
```

---

## 4. Runbook: RDS PostgreSQL failure (P1)

RDS Multi-AZ performs automatic failover in ~60 seconds. The DNS endpoint
(`vendorshield-postgres.xxx.us-east-1.rds.amazonaws.com`) automatically
resolves to the new primary after failover.

**If automatic failover does not occur within 5 minutes:**

```bash
# Force failover to standby
aws rds reboot-db-instance \
  --db-instance-identifier vendorshield-postgres \
  --force-failover
```

**Point-in-time restore (RPO ≤ 5 min for automated backup window):**

```bash
# Find the latest restorable time
aws rds describe-db-instances \
  --db-instance-identifier vendorshield-postgres \
  --query 'DBInstances[0].LatestRestorableTime'

# Restore to new instance
aws rds restore-db-instance-to-point-in-time \
  --source-db-instance-identifier vendorshield-postgres \
  --target-db-instance-identifier vendorshield-postgres-restored \
  --restore-time 2026-03-10T08:00:00Z \
  --db-instance-class db.r6g.large \
  --multi-az

# Update SSM Parameter Store with new endpoint
# Update ECS service to force task restart with new DATABASE_URL
```

---

## 5. Runbook: Redis / ElastiCache failure (P2)

VendorShield degrades gracefully on Redis failure:
- Rate limiter fails open (allows all requests)
- Cache misses fall through to PostgreSQL/ClickHouse (expect 3–10× latency spike)
- Score worker queue pauses until Redis recovers

ElastiCache automatic failover promotes replica in < 60 seconds.

```bash
# Check replication group status
aws elasticache describe-replication-groups \
  --replication-group-id vendorshield-redis \
  --query 'ReplicationGroups[0].{status:Status,nodes:NodeGroups[0].NodeGroupMembers}'
```

**Manual failover to replica:**

```bash
aws elasticache test-failover \
  --replication-group-id vendorshield-redis \
  --node-group-id 0001
```

---

## 6. Runbook: ClickHouse failure (P2)

ClickHouse runs on a single `r6i.2xlarge` EC2 instance. This is the
**only single point of failure** in the architecture.

**Mitigation in place:**
- Daily EBS snapshot via Data Lifecycle Manager
- Degraded mode: API returns cached scores from Redis; live scoring paused

**Recovery from EBS snapshot:**

```bash
# Find most recent snapshot
SNAP_ID=$(aws ec2 describe-snapshots \
  --filters Name=tag:Name,Values=vendorshield-clickhouse-* \
  --query 'sort_by(Snapshots, &StartTime)[-1].SnapshotId' \
  --output text)

# Create new volume from snapshot
aws ec2 create-volume \
  --snapshot-id "$SNAP_ID" \
  --availability-zone us-east-1a \
  --volume-type gp3 \
  --iops 3000 \
  --throughput 125

# Attach to new or existing EC2 instance, mount at /var/lib/clickhouse
# Start ClickHouse: systemctl start clickhouse-server
```

**Planned improvement (Q2 2026):** Migrate to ClickHouse Cloud or add a
replica instance. ADR-007 tracks this decision.

---

## 7. Runbook: Lambda crawler failure (P3)

Each crawler failure is independent. Check CloudWatch Logs and EventBridge
rule status.

```bash
# Check recent Lambda invocation errors
aws logs filter-log-events \
  --log-group-name /aws/lambda/vendorshield-nvd-crawler \
  --filter-pattern "ERROR" \
  --start-time $(date -d '2 hours ago' +%s000) \
  --query 'events[].message'

# Manually trigger a crawler
aws lambda invoke \
  --function-name vendorshield-nvd-crawler \
  --invocation-type RequestResponse \
  /tmp/response.json && cat /tmp/response.json
```

---

## 8. Runbook: Score worker queue backing up (P3)

The score worker consumes from `vs:queue:score_recompute`. Check queue depth:

```bash
# Queue depth (via Redis CLI through SSM Session Manager)
aws ssm start-session --target INSTANCE_ID

# Once connected:
redis-cli -u "$REDIS_URL" LLEN vs:queue:score_recompute
redis-cli -u "$REDIS_URL" LLEN vs:queue:score_recompute:dlq
```

If the DLQ is growing, inspect the dead-letter items:

```bash
redis-cli -u "$REDIS_URL" LRANGE vs:queue:score_recompute:dlq 0 4
```

Scale up the score worker ECS service to increase throughput:

```bash
aws ecs update-service \
  --cluster vendorshield-production-cluster \
  --service vendorshield-score-worker \
  --desired-count 4
```

---

## 9. Backup verification schedule

| Asset               | Backup mechanism           | Verify frequency | Owner     |
|---------------------|----------------------------|------------------|-----------|
| RDS PostgreSQL      | Automated daily snapshot   | Monthly          | Infra     |
| ClickHouse (EBS)    | DLM daily snapshot         | Monthly          | Infra     |
| S3 crawler state    | Versioning enabled         | Quarterly        | Infra     |
| Terraform state     | S3 + DynamoDB locking      | Quarterly        | Infra     |

---

## 10. Post-incident checklist

- [ ] Timeline documented in incident ticket
- [ ] Root cause identified
- [ ] Contributing factors listed
- [ ] Action items with owners and due dates
- [ ] Runbook updated if steps were wrong/missing
- [ ] Stakeholders notified of resolution
- [ ] Metrics reviewed: was alert SLA breached?
