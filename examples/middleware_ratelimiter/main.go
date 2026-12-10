package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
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
