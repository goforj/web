package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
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
