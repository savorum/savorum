package administration

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// publicationModes covers file systems with hard links and those without, such
// as exFAT, FAT, and some network shares.
var publicationModes = []struct {
	name string
	link func(oldname, newname string) error
}{
	{"hard link", nil},
	{"no hard links", func(string, string) error { return errors.ErrUnsupported }},
}

func TestPublishNewFileInterruptedBeforePublicationLeavesDestinationFree(t *testing.T) {
	for _, mode := range publicationModes {
		t.Run(mode.name, func(t *testing.T) {
			directory := t.TempDir()
			destination := filepath.Join(directory, "backup")
			interrupted := errors.New("simulated interruption")

			err := publishNewFileWith(destination, 0o600, func(file *os.File) error {
				return writePublishPayload(file, "complete payload")
			}, publishOptions{link: mode.link, beforePublish: func() error {
				return interrupted
			}})
			if !errors.Is(err, interrupted) {
				t.Fatalf("interruption error = %v, want %v", err, interrupted)
			}

			if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("interrupted publication exposed destination: %v", err)
			}

			assertDirectoryEntries(t, directory)

			if err := publishNewFileWith(destination, 0o600, func(file *os.File) error {
				return writePublishPayload(file, "complete payload")
			}, publishOptions{link: mode.link}); err != nil {
				t.Fatal(err)
			}

			if contents, err := os.ReadFile(destination); err != nil || string(contents) != "complete payload" {
				t.Fatalf("resumed publication = %q, %v", contents, err)
			}

			assertDirectoryEntries(t, directory, "backup")
		})
	}
}

func TestPublishNewFileDoesNotReplaceDestinationCreatedDuringWrite(t *testing.T) {
	for _, mode := range publicationModes {
		t.Run(mode.name, func(t *testing.T) {
			directory := t.TempDir()
			destination := filepath.Join(directory, "backup")
			existing := []byte("independent file")

			err := publishNewFileWith(destination, 0o600, func(file *os.File) error {
				return writePublishPayload(file, "staged replacement")
			}, publishOptions{link: mode.link, beforePublish: func() error {
				return os.WriteFile(destination, existing, 0o600)
			}})
			if !errors.Is(err, errDestinationExists) {
				t.Fatalf("publication error = %v, want destination exists", err)
			}

			if contents, err := os.ReadFile(destination); err != nil || string(contents) != string(existing) {
				t.Fatalf("published file = %q, %v", contents, err)
			}

			assertDirectoryEntries(t, directory, "backup")
		})
	}
}

func TestPublishNewFileAllowsOneConcurrentPublisher(t *testing.T) {
	for _, mode := range publicationModes {
		t.Run(mode.name, func(t *testing.T) {
			destination := filepath.Join(t.TempDir(), "backup")

			arrived := make(chan struct{}, 2)
			release := make(chan struct{})
			results := make(chan error, 2)

			for publisher := range 2 {
				go func() {
					results <- publishNewFileWith(destination, 0o600, func(file *os.File) error {
						return writePublishPayload(file, fmt.Sprintf("publisher-%d", publisher))
					}, publishOptions{link: mode.link, beforePublish: func() error {
						arrived <- struct{}{}

						<-release

						return nil
					}})
				}()
			}

			for range 2 {
				select {
				case <-arrived:
				case <-time.After(10 * time.Second):
					close(release)
					t.Fatal("publishers did not stage concurrently")
				}
			}

			close(release)

			succeeded := 0

			for range 2 {
				switch err := <-results; {
				case err == nil:
					succeeded++
				case errors.Is(err, errDestinationExists):
				default:
					t.Fatalf("publication error: %v", err)
				}
			}

			if succeeded != 1 {
				t.Fatalf("successful publishers = %d, want 1", succeeded)
			}

			contents, err := os.ReadFile(destination)
			if err != nil {
				t.Fatal(err)
			}

			if string(contents) != "publisher-0" && string(contents) != "publisher-1" {
				t.Fatalf("published file = %q", contents)
			}
		})
	}
}

func TestPublishNewFileFailedWriteLeavesDestinationFree(t *testing.T) {
	directory := t.TempDir()
	destination := filepath.Join(directory, "backup")
	writeFailed := errors.New("simulated write failure")

	err := publishNewFileWith(destination, 0o600, func(file *os.File) error {
		if err := writePublishPayload(file, "partial"); err != nil {
			return err
		}

		return writeFailed
	}, publishOptions{})
	if !errors.Is(err, writeFailed) {
		t.Fatalf("failed write error = %v, want %v", err, writeFailed)
	}

	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed write exposed destination: %v", err)
	}

	assertDirectoryEntries(t, directory)
}

func assertDirectoryEntries(t *testing.T, directory string, want ...string) {
	t.Helper()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("directory holds %v, want %v", names, want)
	}
}

func writePublishPayload(file *os.File, payload string) error {
	if _, err := file.WriteString(payload); err != nil {
		return fmt.Errorf("write staged file: %w", err)
	}

	return nil
}
