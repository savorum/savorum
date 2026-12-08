package memoryspace

import (
	"os"

	"golang.org/x/sys/unix"
)

// Inspect reports physical memory and applicable controller headroom.
func Inspect() (Space, error) {
	return inspectLinux(os.ReadFile)
}

func hostMemory() uint64 {
	var (
		info     unix.Sysinfo_t
		capacity uint64
	)

	if unix.Sysinfo(&info) == nil {
		capacity = uint64(info.Totalram) * uint64(info.Unit) //nolint:unconvert // field widths vary by architecture
	}

	_ = visitLimits(os.ReadFile, func(limit uint64, _ string) error {
		if capacity == 0 || limit < capacity {
			capacity = limit
		}

		return nil
	})

	return capacity
}
