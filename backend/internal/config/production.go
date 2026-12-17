package config

import (
	"fmt"
	"net/url"
	"strings"
)

// placeholders are values copied from an example file; none of them is ever a real secret.
var placeholders = []string{"replace", "changeme", "change-me", "change_me", "example", "your-", "your_", "placeholder", "secret-here", "xxxx", "todo", "password", "insert"}

func looksLikePlaceholder(v string) bool {
	l := strings.ToLower(v)
	for _, p := range placeholders {
		if strings.Contains(l, p) {
			return true
		}
	}
	return false
}

func localHost(h string) bool {
	h = strings.ToLower(h)
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "0.0.0.0" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".localhost")
}

// Problems lists what is wrong with the settings. The JWT secret length is always checked. In production (APP_ENV=production) a
// missing, short or placeholder secret, a missing CORS list or proxy list, a local database or web address, plain-http addresses and
// test-only switches are all refused, so a deployment with the example file's values never starts.
func (c *Config) Problems() []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	if len(c.JWTSecret) < 32 {
		add("JWT_SECRET must be set to a random string of at least 32 characters (openssl rand -hex 32)")
	}
	if !c.Production {
		return out
	}
	if looksLikePlaceholder(c.JWTSecret) {
		add("JWT_SECRET looks like an example value; generate a real one with openssl rand -hex 32")
	}
	if strings.TrimSpace(c.AIKeyEncryptionKey) == "" {
		add("AI_KEY_ENCRYPTION_KEY is required (openssl rand -base64 32)")
	} else if looksLikePlaceholder(c.AIKeyEncryptionKey) {
		add("AI_KEY_ENCRYPTION_KEY looks like an example value")
	}
	if c.JobsSecret != "" && (len(c.JobsSecret) < 32 || looksLikePlaceholder(c.JobsSecret)) {
		add("JOBS_SECRET must be a random string of at least 32 characters, or empty to switch the jobs route off")
	}
	if strings.TrimSpace(c.CORSOrigins) == "" {
		add("CORS_ORIGINS must list the web and phone app addresses (empty allows any local-network origin)")
	}
	if strings.TrimSpace(c.TrustedProxies) == "" {
		add("TRUSTED_PROXIES must list the proxy in front of the API (Render, Cloudflare); without it every visitor shares one address and one sign-in limit")
	}
	if u, err := url.Parse(c.MongoURI); err != nil || c.MongoURI == "" {
		add("MONGO_URI is not a valid address")
	} else if localHost(u.Hostname()) {
		add("MONGO_URI points at this machine; a production database is a hosted one with a user and a password")
	} else if u.User == nil {
		add("MONGO_URI has no user and password")
	}
	for name, v := range map[string]string{"APP_BASE_URL": c.AppBaseURL, "MEMBER_APP_URL": c.MemberAppURL} {
		if v == "" && name == "MEMBER_APP_URL" {
			continue
		}
		u, err := url.Parse(v)
		if err != nil || u.Host == "" {
			add("%s must be the public address of the app", name)
		} else if u.Scheme != "https" || localHost(u.Hostname()) {
			add("%s must be an https address that is not on this machine (it is put in e-mailed links)", name)
		}
	}
	for _, o := range strings.Split(c.CORSOrigins, ",") {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		u, err := url.Parse(o)
		if err != nil || u.Host == "" {
			add("CORS_ORIGINS has an entry that is not an address: %q", o)
		} else if o == "*" || (u.Scheme != "https" && u.Scheme != "capacitor") {
			add("CORS_ORIGINS entry %q must be https (the Android app's own origin https://localhost is allowed)", o)
		}
	}
	if (c.WebPushPublicKey == "") != (c.WebPushPrivateKey == "") {
		add("WEBPUSH_VAPID_PUBLIC_KEY and WEBPUSH_VAPID_PRIVATE_KEY must be set together (go run ./cmd/admin vapid-keys), or both left empty to keep notifications off")
	}
	if c.WebPushPublicKey != "" && !(strings.HasPrefix(c.WebPushSubject, "mailto:") || strings.HasPrefix(c.WebPushSubject, "https://")) {
		add("WEBPUSH_SUBJECT must be a mailto: or https:// contact for the push services (for example mailto:admin@your-domain)")
	}
	if c.WebPushAllowPrivate {
		add("WEBPUSH_ALLOW_PRIVATE_URLS lets the server send to addresses on its own network; it exists for tests only")
	}
	if c.MetricsToken != "" && (len(c.MetricsToken) < 32 || looksLikePlaceholder(c.MetricsToken)) {
		add("METRICS_TOKEN must be a random string of at least 32 characters, or empty to switch the metrics route off")
	}
	if c.VirusScanAddr == "" {
		add("VIRUS_SCAN_ADDR is required: the host:port of a ClamAV daemon that checks videos and beneficiary lists, or \"off\" to run without scanning on purpose")
	}
	if !c.cloudStorage() && !c.AllowLocalUploads {
		add("uploads (profile photos, listing and post pictures, videos) would be kept on the server's own disk, which a hosted service wipes at every deploy: set the CLOUDINARY_* or R2_* variables, or ALLOW_LOCAL_UPLOADS=true if UPLOAD_DIR is a persistent volume")
	}
	if c.AIAllowPrivateURLs {
		add("AI_ALLOW_PRIVATE_URLS lets the assistant call addresses on the server's own network; it exists for tests only")
	}
	if c.FieldReportAllowPrivate || c.FieldReportSTACURL != "" || c.FieldReportAssetBase != "" {
		add("FIELD_REPORT_STAC_URL, FIELD_REPORT_ASSET_BASE and FIELD_REPORT_ALLOW_PRIVATE_URLS point the field report at other imagery hosts; they exist for tests only")
	}
	if c.AccessTokenMinutes > 15 {
		add("JWT_ACCESS_MINUTES must be at most 15 in production (a revoked session works until its access token expires)")
	}
	if c.BcryptCost < 12 {
		add("BCRYPT_COST must be at least 12 in production")
	}
	if c.SeedAdminPassword != "" && (len(c.SeedAdminPassword) < 16 || looksLikePlaceholder(c.SeedAdminPassword)) {
		add("SEED_ADMIN_PASSWORD is short or an example value (it is only the first password: the admin must change it at first sign-in)")
	}
	return out
}

// cloudStorage reports whether uploads go to Cloudinary or R2: the same two conditions storage.New uses, in the same order of meaning.
func (c *Config) cloudStorage() bool {
	cloudinary := c.CloudinaryCloudName != "" && c.CloudinaryAPIKey != "" && c.CloudinaryAPISecret != ""
	r2 := c.R2BucketName != "" && c.R2AccessKeyID != "" && c.R2SecretAccessKey != "" && c.R2AccountID != ""
	return cloudinary || r2
}
