package app

import (
	"database/sql"
	"fmt"
	"net/http"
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
	mmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/rs/zerolog/log"
)

type TriggeredReminder struct {
	Reminder models.Reminder
	Complete chan bool
}

type Application struct {
	Db               *sql.DB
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
	db, err := setupDatabase()
	if err != nil {
		return nil, fmt.Errorf("setup database: %w", err)
	}

	if err := runMigrations(db); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	loc, err := time.LoadLocation(os.Getenv("DEFAULT_TZ"))
	if err != nil {
		loc = time.UTC
	}

	rman := rman.New(db, loc)
	err = setupRemindGenerator(db, rman)
	if err != nil {
		return nil, err
	}

	application := &Application{
		Db:               db,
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

func runMigrations(db *sql.DB) error {
	driver, err := mmysql.WithInstance(db, &mmysql.Config{})
	if err != nil {
		return err
	}
	m, err := migrate.NewWithDatabaseInstance(
		"file://migrations",
		"mysql",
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

func setupDatabase() (*sql.DB, error) {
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

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}

	if err = db.Ping(); err != nil {
		return nil, err
	}

	return db, nil
}

func setupRemindGenerator(db *sql.DB, rman rman.RemindManager) error {
	reminders, err := repositories.GetReminders(db)
	if err != nil {
		return err
	}

	go func() {
		rman.AddReminders(reminders...)
	}()

	return nil
}
