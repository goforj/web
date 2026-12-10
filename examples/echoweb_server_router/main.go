package main

import (
	"fmt"
	"goforj.dev/web/adapter/echoweb"
)

func main() {
	server, _ := echoweb.NewServer(echoweb.ServerConfig{})
	fmt.Println(server.Router() != nil)
	// true
}
