package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"log"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.ErrorBodyDump(func(c web.Context, status int, body []byte) {
		log.Printf("%s %s failed with %d", c.Method(), c.URI(), status)
		// GET /reports/42 failed with 404
	}))

	router.GET("/reports/:id", func(c web.Context) error {
		return c.Text(404, "report not found")
	})
}
