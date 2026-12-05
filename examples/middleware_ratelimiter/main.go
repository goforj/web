package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
	"golang.org/x/time/rate"
	"time"
)

func main() {
	store := middleware.NewRateLimiterMemoryStore(rate.Every(time.Second))

	router := echoweb.New().Router()
	router.Use(middleware.RateLimiter(store))

	router.POST("/api/messages", func(c web.Context) error {
		return c.NoContent(202)
	})
}
