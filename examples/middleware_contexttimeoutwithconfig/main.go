package main

import (
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"time"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.ContextTimeoutWithConfig(middleware.ContextTimeoutConfig{
		Timeout: time.Second,
	}))
}
