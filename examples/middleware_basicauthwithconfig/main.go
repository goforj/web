package main

import (
	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.BasicAuthWithConfig(middleware.BasicAuthConfig{
		Realm: "Admin",
		Validator: func(user, pass string, c web.Context) (bool, error) {
			return user == "demo" && pass == "secret", nil
		},
	}))

	router.GET("/admin", func(c web.Context) error {
		return c.Text(200, "welcome")
	})
}
