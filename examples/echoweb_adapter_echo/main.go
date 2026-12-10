package main

import (
	"fmt"
	"goforj.dev/web/adapter/echoweb"
)

func main() {
	adapter := echoweb.New()
	fmt.Println(adapter.Echo() != nil)
	// true
}
