// Package contextkey pairs a request context key with its value type.
package contextkey

import "context"

// Key is identified by its address. Use the same key for storage and retrieval.
type Key[T any] struct{ _ byte }

// With returns a child context carrying value.
func (k *Key[T]) With(ctx context.Context, value T) context.Context {
	return context.WithValue(ctx, k, value)
}

// Get returns the stored value and whether it is present.
func (k *Key[T]) Get(ctx context.Context) (T, bool) {
	value, ok := ctx.Value(k).(T)
	return value, ok
}
