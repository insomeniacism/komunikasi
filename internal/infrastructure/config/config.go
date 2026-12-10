package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	AppEnv            string
	AppHost           string
	AppPort           string
	AppDomain         string
	AppAccountDomain  string
	AllowRegistration bool
	WebDistDir        string
	MariaDBDSN        string
	RedisAddr         string
	RedisPassword     string
	// FederationDevInsecure lets two local nodes federate (private IPs, self-signed TLS). Never in production.
	FederationDevInsecure bool
	MediaDir              string
	MediaMaxBytes         int64
}

func Load() Config {
	domain := envOr("APP_DOMAIN", "localhost:8083")
	return Config{
		AppEnv:                envOr("APP_ENV", "development"),
		AppHost:               envOr("APP_HOST", "127.0.0.1"),
		AppPort:               envOr("APP_PORT", "8083"),
		AppDomain:             domain,
		AppAccountDomain:      envOr("APP_ACCOUNT_DOMAIN", domain),
		AllowRegistration:     envBool("ALLOW_REGISTRATION", true),
		WebDistDir:            envOr("WEB_DIST_DIR", "./web/dist"),
		MariaDBDSN:            os.Getenv("MARIADB_DSN"),
		RedisAddr:             envOr("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:         os.Getenv("REDIS_PASSWORD"),
		FederationDevInsecure: envBool("FEDERATION_DEV_INSECURE", false),
		MediaDir:              envOr("MEDIA_DIR", "./media"),
		MediaMaxBytes:         int64(envInt("MEDIA_MAX_MB", 8)) << 20,
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	switch strings.ToLower(envOr(key, "")) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if n, err := strconv.Atoi(envOr(key, "")); err == nil && n > 0 {
		return n
	}
	return fallback
}
