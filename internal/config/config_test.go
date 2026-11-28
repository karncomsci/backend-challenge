package config

import (
	"testing"
	"time"
)

// testSecret is exactly MinJWTSecretLength characters long.
const testSecret = "0123456789abcdef0123456789abcdef"

func envFrom(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoad(t *testing.T) {
	t.Run("applies defaults when only required values are set", func(t *testing.T) {
		cfg, err := Load(envFrom(map[string]string{
			"MONGO_URI":  "mongodb://db:27017",
			"JWT_SECRET": testSecret,
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := Config{
			HTTPPort:  "8080",
			GRPCPort:  "50051",
			MongoURI:  "mongodb://db:27017",
			MongoDB:   "user_management",
			JWTSecret: testSecret,
			JWTTTL:    15 * time.Minute,
		}
		if cfg != want {
			t.Errorf("got %+v, want %+v", cfg, want)
		}
	})

	t.Run("reads every value", func(t *testing.T) {
		cfg, err := Load(envFrom(map[string]string{
			"HTTP_PORT":  "9000",
			"GRPC_PORT":  "9001",
			"MONGO_URI":  "mongodb://db:27017",
			"MONGO_DB":   "custom",
			"JWT_SECRET": testSecret,
			"JWT_TTL":    "1h",
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.HTTPPort != "9000" || cfg.GRPCPort != "9001" || cfg.MongoDB != "custom" || cfg.JWTTTL != time.Hour {
			t.Errorf("unexpected config: %+v", cfg)
		}
	})

	t.Run("fails on missing or invalid values", func(t *testing.T) {
		tests := map[string]map[string]string{
			"missing MONGO_URI":              {"JWT_SECRET": testSecret},
			"missing JWT_SECRET":             {"MONGO_URI": "mongodb://db:27017"},
			"malformed JWT_TTL":              {"MONGO_URI": "mongodb://db:27017", "JWT_SECRET": testSecret, "JWT_TTL": "soon"},
			"negative JWT_TTL":               {"MONGO_URI": "mongodb://db:27017", "JWT_SECRET": testSecret, "JWT_TTL": "-5m"},
			"example JWT_SECRET":             {"MONGO_URI": "mongodb://db:27017", "JWT_SECRET": "change-me"},
			"JWT_SECRET one character short": {"MONGO_URI": "mongodb://db:27017", "JWT_SECRET": testSecret[1:]},
		}
		for name, env := range tests {
			if _, err := Load(envFrom(env)); err == nil {
				t.Errorf("%s: got nil error, want a failure", name)
			}
		}
	})
}
