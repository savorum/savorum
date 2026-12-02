// Package sqlitetest joins every SQLite storage domain into one value for
// tests whose fixtures cross domains. Production code composes the domain
// stores separately and never imports this package.
package sqlitetest

import (
	"context"
	"fmt"

	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/storage/sqlite"
)

// Stores is every domain of one database.
type Stores struct {
	*sqlite.DB
	*sqlite.LibraryStore
	*sqlite.AssetStore
	*sqlite.AccountStore
	*sqlite.InstanceStore
	*sqlite.PlanningStore
	*sqlite.IntegrationStore
}

// New joins every domain of db.
func New(db *sqlite.DB) *Stores {
	return &Stores{
		DB: db, LibraryStore: sqlite.NewLibraryStore(db), AssetStore: sqlite.NewAssetStore(db),
		AccountStore: sqlite.NewAccountStore(db), InstanceStore: sqlite.NewInstanceStore(db),
		PlanningStore: sqlite.NewPlanningStore(db), IntegrationStore: sqlite.NewIntegrationStore(db),
	}
}

// Open opens path and joins every domain of the database.
func Open(ctx context.Context, path string, options ...sqlite.OpenOption) (*Stores, error) {
	db, err := sqlite.Open(ctx, path, options...)
	if err != nil {
		return nil, fmt.Errorf("open test database: %w", err)
	}

	return New(db), nil
}

// LocalPrincipal resolves the local account.
func (s *Stores) LocalPrincipal(ctx context.Context) (identity.Principal, error) {
	return s.AccountStore.LocalPrincipal(ctx)
}
