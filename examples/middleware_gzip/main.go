package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.GET("/feed", func(c web.Context) error {
		return c.Text(200, "large feed response")
	}, middleware.Gzip())
}
