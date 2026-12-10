package main

import (
	"fmt"
	"goforj.dev/web/adapter/echoweb"
)

func main() {
	adapter := echoweb.Wrap(nil)
	fmt.Println(adapter.Echo() != nil)
	// true
}
