package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.DecompressWithConfig(middleware.DecompressConfig{
		Skipper: func(c web.Context) bool {
			return c.Path() == "/webhooks/raw"
		},
	}))

	router.POST("/ingest", func(c web.Context) error {
		return c.NoContent(202)
	})
}
