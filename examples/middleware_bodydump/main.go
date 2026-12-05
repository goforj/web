package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
	"log"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.BodyDump(func(c web.Context, reqBody, resBody []byte) {
		log.Printf("%s %s -> %d bytes", c.Method(), c.URI(), len(resBody))
		// POST /webhooks -> 16 bytes
	}))

	router.POST("/webhooks", func(c web.Context) error {
		return c.JSON(202, map[string]any{"queued": true})
	})
}
