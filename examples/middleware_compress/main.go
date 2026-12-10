package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()
	router.Use(middleware.Compress())

	router.GET("/reports", func(c web.Context) error {
		return c.Text(200, "large report response")
	})
}
