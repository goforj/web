package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.RequestID())

	router.GET("/healthz", func(c web.Context) error {
		return c.JSON(200, map[string]any{
			"request_id": c.Get("request_id"),
		})
	})
}
