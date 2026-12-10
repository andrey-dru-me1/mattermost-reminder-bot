package repositories

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRebind(t *testing.T) {
	query := "SELECT * FROM reminders WHERE id = ? AND owner = ? AND channel = ?"

	require.Equal(t, query, DialectMySQL.Rebind(query))
	require.Equal(t, query, Dialect("").Rebind(query))
	require.Equal(
		t,
		"SELECT * FROM reminders WHERE id = $1 AND owner = $2 AND channel = $3",
		DialectPostgres.Rebind(query),
	)
	require.Equal(t, "SELECT 1", DialectPostgres.Rebind("SELECT 1"))
}

func TestNormalizeTimestamp(t *testing.T) {
	want := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

	fromString, err := normalizeTimestamp("2024-01-02 03:04:05")
	require.NoError(t, err)
	require.True(t, want.Equal(fromString))

	fromBytes, err := normalizeTimestamp([]byte("2024-01-02 03:04:05"))
	require.NoError(t, err)
	require.True(t, want.Equal(fromBytes))

	fromTime, err := normalizeTimestamp(want)
	require.NoError(t, err)
	require.True(t, want.Equal(fromTime))

	fromRFC, err := normalizeTimestamp("2024-01-02T03:04:05Z")
	require.NoError(t, err)
	require.True(t, want.Equal(fromRFC))

	_, err = normalizeTimestamp(nil)
	require.Error(t, err)

	_, err = normalizeTimestamp("not-a-time")
	require.Error(t, err)

	_, err = normalizeTimestamp(42)
	require.Error(t, err)
}
