package main

import (
	"fmt"
	"goforj.dev/web/middleware"
)

func main() {
	fmt.Println(middleware.DefaultSkipper(nil))
	// false
}
