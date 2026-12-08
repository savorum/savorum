package memoryspace

import (
	"math"
	"strings"
)

// RuntimeLimit returns the default serve budget when GOMEMLIMIT is unset.
func RuntimeLimit(environment []string) int64 { return memoryLimit(environment, hostMemory) }

// memoryLimit is the Go memory limit serve sets when GOMEMLIMIT is unset:
// seven tenths of the smaller of the process's control group limit and
// physical memory. Zero leaves the runtime's own setting.
func memoryLimit(environment []string, host func() uint64) int64 {
	for _, entry := range environment {
		if strings.HasPrefix(entry, "GOMEMLIMIT=") {
			return 0
		}
	}

	return int64(min(host()/10*7, math.MaxInt64))
}
