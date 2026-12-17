package config

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/database"
)

// Config holds all configuration for the application.
type Config struct {
	MongoURI string
	// Pool of the one MongoDB client of this API copy (MONGO_MAX_POOL, MONGO_MIN_POOL, MONGO_MAX_IDLE_SECONDS, MONGO_SELECT_SECONDS).
	MongoMaxPool, MongoMinPool, MongoMaxIdleSeconds, MongoSelectSeconds int
	// Chat limits per person (CHAT_MESSAGES_PER_MINUTE, CHAT_NEW_CONVERSATIONS_PER_DAY, CHAT_NEW_CONVERSATIONS_PER_DAY_STAFF); 0 turns one off.
	ChatMessagesPerMinute, ChatNewPerDay, ChatNewPerDayStaff int
	// RedisURL (REDIS_URL, redis:// or rediss://): shared state for several API copies. Empty = one copy, nothing shared.
	RedisURL string
	// On SIGTERM: report not-ready for DrainDelaySeconds (the load balancer stops sending), then finish requests for up to ShutdownGraceSeconds.
	DrainDelaySeconds, ShutdownGraceSeconds int
	DBName                                  string
	JWTSecret                               string
	// AccessTokenMinutes is the life of an access token (default 10, at most 120). Sessions last longer through refresh tokens.
	AccessTokenMinutes int
	Port               string
	UploadDir          string

	// Cloudflare R2 / S3-compatible cloud storage
	R2AccountID       string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2BucketName      string
	R2PublicURL       string

	// Cloudinary (takes precedence over R2 when set)
	CloudinaryCloudName string
	CloudinaryAPIKey    string
	CloudinaryAPISecret string

	// Brevo (transactional email)
	BrevoAPIKey string
	AppBaseURL  string

	// CORSOrigins is a comma-separated allow-list; empty means dev-only origins (localhost / private LAN).
	CORSOrigins string

	// ProgramListMaxMB caps the beneficiary-list PDF a staff member may upload (1-100).
	ProgramListMaxMB int

	// VirusScanAddr is the host:port of a ClamAV daemon that checks videos and beneficiary-list PDFs. Empty = not scanned (development);
	// "off" = scanning switched off on purpose (production accepts that only when written down). VirusScanTimeoutSec is per file.
	// Web Push: the VAPID key pair (base64url, made by `go run ./cmd/admin vapid-keys`) and the contact in it (mailto: or https). Both keys empty =
	// notifications off. WebPushAllowPrivate lifts the push-service address checks for tests only.
	WebPushPublicKey    string
	WebPushPrivateKey   string
	WebPushSubject      string
	WebPushAllowPrivate bool

	// MetricsToken protects GET /api/internal/metrics (request counts and latency per route); empty = the route answers 404.
	MetricsToken string

	VirusScanAddr string
	// AllowLocalUploads (ALLOW_LOCAL_UPLOADS=true) is the operator's explicit choice to keep pictures and videos on the server's own disk in
	// production, which is only safe on a persistent volume. Without it production needs Cloudinary or R2 (see Problems).
	AllowLocalUploads   bool
	VirusScanTimeoutSec int

	// AuditRetentionDays > 0 expires audit entries after that many days; 0 keeps them forever.
	AuditRetentionDays int

	// MemberAppURL is where invited farmers, buyers and suppliers open their invitation link (for example the
	// mobile PWA). Empty means the same as APP_BASE_URL.
	MemberAppURL string

	// Billing. Prices are placeholders until BillingPricesConfirmed; invoices cannot be issued before. BillingVATPercent
	// stays 0 while the platform is not VAT registered; the seller details print on every billing statement.
	BillingPricesConfirmed bool
	BillingVATPercent      float64
	SellerName             string
	SellerAddress          string
	SellerTIN              string
	PaymentInstructions    string

	// JobsSecret protects POST /api/internal/jobs/run; empty disables the route.
	JobsSecret string

	// AI assistant. Tenants bring their own provider key; it is encrypted with AIKeyEncryptionKey (32 random bytes, base64).
	// Without it the assistant stays off. AIAllowPrivateURLs lifts the address guard and exists for tests only.
	AIEnabled             bool
	AIKeyEncryptionKey    string
	AIKeyEncryptionKeyOld string
	AIMaxDailyTokens      int
	AIRetentionDays       int
	// ChatRetentionDays and NotificationRetentionDays: the daily job deletes chat messages and notifications older than that (0 keeps them).
	ChatRetentionDays         int
	NotificationRetentionDays int
	AIAllowPrivateURLs        bool

	// Field Report: reading a drawn field's satellite photos. Off unless FieldReportEnabled. The imagery addresses default to the
	// public Earth Search ones; the three overrides exist for tests only and production refuses them.
	FieldReportEnabled       bool
	FieldReportMaxConcurrent int
	FieldReportPerHour       int // readings per farmer an hour
	FarmSubmitsPerDay        int // farms one farmer may send to their municipality in a day
	FieldReportSTACURL       string
	FieldReportAssetBase     string
	FieldReportAllowPrivate  bool

	// BcryptCost is the cost of new password hashes (10 to 15); older hashes are upgraded at sign-in.
	BcryptCost int
	// Failed sign-ins allowed per account and per client address in one window (minutes). TrustedProxies lists the proxies
	// whose forwarded client address is believed (comma-separated addresses or CIDR ranges); empty = the connecting address.
	LoginMaxAccount, LoginMaxIP, LoginWindowMinutes int
	// AlertEmailTo: comma-separated operator addresses that get a security alert. Empty = alerts are only logged.
	// SentryDSN: optional; crash reports go to Sentry (scrubbed, see internal/observability). Empty = nothing is sent anywhere.
	SentryDSN            string
	AlertEmailTo         string
	PlatformAllowedCIDRs string // PLATFORM_ALLOWED_CIDRS: optional; the Platform Admin API answers 404 to clients outside these ranges
	TrustedProxies       string
	AuthRatePerMinute    int // requests a minute per address to the public sign-in routes
	AuthRefreshPerMinute int // session renewals a minute per address (every signed-in device renews; phones share addresses)
	// StrictJSON refuses request bodies that carry a field the endpoint does not know. Off (log only) for the first release after the
	// rule was added, so old PWA versions and phones with queued requests keep working; turn it on one release later.
	StrictJSON bool

	// Production is APP_ENV=production: the API then refuses to start with missing, short, placeholder or dev-only settings (see Problems).
	Production bool
	// HIBPEnabled turns the breached-password check on (Pwned Passwords range API, k-anonymity; fails open).
	HIBPEnabled bool

	// Optional bootstrap Super Admin; seeding is skipped unless both are set.
	SeedAdminEmail    string
	SeedAdminPassword string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() *Config {
	cfg := &Config{
		MongoURI:                  getEnv("MONGO_URI", "mongodb://localhost:27017"),
		MongoMaxPool:              getEnvInt("MONGO_MAX_POOL", 100),
		MongoMinPool:              getEnvInt("MONGO_MIN_POOL", 0),
		MongoMaxIdleSeconds:       getEnvInt("MONGO_MAX_IDLE_SECONDS", 300),
		MongoSelectSeconds:        getEnvInt("MONGO_SELECT_SECONDS", 10),
		RedisURL:                  strings.TrimSpace(getEnv("REDIS_URL", "")),
		ChatMessagesPerMinute:     getEnvInt("CHAT_MESSAGES_PER_MINUTE", 30),
		ChatNewPerDay:             getEnvInt("CHAT_NEW_CONVERSATIONS_PER_DAY", 20),
		ChatNewPerDayStaff:        getEnvInt("CHAT_NEW_CONVERSATIONS_PER_DAY_STAFF", 200),
		DrainDelaySeconds:         getEnvInt("DRAIN_DELAY_SECONDS", 5),
		ShutdownGraceSeconds:      getEnvInt("SHUTDOWN_GRACE_SECONDS", 25),
		DBName:                    getEnv("DB_NAME", "agriconnect"),
		JWTSecret:                 getEnv("JWT_SECRET", ""),
		AccessTokenMinutes:        getEnvInt("JWT_ACCESS_MINUTES", 10),
		Port:                      getEnv("PORT", "8080"),
		UploadDir:                 getEnv("UPLOAD_DIR", "./uploads"),
		R2AccountID:               getEnv("R2_ACCOUNT_ID", ""),
		R2AccessKeyID:             getEnv("R2_ACCESS_KEY_ID", ""),
		R2SecretAccessKey:         getEnv("R2_SECRET_ACCESS_KEY", ""),
		R2BucketName:              getEnv("R2_BUCKET_NAME", ""),
		R2PublicURL:               getEnv("R2_PUBLIC_URL", ""),
		CloudinaryCloudName:       getEnv("CLOUDINARY_CLOUD_NAME", ""),
		CloudinaryAPIKey:          getEnv("CLOUDINARY_API_KEY", ""),
		CloudinaryAPISecret:       getEnv("CLOUDINARY_API_SECRET", ""),
		BrevoAPIKey:               getEnv("BREVO_API_KEY", ""),
		AppBaseURL:                getEnv("APP_BASE_URL", "http://localhost:5173"),
		MemberAppURL:              getEnv("MEMBER_APP_URL", ""),
		CORSOrigins:               getEnv("CORS_ORIGINS", ""),
		AuditRetentionDays:        getEnvInt("AUDIT_RETENTION_DAYS", 0),
		ProgramListMaxMB:          getEnvInt("PROGRAM_LIST_MAX_MB", 10),
		WebPushPublicKey:          strings.TrimSpace(getEnv("WEBPUSH_VAPID_PUBLIC_KEY", "")),
		WebPushPrivateKey:         strings.TrimSpace(getEnv("WEBPUSH_VAPID_PRIVATE_KEY", "")),
		WebPushSubject:            strings.TrimSpace(getEnv("WEBPUSH_SUBJECT", "")),
		WebPushAllowPrivate:       getEnv("WEBPUSH_ALLOW_PRIVATE_URLS", "") == "true",
		MetricsToken:              strings.TrimSpace(getEnv("METRICS_TOKEN", "")),
		VirusScanAddr:             strings.TrimSpace(getEnv("VIRUS_SCAN_ADDR", "")),
		AllowLocalUploads:         getEnv("ALLOW_LOCAL_UPLOADS", "") == "true",
		VirusScanTimeoutSec:       getEnvInt("VIRUS_SCAN_TIMEOUT_SEC", 30),
		BillingPricesConfirmed:    getEnv("BILLING_PRICES_CONFIRMED", "") == "true",
		BillingVATPercent:         getEnvFloat("BILLING_VAT_PERCENT", 0),
		SellerName:                getEnv("SELLER_NAME", "AgriConnect"),
		SellerAddress:             getEnv("SELLER_ADDRESS", ""),
		SellerTIN:                 getEnv("SELLER_TIN", ""),
		PaymentInstructions:       getEnv("PAYMENT_INSTRUCTIONS", ""),
		JobsSecret:                getEnv("JOBS_SECRET", ""),
		AIEnabled:                 getEnv("AI_ENABLED", "true") != "false",
		AIKeyEncryptionKey:        getEnv("AI_KEY_ENCRYPTION_KEY", ""),
		AIKeyEncryptionKeyOld:     getEnv("AI_KEY_ENCRYPTION_KEY_PREVIOUS", ""),
		AIMaxDailyTokens:          getEnvInt("AI_MAX_DAILY_TOKENS", 1_000_000),
		AIRetentionDays:           getEnvInt("AI_CONVERSATION_RETENTION_DAYS", 90),
		AIAllowPrivateURLs:        getEnv("AI_ALLOW_PRIVATE_URLS", "") == "true",
		FieldReportEnabled:        getEnv("FIELD_REPORT_ENABLED", "") == "true",
		FieldReportMaxConcurrent:  min(max(getEnvInt("FIELD_REPORT_MAX_CONCURRENT", 2), 1), 8),
		FieldReportPerHour:        min(max(getEnvInt("FIELD_REPORT_PER_HOUR", 6), 1), 60),
		FarmSubmitsPerDay:         min(max(getEnvInt("FARM_SUBMITS_PER_DAY", 10), 1), 100),
		FieldReportSTACURL:        strings.TrimSpace(getEnv("FIELD_REPORT_STAC_URL", "")),
		FieldReportAssetBase:      strings.TrimSpace(getEnv("FIELD_REPORT_ASSET_BASE", "")),
		FieldReportAllowPrivate:   getEnv("FIELD_REPORT_ALLOW_PRIVATE_URLS", "") == "true",
		ChatRetentionDays:         getEnvInt("CHAT_RETENTION_DAYS", 730),
		NotificationRetentionDays: getEnvInt("NOTIFICATION_RETENTION_DAYS", 90),
		BcryptCost:                getEnvInt("BCRYPT_COST", 12),
		LoginMaxAccount:           getEnvInt("LOGIN_MAX_FAILURES_ACCOUNT", 5),
		LoginMaxIP:                getEnvInt("LOGIN_MAX_FAILURES_IP", 20),
		LoginWindowMinutes:        getEnvInt("LOGIN_WINDOW_MINUTES", 15),
		TrustedProxies:            getEnv("TRUSTED_PROXIES", ""),
		AuthRatePerMinute:         getEnvInt("AUTH_RATE_LIMIT_PER_MIN", 20),
		AuthRefreshPerMinute:      getEnvInt("AUTH_REFRESH_LIMIT_PER_MIN", 60),
		StrictJSON:                getEnv("STRICT_JSON", "") == "true",
		Production:                getEnv("APP_ENV", "") == "production",
		PlatformAllowedCIDRs:      getEnv("PLATFORM_ALLOWED_CIDRS", ""),
		AlertEmailTo:              getEnv("ALERT_EMAIL_TO", ""),
		SentryDSN:                 getEnv("SENTRY_DSN", ""),
		HIBPEnabled:               getEnv("HIBP_ENABLED", "true") != "false",
		SeedAdminEmail:            getEnv("SEED_ADMIN_EMAIL", ""),
		SeedAdminPassword:         getEnv("SEED_ADMIN_PASSWORD", ""),
	}
	if cfg.BillingVATPercent < 0 || cfg.BillingVATPercent > 100 {
		cfg.BillingVATPercent = 0
	}
	if cfg.AIMaxDailyTokens < 10_000 {
		cfg.AIMaxDailyTokens = 1_000_000
	}
	if cfg.AIRetentionDays < 1 || cfg.AIRetentionDays > 730 {
		cfg.AIRetentionDays = 90
	}
	if cfg.ProgramListMaxMB < 1 || cfg.ProgramListMaxMB > 100 {
		cfg.ProgramListMaxMB = 10
	}
	return cfg
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

// MongoPool turns the settings into the client's pool; a value that makes no sense (zero or negative size, a minimum above the maximum) falls
// back to the safe default instead of starting a client that cannot work.
func (c *Config) MongoPool() database.Pool {
	p := database.DefaultPool()
	if c.MongoMaxPool > 0 {
		p.MaxSize = uint64(c.MongoMaxPool)
	}
	if c.MongoMinPool > 0 && c.MongoMinPool <= c.MongoMaxPool {
		p.MinSize = uint64(c.MongoMinPool)
	}
	if c.MongoMaxIdleSeconds >= 0 {
		p.MaxIdle = time.Duration(c.MongoMaxIdleSeconds) * time.Second
	}
	if c.MongoSelectSeconds > 0 {
		p.SelectionTO = time.Duration(c.MongoSelectSeconds) * time.Second
	}
	return p
}
