package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.CORS())

	router.GET("/api/healthz", func(c web.Context) error {
		return c.JSON(200, map[string]any{"ok": true})
	})
}
