// Package config loads and validates application configuration using Viper.
// Configuration is sourced from environment variables (prefixed with VS_)
// with fallback to .env file in the working directory.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds the fully resolved application configuration.
// All fields are validated at startup; the application exits if any required
// field is missing or invalid.
type Config struct {
	App        AppConfig
	Server     ServerConfig
	Database   DatabaseConfig
	ClickHouse ClickHouseConfig
	Redis      RedisConfig
	Auth       AuthConfig
	Crawler    CrawlerConfig
	Alert      AlertConfig
	Features   FeatureFlags
}

// AppConfig contains general application settings.
type AppConfig struct {
	Env      string // development | staging | production
	LogLevel string
	Version  string
}

// ServerConfig contains HTTP server settings.
type ServerConfig struct {
	Port             int
	ReadTimeout      time.Duration
	WriteTimeout     time.Duration
	IdleTimeout      time.Duration
	ShutdownTimeout  time.Duration
	CORSOrigins      []string
	RateLimitPerUser int
	RateLimitIngest  int
}

// DatabaseConfig holds PostgreSQL connection settings.
type DatabaseConfig struct {
	URL             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// ClickHouseConfig holds ClickHouse connection settings.
type ClickHouseConfig struct {
	DSN          string
	MaxOpenConns int
	DialTimeout  time.Duration
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	URL      string
	Password string
	DB       int
	PoolSize int

	// TTLs
	ScoreCacheTTL time.Duration
	AlertDedupTTL time.Duration
	SessionTTL    time.Duration
}

// AuthConfig holds JWT and HMAC authentication settings.
type AuthConfig struct {
	APISecret    string
	IngestSecret string
	TokenTTL     time.Duration
}

// CrawlerConfig holds NVD and external service settings.
type CrawlerConfig struct {
	NVDAPIKey         string
	NVDBaseURL        string
	NVDResultsPerPage int
}

// AlertConfig holds alert delivery settings.
type AlertConfig struct {
	SlackWebhookURL     string
	PagerDutyRoutingKey string
	SESFromAddress      string
	SESRegion           string
}

// FeatureFlags gates optional functionality.
type FeatureFlags struct {
	CrawlerIngest bool
	BreachFeed    bool
	PagerDuty     bool
}

// Load reads configuration from environment variables and returns a validated Config.
// It returns an error if any required field is absent or invalid.
func Load() (*Config, error) {
	v := viper.New()

	// Allow VS_ prefix for env vars (VS_DATABASE_URL, etc.)
	v.SetEnvPrefix("VS")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()

	// Fall back to .env file if present
	v.SetConfigName(".env")
	v.SetConfigType("env")
	v.AddConfigPath(".")
	_ = v.ReadInConfig() // Ignore error — .env is optional in production

	setDefaults(v)

	cfg := &Config{
		App: AppConfig{
			Env:      getEnvOrViperString(v, "APP_ENV", "development"),
			LogLevel: getEnvOrViperString(v, "LOG_LEVEL", "info"),
			Version:  getEnvOrViperString(v, "APP_VERSION", "dev"),
		},
		Server: ServerConfig{
			Port:             getEnvOrViperInt(v, "API_PORT", 8080),
			ReadTimeout:      15 * time.Second,
			WriteTimeout:     30 * time.Second,
			IdleTimeout:      60 * time.Second,
			ShutdownTimeout:  30 * time.Second,
			CORSOrigins:      strings.Split(getEnvOrViperString(v, "CORS_ALLOWED_ORIGINS", "http://localhost:5173"), ","),
			RateLimitPerUser: getEnvOrViperInt(v, "RATE_LIMIT_PER_USER", 100),
			RateLimitIngest:  getEnvOrViperInt(v, "RATE_LIMIT_INGEST", 500),
		},
		Database: DatabaseConfig{
			URL:             getEnvOrViperString(v, "DATABASE_URL", ""),
			MaxOpenConns:    getEnvOrViperInt(v, "POSTGRES_MAX_OPEN_CONNS", 25),
			MaxIdleConns:    getEnvOrViperInt(v, "POSTGRES_MAX_IDLE_CONNS", 5),
			ConnMaxLifetime: time.Duration(getEnvOrViperInt(v, "POSTGRES_CONN_MAX_LIFETIME", 300)) * time.Second,
		},
		ClickHouse: ClickHouseConfig{
			DSN:          getEnvOrViperString(v, "CLICKHOUSE_DSN", ""),
			MaxOpenConns: 10,
			DialTimeout:  5 * time.Second,
		},
		Redis: RedisConfig{
			URL:           getEnvOrViperString(v, "REDIS_URL", "redis://localhost:6379/0"),
			Password:      getEnvOrViperString(v, "REDIS_PASSWORD", ""),
			DB:            getEnvOrViperInt(v, "REDIS_DB", 0),
			PoolSize:      getEnvOrViperInt(v, "REDIS_POOL_SIZE", 10),
			ScoreCacheTTL: 5 * time.Minute,
			AlertDedupTTL: 1 * time.Hour,
			SessionTTL:    24 * time.Hour,
		},
		Auth: AuthConfig{
			APISecret:    getEnvOrViperString(v, "API_SECRET", ""),
			IngestSecret: getEnvOrViperString(v, "CRAWLER_INGEST_SECRET", ""),
			TokenTTL:     time.Duration(getEnvOrViperInt(v, "JWT_TTL_SECONDS", 86400)) * time.Second,
		},
		Crawler: CrawlerConfig{
			NVDAPIKey:         getEnvOrViperString(v, "NVD_API_KEY", ""),
			NVDBaseURL:        getEnvOrViperString(v, "NVD_API_BASE_URL", "https://services.nvd.nist.gov/rest/json/cves/2.0"),
			NVDResultsPerPage: getEnvOrViperInt(v, "NVD_RESULTS_PER_PAGE", 500),
		},
		Alert: AlertConfig{
			SlackWebhookURL:     getEnvOrViperString(v, "SLACK_WEBHOOK_URL", ""),
			PagerDutyRoutingKey: getEnvOrViperString(v, "PAGERDUTY_ROUTING_KEY", ""),
			SESFromAddress:      getEnvOrViperString(v, "AWS_SES_FROM_ADDRESS", ""),
			SESRegion:           getEnvOrViperString(v, "AWS_SES_REGION", "us-east-1"),
		},
		Features: FeatureFlags{
			CrawlerIngest: getEnvOrViperBool(v, "FEATURE_CRAWLER_INGEST", true),
			BreachFeed:    getEnvOrViperBool(v, "FEATURE_BREACH_FEED", true),
			PagerDuty:     getEnvOrViperBool(v, "FEATURE_PAGERDUTY", false),
		},
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config.Load: %w", err)
	}

	return cfg, nil
}

// validate checks that required fields are set and values are in range.
func (c *Config) validate() error {
	if c.Database.URL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	if c.ClickHouse.DSN == "" {
		return fmt.Errorf("CLICKHOUSE_DSN is required")
	}

	if c.Auth.APISecret == "" {
		return fmt.Errorf("API_SECRET is required")
	}

	if len(c.Auth.APISecret) < 32 {
		return fmt.Errorf("API_SECRET must be at least 32 characters")
	}

	if c.Auth.IngestSecret == "" {
		return fmt.Errorf("CRAWLER_INGEST_SECRET is required")
	}

	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("API_PORT must be between 1 and 65535, got %d", c.Server.Port)
	}

	validEnvs := map[string]bool{
		"development": true,
		"staging":     true,
		"production":  true,
		"test":        true,
	}
	if !validEnvs[c.App.Env] {
		return fmt.Errorf("APP_ENV must be one of development|staging|production|test, got %q", c.App.Env)
	}

	return nil
}

// IsDevelopment returns true when running in the development environment.
func (c *Config) IsDevelopment() bool { return c.App.Env == "development" }

// IsProduction returns true when running in the production environment.
func (c *Config) IsProduction() bool { return c.App.Env == "production" }

func setDefaults(v *viper.Viper) {
	v.SetDefault("API_PORT", 8080)
	v.SetDefault("APP_ENV", "development")
	v.SetDefault("LOG_LEVEL", "info")
}

func getEnvOrViperString(v *viper.Viper, key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	if v.IsSet(key) {
		return v.GetString(key)
	}

	return def
}

func getEnvOrViperInt(v *viper.Viper, key string, def int) int {
	if val := os.Getenv(key); val != "" {
		v.Set(key, val)
	}
	if v.IsSet(key) {
		return v.GetInt(key)
	}

	return def
}

func getEnvOrViperBool(v *viper.Viper, key string, def bool) bool {
	if val := os.Getenv(key); val != "" {
		v.Set(key, val)
	}
	if v.IsSet(key) {
		return v.GetBool(key)
	}

	return def
}
