package daemon

import (
	"crypto/sha256"
	"time"
)

// Benchmark measures SHA-256 throughput on one core in MB/s. The hub uses the ratio between two
// devices' scores to convert run times from one to the other; it is not meant to be precise.
func Benchmark(d time.Duration) float64 {
	buf := make([]byte, 1<<20)
	for i := range buf {
		buf[i] = byte(i)
	}
	start := time.Now()
	n := 0
	for time.Since(start) < d {
		sha256.Sum256(buf)
		n++
	}
	return float64(n) / time.Since(start).Seconds()
}
