#!/usr/bin/env bash
# restore-clickhouse.sh — Semi-automated ClickHouse restore from EBS snapshot
#
# Usage:
#   ./scripts/restore-clickhouse.sh \
#     --snapshot-id snap-0abc123def456 \
#     --instance-id i-0123456789abcdef0 \
#     --availability-zone us-east-1a \
#     --dry-run
#
# What this script does:
#   1. Optionally find the most recent ClickHouse EBS snapshot (if --snapshot-id not provided)
#   2. Create a new EBS volume from the snapshot
#   3. Detach the current /dev/xvdb volume from the ClickHouse EC2 instance
#   4. Attach the new volume
#   5. Wait for volume attachment
#   6. Print mount + ClickHouse restart instructions
#
# The script intentionally stops BEFORE:
#   - Unmounting the filesystem (requires SSH/SSM session — documented below)
#   - Restarting ClickHouse (requires SSH/SSM session)
#
# These steps require a human in the loop as they involve stopping the service.
# See docs/DISASTER_RECOVERY.md §6 for the full runbook.
#
# Prerequisites:
#   - AWS CLI v2 configured with permissions:
#       ec2:DescribeSnapshots, ec2:CreateVolume, ec2:DetachVolume, ec2:AttachVolume
#       ec2:DescribeVolumes, ec2:DescribeInstances
#   - jq installed locally

set -euo pipefail

# ── Defaults ──────────────────────────────────────────────────────────────────

SNAPSHOT_ID=""
INSTANCE_ID=""
AVAILABILITY_ZONE="us-east-1a"
DEVICE_NAME="/dev/xvdb"
VOLUME_TYPE="gp3"
IOPS=3000
THROUGHPUT=125
DRY_RUN=false
REGION="${AWS_REGION:-us-east-1}"

# ── Argument parsing ──────────────────────────────────────────────────────────

while [[ $# -gt 0 ]]; do
    case $1 in
        --snapshot-id)   SNAPSHOT_ID="$2";       shift 2 ;;
        --instance-id)   INSTANCE_ID="$2";       shift 2 ;;
        --az|--availability-zone) AVAILABILITY_ZONE="$2"; shift 2 ;;
        --device)        DEVICE_NAME="$2";       shift 2 ;;
        --dry-run)       DRY_RUN=true;           shift   ;;
        --region)        REGION="$2";            shift 2 ;;
        *) echo "Unknown argument: $1"; exit 1 ;;
    esac
done

if [[ -z "$INSTANCE_ID" ]]; then
    echo "ERROR: --instance-id is required"
    exit 1
fi

log() { echo "[$(date -u +%H:%M:%S)] $*"; }
dryrun() {
    if [[ "$DRY_RUN" == "true" ]]; then
        echo "[DRY RUN] Would run: $*"
    else
        "$@"
    fi
}

# ── Step 1: Find most recent snapshot if not provided ─────────────────────────

if [[ -z "$SNAPSHOT_ID" ]]; then
    log "No --snapshot-id provided. Finding most recent ClickHouse snapshot..."

    SNAPSHOT_ID=$(aws ec2 describe-snapshots \
        --region "$REGION" \
        --filters "Name=tag:Name,Values=vendorshield-clickhouse-*" \
                  "Name=status,Values=completed" \
        --query "sort_by(Snapshots, &StartTime)[-1].SnapshotId" \
        --output text)

    if [[ -z "$SNAPSHOT_ID" || "$SNAPSHOT_ID" == "None" ]]; then
        echo "ERROR: No completed ClickHouse snapshots found"
        echo "Check that the DLM policy is creating snapshots with tag Name=vendorshield-clickhouse-*"
        exit 1
    fi

    SNAP_TIME=$(aws ec2 describe-snapshots \
        --region "$REGION" \
        --snapshot-ids "$SNAPSHOT_ID" \
        --query "Snapshots[0].StartTime" --output text)

    log "Found snapshot: $SNAPSHOT_ID (created $SNAP_TIME)"
fi

# ── Step 2: Get current attached volume ID ────────────────────────────────────

log "Getting current volume attached at $DEVICE_NAME on $INSTANCE_ID..."

CURRENT_VOLUME=$(aws ec2 describe-instances \
    --region "$REGION" \
    --instance-ids "$INSTANCE_ID" \
    --query "Reservations[0].Instances[0].BlockDeviceMappings[?DeviceName=='$DEVICE_NAME'].Ebs.VolumeId" \
    --output text)

if [[ -z "$CURRENT_VOLUME" || "$CURRENT_VOLUME" == "None" ]]; then
    log "WARNING: No volume found at $DEVICE_NAME. Proceeding without detach step."
    CURRENT_VOLUME=""
fi

log "Current volume at $DEVICE_NAME: ${CURRENT_VOLUME:-none}"

# ── Step 3: Create new volume from snapshot ───────────────────────────────────

log "Creating new $VOLUME_TYPE volume from snapshot $SNAPSHOT_ID in $AVAILABILITY_ZONE..."

if [[ "$DRY_RUN" != "true" ]]; then
    NEW_VOLUME=$(aws ec2 create-volume \
        --region "$REGION" \
        --snapshot-id "$SNAPSHOT_ID" \
        --availability-zone "$AVAILABILITY_ZONE" \
        --volume-type "$VOLUME_TYPE" \
        --iops "$IOPS" \
        --throughput "$THROUGHPUT" \
        --tag-specifications "ResourceType=volume,Tags=[{Key=Name,Value=vendorshield-clickhouse-restore},{Key=Project,Value=vendorshield},{Key=RestoredFrom,Value=$SNAPSHOT_ID}]" \
        --query "VolumeId" --output text)

    log "Created volume: $NEW_VOLUME — waiting for availability..."

    aws ec2 wait volume-available --region "$REGION" --volume-ids "$NEW_VOLUME"
    log "Volume $NEW_VOLUME is available"
else
    NEW_VOLUME="vol-DRY-RUN"
    log "[DRY RUN] Would create volume from $SNAPSHOT_ID"
fi

# ── Step 4: Human checkpoint ──────────────────────────────────────────────────

echo ""
echo "============================================================"
echo "  MANUAL STEP REQUIRED BEFORE CONTINUING"
echo "============================================================"
echo ""
echo "  Connect to the ClickHouse EC2 instance via SSM:"
echo ""
echo "    aws ssm start-session --target $INSTANCE_ID --region $REGION"
echo ""
echo "  Then run the following commands on the instance:"
echo ""
echo "    sudo systemctl stop clickhouse-server"
echo "    sudo umount /var/lib/clickhouse"
echo ""
echo "  Press ENTER when ClickHouse is stopped and /var/lib/clickhouse is unmounted."
echo "============================================================"
read -r

# ── Step 5: Detach current volume ────────────────────────────────────────────

if [[ -n "$CURRENT_VOLUME" ]]; then
    log "Detaching current volume $CURRENT_VOLUME..."
    dryrun aws ec2 detach-volume \
        --region "$REGION" \
        --volume-id "$CURRENT_VOLUME"

    if [[ "$DRY_RUN" != "true" ]]; then
        log "Waiting for $CURRENT_VOLUME to detach..."
        aws ec2 wait volume-available --region "$REGION" --volume-ids "$CURRENT_VOLUME"
    fi
    log "Volume $CURRENT_VOLUME detached"
fi

# ── Step 6: Attach new volume ─────────────────────────────────────────────────

log "Attaching $NEW_VOLUME to $INSTANCE_ID at $DEVICE_NAME..."
dryrun aws ec2 attach-volume \
    --region "$REGION" \
    --volume-id "$NEW_VOLUME" \
    --instance-id "$INSTANCE_ID" \
    --device "$DEVICE_NAME"

if [[ "$DRY_RUN" != "true" ]]; then
    log "Waiting for volume to attach..."
    aws ec2 wait volume-in-use --region "$REGION" --volume-ids "$NEW_VOLUME"
fi

log "Volume attached."

# ── Step 7: Print final instructions ─────────────────────────────────────────

echo ""
echo "============================================================"
echo "  RESUME ON INSTANCE"
echo "============================================================"
echo ""
echo "  In your SSM session on $INSTANCE_ID, run:"
echo ""
echo "    sudo mount /dev/xvdb /var/lib/clickhouse"
echo "    sudo chown -R clickhouse:clickhouse /var/lib/clickhouse"
echo "    sudo systemctl start clickhouse-server"
echo "    sudo systemctl status clickhouse-server"
echo ""
echo "  Then verify ClickHouse is healthy:"
echo ""
echo "    clickhouse-client --query 'SELECT count() FROM system.tables'"
echo ""
echo "  Expected: >30 rows (vendorshield tables + system tables)"
echo ""
echo "  Update SSM /vendorshield/prod/clickhouse_dsn if the hostname changed."
echo "  Force ECS service update to reconnect API tasks:"
echo ""
echo "    aws ecs update-service \\"
echo "      --cluster vendorshield-production-cluster \\"
echo "      --service vendorshield-api \\"
echo "      --force-new-deployment"
echo ""
echo "  Estimated total recovery time from snapshot: 15–30 minutes"
echo "============================================================"
