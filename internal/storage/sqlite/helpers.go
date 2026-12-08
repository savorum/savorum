package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/recipe"
	sqliteDriver "modernc.org/sqlite"
	sqliteCode "modernc.org/sqlite/lib"
)

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	return value
}

func nullableSessionID(value *string) any {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}

	return *value
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func parseTime(raw, field string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse %s: %w", field, err)
	}

	return parsed, nil
}

func parseNullableTime(raw sql.NullString, field string) (*time.Time, error) {
	if !raw.Valid {
		return nil, nil
	}

	parsed, err := parseTime(raw.String, field)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}

func rationalOrNil(value sql.NullString) *recipe.Rational {
	if !value.Valid || value.String == "" {
		return nil
	}

	converted := recipe.Rational(value.String)

	return &converted
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}

	return formatTime(*value)
}

func isConstraint(err error) bool {
	var failure *sqliteDriver.Error
	return errors.As(err, &failure) && failure.Code()&0xff == sqliteCode.SQLITE_CONSTRAINT
}

// countOrNil converts a nullable stored counter into the domain's unsigned
// form, clamping a negative value rather than letting it wrap.
func countOrNil(value sql.NullInt64) *uint64 {
	if !value.Valid {
		return nil
	}

	converted := uint64(max(value.Int64, 0))

	return &converted
}
