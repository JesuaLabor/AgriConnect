package config

import (
	"os"
	"strconv"
)

// Config holds all configuration for the application.
type Config struct {
	MongoURI     string
	DBName       string
	JWTSecret    string
	JWTExpiryHrs int
	Port         string
	UploadDir    string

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

	// AuditRetentionDays > 0 expires audit entries after that many days; 0 keeps them forever.
	AuditRetentionDays int

	// MemberAppURL is where invited farmers, buyers and suppliers open their invitation link (for example the
	// mobile PWA). Empty means the same as APP_BASE_URL.
	MemberAppURL string

	// Optional bootstrap Super Admin; seeding is skipped unless both are set.
	SeedAdminEmail    string
	SeedAdminPassword string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() *Config {
	cfg := &Config{
		MongoURI:          getEnv("MONGO_URI", "mongodb://localhost:27017"),
		DBName:            getEnv("DB_NAME", "agriconnect"),
		JWTSecret:         getEnv("JWT_SECRET", ""),
		JWTExpiryHrs:      getEnvInt("JWT_EXPIRY_HOURS", 24),
		Port:              getEnv("PORT", "8080"),
		UploadDir:         getEnv("UPLOAD_DIR", "./uploads"),
		R2AccountID:       getEnv("R2_ACCOUNT_ID", ""),
		R2AccessKeyID:     getEnv("R2_ACCESS_KEY_ID", ""),
		R2SecretAccessKey: getEnv("R2_SECRET_ACCESS_KEY", ""),
		R2BucketName:      getEnv("R2_BUCKET_NAME", ""),
		R2PublicURL:       getEnv("R2_PUBLIC_URL", ""),
		CloudinaryCloudName: getEnv("CLOUDINARY_CLOUD_NAME", ""),
		CloudinaryAPIKey:    getEnv("CLOUDINARY_API_KEY", ""),
		CloudinaryAPISecret: getEnv("CLOUDINARY_API_SECRET", ""),
		BrevoAPIKey:       getEnv("BREVO_API_KEY", ""),
		AppBaseURL:        getEnv("APP_BASE_URL", "http://localhost:5173"),
		MemberAppURL:      getEnv("MEMBER_APP_URL", ""),
		CORSOrigins:       getEnv("CORS_ORIGINS", ""),
		AuditRetentionDays: getEnvInt("AUDIT_RETENTION_DAYS", 0),
		ProgramListMaxMB:   getEnvInt("PROGRAM_LIST_MAX_MB", 10),
		SeedAdminEmail:    getEnv("SEED_ADMIN_EMAIL", ""),
		SeedAdminPassword: getEnv("SEED_ADMIN_PASSWORD", ""),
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
