package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/app"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/controllers"
	"github.com/andrey-dru-me1/mattermost-reminder-bot/reminder/services"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() {
	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})

	application, err := app.SetupApplication()
	if err != nil {
		log.Fatal().Err(err).Msg("Error setting application up")
	}
	defer application.Db.Close()

	ctx, stop := signal.NotifyContext(
		context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go services.DeliveryLoop(ctx, application)

	router := gin.Default()

	router.Use(func(c *gin.Context) {
		c.Set("app", application)
		c.Next()
	})

	router.GET("/healthcheck", controllers.Healthcheck)
	router.GET("/readyz", controllers.Readyz)
	router.GET("/reminders", controllers.GetReminders)
	router.POST("/reminders", controllers.CreateReminder)
	router.DELETE("/reminder/:id", controllers.DeleteReminder)

	router.GET("/reminders/triggered", controllers.GetTriggeredReminders)
	router.POST("/reminders/triggered", controllers.CompleteReminds)
	router.POST("/internal/deliver-triggered", controllers.DeliverTriggered)

	router.POST("/mattermost/reminders", controllers.MattermostReminder)

	if err := router.Run(); err != nil {
		log.Fatal().Err(err).Msg("Error running server")
	}
}
