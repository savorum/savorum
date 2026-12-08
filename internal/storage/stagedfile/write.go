// Package stagedfile publishes a complete file from a temporary sibling.
package stagedfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Write syncs and closes the file before invoking publish. Callers that
// require durable directory entries sync the parent after Write succeeds.
func Write(path string, mode fs.FileMode, write func(*os.File) error, publish func(string, string) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".savorum-stage-*")
	if err != nil {
		return fmt.Errorf("create staging file: %w", err)
	}
	defer func() { _ = os.Remove(file.Name()) }()

	if err := write(file); err != nil {
		_ = file.Close()
		return err
	}

	if err := errors.Join(file.Chmod(mode), file.Sync(), file.Close()); err != nil {
		return fmt.Errorf("finish staging file: %w", err)
	}

	if err := publish(file.Name(), path); err != nil {
		return fmt.Errorf("publish staging file: %w", err)
	}

	return nil
}
