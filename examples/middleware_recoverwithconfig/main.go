package main

import (
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.RecoverWithConfig(middleware.RecoverConfig{
		DisableStack: true,
		HandleError: func(c web.Context, err error, stack []byte) error {
			return c.JSON(500, map[string]any{"error": "internal server error"})
		},
	}))
}
