package config

import (
	"errors"
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	DatabaseURL                  string
	WebshareAPIKey               string
	InternalAPIKey               string
	DefaultLeaseTTLSeconds       int
	SyncIntervalHours            int
	LeaseExpiryCheckIntervalSecs int
	DBMaxOpenConns               int
	DBMaxIdleConns               int
}

func LoadConfig() (*Config, error) {
	err := godotenv.Load()
	if err != nil && !os.IsNotExist(err) {
		log.Printf("Warning: Error loading .env file: %v", err)
	}

	cfg := &Config{
		DatabaseURL:                  getEnv("DATABASE_URL", ""),
		WebshareAPIKey:               getEnv("WEBSHARE_API_KEY", ""),
		InternalAPIKey:               getEnv("INTERNAL_API_KEY", ""),
		DefaultLeaseTTLSeconds:       getEnvAsInt("DEFAULT_LEASE_TTL_SECONDS", 1800),
		SyncIntervalHours:            getEnvAsInt("SYNC_INTERVAL_HOURS", 24),
		LeaseExpiryCheckIntervalSecs: getEnvAsInt("LEASE_EXPIRY_CHECK_INTERVAL_SECONDS", 60),
		DBMaxOpenConns:               getEnvAsInt("DB_MAX_OPEN_CONNS", 50),
		DBMaxIdleConns:               getEnvAsInt("DB_MAX_IDLE_CONNS", 25),
	}

	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL environment variable is required")
	}

	if cfg.InternalAPIKey == "" {
		return nil, errors.New("INTERNAL_API_KEY environment variable is required")
	}

	return cfg, nil
}

func getEnv(key string, defaultVal string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultVal
}

func getEnvAsInt(name string, defaultVal int) int {
	valueStr := getEnv(name, "")
	if value, err := strconv.Atoi(valueStr); err == nil {
		return value
	}
	return defaultVal
}
