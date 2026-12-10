package main

import (
	"goforj.dev/web/adapter/echoweb"
	"goforj.dev/web/middleware"
)

func main() {
	router := echoweb.New().Router()

	router.Use(middleware.HTTPSNonWWWRedirectWithConfig(middleware.RedirectConfig{
		Code: 307,
	}))
}
