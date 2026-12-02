package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
)

// ChangeMarker returns the token that every committed row change replaces.
func (s *Store) ChangeMarker(ctx context.Context) (string, error) {
	var token string
	if err := s.db.QueryRowContext(ctx, "SELECT token FROM change_marker WHERE id=1").Scan(&token); err != nil {
		return "", fmt.Errorf("read change marker: %w", err)
	}

	return token, nil
}

// SnapshotChangeMarker returns the change marker recorded in a database
// snapshot that nothing writes.
func SnapshotChangeMarker(ctx context.Context, path string) (string, error) {
	location := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}

	database, err := sql.Open("sqlite", location.String())
	if err != nil {
		return "", fmt.Errorf("open snapshot: %w", err)
	}
	defer database.Close()

	var token string
	if err := database.QueryRowContext(ctx, "SELECT token FROM change_marker WHERE id=1").Scan(&token); err != nil {
		return "", fmt.Errorf("read snapshot change marker: %w", err)
	}

	return token, nil
}
