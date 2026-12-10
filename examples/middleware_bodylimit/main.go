package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.BodyLimit("2MB"))

	router.POST("/uploads", func(c web.Context) error {
		return c.NoContent(204)
	})
}
