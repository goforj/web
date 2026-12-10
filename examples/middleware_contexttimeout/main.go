package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"time"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.ContextTimeout(2 * time.Second))

	router.GET("/reports", func(c web.Context) error {
		return c.JSON(200, map[string]any{"ready": true})
	})
}
