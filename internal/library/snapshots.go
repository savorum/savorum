package library

import "context"

// ResolveEntries reads entries in order. Selections keep the first occurrence
// of each ID. Books preserve every position in their section sequence.
func ResolveEntries[T any](ctx context.Context, ids []EntryID, selection bool, read func(context.Context, EntryID) (T, error)) ([]T, error) {
	result := make([]T, 0, len(ids))

	var seen map[EntryID]bool
	if selection {
		seen = make(map[EntryID]bool, len(ids))
	}

	for _, id := range ids {
		if seen != nil {
			if seen[id] {
				continue
			}

			seen[id] = true
		}

		value, err := read(ctx, id)
		if err != nil {
			return nil, err
		}

		result = append(result, value)
	}

	return result, nil
}
