package memoryspace

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// vmStatistics matches revision 1 of Mach's vm_statistics64.
type vmStatistics struct {
	free, _, inactive, _ uint32
	_                    [9]uint64
	_, speculative       uint32
	_                    [4]uint64
	_, _, external, _    uint32
	_                    uint64
}

var hostStatistics = sync.OnceValue(func() func(*vmStatistics, *uint32) int32 {
	var (
		hostSelf   func() uint32
		statistics func(uint32, int32, *vmStatistics, *uint32) int32
	)

	purego.RegisterLibFunc(&hostSelf, purego.RTLD_DEFAULT, "mach_host_self")
	purego.RegisterLibFunc(&statistics, purego.RTLD_DEFAULT, "host_statistics64")

	host := hostSelf()

	return func(stats *vmStatistics, count *uint32) int32 {
		const hostVMInfo64 = 4
		return statistics(host, hostVMInfo64, stats, count)
	}
})

// Inspect reports physical memory capacity and available admission headroom.
func Inspect() (Space, error) {
	total := hostMemory()
	if total == 0 {
		return Space{}, errors.New("physical memory capacity is unknown")
	}

	var stats vmStatistics

	const words = uint32(unsafe.Sizeof(stats) / unsafe.Sizeof(uint32(0)))

	count := words
	if status := hostStatistics()(&stats, &count); status != 0 || count < words {
		return Space{}, fmt.Errorf("physical memory counters unavailable (Mach status %d, count %d)", status, count)
	}

	pageSize := unix.Getpagesize()
	if pageSize <= 0 || stats.free < stats.speculative {
		return Space{}, errors.New("invalid physical memory counters")
	}
	// Mach includes speculative pages in free. Inactive file cache is estimated
	// by the smaller count because the kernel does not report their intersection.
	pages := uint64(stats.free-stats.speculative) + uint64(min(stats.inactive, stats.external))

	return Space{TotalBytes: total, AvailableBytes: min(total, pages*uint64(pageSize))}, nil
}

func hostMemory() uint64 { size, _ := unix.SysctlUint64("hw.memsize"); return size }
