package diskspace

import "testing"

func TestFATFamilySkipsInodeAccounting(t *testing.T) {
	for fstype, want := range map[string]bool{"exfat": false, "msdos": false, "apfs": true, "hfs": true, "smbfs": true} {
		if got := countsInodesOn(fstype); got != want {
			t.Errorf("countsInodesOn(%q) = %v", fstype, got)
		}
	}
}
