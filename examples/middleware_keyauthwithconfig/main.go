package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.KeyAuthWithConfig(middleware.KeyAuthConfig{
		KeyLookup: "query:api_key",
		Validator: func(key string, c web.Context) (bool, error) {
			return key == "demo-key", nil
		},
	}))

	router.GET("/api/reports", func(c web.Context) error {
		return c.JSON(200, map[string]any{"ready": true})
	})
}
