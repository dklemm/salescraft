package testutil

import (
	"testing"

	"github.com/chaordic-io/crm/server/internal/config"
)

// TestEnv is a valid environment for config.Load. The secrets in it are test values.
func TestEnv() map[string]string {
	return map[string]string{ //nolint:gosec // G101: test credentials, used only against test services
		config.EnvHTTPAddr:      "127.0.0.1:0",
		config.EnvDatabaseURL:   "postgres://crm_app:test-password@localhost:5432/crm",
		config.EnvDatabaseOwner: "postgres://crm_owner:test-password@localhost:5432/crm",
		config.EnvBaseDomain:    "crm.test",
		config.EnvSMTPURL:       "smtp://localhost:1025",
		config.EnvSessionKey:    "dGVzdC1zZXNzaW9uLWtleS10ZXN0LXNlc3Npb24ta2V5LTAx", // 36 bytes
	}
}

// Config loads TestEnv with the overrides applied, failing the test if it does not load.
func Config(tb testing.TB, overrides map[string]string) config.Config {
	tb.Helper()
	env := TestEnv()
	for k, v := range overrides {
		env[k] = v
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		tb.Fatalf("test configuration: %v", err)
	}
	return cfg
}
