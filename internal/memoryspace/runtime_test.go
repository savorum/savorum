package memoryspace

import "testing"

func TestAnExplicitGoMemoryLimitIsKept(t *testing.T) {
	t.Parallel()

	host := func() uint64 { return 1000 << 20 }

	if got := memoryLimit(nil, host); got != 700<<20 {
		t.Fatalf("memory limit = %d, want seven tenths of the host", got)
	}

	if got := memoryLimit([]string{"GOMEMLIMIT=2GiB"}, host); got != 0 {
		t.Fatalf("memory limit = %d, want GOMEMLIMIT kept", got)
	}

	if got := memoryLimit(nil, func() uint64 { return 0 }); got != 0 {
		t.Fatalf("memory limit = %d with unknown host memory", got)
	}
}
