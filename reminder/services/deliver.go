package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/models"
	"github.com/rs/zerolog/log"
)

type DeliverySummary struct {
	Checked          int     `json:"checked"`
	Sent             []int64 `json:"sent"`
	SkippedNoWebhook []int64 `json:"skipped_no_webhook"`
	Failed           []int64 `json:"failed"`
}

func emptyDeliverySummary() DeliverySummary {
	return DeliverySummary{
		Checked:          0,
		Sent:             []int64{},
		SkippedNoWebhook: []int64{},
		Failed:           []int64{},
	}
}

type webhookPayload struct {
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

func hookClient(application *app.Application) *http.Client {
	if application.HookClient != nil {
		return application.HookClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func sendToWebhook(
	ctx context.Context,
	application *app.Application,
	remind models.Remind,
) int {
	payload, err := json.Marshal(webhookPayload{
		Channel: remind.Channel,
		Text:    remind.Message,
	})
	if err != nil {
		return 0
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		application.HookBaseURL+"/"+remind.Webhook,
		bytes.NewReader(payload),
	)
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := hookClient(application).Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func DeliverTriggeredReminds(
	ctx context.Context,
	application *app.Application,
) DeliverySummary {
	summary := emptyDeliverySummary()
	reminds := GetReminds(application)
	summary.Checked = len(reminds)

	for _, remind := range reminds {
		if remind.Webhook == "" {
			summary.SkippedNoWebhook = append(
				summary.SkippedNoWebhook, remind.ReminderId)
			if application.MarkSkipLogged(remind.ReminderId) {
				log.Info().
					Int64("id", remind.ReminderId).
					Str("channel", remind.Channel).
					Msg("skipping reminder without webhook")
			}
			continue
		}

		status := sendToWebhook(ctx, application, remind)
		if status == http.StatusOK {
			CompleteReminds(application, []int64{remind.ReminderId})
			application.ClearSkipLogged(remind.ReminderId)
			summary.Sent = append(summary.Sent, remind.ReminderId)
		} else {
			summary.Failed = append(summary.Failed, remind.ReminderId)
			log.Error().
				Int64("id", remind.ReminderId).
				Str("channel", remind.Channel).
				Int("status", status).
				Msg("failed to deliver reminder to Mattermost")
		}
	}

	application.SetLastDeliveryRun(time.Now())
	log.Info().
		Int("checked", summary.Checked).
		Int("sent", len(summary.Sent)).
		Int("skipped", len(summary.SkippedNoWebhook)).
		Int("failed", len(summary.Failed)).
		Msg("delivery run completed")
	return summary
}

func TryDeliverTriggeredReminds(
	ctx context.Context,
	application *app.Application,
) (summary DeliverySummary, acquired bool, panicked bool) {
	summary = emptyDeliverySummary()
	if !application.TryLockDelivery() {
		return summary, false, false
	}
	defer application.UnlockDelivery()
	defer func() {
		if r := recover(); r != nil {
			acquired = true
			panicked = true
			summary = emptyDeliverySummary()
			log.Error().
				Any("panic", r).
				Bytes("stack", debug.Stack()).
				Msg("delivery run panicked")
		}
	}()
	summary = DeliverTriggeredReminds(ctx, application)
	return summary, true, false
}

func runDeliveryLoop(
	ctx context.Context,
	interval time.Duration,
	run func(context.Context),
) {
	if interval <= 0 {
		log.Info().Msg("in-bot delivery ticker disabled")
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Error().
							Any("panic", r).
							Bytes("stack", debug.Stack()).
							Msg("delivery run panicked")
					}
				}()
				run(ctx)
			}()
		}
	}
}

func DeliveryLoop(ctx context.Context, application *app.Application) {
	runDeliveryLoop(ctx, application.DeliveryInterval, func(runCtx context.Context) {
		if application.HookBaseURL == "" {
			log.Error().Msg("delivery skipped: MM_HOOK_BASE is not configured")
			return
		}
		application.LockDelivery()
		defer application.UnlockDelivery()
		DeliverTriggeredReminds(runCtx, application)
	})
}
