//go:build ignore

package main

import "fmt"

// greet returns a greeting.
func greet(name string) string {
	return "Hello, " + name
}

func main() {
	fmt.Println(greet("world"))
	fmt.Println("done")
}
