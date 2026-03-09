output "vpc_id" {
  description = "VPC ID"
  value       = module.vpc.vpc_id
}

output "private_subnet_ids" {
  description = "Private subnet IDs (ECS, RDS, Redis)"
  value       = module.vpc.private_subnets
}

output "public_subnet_ids" {
  description = "Public subnet IDs (ALB)"
  value       = module.vpc.public_subnets
}

output "api_ecr_repository_url" {
  description = "ECR URL for the API image"
  value       = aws_ecr_repository.api.repository_url
}

output "frontend_ecr_repository_url" {
  description = "ECR URL for the frontend image"
  value       = aws_ecr_repository.frontend.repository_url
}

output "ecs_cluster_name" {
  description = "ECS cluster name"
  value       = aws_ecs_cluster.main.name
}

output "postgres_endpoint" {
  description = "RDS PostgreSQL endpoint"
  value       = aws_db_instance.postgres.endpoint
  sensitive   = true
}

output "redis_primary_endpoint" {
  description = "ElastiCache Redis primary endpoint"
  value       = aws_elasticache_replication_group.redis.primary_endpoint_address
  sensitive   = true
}

output "crawler_state_bucket" {
  description = "S3 bucket name for crawler state"
  value       = aws_s3_bucket.crawler_state.bucket
}

output "alb_dns_name" {
  description = "ALB DNS name — point your CNAME here"
  value       = aws_lb.api.dns_name
}

output "alb_zone_id" {
  description = "ALB hosted zone ID for Route53 alias records"
  value       = aws_lb.api.zone_id
}

output "ecs_service_name" {
  description = "ECS service name for deploy commands"
  value       = aws_ecs_service.api.name
}

output "ecs_task_definition_arn" {
  description = "Current ECS task definition ARN"
  value       = aws_ecs_task_definition.api.arn
}

output "crawler_lambda_role_arn" {
  description = "IAM role ARN assigned to crawler Lambda functions"
  value       = aws_iam_role.crawler_lambda.arn
}
