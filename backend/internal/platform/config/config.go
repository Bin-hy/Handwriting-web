package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Role string

const (
	RoleLicense     Role = "license"
	RoleHandwriting Role = "handwriting"
)

type S3Config struct {
	Endpoint       string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	UseSSL         bool
	ForcePathStyle bool
}

type FontStorage struct {
	S3         S3Config
	PresignTTL time.Duration
}

type Config struct {
	Role Role

	LicenseDBDSN     string
	HandwritingDBDSN string

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	FontS3            S3Config
	FontPresignTTLSec int
	S3                S3Config

	LicenseGRPCListenAddr string
	LicenseGRPCAddr       string
	LicenseClientID       string
	LicenseClientSecret   string

	ProductID              string
	PublicAPIBase          string
	FontCDNBase            string
	FontManifestRefreshSec int

	KeyHashPepper             string
	KeyKEK                    []byte
	KeyKEKVersion             int
	AdminSessionSecret        string
	CSRFSecret                string
	AllowedOrigin             string
	HandwritingAllowedOrigins []string
	CookieSecure              bool
	CookieSameSite            string
	AdminSessionTTL           time.Duration
	AdminBootstrapUsername    string
	AdminBootstrapPassword    string

	RenderJobStream    string
	RenderResultStream string

	ImportJobStream        string
	ImportResultStream     string
	ImportMaxBytes         int
	ImportMaxPages         int
	ImportPageTTL          time.Duration
	ImportRateLimitPerHour int

	PDFTTL   time.Duration
	AssetTTL time.Duration

	DefaultDailyExportCap int
	DefaultDailyPageCap   int
	DefaultMaxPagesPerJob int
}

type lookupFunc func(string) (string, bool)

// Load reads configuration for the given service role from the environment.
func Load(role Role) (*Config, error) {
	return loadFrom(role, os.LookupEnv)
}

func loadFrom(role Role, lookup lookupFunc) (*Config, error) {
	cfg := &Config{
		Role:                      role,
		RedisDB:                   0,
		LicenseGRPCListenAddr:     ":9090",
		AllowedOrigin:             "http://localhost:5173",
		HandwritingAllowedOrigins: []string{"http://localhost:5173"},
		CookieSecure:              false,
		CookieSameSite:            "lax",
		AdminSessionTTL:           8 * time.Hour,
		RenderJobStream:           "render:jobs",
		RenderResultStream:        "render:results",
		ImportJobStream:           "import:jobs",
		ImportResultStream:        "import:results",
		ImportMaxBytes:            30 << 20,
		ImportMaxPages:            100,
		ImportPageTTL:             24 * time.Hour,
		ImportRateLimitPerHour:    60,
		PDFTTL:                    24 * time.Hour,
		AssetTTL:                  7 * 24 * time.Hour,
		DefaultDailyExportCap:     20,
		DefaultDailyPageCap:       300,
		DefaultMaxPagesPerJob:     100,
		KeyKEKVersion:             1,
	}

	var errs []error
	var kekRaw string
	required := func(name string, dst *string) {
		if v, ok := lookup(name); ok && strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
			return
		}
		errs = append(errs, fmt.Errorf("%s is required", name))
	}
	optional := func(name, def string, dst *string) {
		if v, ok := lookup(name); ok && strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
			return
		}
		*dst = def
	}
	optionalInt := func(name string, def int, dst *int) {
		v, ok := lookup(name)
		if !ok || strings.TrimSpace(v) == "" {
			*dst = def
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s must be an integer: %w", name, err))
			return
		}
		*dst = n
	}
	optionalBool := func(name string, def bool, dst *bool) {
		v, ok := lookup(name)
		if !ok || strings.TrimSpace(v) == "" {
			*dst = def
			return
		}
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s must be a boolean: %w", name, err))
			return
		}
		*dst = b
	}
	optionalHours := func(name string, def time.Duration, dst *time.Duration) {
		v, ok := lookup(name)
		if !ok || strings.TrimSpace(v) == "" {
			*dst = def
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%s must be a positive integer", name))
			return
		}
		*dst = time.Duration(n) * time.Hour
	}

	required("REDIS_ADDR", &cfg.RedisAddr)
	optional("REDIS_PASSWORD", "", &cfg.RedisPassword)
	optionalInt("REDIS_DB", 0, &cfg.RedisDB)
	optional("ALLOWED_ORIGIN", "http://localhost:5173", &cfg.AllowedOrigin)
	optional("RENDER_JOB_STREAM", "render:jobs", &cfg.RenderJobStream)
	optional("RENDER_RESULT_STREAM", "render:results", &cfg.RenderResultStream)
	optionalHours("PDF_TTL_HOURS", 24*time.Hour, &cfg.PDFTTL)
	optionalHours("ASSET_TTL_HOURS", 7*24*time.Hour, &cfg.AssetTTL)
	optionalInt("DEFAULT_DAILY_EXPORT_CAP", 20, &cfg.DefaultDailyExportCap)
	optionalInt("DEFAULT_DAILY_PAGE_CAP", 300, &cfg.DefaultDailyPageCap)
	optionalInt("DEFAULT_MAX_PAGES_PER_JOB", 100, &cfg.DefaultMaxPagesPerJob)

	switch role {
	case RoleLicense:
		required("LICENSE_DB_DSN", &cfg.LicenseDBDSN)
		required("KEY_HASH_PEPPER", &cfg.KeyHashPepper)
		required("KEY_KEK", &kekRaw)
		required("ADMIN_SESSION_SECRET", &cfg.AdminSessionSecret)
		required("CSRF_SECRET", &cfg.CSRFSecret)
		optional("LICENSE_GRPC_LISTEN_ADDR", ":9090", &cfg.LicenseGRPCListenAddr)
		optionalInt("KEY_KEK_VERSION", 1, &cfg.KeyKEKVersion)
		optionalBool("COOKIE_SECURE", false, &cfg.CookieSecure)
		optional("COOKIE_SAME_SITE", "lax", &cfg.CookieSameSite)
		optionalHours("ADMIN_SESSION_TTL_HOURS", 8*time.Hour, &cfg.AdminSessionTTL)
		optional("ADMIN_BOOTSTRAP_USERNAME", "", &cfg.AdminBootstrapUsername)
		optional("ADMIN_BOOTSTRAP_PASSWORD", "", &cfg.AdminBootstrapPassword)
		fontS3, s3Errs := parseS3(lookup, "FONT_S3_", true, true)
		cfg.FontS3 = fontS3
		errs = append(errs, s3Errs...)
		ttl, ttlErrs := parseFontPresignTTL(lookup)
		cfg.FontPresignTTLSec = ttl
		errs = append(errs, ttlErrs...)
		optional("PUBLIC_API_BASE", "", &cfg.PublicAPIBase)
		optional("FONT_CDN_BASE", "", &cfg.FontCDNBase)
	case RoleHandwriting:
		required("HANDWRITING_DB_DSN", &cfg.HandwritingDBDSN)
		required("LICENSE_GRPC_ADDR", &cfg.LicenseGRPCAddr)
		required("LICENSE_CLIENT_ID", &cfg.LicenseClientID)
		required("LICENSE_CLIENT_SECRET", &cfg.LicenseClientSecret)
		required("PRODUCT_ID", &cfg.ProductID)
		optional("PUBLIC_API_BASE", "", &cfg.PublicAPIBase)
		optional("FONT_CDN_BASE", "", &cfg.FontCDNBase)
		optionalInt("FONT_MANIFEST_REFRESH_SECONDS", 60, &cfg.FontManifestRefreshSec)
		optional("IMPORT_JOB_STREAM", "import:jobs", &cfg.ImportJobStream)
		optional("IMPORT_RESULT_STREAM", "import:results", &cfg.ImportResultStream)
		optionalInt("IMPORT_MAX_BYTES", 30<<20, &cfg.ImportMaxBytes)
		optionalInt("IMPORT_MAX_PAGES", 100, &cfg.ImportMaxPages)
		optionalHours("IMPORT_PAGE_TTL_HOURS", 24*time.Hour, &cfg.ImportPageTTL)
		optionalInt("IMPORT_RATE_LIMIT_PER_HOUR", 60, &cfg.ImportRateLimitPerHour)
		s3cfg, s3Errs := parseS3(lookup, "S3_", true, false)
		cfg.S3 = s3cfg
		errs = append(errs, s3Errs...)
	default:
		errs = append(errs, fmt.Errorf("unknown role %q", role))
	}

	if role == RoleHandwriting {
		raw := cfg.AllowedOrigin
		optional("HANDWRITING_ALLOWED_ORIGINS", cfg.AllowedOrigin, &raw)
		cfg.HandwritingAllowedOrigins = splitCSV(raw)
	}

	if role == RoleLicense && kekRaw != "" {
		kek, err := base64.StdEncoding.DecodeString(kekRaw)
		if err != nil {
			errs = append(errs, fmt.Errorf("KEY_KEK must be base64: %w", err))
		} else if len(kek) != 32 {
			errs = append(errs, fmt.Errorf("KEY_KEK must decode to 32 bytes, got %d", len(kek)))
		} else {
			cfg.KeyKEK = kek
		}
	}

	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("invalid %s config: %w", role, err)
	}
	return cfg, nil
}

func (cfg *Config) IsAllowedOrigin(origin string) bool {
	for _, allowed := range cfg.HandwritingAllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func parseS3(lookup lookupFunc, prefix string, required bool, defaultUseSSL bool) (S3Config, []error) {
	cfg := S3Config{Region: "us-east-1"}
	var errs []error
	readString := func(name string, dst *string, must bool, def string) {
		v, ok := lookup(name)
		v = strings.TrimSpace(v)
		if ok && v != "" {
			*dst = v
			return
		}
		if must {
			errs = append(errs, fmt.Errorf("%s is required", name))
			return
		}
		*dst = def
	}
	readBool := func(name string, dst *bool, def bool) {
		v, ok := lookup(name)
		if !ok || strings.TrimSpace(v) == "" {
			*dst = def
			return
		}
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s must be a boolean: %w", name, err))
			return
		}
		*dst = b
	}
	readString(prefix+"ENDPOINT", &cfg.Endpoint, required, "")
	readString(prefix+"BUCKET", &cfg.Bucket, required, "")
	readString(prefix+"ACCESS_KEY", &cfg.AccessKey, required, "")
	readString(prefix+"SECRET_KEY", &cfg.SecretKey, required, "")
	readString(prefix+"REGION", &cfg.Region, false, "us-east-1")
	readBool(prefix+"USE_SSL", &cfg.UseSSL, defaultUseSSL)
	readBool(prefix+"FORCE_PATH_STYLE", &cfg.ForcePathStyle, false)
	return cfg, errs
}

func parseFontPresignTTL(lookup lookupFunc) (int, []error) {
	v, ok := lookup("FONT_S3_PRESIGN_TTL_SECONDS")
	if !ok || strings.TrimSpace(v) == "" {
		return 900, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 900, []error{fmt.Errorf("FONT_S3_PRESIGN_TTL_SECONDS must be an integer: %w", err)}
	}
	if n < 1 || n > 900 {
		return 900, []error{fmt.Errorf("FONT_S3_PRESIGN_TTL_SECONDS must be between 1 and 900, got %d", n)}
	}
	return n, nil
}

func parseFontStorage(lookup lookupFunc) (FontStorage, []error) {
	cfg, errs := parseS3(lookup, "FONT_S3_", true, true)
	ttl, ttlErrs := parseFontPresignTTL(lookup)
	errs = append(errs, ttlErrs...)
	return FontStorage{S3: cfg, PresignTTL: time.Duration(ttl) * time.Second}, errs
}

// LoadFontStorage reads only the font object storage settings.
func LoadFontStorage() (FontStorage, error) {
	fs, errs := parseFontStorage(os.LookupEnv)
	if err := errors.Join(errs...); err != nil {
		return FontStorage{}, fmt.Errorf("invalid font storage config: %w", err)
	}
	return fs, nil
}

// DefaultForTest returns a fully populated configuration for unit tests.
func DefaultForTest() *Config {
	return &Config{
		Role:                      RoleHandwriting,
		LicenseDBDSN:              "user:pass@tcp(127.0.0.1:3306)/license?parseTime=true",
		HandwritingDBDSN:          "user:pass@tcp(127.0.0.1:3306)/handwriting?parseTime=true",
		RedisAddr:                 "127.0.0.1:6379",
		FontS3: S3Config{
			Endpoint:       "127.0.0.1:9000",
			Region:         "us-east-1",
			Bucket:         "handwriting-fonts",
			AccessKey:      "minio",
			SecretKey:      "minio-secret",
			UseSSL:         false,
			ForcePathStyle: true,
		},
		FontPresignTTLSec: 900,
		S3: S3Config{
			Endpoint:       "127.0.0.1:9000",
			Region:         "us-east-1",
			Bucket:         "handwriting-private",
			AccessKey:      "minio",
			SecretKey:      "minio-secret",
			UseSSL:         false,
			ForcePathStyle: false,
		},
		LicenseGRPCListenAddr:     ":9090",
		LicenseGRPCAddr:           "127.0.0.1:9090",
		LicenseClientID:           "client-1",
		LicenseClientSecret:       "secret",
		ProductID:                 "prod-1",
		PublicAPIBase:             "",
		FontCDNBase:               "",
		FontManifestRefreshSec:    60,
		KeyHashPepper:             "test-pepper",
		KeyKEK:                    make([]byte, 32),
		KeyKEKVersion:             1,
		AdminSessionSecret:        "test-session-secret",
		CSRFSecret:                "test-csrf-secret",
		AllowedOrigin:             "http://localhost:5173",
		HandwritingAllowedOrigins: []string{"http://localhost:5173"},
		CookieSecure:              false,
		CookieSameSite:            "lax",
		AdminSessionTTL:           8 * time.Hour,
		RenderJobStream:           "render:jobs",
		RenderResultStream:        "render:results",
		ImportJobStream:           "import:jobs",
		ImportResultStream:        "import:results",
		ImportMaxBytes:            30 << 20,
		ImportMaxPages:            100,
		ImportPageTTL:             24 * time.Hour,
		ImportRateLimitPerHour:    60,
		PDFTTL:                    24 * time.Hour,
		AssetTTL:                  7 * 24 * time.Hour,
		DefaultDailyExportCap:     20,
		DefaultDailyPageCap:       300,
		DefaultMaxPagesPerJob:     100,
	}
}
