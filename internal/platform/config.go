package platform

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	Port                string
	DatabaseURL         string
	DatabaseURLDirect   string
	SimSpeed            float64
	EvalEnabled         bool
	EvalMaxActiveUsers  int
	EvalTokenTTL        time.Duration
	AllowedOrigins      []string
	AllowedHosts        []string
	MaxBodyBytes        int64
	RateLimitPerMin     int
	EvalRateLimitPerMin int
	GoogleClientIDs     []string
	MCPOAuthIssuer      string
	MCPOAuthResourceURL string
	WorkOSAPIKey        string
	WorkOSClientID      string
	WorkOSRedirectURI   string
	DataDir             string
}

// LoadConfig reads Config from environment variables with safe MVP defaults.
func LoadConfig() Config {
	return Config{
		Port:                envOr("PORT", "8080"),
		DatabaseURL:         envOr("DATABASE_URL", ""),
		DatabaseURLDirect:   envOr("DATABASE_URL_DIRECT", ""),
		SimSpeed:            envFloat("SIM_SPEED", 1.0),
		EvalEnabled:         envBool("EVAL_ENABLED", false),
		EvalMaxActiveUsers:  envInt("EVAL_MAX_ACTIVE_USERS", 100),
		EvalTokenTTL:        time.Duration(envInt("EVAL_TOKEN_TTL_MIN", 30)) * time.Minute,
		AllowedOrigins:      envCSV("ALLOWED_ORIGINS", []string{"http://localhost:8081", "http://127.0.0.1:8081", "http://localhost:19006"}),
		AllowedHosts:        envCSV("ALLOWED_HOSTS", []string{"localhost", "127.0.0.1"}),
		MaxBodyBytes:        int64(envInt("MAX_BODY_BYTES", 64*1024)),
		RateLimitPerMin:     envInt("RATE_LIMIT_PER_MIN", 120),
		EvalRateLimitPerMin: envInt("EVAL_RATE_LIMIT_PER_MIN", 60),
		GoogleClientIDs:     envCSV("GOOGLE_CLIENT_IDS", nil),
		MCPOAuthIssuer:      envOr("MCP_OAUTH_ISSUER", ""),
		MCPOAuthResourceURL: envOr("MCP_OAUTH_RESOURCE_URL", ""),
		WorkOSAPIKey:        envOr("WORKOS_API_KEY", ""),
		WorkOSClientID:      envOr("WORKOS_CLIENT_ID", ""),
		WorkOSRedirectURI:   envOr("WORKOS_REDIRECT_URI", ""),
		DataDir:             envOr("DATA_DIR", "data/twiggy_genie_v1"),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func envFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		return fallback
	}
	return f
}

func envBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	default:
		return fallback
	}
}

func envCSV(key string, fallback []string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
