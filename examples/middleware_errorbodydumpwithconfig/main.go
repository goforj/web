package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"log"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.ErrorBodyDumpWithConfig(middleware.ErrorBodyDumpConfig{
		Skipper: func(c web.Context) bool {
			return c.Path() == "/healthz"
		},
		Handler: func(c web.Context, status int, body []byte) {
			log.Printf("%s %s failed with %d", c.Method(), c.URI(), status)
			// GET /reports/42 failed with 404
		},
	}))
}
