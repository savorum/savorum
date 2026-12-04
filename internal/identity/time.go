package identity

import "time"

// Time converts a stored Unix time in seconds to UTC.
func Time(seconds int64) time.Time {
	return time.Unix(seconds, 0).UTC()
}

// OptionalTime converts a stored Unix time where zero means unset.
func OptionalTime(seconds int64) *time.Time {
	if seconds == 0 {
		return nil
	}

	return new(Time(seconds))
}
