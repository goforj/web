package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
	"log"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.BodyDumpWithConfig(middleware.BodyDumpConfig{
		Skipper: func(c web.Context) bool {
			return c.Path() == "/healthz"
		},
		Handler: func(c web.Context, reqBody, resBody []byte) {
			log.Printf("%s %s -> %d bytes", c.Method(), c.URI(), len(resBody))
			// POST /webhooks -> 16 bytes
		},
	}))
}
