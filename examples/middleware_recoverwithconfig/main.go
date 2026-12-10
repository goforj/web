package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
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
