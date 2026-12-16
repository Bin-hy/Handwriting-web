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
		"FONT_S3_ENDPOINT":     "127.0.0.1:9000",
		"FONT_S3_BUCKET":       "handwriting-fonts",
		"FONT_S3_ACCESS_KEY":   "font-access",
		"FONT_S3_SECRET_KEY":   "font-secret",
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
	if cfg.FontS3.Endpoint != "127.0.0.1:9000" || cfg.FontS3.Bucket != "handwriting-fonts" ||
		cfg.FontS3.AccessKey != "font-access" || cfg.FontS3.SecretKey != "font-secret" {
		t.Fatalf("unexpected font s3 config: %+v", cfg.FontS3)
	}
	if cfg.FontS3.Region != "us-east-1" || !cfg.FontS3.UseSSL || cfg.FontS3.ForcePathStyle {
		t.Fatalf("unexpected font s3 defaults: %+v", cfg.FontS3)
	}
	if cfg.FontPresignTTLSec != 900 {
		t.Fatalf("font presign ttl = %d, want 900", cfg.FontPresignTTLSec)
	}
}

func TestLoadLicenseFontS3Overrides(t *testing.T) {
	values := validLicenseEnv()
	values["FONT_S3_REGION"] = "auto"
	values["FONT_S3_USE_SSL"] = "false"
	values["FONT_S3_FORCE_PATH_STYLE"] = "true"
	values["FONT_S3_PRESIGN_TTL_SECONDS"] = "300"

	cfg, err := loadFrom(RoleLicense, env(values))
	if err != nil {
		t.Fatalf("load license: %v", err)
	}
	if cfg.FontS3.Region != "auto" || cfg.FontS3.UseSSL || !cfg.FontS3.ForcePathStyle {
		t.Fatalf("font s3 overrides not applied: %+v", cfg.FontS3)
	}
	if cfg.FontPresignTTLSec != 300 {
		t.Fatalf("font presign ttl = %d, want 300", cfg.FontPresignTTLSec)
	}
}

func TestLoadLicenseMissingFontS3(t *testing.T) {
	for _, key := range []string{"FONT_S3_ENDPOINT", "FONT_S3_BUCKET", "FONT_S3_ACCESS_KEY", "FONT_S3_SECRET_KEY"} {
		t.Run(key, func(t *testing.T) {
			values := validLicenseEnv()
			delete(values, key)
			_, err := loadFrom(RoleLicense, env(values))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("expected %s error, got %v", key, err)
			}
		})
	}
}

func TestLoadLicenseInvalidFontPresignTTL(t *testing.T) {
	for _, raw := range []string{"0", "901"} {
		t.Run(raw, func(t *testing.T) {
			values := validLicenseEnv()
			values["FONT_S3_PRESIGN_TTL_SECONDS"] = raw
			_, err := loadFrom(RoleLicense, env(values))
			if err == nil || !strings.Contains(err.Error(), "FONT_S3_PRESIGN_TTL_SECONDS") {
				t.Fatalf("expected TTL error, got %v", err)
			}
		})
	}
}

func TestLoadHandwritingValidAndOverrides(t *testing.T) {
	values := validHandwritingEnv()
	values["REDIS_DB"] = "3"
	values["S3_USE_SSL"] = "true"
	values["S3_REGION"] = "auto"
	values["S3_FORCE_PATH_STYLE"] = "true"
	values["PDF_TTL_HOURS"] = "48"
	values["DEFAULT_MAX_PAGES_PER_JOB"] = "80"

	cfg, err := loadFrom(RoleHandwriting, env(values))
	if err != nil {
		t.Fatalf("load handwriting: %v", err)
	}
	if cfg.RedisDB != 3 || !cfg.S3.UseSSL || cfg.S3.Region != "auto" || !cfg.S3.ForcePathStyle {
		t.Fatalf("overrides not applied: db=%d s3=%+v", cfg.RedisDB, cfg.S3)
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
	if cfg.FontS3.Bucket == "" || cfg.FontPresignTTLSec != 900 || cfg.S3.Bucket == "" {
		t.Fatalf("incomplete storage test config: %+v", cfg)
	}
}

func TestParseFontStorageDefaults(t *testing.T) {
	fs, errs := parseFontStorage(env(map[string]string{
		"FONT_S3_ENDPOINT":   "127.0.0.1:9000",
		"FONT_S3_BUCKET":     "handwriting-fonts",
		"FONT_S3_ACCESS_KEY": "font-access",
		"FONT_S3_SECRET_KEY": "font-secret",
	}))
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if fs.S3.Region != "us-east-1" || !fs.S3.UseSSL || fs.S3.ForcePathStyle {
		t.Fatalf("unexpected defaults: %+v", fs.S3)
	}
	if fs.PresignTTL != 900*time.Second {
		t.Fatalf("presign ttl = %v, want 15m", fs.PresignTTL)
	}
}

func TestParseFontStorageMissingRequired(t *testing.T) {
	for _, key := range []string{"FONT_S3_ENDPOINT", "FONT_S3_BUCKET", "FONT_S3_ACCESS_KEY", "FONT_S3_SECRET_KEY"} {
		t.Run(key, func(t *testing.T) {
			values := map[string]string{
				"FONT_S3_ENDPOINT":   "127.0.0.1:9000",
				"FONT_S3_BUCKET":     "handwriting-fonts",
				"FONT_S3_ACCESS_KEY": "font-access",
				"FONT_S3_SECRET_KEY": "font-secret",
			}
			delete(values, key)
			_, errs := parseFontStorage(env(values))
			if len(errs) == 0 || !strings.Contains(errs[0].Error(), key) {
				t.Fatalf("expected %s error, got %v", key, errs)
			}
		})
	}
}
