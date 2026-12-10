package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
		Limit: "10MB",
	}))

	router.POST("/imports", func(c web.Context) error {
		return c.NoContent(202)
	})
}
