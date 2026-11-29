//go:build ignore

package main

import (
	"fmt"
	"strings"
)

// greet returns a greeting in upper case.
func greet(name string) string {
	return "Hello, " + strings.ToUpper(name) + "!"
}

func main() {
	fmt.Println(greet("MyCompare"))
}
