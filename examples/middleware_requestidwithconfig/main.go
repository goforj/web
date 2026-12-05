package main

import (
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.RequestIDWithConfig(middleware.RequestIDConfig{
		TargetHeader: "X-Correlation-ID",
		ContextKey:   "correlation_id",
	}))
}
