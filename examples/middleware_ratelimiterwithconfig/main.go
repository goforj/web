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

	router.Use(middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: store,
		IdentifierExtractor: func(c web.Context) (string, error) {
			return c.Header("X-Account-ID"), nil
		},
	}))
}
