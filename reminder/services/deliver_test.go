package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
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

func (f *fakeRemindManager) RemoveReminders(ids ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		kept := f.reminds[:0]
		for _, r := range f.reminds {
			if r.ReminderId != id {
				kept = append(kept, r)
			}
		}
		f.reminds = kept
	}
}

func (f *fakeRemindManager) completedIDs() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]int64, len(f.completed))
	copy(out, f.completed)
	return out
}

type panickingRemindManager struct {
	*fakeRemindManager
}

func (p *panickingRemindManager) CompleteReminds(ids ...int64) {
	panic("boom")
}

func newDeliveryTestApp(
	manager *fakeRemindManager,
	hookBase string,
	client *http.Client,
) *app.Application {
	return &app.Application{
		RemindManager:    manager,
		HookBaseURL:      hookBase,
		DeliveryInterval: time.Minute,
		HookClient:       client,
	}
}

func TestDeliverSuccessPayloadAndAck(t *testing.T) {
	message := "Привет \"мир\" 😀\nsecond line"
	var gotPath string
	var gotContentType string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 7,
		Channel:    "general",
		Message:    message,
		Webhook:    "token123",
	})
	application := newDeliveryTestApp(manager, server.URL, server.Client())

	summary := DeliverTriggeredReminds(context.Background(), application)

	require.Equal(t, 1, summary.Checked)
	require.Equal(t, []int64{7}, summary.Sent)
	require.Empty(t, summary.Failed)
	require.Empty(t, summary.SkippedNoWebhook)
	require.Equal(t, "/token123", gotPath)
	require.Equal(t, "application/json", gotContentType)

	var payload webhookPayload
	require.NoError(t, json.Unmarshal(gotBody, &payload))
	require.Equal(t, "general", payload.Channel)
	require.Equal(t, message, payload.Text)

	require.Equal(t, []int64{7}, manager.completedIDs())
	require.Empty(t, manager.GetReminds())
}

func TestDeliverOwnerlessSkippedRepeatedly(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 3,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "",
	})
	application := newDeliveryTestApp(manager, server.URL, server.Client())

	for range 2 {
		summary := DeliverTriggeredReminds(context.Background(), application)
		require.Equal(t, 1, summary.Checked)
		require.Equal(t, []int64{3}, summary.SkippedNoWebhook)
		require.Empty(t, summary.Sent)
		require.Empty(t, summary.Failed)
	}

	require.Equal(t, int32(0), requests.Load())
	require.Empty(t, manager.completedIDs())
	require.Len(t, manager.GetReminds(), 1)
}

func TestDeliverServerErrorRetriesNextTick(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusInternalServerError)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(status.Load()))
	}))
	defer server.Close()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 11,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	application := newDeliveryTestApp(manager, server.URL, server.Client())

	summary := DeliverTriggeredReminds(context.Background(), application)
	require.Equal(t, []int64{11}, summary.Failed)
	require.Empty(t, summary.Sent)
	require.Empty(t, manager.completedIDs())
	require.Len(t, manager.GetReminds(), 1)

	status.Store(http.StatusOK)
	summary = DeliverTriggeredReminds(context.Background(), application)
	require.Equal(t, []int64{11}, summary.Sent)
	require.Empty(t, summary.Failed)
	require.Equal(t, []int64{11}, manager.completedIDs())
}

func TestDeliverUnreachable(t *testing.T) {
	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 12,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	application := newDeliveryTestApp(manager, "http://127.0.0.1:1", nil)

	summary := DeliverTriggeredReminds(context.Background(), application)
	require.Equal(t, []int64{12}, summary.Failed)
	require.Empty(t, summary.Sent)
	require.Empty(t, manager.completedIDs())
	require.Len(t, manager.GetReminds(), 1)
}

func TestDeliverEmptySnapshot(t *testing.T) {
	manager := &fakeRemindManager{}
	application := newDeliveryTestApp(manager, "http://127.0.0.1:1", nil)

	summary := DeliverTriggeredReminds(context.Background(), application)
	require.Equal(t, 0, summary.Checked)
	require.Empty(t, summary.Sent)
	require.Empty(t, summary.SkippedNoWebhook)
	require.Empty(t, summary.Failed)

	data, err := json.Marshal(summary)
	require.NoError(t, err)
	require.Contains(t, string(data), `"sent":[]`)
	require.Contains(t, string(data), `"skipped_no_webhook":[]`)
	require.Contains(t, string(data), `"failed":[]`)
	require.NotContains(t, string(data), "null")
}

func TestDeliverHangingMattermostTimesOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer server.Close()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 13,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	client := &http.Client{Timeout: 100 * time.Millisecond}
	application := newDeliveryTestApp(manager, server.URL, client)

	start := time.Now()
	summary := DeliverTriggeredReminds(context.Background(), application)
	require.Less(t, time.Since(start), 2*time.Second)
	require.Equal(t, []int64{13}, summary.Failed)
	require.Empty(t, manager.completedIDs())
}

func TestTryDeliverConflictAndPanicRecovery(t *testing.T) {
	manager := &fakeRemindManager{}
	application := newDeliveryTestApp(manager, "http://127.0.0.1:1", nil)

	application.LockDelivery()
	summary, acquired, panicked := TryDeliverTriggeredReminds(
		context.Background(), application)
	require.False(t, acquired)
	require.False(t, panicked)
	require.Equal(t, 0, summary.Checked)
	application.UnlockDelivery()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	panicManager := &fakeRemindManager{}
	panicManager.TriggerReminds(models.Remind{
		ReminderId: 21,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	panicApp := &app.Application{
		RemindManager:    &panickingRemindManager{fakeRemindManager: panicManager},
		HookBaseURL:      server.URL,
		DeliveryInterval: time.Minute,
		HookClient:       server.Client(),
	}

	_, acquired, panicked = TryDeliverTriggeredReminds(
		context.Background(), panicApp)
	require.True(t, acquired)
	require.True(t, panicked)

	// Lock must have been released despite the panic.
	_, acquired, _ = TryDeliverTriggeredReminds(context.Background(), panicApp)
	require.True(t, acquired)
}

func TestDeliveryLoopTickerDelivers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 31,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	application := newDeliveryTestApp(manager, server.URL, server.Client())
	application.DeliveryInterval = 20 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go DeliveryLoop(ctx, application)

	require.Eventually(t, func() bool {
		return len(manager.completedIDs()) == 1
	}, 2*time.Second, 10*time.Millisecond)
}

func TestDeliveryLoopDisabledWithZeroInterval(t *testing.T) {
	manager := &fakeRemindManager{}
	manager.TriggerReminds(models.Remind{
		ReminderId: 32,
		Channel:    "general",
		Message:    "hello",
		Webhook:    "tok",
	})
	application := newDeliveryTestApp(manager, "http://127.0.0.1:1", nil)
	application.DeliveryInterval = 0

	done := make(chan struct{})
	go func() {
		defer close(done)
		DeliveryLoop(context.Background(), application)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("DeliveryLoop with zero interval did not return")
	}
	require.Empty(t, manager.completedIDs())
}

func TestRunDeliveryLoopRecoversPanicAndStopsOnCancel(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runDeliveryLoop(ctx, 10*time.Millisecond, func(context.Context) {
			if calls.Add(1) == 1 {
				panic("boom")
			}
		})
	}()

	require.Eventually(t, func() bool {
		return calls.Load() >= 2
	}, 2*time.Second, 5*time.Millisecond)

	cancel()
	select {
	case <-loopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("delivery loop did not stop after context cancellation")
	}
}
