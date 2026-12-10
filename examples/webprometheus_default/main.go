package main

import (
	"fmt"
	"goforj.dev/web/webprometheus"
)

func main() {
	fmt.Println(webprometheus.Default() == webprometheus.Default())
	// true
}
