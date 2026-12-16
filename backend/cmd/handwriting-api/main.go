package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"handwriting/web/backend/internal/handwriting/api"
	"handwriting/web/backend/internal/handwriting/assets"
	"handwriting/web/backend/internal/handwriting/importjob"
	"handwriting/web/backend/internal/handwriting/job"
	"handwriting/web/backend/internal/handwriting/reconcile"
	"handwriting/web/backend/internal/handwriting/render"
	hwstore "handwriting/web/backend/internal/handwriting/store"
	"handwriting/web/backend/internal/license/rpc"
	"handwriting/web/backend/internal/platform/config"
	"handwriting/web/backend/internal/platform/health"
	"handwriting/web/backend/internal/platform/logging"
	"handwriting/web/backend/internal/platform/middleware"
	"handwriting/web/backend/internal/platform/mysql"
	"handwriting/web/backend/internal/platform/redis"
	"handwriting/web/backend/internal/platform/s3"
	"handwriting/web/backend/internal/platform/server"
)

func main() {
	log := logging.New("handwriting-api")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(config.RoleHandwriting)
	if err != nil {
		log.Error("load config", "error", err)
		os.Exit(1)
	}

	startCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := mysql.Open(startCtx, cfg.HandwritingDBDSN)
	if err != nil {
		log.Error("connect mysql", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	rdb, err := redis.Open(startCtx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		log.Error("connect redis", "error", err)
		os.Exit(1)
	}
	defer rdb.Close()
	objects, err := s3.Open(s3.Options{
		Endpoint:       cfg.S3.Endpoint,
		Region:         cfg.S3.Region,
		Bucket:         cfg.S3.Bucket,
		AccessKey:      cfg.S3.AccessKey,
		SecretKey:      cfg.S3.SecretKey,
		UseSSL:         cfg.S3.UseSSL,
		ForcePathStyle: cfg.S3.ForcePathStyle,
	})
	if err != nil {
		log.Error("init s3", "error", err)
		os.Exit(1)
	}
	if err := objects.Ping(startCtx); err != nil {
		log.Error("s3 bucket unavailable", "error", err)
		os.Exit(1)
	}

	licenseClient, err := rpc.NewClient(cfg.LicenseGRPCAddr, cfg.LicenseClientID, cfg.LicenseClientSecret)
	if err != nil {
		log.Error("init license client", "error", err)
		os.Exit(1)
	}
	defer licenseClient.Close()
	fontProvider := assets.NewFontProvider(licenseClient, rdb, time.Duration(cfg.FontManifestRefreshSec)*time.Second, log)

	hw := hwstore.New(db)
	assetSvc := assets.New(hw, objects, cfg.ProductID, cfg.AssetTTL)
	publisher := render.NewPublisher(rdb, cfg.RenderJobStream)
	jobSvc := job.New(hw, hw, licenseClient, publisher, objects, cfg.ProductID, cfg.DefaultMaxPagesPerJob, cfg.PDFTTL, cfg.LicenseClientSecret)
	importPublisher := importjob.NewPublisher(rdb, cfg.ImportJobStream)
	importSvc := importjob.New(hw, objects, importPublisher, cfg.ProductID, cfg.ImportMaxBytes, cfg.ImportMaxPages, cfg.ImportPageTTL)

	hostname, _ := os.Hostname()
	consumerName := fmt.Sprintf("%s-%d", hostname, os.Getpid())
	consumer := render.NewResultConsumer(rdb, cfg.RenderResultStream, "handwriting-api", consumerName, log, jobSvc.HandleResult)
	go func() {
		if err := consumer.Run(ctx); err != nil && ctx.Err() == nil {
			log.Error("result consumer stopped", "error", err)
			stop()
		}
	}()
	importConsumer := render.NewImportResultConsumer(rdb, cfg.ImportResultStream, "handwriting-api-imports",
		consumerName+"-import", log, importSvc.HandleResult)
	go func() {
		if err := importConsumer.Run(ctx); err != nil && ctx.Err() == nil {
			log.Error("import result consumer stopped", "error", err)
			stop()
		}
	}()

	reconciler := reconcile.New(hw, licenseClient, importSvc, objects, jobSvc, log)
	go reconciler.Run(ctx)

	handler := api.NewRouter(api.NewHandlers(assetSvc, jobSvc, importSvc, cfg.PublicAPIBase, cfg.FontCDNBase, fontProvider,
		cfg.ImportMaxBytes, cfg.ImportRateLimitPerHour), rdb, cfg.HandwritingAllowedOrigins, 120)
	root := http.NewServeMux()
	root.Handle("/readyz", health.ReadyHandler(
		func(ctx context.Context) error { return db.PingContext(ctx) },
		func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
		func(ctx context.Context) error { return objects.Ping(ctx) },
	))
	root.Handle("/", handler)
	var httpHandler http.Handler = root
	httpHandler = middleware.Recover(log, httpHandler)
	httpHandler = middleware.AccessLog(log, httpHandler)
	httpHandler = middleware.RequestID(httpHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8082"
	}
	if err := server.Run(ctx, log, ":"+port, httpHandler); err != nil {
		log.Error("service exited", "error", err)
		os.Exit(1)
	}
}
