package app

import (
	"testing"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/repositories"
	"github.com/stretchr/testify/require"
)

func setLegacyEnv(t *testing.T) {
	t.Helper()
	t.Setenv("MYSQL_USER", "legacyuser")
	t.Setenv("MYSQL_PASSWORD", "legacypass")
	t.Setenv("DB_HOST", "legacyhost")
	t.Setenv("DB_PORT", "3307")
	t.Setenv("DB_NAME", "legacydb")
}

func TestResolveDBConfigPostgres(t *testing.T) {
	for _, scheme := range []string{"postgres", "postgresql"} {
		t.Run(scheme, func(t *testing.T) {
			setLegacyEnv(t)
			raw := scheme + "://pguser:pgpass@pghost:5433/pgdb?sslmode=require"
			t.Setenv("DATABASE_URL", raw)

			cfg, err := resolveDBConfig()
			require.NoError(t, err)
			require.Equal(t, repositories.DialectPostgres, cfg.dialect)
			require.Equal(t, "pgx", cfg.driverName)
			require.Equal(t, raw, cfg.dsn)
			require.Equal(t, "postgres", cfg.migrateDriver)
			require.Equal(t, "file://migrations/postgres", cfg.migrationsSource)
		})
	}
}

func TestResolveDBConfigMySQLURL(t *testing.T) {
	setLegacyEnv(t)
	t.Setenv("DATABASE_URL", "mysql://urluser:p%40ss%3Aword@urlhost:3308/urldb")

	cfg, err := resolveDBConfig()
	require.NoError(t, err)
	require.Equal(t, repositories.DialectMySQL, cfg.dialect)
	require.Equal(t, "mysql", cfg.driverName)
	require.Equal(t, "mysql", cfg.migrateDriver)
	require.Equal(t, "file://migrations/mysql", cfg.migrationsSource)
	require.Contains(t, cfg.dsn, "urlhost:3308")
	require.Contains(t, cfg.dsn, "urldb")
	require.Contains(t, cfg.dsn, "multiStatements=true")
	require.Contains(t, cfg.dsn, "p@ss:word")
}

func TestResolveDBConfigMySQLURLDefaultPort(t *testing.T) {
	setLegacyEnv(t)
	t.Setenv("DATABASE_URL", "mysql://urluser:urlpass@urlhost/urldb")

	cfg, err := resolveDBConfig()
	require.NoError(t, err)
	require.Contains(t, cfg.dsn, "urlhost:3306")
}

func TestResolveDBConfigLegacyFallback(t *testing.T) {
	setLegacyEnv(t)
	t.Setenv("DATABASE_URL", "")

	cfg, err := resolveDBConfig()
	require.NoError(t, err)
	require.Equal(t, repositories.DialectMySQL, cfg.dialect)
	require.Equal(t, "mysql", cfg.driverName)
	require.Contains(t, cfg.dsn, "legacyuser")
	require.Contains(t, cfg.dsn, "legacyhost:3307")
	require.Contains(t, cfg.dsn, "legacydb")
	require.Contains(t, cfg.dsn, "multiStatements=true")
	require.Equal(t, "file://migrations/mysql", cfg.migrationsSource)
}

func TestResolveDBConfigErrorsNeverEchoSecrets(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{name: "bad scheme", url: "oracle://user:s3cr3tpass@dbhost:1521/oracledb"},
		{name: "missing dbname postgres", url: "postgres://user:s3cr3tpass@dbhost:5432/"},
		{name: "missing dbname mysql", url: "mysql://user:s3cr3tpass@dbhost:3306"},
		{name: "malformed url", url: "postgres://user:s3cr3tpass@%zz"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setLegacyEnv(t)
			t.Setenv("DATABASE_URL", tc.url)

			_, err := resolveDBConfig()
			require.Error(t, err)
			require.NotContains(t, err.Error(), "s3cr3tpass")
			require.NotContains(t, err.Error(), tc.url)
			require.NotContains(t, err.Error(), "dbhost")
		})
	}
}
