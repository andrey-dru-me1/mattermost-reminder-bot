package controllers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/controllers"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/services"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeRemindManager struct {
	mu        sync.Mutex
	reminds   []models.Remind
	completed []int64
}

func (f *fakeRemindManager) TriggerReminds(reminds ...models.Remind) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reminds = append(f.reminds, reminds...)
}

func (f *fakeRemindManager) GetReminds() []models.Remind {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]models.Remind, len(f.reminds))
	copy(out, f.reminds)
	return out
}

func (f *fakeRemindManager) CompleteReminds(ids ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		f.completed = append(f.completed, id)
		kept := f.reminds[:0]
		for _, r := range f.reminds {
			if r.ReminderId != id {
				kept = append(kept, r)
			}
		}
		f.reminds = kept
	}
}

func (f *fakeRemindManager) AddReminders(reminders ...models.Reminder) {}

func (f *fakeRemindManager) UpdateReminderOwner(id int64, owner string) {}

func (f *fakeRemindManager) UpdateRemindWebhook(id int64, webhook string) {}

func (f *fakeRemindManager) RemoveReminders(ids ...int64) {}

func newTestRouter(application *app.Application) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("app", application)
		c.Next()
	})
	router.GET("/healthcheck", controllers.Healthcheck)
	router.GET("/readyz", controllers.Readyz)
	router.POST("/internal/deliver-triggered", controllers.DeliverTriggered)
	return router
}

func doPost(router *gin.Engine, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestDeliverTriggeredSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 5,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	application := &app.Application{
		RemindManager:    manager,
		HookBaseURL:      server.URL,
		DeliveryInterval: time.Minute,
		HookClient:       server.Client(),
	}
	router := newTestRouter(application)

	rec := doPost(router, "/internal/deliver-triggered")
	require.Equal(t, http.StatusOK, rec.Code)

	var summary services.DeliverySummary
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &summary))
	require.Equal(t, 1, summary.Checked)
	require.Equal(t, []int64{5}, summary.Sent)
	require.Empty(t, summary.Failed)
	require.Contains(t, rec.Body.String(), `"skipped_no_webhook":[]`)
	require.Contains(t, rec.Body.String(), `"failed":[]`)
	require.NotContains(t, rec.Body.String(), "null")
}

func TestDeliverTriggeredHookBaseUnset(t *testing.T) {
	application := &app.Application{
		RemindManager:    &fakeRemindManager{},
		DeliveryInterval: time.Minute,
	}
	router := newTestRouter(application)

	rec := doPost(router, "/internal/deliver-triggered")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestDeliverTriggeredConflict(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enteredOnce.Do(func() { close(entered) })
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseAll()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 9,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	application := &app.Application{
		RemindManager:    manager,
		HookBaseURL:      server.URL,
		DeliveryInterval: time.Minute,
		HookClient:       server.Client(),
	}
	router := newTestRouter(application)

	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		firstDone <- doPost(router, "/internal/deliver-triggered")
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first delivery did not reach Mattermost")
	}

	rec := doPost(router, "/internal/deliver-triggered")
	require.Equal(t, http.StatusConflict, rec.Code)

	releaseAll()
	select {
	case rec := <-firstDone:
		require.Equal(t, http.StatusOK, rec.Code)
	case <-time.After(2 * time.Second):
		t.Fatal("first delivery did not finish")
	}
}
