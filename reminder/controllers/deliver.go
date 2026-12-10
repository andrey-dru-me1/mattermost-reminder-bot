package controllers

import (
	"net/http"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/services"
	"github.com/gin-gonic/gin"
)

func DeliverTriggered(c *gin.Context) {
	application := c.MustGet("app").(*app.Application)

	if application.HookBaseURL == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "MM_HOOK_BASE is not configured",
		})
		return
	}

	summary, acquired, panicked := services.TryDeliverTriggeredReminds(
		c.Request.Context(), application)
	if panicked {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "delivery run failed",
		})
		return
	}
	if !acquired {
		c.JSON(http.StatusConflict, gin.H{
			"error": "delivery run already in progress",
		})
		return
	}

	c.JSON(http.StatusOK, summary)
}
