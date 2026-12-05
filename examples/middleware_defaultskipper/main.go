package main

import (
	"fmt"
	"github.com/goforj/web/middleware"
)

func main() {
	fmt.Println(middleware.DefaultSkipper(nil))
	// false
}
