package diskspace

import "syscall"

func filesystemDevice(stat *syscall.Stat_t) uint64 { return stat.Dev }

// Linux reports zero inodes for file systems without inode accounting.
func countsInodes(*syscall.Statfs_t) bool { return true }
