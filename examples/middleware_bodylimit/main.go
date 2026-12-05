package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.BodyLimit("2MB"))

	router.POST("/uploads", func(c web.Context) error {
		return c.NoContent(204)
	})
}
