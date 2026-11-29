//go:build !js

// Command wasm only builds for js/wasm; this stub keeps `go build ./...` and
// `go vet ./...` working on the host so the verification gate stays honest.
package main

import "fmt"

func main() {
	fmt.Println("dalangs_cost is a Go Wasm module; build it with ./scripts/build_wasm.sh")
}
