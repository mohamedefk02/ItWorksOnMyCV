package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds validated runtime configuration loaded from environment variables.
type Config struct {
	AppEnv             string
	LogLevel           string
	APIPort            string
	DatabaseURL        string
	AutoMigrate        bool
	CORSAllowedOrigins []string
	DataDir            string
	CompilerURL        string

	AdminEmail    string
	AdminPassword string
	SessionSecret string

	GeminiAPIKey         string
	GeminiModelFast      string
	GeminiModelReasoning string

	SearchProvider string
	SearchAPIKey   string
}

// Load reads environment variables with sensible development defaults and validates them.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:               getEnv("APP_ENV", "development"),
		LogLevel:             getEnv("LOG_LEVEL", "info"),
		APIPort:              getEnv("API_PORT", "8080"),
		DatabaseURL:          strings.TrimSpace(os.Getenv("DATABASE_URL")),
		AutoMigrate:          getEnvBool("AUTO_MIGRATE", true),
		CORSAllowedOrigins:   splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000")),
		DataDir:              getEnv("DATA_DIR", "./data"),
		CompilerURL:          getEnv("COMPILER_URL", "http://localhost:8090"),
		AdminEmail:           getEnv("ADMIN_EMAIL", "admin@local.test"),
		AdminPassword:        os.Getenv("ADMIN_PASSWORD"),
		SessionSecret:        os.Getenv("SESSION_SECRET"),
		GeminiAPIKey:         os.Getenv("GEMINI_API_KEY"),
		GeminiModelFast:      getEnv("GEMINI_MODEL_FAST", "gemini-2.5-flash"),
		GeminiModelReasoning: getEnv("GEMINI_MODEL_REASONING", "gemini-2.5-pro"),
		SearchProvider:       getEnv("SEARCH_PROVIDER", "tavily"),
		SearchAPIKey:         os.Getenv("SEARCH_API_KEY"),
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate enforces required invariants so misconfigurations fail fast on startup.
func (c Config) Validate() error {
	port, err := strconv.Atoi(c.APIPort)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid API_PORT %q: must be between 1 and 65535", c.APIPort)
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return fmt.Errorf("DATA_DIR must not be empty")
	}
	if c.AppEnv == "production" {
		if c.DatabaseURL == "" {
			return fmt.Errorf("DATABASE_URL is required in production")
		}
		if len(c.SessionSecret) < 32 {
			return fmt.Errorf("SESSION_SECRET must be at least 32 characters in production")
		}
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
