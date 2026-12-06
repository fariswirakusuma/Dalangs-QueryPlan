//go:build tinygo

package rpc

import "runtime"

// TinyGo's runtime.MemStats has no PauseTotalNs. The browser still measures
// wall-clock execution and memory pages, so only the GC-pause series is absent.
func pauseTotalNs(*runtime.MemStats) uint64 {
	return 0
}
