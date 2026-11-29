//go:build js && wasm

// Command wasm is the browser shim for the cost engine. The protocol itself
// lives in internal/rpc so it can be unit-tested without a browser.
package main

import (
	"syscall/js"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/rpc"
)

func main() {
	js.Global().Set("dalangsCall", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return rpc.Handle("")
		}
		return rpc.Handle(args[0].String())
	}))
	select {}
}
