//go:build unix

package main

import (
	"fmt"
	"syscall"
)

func fileOwner(path string) (int, int, error) {
	var stat syscall.Stat_t
	if err := syscall.Stat(path, &stat); err != nil {
		return 0, 0, fmt.Errorf("inspect recovery volume: %w", err)
	}

	return int(stat.Uid), int(stat.Gid), nil
}

func setVolumeOwner(uid, gid int) error {
	if err := syscall.Setgroups([]int{}); err != nil {
		return fmt.Errorf("clear supplementary groups: %w", err)
	}

	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("set the volume group: %w", err)
	}

	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("set the volume user: %w", err)
	}

	return nil
}
