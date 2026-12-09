package resource

// StorageStatus is a fresh observation, never an admission decision. Unknown values
// are omitted so a failed probe cannot be mistaken for zero usage.
type StorageStatus struct {
	State           string  `json:"state" enum:"normal,warning,limited,unknown"`
	UsedBytes       *int64  `json:"used_bytes,omitempty"`
	LimitBytes      *int64  `json:"limit_bytes,omitempty"`
	AvailableBytes  *uint64 `json:"available_bytes,omitempty"`
	AvailableInodes *uint64 `json:"available_inodes,omitempty"`
}
