package controllers

import (
	"context"
	"net/http"
	"time"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/gin-gonic/gin"
)

func Healthcheck(c *gin.Context) {
	c.Status(http.StatusOK)
}

func Readyz(c *gin.Context) {
	application := c.MustGet("app").(*app.Application)

	dbStatus := "ok"
	if application.Db == nil {
		dbStatus = "down"
	} else {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		err := application.Db.PingContext(ctx)
		cancel()
		if err != nil {
			dbStatus = "down"
		}
	}

	deliveryStatus := "disabled"
	deliveryOK := true
	if application.DeliveryInterval > 0 {
		if time.Since(application.LastDeliveryRun()) <= 2*application.DeliveryInterval {
			deliveryStatus = "ok"
		} else {
			deliveryStatus = "stale"
			deliveryOK = false
		}
	}

	status := http.StatusOK
	if dbStatus != "ok" || !deliveryOK {
		status = http.StatusServiceUnavailable
	}

	c.JSON(status, gin.H{
		"db":       dbStatus,
		"delivery": deliveryStatus,
	})
}
