# Lambda execution role ───────────────────────────────────────────────────────

resource "aws_iam_role" "crawler_lambda" {
  name = "${var.name_prefix}-crawler-lambda-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action    = "sts:AssumeRole"
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
    }]
  })

  tags = local.common_tags
}

resource "aws_iam_role_policy" "crawler_lambda" {
  name = "${var.name_prefix}-crawler-policy"
  role = aws_iam_role.crawler_lambda.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "logs:CreateLogGroup",
          "logs:CreateLogStream",
          "logs:PutLogEvents"
        ]
        Resource = "arn:aws:logs:*:*:*"
      },
      {
        Effect = "Allow"
        Action = ["ssm:GetParameter", "ssm:GetParameters", "ssm:GetParametersByPath"]
        Resource = "arn:aws:ssm:${var.aws_region}:${data.aws_caller_identity.current.account_id}:parameter/vendorshield/*"
      },
      {
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource = "${aws_s3_bucket.crawler_state.arn}/*"
      },
      {
        Effect   = "Allow"
        Action   = ["s3:ListBucket"]
        Resource = aws_s3_bucket.crawler_state.arn
      }
    ]
  })
}

# ── Lambda functions ──────────────────────────────────────────────────────────

locals {
  crawler_env = {
    INGEST_URL    = "https://${var.api_domain}/api/v1/ingest"
    S3_BUCKET     = aws_s3_bucket.crawler_state.bucket
    VENDOR_SSM_PATH  = "/vendorshield/${var.environment}/vendors"
    BREACH_FEEDS_SSM = "/vendorshield/${var.environment}/breach_feeds"
  }
}

resource "aws_lambda_function" "nvd_crawler" {
  function_name = "${var.name_prefix}-nvd-crawler"
  role          = aws_iam_role.crawler_lambda.arn
  runtime       = "python3.11"
  handler       = "handler.handler"
  timeout       = 300
  memory_size   = 256

  # Placeholder zip — replace with real deployment artifact
  filename         = "${path.module}/../../crawlers/nvd/nvd-crawler.zip"
  source_code_hash = filebase64sha256("${path.module}/../../crawlers/nvd/handler.py")

  environment {
    variables = merge(local.crawler_env, {
      CRAWLER_TYPE = "nvd"
    })
  }

  tags = merge(local.common_tags, { CrawlerType = "nvd" })
}

resource "aws_lambda_function" "ssl_crawler" {
  function_name = "${var.name_prefix}-ssl-crawler"
  role          = aws_iam_role.crawler_lambda.arn
  runtime       = "python3.11"
  handler       = "handler.handler"
  timeout       = 120
  memory_size   = 128

  filename         = "${path.module}/../../crawlers/ssl/ssl-crawler.zip"
  source_code_hash = filebase64sha256("${path.module}/../../crawlers/ssl/handler.py")

  environment {
    variables = merge(local.crawler_env, {
      CRAWLER_TYPE = "ssl"
    })
  }

  tags = merge(local.common_tags, { CrawlerType = "ssl" })
}

resource "aws_lambda_function" "dns_crawler" {
  function_name = "${var.name_prefix}-dns-crawler"
  role          = aws_iam_role.crawler_lambda.arn
  runtime       = "python3.11"
  handler       = "handler.handler"
  timeout       = 120
  memory_size   = 128

  filename         = "${path.module}/../../crawlers/dns/dns-crawler.zip"
  source_code_hash = filebase64sha256("${path.module}/../../crawlers/dns/handler.py")

  environment {
    variables = merge(local.crawler_env, {
      CRAWLER_TYPE = "dns"
    })
  }

  tags = merge(local.common_tags, { CrawlerType = "dns" })
}

resource "aws_lambda_function" "breach_crawler" {
  function_name = "${var.name_prefix}-breach-crawler"
  role          = aws_iam_role.crawler_lambda.arn
  runtime       = "python3.11"
  handler       = "handler.handler"
  timeout       = 300
  memory_size   = 256

  filename         = "${path.module}/../../crawlers/breach/breach-crawler.zip"
  source_code_hash = filebase64sha256("${path.module}/../../crawlers/breach/handler.py")

  environment {
    variables = merge(local.crawler_env, {
      CRAWLER_TYPE = "breach"
    })
  }

  tags = merge(local.common_tags, { CrawlerType = "breach" })
}

# ── EventBridge schedules ────────────────────────────────────────────────────

resource "aws_cloudwatch_event_rule" "nvd_schedule" {
  name                = "${var.name_prefix}-nvd-schedule"
  description         = "Trigger NVD CVE crawler every 6 hours"
  schedule_expression = "rate(6 hours)"
  tags                = local.common_tags
}

resource "aws_cloudwatch_event_target" "nvd" {
  rule = aws_cloudwatch_event_rule.nvd_schedule.name
  arn  = aws_lambda_function.nvd_crawler.arn
}

resource "aws_lambda_permission" "nvd_eventbridge" {
  statement_id  = "AllowEventBridgeNVD"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.nvd_crawler.function_name
  principal     = "events.amazonaws.com"
  source_arn    = aws_cloudwatch_event_rule.nvd_schedule.arn
}

resource "aws_cloudwatch_event_rule" "ssl_schedule" {
  name                = "${var.name_prefix}-ssl-schedule"
  description         = "Trigger SSL certificate checker daily"
  schedule_expression = "rate(1 day)"
  tags                = local.common_tags
}

resource "aws_cloudwatch_event_target" "ssl" {
  rule = aws_cloudwatch_event_rule.ssl_schedule.name
  arn  = aws_lambda_function.ssl_crawler.arn
}

resource "aws_lambda_permission" "ssl_eventbridge" {
  statement_id  = "AllowEventBridgeSSL"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.ssl_crawler.function_name
  principal     = "events.amazonaws.com"
  source_arn    = aws_cloudwatch_event_rule.ssl_schedule.arn
}

resource "aws_cloudwatch_event_rule" "dns_schedule" {
  name                = "${var.name_prefix}-dns-schedule"
  description         = "Trigger DNS monitor every hour"
  schedule_expression = "rate(1 hour)"
  tags                = local.common_tags
}

resource "aws_cloudwatch_event_target" "dns" {
  rule = aws_cloudwatch_event_rule.dns_schedule.name
  arn  = aws_lambda_function.dns_crawler.arn
}

resource "aws_lambda_permission" "dns_eventbridge" {
  statement_id  = "AllowEventBridgeDNS"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.dns_crawler.function_name
  principal     = "events.amazonaws.com"
  source_arn    = aws_cloudwatch_event_rule.dns_schedule.arn
}

resource "aws_cloudwatch_event_rule" "breach_schedule" {
  name                = "${var.name_prefix}-breach-schedule"
  description         = "Trigger breach disclosure crawler every 12 hours"
  schedule_expression = "rate(12 hours)"
  tags                = local.common_tags
}

resource "aws_cloudwatch_event_target" "breach" {
  rule = aws_cloudwatch_event_rule.breach_schedule.name
  arn  = aws_lambda_function.breach_crawler.arn
}

resource "aws_lambda_permission" "breach_eventbridge" {
  statement_id  = "AllowEventBridgeBreach"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.breach_crawler.function_name
  principal     = "events.amazonaws.com"
  source_arn    = aws_cloudwatch_event_rule.breach_schedule.arn
}
