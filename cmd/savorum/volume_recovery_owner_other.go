//go:build !unix

package main

import (
	"errors"
	"fmt"
	"os"
)

func fileOwner(path string) (int, int, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, 0, fmt.Errorf("inspect recovery volume: %w", err)
	}
	return 0, 0, errors.New("cannot determine the recovery volume owner")
}

func setVolumeOwner(_, _ int) error {
	return errors.New("changing the process owner is unsupported on this platform")
}
