package archivepolicy

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"
)

func TestPreflightRefusesEntryCountBeforeArchiveReaderAllocation(t *testing.T) {
	var data bytes.Buffer

	writer := zip.NewWriter(&data)
	for index := range 200 {
		entry, err := writer.Create(fmt.Sprintf("entry-%03d", index))
		if err != nil {
			t.Fatal(err)
		}

		if _, err := entry.Write(nil); err != nil {
			t.Fatal(err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	if err := Preflight(data.Bytes(), 10, 1<<20); !errors.Is(err, ErrLimit) {
		t.Fatalf("preflight = %v, want entry-count refusal", err)
	}
}

func TestPreflightAcceptsOrdinaryArchive(t *testing.T) {
	var data bytes.Buffer

	writer := zip.NewWriter(&data)

	entry, err := writer.Create("recipe.json")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := entry.Write([]byte("{}")); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	if err := Preflight(data.Bytes(), 2, 1<<10); err != nil {
		t.Fatalf("ordinary archive refused: %v", err)
	}
}

func TestPreflightSeparatesMalformedBytesFromResourceExhaustion(t *testing.T) {
	if err := Preflight([]byte("not a zip"), 2, 1<<10); !errors.Is(err, ErrInvalid) {
		t.Fatalf("preflight = %v, want malformed archive", err)
	}
}

func TestPreflightRequiresRightmostEndRecordToReachEOF(t *testing.T) {
	const endSize = 22

	var records [2*endSize + 1]byte
	binary.LittleEndian.PutUint32(records[:], 0x06054b50)
	binary.LittleEndian.PutUint16(records[20:], endSize+1)

	if err := Preflight(records[:], 1, 1024); err != nil {
		t.Fatalf("end record with comment = %v", err)
	}

	binary.LittleEndian.PutUint32(records[endSize:], 0x06054b50)

	if err := Preflight(records[:], 1, 1024); !errors.Is(err, ErrInvalid) {
		t.Fatalf("end record with trailing byte = %v, want ErrInvalid", err)
	}
}

func TestPreflightRequiresSingleDiskZIP64Locator(t *testing.T) {
	const (
		locatorPos = 56
		endPos     = locatorPos + 20
	)

	var records [endPos + 22]byte
	binary.LittleEndian.PutUint32(records[:], 0x06064b50)
	binary.LittleEndian.PutUint64(records[4:], 44)
	binary.LittleEndian.PutUint32(records[locatorPos:], 0x07064b50)
	binary.LittleEndian.PutUint32(records[locatorPos+16:], 1)
	binary.LittleEndian.PutUint32(records[endPos:], 0x06054b50)
	binary.LittleEndian.PutUint16(records[endPos+10:], 0xffff)

	if err := Preflight(records[:], 1, 1024); err != nil {
		t.Fatalf("single-disk end records = %v", err)
	}

	for _, tt := range []struct {
		name   string
		offset int
		value  uint32
	}{
		{"directory start disk", locatorPos + 4, 1},
		{"total disks", locatorPos + 16, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			invalid := records
			binary.LittleEndian.PutUint32(invalid[tt.offset:], tt.value)

			if err := Preflight(invalid[:], 1, 1024); !errors.Is(err, ErrInvalid) {
				t.Fatalf("preflight = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestPreflightWalksTheCentralDirectory(t *testing.T) {
	var data bytes.Buffer

	writer := zip.NewWriter(&data)
	for index := range 3 {
		if _, err := writer.Create(fmt.Sprintf("entry-%d", index)); err != nil {
			t.Fatal(err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	end := data.Len() - 22

	understated := bytes.Clone(data.Bytes())
	binary.LittleEndian.PutUint16(understated[end+8:], 1)
	binary.LittleEndian.PutUint16(understated[end+10:], 1)

	if err := Preflight(understated, 2, 1<<10); !errors.Is(err, ErrLimit) {
		t.Fatalf("understated entry count = %v, want the walked count refused", err)
	}

	if err := Preflight(understated, 0, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("understated entry count = %v, want malformed archive", err)
	}

	misplaced := bytes.Clone(data.Bytes())
	binary.LittleEndian.PutUint32(misplaced[end+16:], binary.LittleEndian.Uint32(misplaced[end+16:])+1)

	if err := Preflight(misplaced, 0, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("misplaced directory = %v, want malformed archive", err)
	}
}
