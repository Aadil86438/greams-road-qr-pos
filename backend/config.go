package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration loaded once at startup.
type Config struct {
	AppEnv               string
	Port                 string
	DemoMode             bool
	AllowedOrigins       []string
	FrontendBaseURL      string
	DBHost               string
	DBPort               string
	DBUser               string
	DBPassword           string
	DBName               string
	DBMaintenanceDB      string
	DBSSLMode            string
	DBMaxOpenConns       int
	DBMaxIdleConns       int
	SessionSecret        string
	CookieSecure         bool
	DemoPaymentPIN       string
	SessionTTL           time.Duration
	StaffSessionTTL      time.Duration
	RateLimitMaxAttempts int
	RateLimitLockout     time.Duration
}

// LoadConfig reads optional .env file and environment variables.
func LoadConfig(envPath string) Config {
	loadDotEnv(envPath)

	originsRaw := getEnv("ALLOWED_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		trimmed := strings.TrimSpace(o)
		if trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	return Config{
		AppEnv:               getEnv("APP_ENV", "development"),
		Port:                 getEnv("PORT", "8080"),
		DemoMode:             getEnvBool("DEMO_MODE", true),
		AllowedOrigins:       origins,
		FrontendBaseURL:      strings.TrimRight(getEnv("FRONTEND_BASE_URL", "http://localhost:5173"), "/"),
		DBHost:               getEnv("DB_HOST", "localhost"),
		DBPort:               getEnv("DB_PORT", "5432"),
		DBUser:               getEnv("DB_USER", "postgres"),
		DBPassword:           getEnv("DB_PASSWORD", ""),
		DBName:               getEnv("DB_NAME", "fruitshop_saas"),
		DBMaintenanceDB:      getEnv("DB_MAINTENANCE_DB", "postgres"),
		DBSSLMode:            getEnv("DB_SSLMODE", "disable"),
		DBMaxOpenConns:       getEnvInt("DB_MAX_OPEN_CONNS", 25),
		DBMaxIdleConns:       getEnvInt("DB_MAX_IDLE_CONNS", 10),
		SessionSecret:        getEnv("SESSION_SECRET", "dev-ephemeral-secret-change-in-production"),
		CookieSecure:         getEnvBool("COOKIE_SECURE", false),
		DemoPaymentPIN:       getEnv("DEMO_PAYMENT_PIN", "1101"),
		SessionTTL:           time.Duration(getEnvInt("SESSION_TTL_HOURS", 12)) * time.Hour,
		StaffSessionTTL:      time.Duration(getEnvInt("STAFF_SESSION_TTL_HOURS", 24)) * time.Hour,
		RateLimitMaxAttempts: getEnvInt("RATE_LIMIT_MAX_ATTEMPTS", 5),
		RateLimitLockout:     time.Duration(getEnvInt("RATE_LIMIT_LOCKOUT_SECONDS", 120)) * time.Second,
	}
}

func loadDotEnv(path string) {
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(raw), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		idx := strings.IndexByte(trimmed, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		val := strings.TrimSpace(trimmed[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err == nil {
			return b
		}
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v, ok := os.LookupEnv(key); ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil {
			return n
		}
	}
	return fallback
}
