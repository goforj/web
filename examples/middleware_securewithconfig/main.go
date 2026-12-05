package main

import (
	"github.com/goforj/web/adapter/echoweb"
	"github.com/goforj/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.SecureWithConfig(middleware.SecureConfig{
		ReferrerPolicy:        "same-origin",
		ContentSecurityPolicy: "default-src 'self'",
	}))
}
