package controllers_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/stretchr/testify/require"
)

type fakeConnector struct {
	pingErr error
}

func (c *fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeConn{pingErr: c.pingErr}, nil
}

func (c *fakeConnector) Driver() driver.Driver {
	return fakeDriver{connector: c}
}

type fakeDriver struct {
	connector *fakeConnector
}

func (d fakeDriver) Open(string) (driver.Conn, error) {
	return d.connector.Connect(context.Background())
}

type fakeConn struct {
	pingErr error
}

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (c *fakeConn) Ping(context.Context) error          { return c.pingErr }

func TestReadyzAndHealthcheck(t *testing.T) {
	dbUp := sql.OpenDB(&fakeConnector{})
	defer dbUp.Close()
	dbDown := sql.OpenDB(&fakeConnector{pingErr: errors.New("down")})
	defer dbDown.Close()

	tests := []struct {
		name         string
		db           *sql.DB
		interval     time.Duration
		lastRun      time.Time
		wantStatus   int
		wantDB       string
		wantDelivery string
	}{
		{
			name:         "db up ticker disabled",
			db:           dbUp,
			interval:     0,
			wantStatus:   http.StatusOK,
			wantDB:       "ok",
			wantDelivery: "disabled",
		},
		{
			name:         "db up fresh",
			db:           dbUp,
			interval:     time.Minute,
			lastRun:      time.Now(),
			wantStatus:   http.StatusOK,
			wantDB:       "ok",
			wantDelivery: "ok",
		},
		{
			name:         "db up stale",
			db:           dbUp,
			interval:     time.Minute,
			lastRun:      time.Now().Add(-10 * time.Minute),
			wantStatus:   http.StatusServiceUnavailable,
			wantDB:       "ok",
			wantDelivery: "stale",
		},
		{
			name:         "db down ticker disabled",
			db:           dbDown,
			interval:     0,
			wantStatus:   http.StatusServiceUnavailable,
			wantDB:       "down",
			wantDelivery: "disabled",
		},
		{
			name:         "db nil",
			db:           nil,
			interval:     0,
			wantStatus:   http.StatusServiceUnavailable,
			wantDB:       "down",
			wantDelivery: "disabled",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			application := &app.Application{
				Db:               tc.db,
				RemindManager:    &fakeRemindManager{},
				DeliveryInterval: tc.interval,
			}
			if !tc.lastRun.IsZero() {
				application.SetLastDeliveryRun(tc.lastRun)
			}
			router := newTestRouter(application)

			req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(t, tc.wantStatus, rec.Code)
			var body map[string]string
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, tc.wantDB, body["db"])
			require.Equal(t, tc.wantDelivery, body["delivery"])
		})
	}

	t.Run("healthcheck ignores db state", func(t *testing.T) {
		application := &app.Application{
			Db:               dbDown,
			RemindManager:    &fakeRemindManager{},
			DeliveryInterval: time.Minute,
		}
		router := newTestRouter(application)

		req := httptest.NewRequest(http.MethodGet, "/healthcheck", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
	})
}
