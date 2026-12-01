// Package testsupport holds helpers shared by integration tests. It is imported by tests only.
package testsupport

import (
	"os"
	"testing"

	"backend/internal/config"
)

// missingDatabaseHelp explains how to provide the disposable test database (testing.md).
const missingDatabaseHelp = `integration tests need the disposable PostgreSQL from docker-compose.test.yaml.
Start it and run the tests through the helper script, which passes the connection settings:
  scripts/test-backend.sh   (Windows: scripts/test-backend.ps1)
Configuration problem: %v`

// DatabaseConfig returns the connection settings of the disposable test database, read from the
// same environment variables the backend uses. It fails the test when they are missing: these
// tests must run against a real PostgreSQL and are never skipped silently.
func DatabaseConfig(t *testing.T) config.DatabaseConfig {
	t.Helper()
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		t.Fatalf(missingDatabaseHelp, err)
	}
	return cfg.Database
}
