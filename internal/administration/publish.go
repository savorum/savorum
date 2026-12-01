package administration

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// errDestinationExists reports a publication that lost a race to another writer.
var errDestinationExists = errors.New("destination already exists")

// publishOptions are test seams for the moment of publication.
type publishOptions struct {
	beforePublish func() error
	link          func(oldname, newname string) error
}

// publishNewFile writes a private sibling of destination, syncs and closes it,
// then moves it into place only while destination is still absent. Syncing the
// parent directory makes the publication durable.
func publishNewFile(destination string, mode fs.FileMode, write func(*os.File) error) error {
	return publishNewFileWith(destination, mode, write, publishOptions{})
}

func publishNewFileWith(destination string, mode fs.FileMode, write func(*os.File) error, options publishOptions) error {
	directory := filepath.Dir(destination)

	temporary, err := os.CreateTemp(directory, ".savorum-publish-*")
	if err != nil {
		return fmt.Errorf("create staging file: %w", err)
	}

	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()

	if err := write(temporary); err != nil {
		_ = temporary.Close()
		return err
	}

	chmodErr := temporary.Chmod(mode)
	syncErr := temporary.Sync()
	closeErr := temporary.Close()

	if err := errors.Join(chmodErr, syncErr, closeErr); err != nil {
		return err
	}

	if options.beforePublish != nil {
		if err := options.beforePublish(); err != nil {
			return err
		}
	}

	link := options.link
	if link == nil {
		link = os.Link
	}

	if err := publishStagedFile(temporaryPath, destination, link); err != nil {
		return err
	}

	// The file is published. A staging name left by a failed removal is a
	// second link to it, so it is not worth failing the publication over.
	_ = os.Remove(temporaryPath)

	return syncDirectory(directory)
}

// publishStagedFile moves a complete staged file to destination without
// replacing a file another writer created. A hard link publishes it atomically.
// File systems without hard links, such as exFAT, FAT, and some network shares,
// reserve destination exclusively with an empty file and then replace it; a
// hard kill in that brief window can leave the empty reservation behind.
func publishStagedFile(staged, destination string, link func(oldname, newname string) error) error {
	linkErr := link(staged, destination)
	if linkErr == nil {
		return nil
	}

	if errors.Is(linkErr, os.ErrExist) {
		return errDestinationExists
	}

	reservation, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // destination is the operator's new backup file.
	if errors.Is(err, os.ErrExist) {
		return errDestinationExists
	}

	if err != nil {
		return fmt.Errorf("publish staged file: %w", errors.Join(linkErr, err))
	}

	reserved, statErr := reservation.Stat()
	if err := errors.Join(statErr, reservation.Close()); err != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("reserve destination: %w", err)
	}

	if err := os.Rename(staged, destination); err != nil {
		if current, statErr := os.Lstat(destination); statErr == nil && os.SameFile(reserved, current) {
			_ = os.Remove(destination)
		}

		return fmt.Errorf("publish staged file: %w", err)
	}

	return nil
}
