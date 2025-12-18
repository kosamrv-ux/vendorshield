// Package main is the entry point for the VendorShield API server.
// It wires together configuration, database connections, repositories,
// services, handlers, and the HTTP router, then starts the server with
// graceful shutdown support.
package main

import (
	"context"
	"fmt"
	"net/http"
	_ "net/http/pprof" // Register pprof handlers in dev mode
	"os"
	"os/signal"
	"syscall"
	"time"

	clickhousedriver "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httprate"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/kosamrv-ux/vendorshield/config"
	"github.com/kosamrv-ux/vendorshield/internal/handler"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// version and buildTime are set at compile time via -ldflags.
var (
	version   = "dev"
	buildTime = "unknown"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// ── Configuration ──────────────────────────────────────────────────────────
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	// ── Logger ─────────────────────────────────────────────────────────────────
	log, err := buildLogger(cfg)
	if err != nil {
		return fmt.Errorf("logger: %w", err)
	}
	defer log.Sync() //nolint:errcheck

	log.Info("starting VendorShield API",
		zap.String("version", version),
		zap.String("built", buildTime),
		zap.String("env", cfg.App.Env),
		zap.Int("port", cfg.Server.Port),
	)

	// ── PostgreSQL ─────────────────────────────────────────────────────────────
	db, err := sqlx.Open("postgres", cfg.Database.URL)
	if err != nil {
		return fmt.Errorf("postgres open: %w", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(cfg.Database.MaxOpenConns)
	db.SetMaxIdleConns(cfg.Database.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.Database.ConnMaxLifetime)

	dbCtx, dbCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer dbCancel()
	if err := db.PingContext(dbCtx); err != nil {
		return fmt.Errorf("postgres ping: %w", err)
	}
	log.Info("connected to PostgreSQL")

	// ── ClickHouse ─────────────────────────────────────────────────────────────
	chOpts, err := clickhousedriver.ParseDSN(cfg.ClickHouse.DSN)
	if err != nil {
		return fmt.Errorf("clickhouse DSN parse: %w", err)
	}
	chOpts.MaxOpenConns = cfg.ClickHouse.MaxOpenConns
	chOpts.DialTimeout = cfg.ClickHouse.DialTimeout

	chConn, err := clickhousedriver.Open(chOpts)
	if err != nil {
		return fmt.Errorf("clickhouse open: %w", err)
	}
	defer chConn.Close()

	chCtx, chCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer chCancel()
	if err := chConn.Ping(chCtx); err != nil {
		return fmt.Errorf("clickhouse ping: %w", err)
	}
	log.Info("connected to ClickHouse")

	// ── Redis ──────────────────────────────────────────────────────────────────
	redisOpts, err := redis.ParseURL(cfg.Redis.URL)
	if err != nil {
		return fmt.Errorf("redis URL parse: %w", err)
	}
	redisOpts.PoolSize = cfg.Redis.PoolSize
	if cfg.Redis.Password != "" {
		redisOpts.Password = cfg.Redis.Password
	}

	redisClient := redis.NewClient(redisOpts)
	defer redisClient.Close()

	redisCtx, redisCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer redisCancel()
	if err := redisClient.Ping(redisCtx).Err(); err != nil {
		return fmt.Errorf("redis ping: %w", err)
	}
	log.Info("connected to Redis")

	// ── Repositories ───────────────────────────────────────────────────────────
	vendorRepo := repository.NewVendorRepository(db)
	scoreRepo := repository.NewScoreRepository(chConn)
	alertRepo := repository.NewAlertRepository(db)
	userRepo := repository.NewUserRepository(db)

	// ── Services ───────────────────────────────────────────────────────────────
	vendorSvc := service.NewVendorService(vendorRepo, scoreRepo, redisClient, log)
	scoreSvc := service.NewScoreService(scoreRepo, redisClient, log)
	alertSvc := service.NewAlertService(alertRepo, redisClient, log)
	ingestSvc := service.NewIngestService(scoreRepo, scoreSvc, alertSvc, vendorRepo, log)

	_ = userRepo // used by authHandler below

	// ── Handlers ───────────────────────────────────────────────────────────────
	authHandler := handler.NewAuthHandler(db, cfg.Auth.APISecret, cfg.Auth.TokenTTL, log)
	vendorHandler := handler.NewVendorHandler(vendorSvc, scoreSvc, log)
	healthHandler := handler.NewHealthHandler(db, redisClient, version, log)
	alertHandler := handler.NewAlertHandler(alertSvc, log)
	ingestHandler := handler.NewIngestHandler(ingestSvc, cfg.Auth.IngestSecret, log)

	// ── Router ─────────────────────────────────────────────────────────────────
	r := buildRouter(cfg, log, authHandler, vendorHandler, healthHandler, alertHandler, ingestHandler)

	// ── HTTP Server ─────────────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}

	// ── Start pprof in dev mode ─────────────────────────────────────────────────
	if cfg.IsDevelopment() {
		go func() {
			log.Info("starting pprof server on :6060")
			if err := http.ListenAndServe(":6060", nil); err != nil {
				log.Warn("pprof server stopped", zap.Error(err))
			}
		}()
	}

	// ── Graceful shutdown ──────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	serverErr := make(chan error, 1)
	go func() {
		log.Info("API server listening", zap.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return fmt.Errorf("server error: %w", err)
	case sig := <-quit:
		log.Info("shutdown signal received", zap.String("signal", sig.String()))
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown failed: %w", err)
	}

	log.Info("API server stopped gracefully")

	return nil
}

// buildRouter constructs the Chi router with all routes and middleware.
func buildRouter(
	cfg *config.Config,
	log *zap.Logger,
	authH *handler.AuthHandler,
	vendorH *handler.VendorHandler,
	healthH *handler.HealthHandler,
	alertH *handler.AlertHandler,
	ingestH *handler.IngestHandler,
) http.Handler {
	r := chi.NewRouter()

	// ── Global middleware ───────────────────────────────────────────────────────
	r.Use(chimiddleware.RequestID)
	r.Use(chimiddleware.RealIP)
	r.Use(middleware.RequestLogger(log))
	r.Use(chimiddleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.Server.CORSOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID"},
		ExposedHeaders:   []string{"X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// ── Rate limiting ───────────────────────────────────────────────────────────
	r.Use(httprate.LimitByIP(cfg.Server.RateLimitPerUser, time.Minute))

	// ── Routes ─────────────────────────────────────────────────────────────────
	r.Route("/api/v1", func(r chi.Router) {
		// Health — no auth required
		r.Get("/health", healthH.Health)
		r.Get("/ready", healthH.Ready)

		// Auth — no auth required
		r.Post("/auth/login", authH.Login)

		// Protected routes
		r.Group(func(r chi.Router) {
			r.Use(middleware.Auth(cfg.Auth.APISecret, log))

			// Vendors
			r.Route("/vendors", func(r chi.Router) {
				r.Get("/", vendorH.List)

				r.Group(func(r chi.Router) {
					r.Use(middleware.RequireRole("analyst"))
					r.Post("/", vendorH.Create)
				})

				r.Route("/{id}", func(r chi.Router) {
					r.Get("/", vendorH.Get)
					r.Get("/score", vendorH.GetScore)
					r.Get("/history", vendorH.GetScoreHistory)

					r.Group(func(r chi.Router) {
						r.Use(middleware.RequireRole("analyst"))
						r.Put("/", vendorH.Update)
					})

					r.Group(func(r chi.Router) {
						r.Use(middleware.RequireRole("admin"))
						r.Delete("/", vendorH.Delete)
					})
				})
			})

			// Alerts
			r.Route("/alerts", func(r chi.Router) {
				r.Get("/", alertH.ListAlerts)
				r.Get("/policies", alertH.ListPolicies)

				r.Group(func(r chi.Router) {
					r.Use(middleware.RequireRole("analyst"))
					r.Post("/{id}/acknowledge", alertH.AcknowledgeAlert)
				})
			})
		})

		// Ingest — authenticated via HMAC-SHA256 signature (no JWT)
		r.Post("/ingest", ingestH.Ingest)
	})

	return r
}

// buildLogger creates a zap logger configured for the current environment.
func buildLogger(cfg *config.Config) (*zap.Logger, error) {
	var logCfg zap.Config

	if cfg.IsProduction() {
		logCfg = zap.NewProductionConfig()
	} else {
		logCfg = zap.NewDevelopmentConfig()
		logCfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}

	level, err := zapcore.ParseLevel(cfg.App.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("invalid LOG_LEVEL %q: %w", cfg.App.LogLevel, err)
	}
	logCfg.Level = zap.NewAtomicLevelAt(level)

	return logCfg.Build()
}
