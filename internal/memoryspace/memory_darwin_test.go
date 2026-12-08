package memoryspace

import "testing"

func TestDarwinPhysicalMemorySnapshot(t *testing.T) {
	space, err := Inspect()
	if err != nil || space.TotalBytes == 0 || space.AvailableBytes > space.TotalBytes {
		t.Fatalf("physical memory snapshot = %+v, %v", space, err)
	}
}
