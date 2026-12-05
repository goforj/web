package main

import (
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
	"time"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.TimeoutWithConfig(middleware.TimeoutConfig{
		Timeout:      time.Second,
		ErrorMessage: "request timed out",
	}))
}
