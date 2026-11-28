// Package config reads the service configuration from environment variables.
package config

import (
	"fmt"
	"time"
)

// Config holds every setting the service needs to start.
type Config struct {
	HTTPPort  string
	GRPCPort  string
	MongoURI  string
	MongoDB   string
	JWTSecret string
	JWTTTL    time.Duration
}

// Load reads the configuration through getenv (os.Getenv in production).
// MONGO_URI and JWT_SECRET are required: starting without them would mean an
// unusable or insecure service, so Load fails instead of guessing.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPPort:  valueOr(getenv("HTTP_PORT"), "8080"),
		GRPCPort:  valueOr(getenv("GRPC_PORT"), "50051"),
		MongoURI:  getenv("MONGO_URI"),
		MongoDB:   valueOr(getenv("MONGO_DB"), "user_management"),
		JWTSecret: getenv("JWT_SECRET"),
	}
	if cfg.MongoURI == "" {
		return Config{}, fmt.Errorf("MONGO_URI is required")
	}
	if cfg.JWTSecret == "" {
		return Config{}, fmt.Errorf("JWT_SECRET is required")
	}

	ttl, err := time.ParseDuration(valueOr(getenv("JWT_TTL"), "15m"))
	if err != nil {
		return Config{}, fmt.Errorf("JWT_TTL is not a valid duration: %w", err)
	}
	if ttl <= 0 {
		return Config{}, fmt.Errorf("JWT_TTL must be positive")
	}
	cfg.JWTTTL = ttl
	return cfg, nil
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
