package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) lookupFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func validLicenseEnv() map[string]string {
	return map[string]string{
		"REDIS_ADDR":           "127.0.0.1:6379",
		"LICENSE_DB_DSN":       "user:pass@tcp(127.0.0.1:3306)/license?parseTime=true",
		"KEY_HASH_PEPPER":      "pepper",
		"KEY_KEK":              base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"ADMIN_SESSION_SECRET": "session",
		"CSRF_SECRET":          "csrf",
		"COS_REGION":           "ap-guangzhou",
		"COS_BUCKET":           "handwriting-fonts-1250000000",
		"COS_SECRET_ID":        "cos-id",
		"COS_SECRET_KEY":       "cos-key",
	}
}

func validHandwritingEnv() map[string]string {
	return map[string]string{
		"REDIS_ADDR":            "127.0.0.1:6379",
		"HANDWRITING_DB_DSN":    "user:pass@tcp(127.0.0.1:3306)/handwriting?parseTime=true",
		"LICENSE_GRPC_ADDR":     "127.0.0.1:9090",
		"LICENSE_CLIENT_ID":     "client-1",
		"LICENSE_CLIENT_SECRET": "secret",
		"PRODUCT_ID":            "prod-1",
		"S3_ENDPOINT":           "127.0.0.1:9000",
		"S3_BUCKET":             "handwriting-private",
		"S3_ACCESS_KEY":         "minio",
		"S3_SECRET_KEY":         "secret",
	}
}

func TestLoadLicenseValid(t *testing.T) {
	cfg, err := loadFrom(RoleLicense, env(validLicenseEnv()))
	if err != nil {
		t.Fatalf("load license: %v", err)
	}
	if len(cfg.KeyKEK) != 32 {
		t.Fatalf("kek length = %d, want 32", len(cfg.KeyKEK))
	}
	if cfg.PDFTTL != 24*time.Hour {
		t.Fatalf("pdf ttl = %v, want 24h", cfg.PDFTTL)
	}
	if cfg.RenderJobStream != "render:jobs" || cfg.RenderResultStream != "render:results" {
		t.Fatalf("unexpected stream defaults: %q %q", cfg.RenderJobStream, cfg.RenderResultStream)
	}
	if cfg.AllowedOrigin != "http://localhost:5173" {
		t.Fatalf("unexpected origin: %q", cfg.AllowedOrigin)
	}
}

func TestLoadHandwritingValidAndOverrides(t *testing.T) {
	values := validHandwritingEnv()
	values["REDIS_DB"] = "3"
	values["S3_USE_SSL"] = "true"
	values["PDF_TTL_HOURS"] = "48"
	values["DEFAULT_MAX_PAGES_PER_JOB"] = "80"

	cfg, err := loadFrom(RoleHandwriting, env(values))
	if err != nil {
		t.Fatalf("load handwriting: %v", err)
	}
	if cfg.RedisDB != 3 || !cfg.S3UseSSL {
		t.Fatalf("overrides not applied: db=%d ssl=%v", cfg.RedisDB, cfg.S3UseSSL)
	}
	if cfg.PDFTTL != 48*time.Hour {
		t.Fatalf("pdf ttl = %v, want 48h", cfg.PDFTTL)
	}
	if cfg.DefaultMaxPagesPerJob != 80 {
		t.Fatalf("max pages = %d, want 80", cfg.DefaultMaxPagesPerJob)
	}
	if len(cfg.KeyKEK) != 0 {
		t.Fatalf("handwriting role should not load kek")
	}
}

func TestLoadMissingRequired(t *testing.T) {
	values := validLicenseEnv()
	delete(values, "LICENSE_DB_DSN")

	_, err := loadFrom(RoleLicense, env(values))
	if err == nil || !strings.Contains(err.Error(), "LICENSE_DB_DSN") {
		t.Fatalf("expected LICENSE_DB_DSN error, got %v", err)
	}
}

func TestLoadInvalidKEK(t *testing.T) {
	values := validLicenseEnv()
	values["KEY_KEK"] = "not-base64!!"

	_, err := loadFrom(RoleLicense, env(values))
	if err == nil || !strings.Contains(err.Error(), "KEY_KEK") {
		t.Fatalf("expected KEY_KEK error, got %v", err)
	}

	values["KEY_KEK"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
	_, err = loadFrom(RoleLicense, env(values))
	if err == nil || !strings.Contains(err.Error(), "32 bytes") {
		t.Fatalf("expected kek length error, got %v", err)
	}
}

func TestLoadUnknownRole(t *testing.T) {
	_, err := loadFrom(Role("unknown"), env(validLicenseEnv()))
	if err == nil || !strings.Contains(err.Error(), "unknown role") {
		t.Fatalf("expected unknown role error, got %v", err)
	}
}

func TestDefaultForTest(t *testing.T) {
	cfg := DefaultForTest()
	if cfg.RedisAddr == "" || len(cfg.KeyKEK) != 32 || cfg.DefaultMaxPagesPerJob != 100 {
		t.Fatalf("incomplete test config: %+v", cfg)
	}
}
