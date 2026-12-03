package archivepolicy

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"
)

// FuzzPreflight checks that Preflight classifies every input as accepted,
// malformed, or over policy, and that an accepted archive never makes
// archive/zip materialize more entries than the policy allows.
func FuzzPreflight(f *testing.F) {
	for _, entries := range []int{0, 1, 3} {
		var data bytes.Buffer

		writer := zip.NewWriter(&data)
		for index := range entries {
			entry, err := writer.Create(string(rune('a'+index)) + ".json")
			if err != nil {
				f.Fatal(err)
			}

			_, _ = entry.Write([]byte("{}"))
		}

		if err := writer.SetComment("savorum"); err != nil {
			f.Fatal(err)
		}

		if err := writer.Close(); err != nil {
			f.Fatal(err)
		}

		f.Add(data.Bytes())
	}

	f.Add([]byte("PK\x05\x06" + string(make([]byte, 18))))
	f.Add([]byte("not a zip"))

	const maximumEntries = 2

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}

		err := Preflight(data, maximumEntries, 4<<10)
		if err != nil {
			if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrLimit) {
				t.Fatalf("preflight error %v is neither malformed nor over policy", err)
			}

			return
		}

		reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return
		}

		if len(reader.File) > maximumEntries {
			t.Fatalf("preflight accepted an archive of %d entries, limit %d", len(reader.File), maximumEntries)
		}
	})
}
