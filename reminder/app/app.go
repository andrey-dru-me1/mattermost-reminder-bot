package app

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/internal/rman"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/repositories"
	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	mmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	mpostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/rs/zerolog/log"
)

type TriggeredReminder struct {
	Reminder models.Reminder
	Complete chan bool
}

type Application struct {
	Db               *sql.DB
	Dialect          repositories.Dialect
	RemindManager    rman.RemindManager
	DefaultLocation  *time.Location
	HookBaseURL      string
	DeliveryInterval time.Duration
	HookClient       *http.Client

	deliveryMu      sync.Mutex
	skipMu          sync.Mutex
	skipLogged      map[int64]bool
	lastDeliveryRun atomic.Int64
}

func (a *Application) TryLockDelivery() bool {
	return a.deliveryMu.TryLock()
}

func (a *Application) LockDelivery() {
	a.deliveryMu.Lock()
}

func (a *Application) UnlockDelivery() {
	a.deliveryMu.Unlock()
}

func (a *Application) MarkSkipLogged(id int64) bool {
	a.skipMu.Lock()
	defer a.skipMu.Unlock()
	if a.skipLogged == nil {
		a.skipLogged = make(map[int64]bool)
	}
	if a.skipLogged[id] {
		return false
	}
	a.skipLogged[id] = true
	return true
}

func (a *Application) ClearSkipLogged(id int64) {
	a.skipMu.Lock()
	defer a.skipMu.Unlock()
	delete(a.skipLogged, id)
}

func (a *Application) SetLastDeliveryRun(t time.Time) {
	a.lastDeliveryRun.Store(t.UnixNano())
}

func (a *Application) LastDeliveryRun() time.Time {
	return time.Unix(0, a.lastDeliveryRun.Load())
}

func parseDeliveryInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("DELIVERY_INTERVAL"))
	if raw == "" {
		return time.Minute
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		log.Warn().
			Str("DELIVERY_INTERVAL", raw).
			Msg("Invalid DELIVERY_INTERVAL, using default value: 1m")
		return time.Minute
	}
	return d
}

func SetupApplication() (*Application, error) {
	cfg, err := resolveDBConfig()
	if err != nil {
		return nil, fmt.Errorf("resolve database config: %w", err)
	}

	db, err := setupDatabase(cfg)
	if err != nil {
		return nil, fmt.Errorf("setup database: %w", err)
	}

	if err := runMigrations(db, cfg); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	loc, err := time.LoadLocation(os.Getenv("DEFAULT_TZ"))
	if err != nil {
		loc = time.UTC
	}

	rman := rman.NewWithDialect(db, loc, cfg.dialect)
	err = setupRemindGenerator(db, cfg.dialect, rman)
	if err != nil {
		return nil, err
	}

	application := &Application{
		Db:               db,
		Dialect:          cfg.dialect,
		RemindManager:    rman,
		DefaultLocation:  loc,
		HookBaseURL:      strings.TrimRight(os.Getenv("MM_HOOK_BASE"), "/"),
		DeliveryInterval: parseDeliveryInterval(),
		HookClient:       &http.Client{Timeout: 15 * time.Second},
		skipLogged:       make(map[int64]bool),
	}
	application.SetLastDeliveryRun(time.Now())
	return application, nil
}

func runMigrations(db *sql.DB, cfg dbConfig) error {
	var driver database.Driver
	var err error
	if cfg.dialect == repositories.DialectPostgres {
		driver, err = mpostgres.WithInstance(db, &mpostgres.Config{})
	} else {
		driver, err = mmysql.WithInstance(db, &mmysql.Config{})
	}
	if err != nil {
		return err
	}
	m, err := migrate.NewWithDatabaseInstance(
		cfg.migrationsSource,
		cfg.migrateDriver,
		driver,
	)
	if err != nil {
		return err
	}

	if err := m.Up(); err != nil && err.Error() != "no change" {
		return err
	}
	return nil
}

type dbConfig struct {
	dialect          repositories.Dialect
	driverName       string
	dsn              string
	migrateDriver    string
	migrationsSource string
}

var errInvalidDatabaseURL = errors.New(
	"invalid DATABASE_URL: expected a postgres://, postgresql:// or mysql:// connection string with a database name")

func resolveDBConfig() (dbConfig, error) {
	raw := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if raw == "" {
		cfg := mysql.Config{
			User:   os.Getenv("MYSQL_USER"),
			Passwd: os.Getenv("MYSQL_PASSWORD"),
			Net:    "tcp",
			Addr: fmt.Sprintf(
				"%s:%s",
				os.Getenv("DB_HOST"),
				os.Getenv("DB_PORT"),
			),
			DBName:          os.Getenv("DB_NAME"),
			MultiStatements: true,
		}
		return dbConfig{
			dialect:          repositories.DialectMySQL,
			driverName:       "mysql",
			dsn:              cfg.FormatDSN(),
			migrateDriver:    "mysql",
			migrationsSource: "file://migrations/mysql",
		}, nil
	}

	u, err := url.Parse(raw)
	if err != nil {
		return dbConfig{}, errInvalidDatabaseURL
	}
	dbName := strings.Trim(u.Path, "/")
	if dbName == "" {
		return dbConfig{}, errInvalidDatabaseURL
	}

	switch u.Scheme {
	case "postgres", "postgresql":
		return dbConfig{
			dialect:          repositories.DialectPostgres,
			driverName:       "pgx",
			dsn:              raw,
			migrateDriver:    "postgres",
			migrationsSource: "file://migrations/postgres",
		}, nil
	case "mysql":
		port := u.Port()
		if port == "" {
			port = "3306"
		}
		passwd, _ := u.User.Password()
		cfg := mysql.Config{
			User:   u.User.Username(),
			Passwd: passwd,
			Net:    "tcp",
			Addr:   u.Hostname() + ":" + port,
			DBName: dbName,
		}
		cfg.MultiStatements = true
		return dbConfig{
			dialect:          repositories.DialectMySQL,
			driverName:       "mysql",
			dsn:              cfg.FormatDSN(),
			migrateDriver:    "mysql",
			migrationsSource: "file://migrations/mysql",
		}, nil
	default:
		return dbConfig{}, errInvalidDatabaseURL
	}
}

func setupDatabase(cfg dbConfig) (*sql.DB, error) {
	db, err := sql.Open(cfg.driverName, cfg.dsn)
	if err != nil {
		return nil, err
	}

	if err = db.Ping(); err != nil {
		return nil, err
	}

	return db, nil
}

func setupRemindGenerator(db *sql.DB, dialect repositories.Dialect, rman rman.RemindManager) error {
	reminders, err := repositories.GetReminders(db, dialect)
	if err != nil {
		return err
	}

	go func() {
		rman.AddReminders(reminders...)
	}()

	return nil
}
