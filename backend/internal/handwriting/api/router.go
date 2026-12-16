package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"handwriting/web/backend/internal/platform/health"
	"handwriting/web/backend/internal/platform/httpx"
)

func NewRouter(h *Handlers, rdb *goredis.Client, allowedOrigins []string, rateLimit int) http.Handler {
	r := chi.NewRouter()
	r.Use(corsMiddleware(allowedOrigins))
	r.Use(rateLimitMiddleware(rdb, rateLimit))

	r.Get("/healthz", health.Handler("handwriting-api"))
	r.Get("/api/assets/manifest", h.AssetManifest)
	r.Get("/api/assets/files/*", h.AssetFile)
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/assets", h.UploadAsset)
		r.Post("/exports", h.CreateExport)
		r.Get("/exports/{id}", h.GetExport)
		r.Post("/exports/{id}/download-url", h.DownloadURL)
		r.Post("/imports", h.CreateImport)
		r.Get("/imports/{id}", h.GetImport)
		r.Post("/local-exports/authorize", h.AuthorizeLocalExport)
		r.Post("/local-exports/{id}/complete", h.CompleteLocalExport)
		r.Post("/local-exports/{id}/release", h.ReleaseLocalExport)
		r.Post("/keys/validate", h.ValidateKey)
	})
	return r
}

func corsMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[origin] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && allowed[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID, Idempotency-Key")
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func rateLimitMiddleware(rdb *goredis.Client, limit int) func(http.Handler) http.Handler {
	if limit <= 0 {
		limit = 120
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			window := time.Now().Unix() / 60
			key := fmt.Sprintf("rl:http:%s:%d", clientIP(r), window)
			ctx, cancel := context.WithTimeout(r.Context(), 200*time.Millisecond)
			n, err := rdb.Incr(ctx, key).Result()
			if err == nil && n == 1 {
				_ = rdb.Expire(ctx, key, 90*time.Second).Err()
			}
			cancel()
			if err != nil {
				httpx.Error(w, http.StatusServiceUnavailable, "RATE_LIMIT_UNAVAILABLE", "限流服务不可用")
				return
			}
			if n > int64(limit) {
				w.Header().Set("Retry-After", strconv.Itoa(60-int(time.Now().Unix()%60)))
				httpx.Error(w, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
