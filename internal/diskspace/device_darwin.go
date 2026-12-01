package diskspace

import (
	"strings"
	"syscall"
)

func filesystemDevice(stat *syscall.Stat_t) uint64 {
	// Device identifiers retain all 32 bits of the signed platform representation.
	return uint64(int64(stat.Dev) & 0xffffffff)
}

func countsInodes(fs *syscall.Statfs_t) bool {
	var name strings.Builder

	for _, c := range fs.Fstypename {
		if c <= 0 {
			break
		}

		name.WriteRune(rune(c))
	}

	return countsInodesOn(name.String())
}

// FAT-family file systems keep no inode table; macOS reports one used inode
// and none free for them.
func countsInodesOn(fstype string) bool {
	switch fstype {
	case "exfat", "msdos":
		return false
	default:
		return true
	}
}
