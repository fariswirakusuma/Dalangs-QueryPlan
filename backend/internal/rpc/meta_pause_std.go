//go:build !tinygo

package rpc

import "runtime"

// pauseTotalNs is the standard Go runtime field. TinyGo's MemStats does not
// carry it, so the TinyGo build reports 0 instead of failing to compile.
func pauseTotalNs(stats *runtime.MemStats) uint64 {
	return stats.PauseTotalNs
}
