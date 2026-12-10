// Integration tests against real MySQL and Postgres.
//
// Run with local test databases, for example:
//
//	docker compose up db -d   # MySQL on localhost:3306, database "reminders"
//	docker run -d --name reminder-pg-test -e POSTGRES_USER=reminders \
//	  -e POSTGRES_PASSWORD=XXXXXX -e POSTGRES_DB=reminders_test -p 5433:5432 postgres:16
//	TEST_MYSQL_DSN='reminders:XXXXXX@tcp(localhost:3306)/reminders?multiStatements=true' \
//	TEST_POSTGRES_DSN='postgres://reminders:XXXXXX@localhost:5433/reminders_test?sslmode=disable' \
//	go test ./repositories/ -run TestRepositoriesIntegration -count=1 -v
package repositories_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/dtos"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/repositories"
	"github.com/golang-migrate/migrate/v4"
	mmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	mpostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

func TestRepositoriesIntegration(t *testing.T) {
	mysqlDSN := os.Getenv("TEST_MYSQL_DSN")
	postgresDSN := os.Getenv("TEST_POSTGRES_DSN")
	if mysqlDSN == "" && postgresDSN == "" {
		t.Skip("set TEST_MYSQL_DSN and/or TEST_POSTGRES_DSN to run dialect integration tests")
	}

	if mysqlDSN != "" {
		t.Run("mysql", func(t *testing.T) {
			db, err := sql.Open("mysql", mysqlDSN)
			require.NoError(t, err)
			defer db.Close()
			require.NoError(t, db.Ping())
			runDialectRoundTrip(t, db, repositories.DialectMySQL)
		})
	}

	if postgresDSN != "" {
		t.Run("postgres", func(t *testing.T) {
			db, err := sql.Open("pgx", postgresDSN)
			require.NoError(t, err)
			defer db.Close()
			require.NoError(t, db.Ping())
			runDialectRoundTrip(t, db, repositories.DialectPostgres)
		})
	}
}

func resetAndMigrate(t *testing.T, db *sql.DB, dialect repositories.Dialect) {
	t.Helper()
	for _, stmt := range []string{
		"DROP TABLE IF EXISTS reminders",
		"DROP TABLE IF EXISTS channels",
		"DROP TABLE IF EXISTS users",
		"DROP TABLE IF EXISTS schema_migrations",
	} {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	dir, err := filepath.Abs(filepath.Join("..", "migrations", string(dialect)))
	require.NoError(t, err)

	var driverName string
	var m *migrate.Migrate
	switch dialect {
	case repositories.DialectPostgres:
		driverName = "postgres"
		d, err := mpostgres.WithInstance(db, &mpostgres.Config{})
		require.NoError(t, err)
		m, err = migrate.NewWithDatabaseInstance("file://"+dir, driverName, d)
		require.NoError(t, err)
	default:
		driverName = "mysql"
		d, err := mmysql.WithInstance(db, &mmysql.Config{})
		require.NoError(t, err)
		m, err = migrate.NewWithDatabaseInstance("file://"+dir, driverName, d)
		require.NoError(t, err)
	}

	err = m.Up()
	require.True(t, err == nil || errors.Is(err, migrate.ErrNoChange), "migrate up: %v", err)
}

func runDialectRoundTrip(t *testing.T, db *sql.DB, dialect repositories.Dialect) {
	resetAndMigrate(t, db, dialect)

	require.NoError(t, repositories.InsertChannel(
		db, dialect, models.Channel{Name: "general", TimeZone: "Asia/Novosibirsk"}))
	require.NoError(t, repositories.InsertChannel(
		db, dialect, models.Channel{Name: "general", TimeZone: "Europe/Moscow"}))
	channel, err := repositories.GetChannel(db, dialect, "general")
	require.NoError(t, err)
	require.Equal(t, "Europe/Moscow", channel.TimeZone)

	require.NoError(t, repositories.InsertUser(db, dialect, models.User{
		Name:    "alice",
		Webhook: sql.NullString{String: "tok1", Valid: true},
	}))
	require.NoError(t, repositories.InsertUser(db, dialect, models.User{
		Name:    "alice",
		Webhook: sql.NullString{String: "tok2", Valid: true},
	}))
	user, err := repositories.GetUser(db, dialect, "alice")
	require.NoError(t, err)
	require.True(t, user.Webhook.Valid)
	require.Equal(t, "tok2", user.Webhook.String)

	require.NoError(t, repositories.InsertUser(db, dialect, models.User{Name: "bob"}))
	bob, err := repositories.GetUser(db, dialect, "bob")
	require.NoError(t, err)
	require.False(t, bob.Webhook.Valid)

	message := "Привет \"мир\" 😀\nsecond line"
	id, err := repositories.CreateReminder(db, dialect, dtos.ReminderDTO{
		Name:    "standup",
		Owner:   "alice",
		Rule:    "0 12 * * *",
		Channel: "general",
		Message: message,
	})
	require.NoError(t, err)
	require.Positive(t, id)

	reminder, err := repositories.GetReminder(db, dialect, id)
	require.NoError(t, err)
	require.Equal(t, "standup", reminder.Name)
	require.Equal(t, "alice", reminder.Owner.String)
	require.True(t, reminder.Owner.Valid)
	require.Equal(t, message, reminder.Message)
	require.False(t, reminder.CreatedAt.IsZero())
	require.False(t, reminder.ModifiedAt.IsZero())

	// NULL owner / NULL message scan defensively.
	nullID := insertNullOwnerReminder(t, db, dialect)
	nullReminder, err := repositories.GetReminder(db, dialect, nullID)
	require.NoError(t, err)
	require.False(t, nullReminder.Owner.Valid)
	require.Equal(t, "", nullReminder.Message)

	byChannel, err := repositories.GetRemindersByChannel(db, dialect, "general")
	require.NoError(t, err)
	require.Len(t, byChannel, 2)

	require.NoError(t, repositories.UpdateReminderOwner(db, dialect, id, "bob"))
	updated, err := repositories.GetReminder(db, dialect, id)
	require.NoError(t, err)
	require.Equal(t, "bob", updated.Owner.String)

	require.NoError(t, repositories.DeleteReminder(db, dialect, id))
	_, err = repositories.GetReminder(db, dialect, id)
	require.Error(t, err)

	require.Error(t, repositories.DeleteReminder(db, dialect, 999999999))
}

func insertNullOwnerReminder(t *testing.T, db *sql.DB, dialect repositories.Dialect) int64 {
	t.Helper()
	query := dialect.Rebind(
		"INSERT INTO reminders (name, owner, rule, channel, message) VALUES (?, NULL, ?, ?, NULL)")
	if dialect == repositories.DialectPostgres {
		var id int64
		err := db.QueryRow(query+" RETURNING id", "null-owner", "* * * * *", "general").Scan(&id)
		require.NoError(t, err)
		return id
	}
	res, err := db.Exec(query, "null-owner", "* * * * *", "general")
	require.NoError(t, err)
	id, err := res.LastInsertId()
	require.NoError(t, err)
	return id
}
