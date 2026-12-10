package main

import (
	"fmt"
	"goforj.dev/web/adapter/echoweb"
)

func main() {
	_, ok := echoweb.UnwrapWebSocketConn(nil)
	fmt.Println(ok)
	// false
}
