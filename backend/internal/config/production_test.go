package config

import (
	"strings"
	"testing"
)

func good() *Config {
	return &Config{
		Production: true, JWTSecret: strings.Repeat("a1b2", 10), AIKeyEncryptionKey: "mV3pXq8uF2dZ0wHn6bTj1sYc4eLr9oKa5gUi7xNfQhE=",
		CORSOrigins: "https://app.agri.ph,https://m.agri.ph,https://localhost", TrustedProxies: "103.21.244.0/22",
		MongoURI: "mongodb+srv://agri:Zk3pQ9@cluster0.abcde.mongodb.net/?retryWrites=true", AppBaseURL: "https://app.agri.ph", MemberAppURL: "https://m.agri.ph",
		AccessTokenMinutes: 10, BcryptCost: 12, JobsSecret: strings.Repeat("9f", 20), VirusScanAddr: "clamav.internal:3310",
		CloudinaryCloudName: "agri", CloudinaryAPIKey: "k", CloudinaryAPISecret: "s",
	}
}

func TestAGoodProductionConfigHasNoProblems(t *testing.T) {
	if p := good().Problems(); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
}

func TestProductionRefusesEveryBadSetting(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"short JWT secret":        func(c *Config) { c.JWTSecret = "short" },
		"example JWT secret":      func(c *Config) { c.JWTSecret = "replace-with-openssl-rand-hex-32-output" },
		"no master key":           func(c *Config) { c.AIKeyEncryptionKey = "" },
		"example master key":      func(c *Config) { c.AIKeyEncryptionKey = "your-key-here-base64" },
		"short jobs secret":       func(c *Config) { c.JobsSecret = "abc" },
		"no CORS list":            func(c *Config) { c.CORSOrigins = "" },
		"http CORS origin":        func(c *Config) { c.CORSOrigins = "http://app.agri.ph" },
		"wildcard CORS":           func(c *Config) { c.CORSOrigins = "*" },
		"plain-http localhost":    func(c *Config) { c.CORSOrigins = "https://app.agri.ph,http://localhost:5173" },
		"no trusted proxies":      func(c *Config) { c.TrustedProxies = "" },
		"local database":          func(c *Config) { c.MongoURI = "mongodb://localhost:27017" },
		"database without login":  func(c *Config) { c.MongoURI = "mongodb://db.example.net:27017" },
		"http app address":        func(c *Config) { c.AppBaseURL = "http://app.agri.ph" },
		"local app address":       func(c *Config) { c.AppBaseURL = "https://localhost:5173" },
		"http member address":     func(c *Config) { c.MemberAppURL = "http://m.agri.ph" },
		"private AI addresses":    func(c *Config) { c.AIAllowPrivateURLs = true },
		"other imagery host":      func(c *Config) { c.FieldReportSTACURL = "https://stac.evil.example/v1" },
		"other imagery files":     func(c *Config) { c.FieldReportAssetBase = "https://files.evil.example/" },
		"private imagery hosts":   func(c *Config) { c.FieldReportAllowPrivate = true },
		"long access tokens":      func(c *Config) { c.AccessTokenMinutes = 120 },
		"weak bcrypt":             func(c *Config) { c.BcryptCost = 8 },
		"short metrics token":     func(c *Config) { c.MetricsToken = "short" },
		"example metrics token":   func(c *Config) { c.MetricsToken = "replace-with-a-long-random-token-1234567" },
		"no virus scanner choice": func(c *Config) { c.VirusScanAddr = "" },
		"local-only uploads":      func(c *Config) { c.CloudinaryCloudName = "" },
		"half-set Cloudinary":     func(c *Config) { c.CloudinaryAPISecret = "" },
		"example admin password":  func(c *Config) { c.SeedAdminPassword = "Password-Example-123" },
	} {
		c := good()
		mutate(c)
		if len(c.Problems()) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestOutsideProductionOnlyTheSecretLengthIsChecked(t *testing.T) {
	c := &Config{JWTSecret: "short"}
	if len(c.Problems()) != 1 {
		t.Errorf("dev problems: %v", c.Problems())
	}
	c.JWTSecret = strings.Repeat("x", 40)
	if len(c.Problems()) != 0 {
		t.Errorf("a dev config with a long secret was refused: %v", c.Problems())
	}
}

// Saying "off" is a choice the operator makes on purpose; it is the only way to run production without a scanner.
func TestProductionAcceptsAnExplicitScannerOff(t *testing.T) {
	c := good()
	c.VirusScanAddr = "off"
	if p := c.Problems(); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
}

// Cloudinary or R2 keeps uploads off the server's disk; ALLOW_LOCAL_UPLOADS is the only other way, and it is a choice made on purpose.
func TestProductionNeedsCloudStorageOrAnExplicitLocalChoice(t *testing.T) {
	c := good()
	c.CloudinaryCloudName, c.CloudinaryAPIKey, c.CloudinaryAPISecret = "", "", ""
	if len(c.Problems()) != 1 {
		t.Fatalf("local-only uploads: %v", c.Problems())
	}
	c.AllowLocalUploads = true
	if p := c.Problems(); len(p) != 0 {
		t.Fatalf("explicit local choice refused: %v", p)
	}
	c.AllowLocalUploads = false
	c.R2AccountID, c.R2AccessKeyID, c.R2SecretAccessKey, c.R2BucketName = "a", "b", "c", "d"
	if p := c.Problems(); len(p) != 0 {
		t.Fatalf("R2 refused: %v", p)
	}
}
