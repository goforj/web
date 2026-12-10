package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.Static("public"))

	router.GET("/healthz", func(c web.Context) error {
		return c.NoContent(204)
	})
}
