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

	router.Use(middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: store,
		IdentifierExtractor: func(c web.Context) (string, error) {
			return c.Header("X-Account-ID"), nil
		},
	}))
}
