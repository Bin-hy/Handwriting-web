package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"handwriting/web/backend/internal/license/admin"
	"handwriting/web/backend/internal/license/fontcat"
	"handwriting/web/backend/internal/license/rpc"
	"handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/license/store"
	"handwriting/web/backend/internal/platform/config"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
	"handwriting/web/backend/internal/platform/health"
	"handwriting/web/backend/internal/platform/logging"
	"handwriting/web/backend/internal/platform/middleware"
	"handwriting/web/backend/internal/platform/mysql"
	"handwriting/web/backend/internal/platform/redis"
	platforms3 "handwriting/web/backend/internal/platform/s3"
	"handwriting/web/backend/internal/platform/server"
)

func main() {
	log := logging.New("license-service")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(config.RoleLicense)
	if err != nil {
		log.Error("load config", "error", err)
		os.Exit(1)
	}

	startCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	db, err := mysql.Open(startCtx, cfg.LicenseDBDSN)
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

	hasher := keycrypto.NewHasher(cfg.KeyHashPepper)
	cipher, err := keycrypto.NewCipher(cfg.KeyKEK, cfg.KeyKEKVersion)
	if err != nil {
		log.Error("init cipher", "error", err)
		os.Exit(1)
	}
	st := store.New(db)
	quota := service.NewQuotaService(db, st, hasher)
	batchService := service.NewBatchService(st, hasher, cipher)
	fontObjects, err := fontcat.NewS3Store(platforms3.Options{
		Endpoint:       cfg.FontS3.Endpoint,
		Region:         cfg.FontS3.Region,
		Bucket:         cfg.FontS3.Bucket,
		AccessKey:      cfg.FontS3.AccessKey,
		SecretKey:      cfg.FontS3.SecretKey,
		UseSSL:         cfg.FontS3.UseSSL,
		ForcePathStyle: cfg.FontS3.ForcePathStyle,
	}, time.Duration(cfg.FontPresignTTLSec)*time.Second)
	if err != nil {
		log.Error("init font storage", "error", err)
		os.Exit(1)
	}
	fontService := service.NewFontService(st, fontObjects, service.NewRedisUploadLocker(rdb))

	created, err := admin.EnsureBootstrap(ctx, st, cfg.AdminBootstrapUsername, cfg.AdminBootstrapPassword)
	if err != nil {
		log.Error("bootstrap admin", "error", err)
		os.Exit(1)
	}
	if created {
		log.Info("bootstrap admin created", "username", cfg.AdminBootstrapUsername)
	}

	sessions := admin.NewSessionStore(rdb, cfg.AdminSessionTTL)
	sameSite := http.SameSiteLaxMode
	switch strings.ToLower(strings.TrimSpace(cfg.CookieSameSite)) {
	case "", "lax":
		sameSite = http.SameSiteLaxMode
	case "strict":
		sameSite = http.SameSiteStrictMode
	case "none":
		sameSite = http.SameSiteNoneMode
		if !cfg.CookieSecure {
			log.Error("COOKIE_SAME_SITE=none requires COOKIE_SECURE=true")
			os.Exit(1)
		}
	default:
		log.Error("invalid COOKIE_SAME_SITE", "value", cfg.CookieSameSite)
		os.Exit(1)
	}
	auth := admin.NewAuth(st, sessions, cipher, cfg.CookieSecure, sameSite)

	rpcServer := rpc.NewServer(quota, st, hasher, st)
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(rpcServer.UnaryAuthInterceptor))
	rpcServer.Register(grpcServer)
	lis, err := net.Listen("tcp", cfg.LicenseGRPCListenAddr)
	if err != nil {
		log.Error("listen grpc", "error", err)
		os.Exit(1)
	}
	go func() {
		log.Info("grpc listening", "addr", cfg.LicenseGRPCListenAddr)
		if err := grpcServer.Serve(lis); err != nil {
			log.Error("grpc serve", "error", err)
			stop()
		}
	}()
	go func() {
		<-ctx.Done()
		grpcServer.GracefulStop()
	}()
	defer grpcServer.Stop()

	handler := admin.NewRouter(auth, admin.NewHandlers(st, batchService, hasher, rdb, cfg.RenderJobStream, cfg.RenderResultStream, "render-workers", fontService, fontObjects, cfg.PublicAPIBase))
	handler = admin.CORSMiddleware(cfg.AllowedOrigin)(handler)
	root := http.NewServeMux()
	root.Handle("/readyz", health.ReadyHandler(
		func(ctx context.Context) error { return db.PingContext(ctx) },
		func(ctx context.Context) error { return rdb.Ping(ctx).Err() },
	))
	root.Handle("/", handler)
	var httpHandler http.Handler = root
	httpHandler = middleware.Recover(log, httpHandler)
	httpHandler = middleware.AccessLog(log, httpHandler)
	httpHandler = middleware.RequestID(httpHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	if err := server.Run(ctx, log, ":"+port, httpHandler); err != nil {
		log.Error("service exited", "error", err)
		os.Exit(1)
	}
}
