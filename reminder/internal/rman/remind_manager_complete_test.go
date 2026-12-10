package rman

import (
	"testing"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/internal/syncmap"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
	"github.com/stretchr/testify/require"
)

func TestCompleteRemindsAfterRemoveDoesNotPanicOrDeadlock(t *testing.T) {
	rm := &defaultRemindManager{
		cancels:         syncmap.New[int64, chan<- bool](),
		completes:       syncmap.New[int64, chan<- bool](),
		reminds:         syncmap.New[int64, models.Remind](),
		defaultLocation: time.UTC,
	}

	complete := make(chan bool)
	close(complete)
	rm.completes.Set(1, complete)
	rm.reminds.Set(1, models.Remind{
		ReminderId: 1,
		Channel:    "general",
		Message:    "hello",
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		rm.CompleteReminds(1)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("CompleteReminds deadlocked on closed complete channel")
	}

	require.Empty(t, rm.GetReminds())

	// Completing an unknown id is a no-op and must not block or panic.
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		rm.CompleteReminds(999)
	}()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("CompleteReminds deadlocked on unknown id")
	}
}
