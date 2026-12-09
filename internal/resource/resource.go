// Package resource describes capacity limits shared by application services.
package resource

import "errors"

// Resource errors classify storage and physical-memory admission failures.
var (
	ErrCapacity = errors.New("storage capacity is exhausted")
	ErrMemory   = errors.New("operation memory capacity is exhausted")
)

// CapacityError identifies a storage limit while retaining its specific diagnostic.
type CapacityError string

func (e CapacityError) Error() string { return string(e) }
func (CapacityError) Unwrap() error   { return ErrCapacity }
