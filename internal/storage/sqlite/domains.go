package sqlite

// LibraryStore persists recipes, books, organization, taxonomy, saved views,
// cooking records, and their history.
type LibraryStore struct{ *core }

// NewLibraryStore returns the library domain of db.
func NewLibraryStore(db *DB) *LibraryStore { return &LibraryStore{db.core} }

// AssetStore records stored asset metadata and reachability.
type AssetStore struct{ *core }

// NewAssetStore returns the asset domain of db.
func NewAssetStore(db *DB) *AssetStore { return &AssetStore{db.core} }

// AccountStore persists users, credentials, sessions, libraries and their
// members, federation state, audit records, and personal preferences.
type AccountStore struct{ *core }

// NewAccountStore returns the account domain of db.
func NewAccountStore(db *DB) *AccountStore { return &AccountStore{db.core} }

// InstanceStore persists instance identity, instance settings, and hosting
// tenancy.
type InstanceStore struct{ *core }

// NewInstanceStore returns the instance domain of db.
func NewInstanceStore(db *DB) *InstanceStore { return &InstanceStore{db.core} }

// PlanningStore persists meals, saved meals, calendar feeds, shopping lists,
// and the pantry.
type PlanningStore struct{ *core }

// NewPlanningStore returns the planning domain of db.
func NewPlanningStore(db *DB) *PlanningStore { return &PlanningStore{db.core} }

// IntegrationStore persists events, webhooks, automation and import jobs,
// and idempotency receipts.
type IntegrationStore struct{ *core }

// NewIntegrationStore returns the integration domain of db.
func NewIntegrationStore(db *DB) *IntegrationStore { return &IntegrationStore{db.core} }
