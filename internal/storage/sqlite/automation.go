package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/automation"
	"github.com/savorum/savorum/internal/event"
	"github.com/savorum/savorum/internal/identity"
)

// CreateAutomationJob atomically creates a job and its 24-hour retry receipt.
func (s *IntegrationStore) CreateAutomationJob(ctx context.Context, record automation.Record) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return operationError("CreateAutomationJob", err)
	}
	defer tx.Rollback()

	role := automationRole(record.Job.Kind)

	if err := s.authorizeScopeWith(ctx, tx, role); err != nil {
		return operationError("CreateAutomationJob", err)
	}

	if err := authorizeTokenCapability(ctx, tx, automationCapability(record.Job.Kind)); err != nil {
		return operationError("CreateAutomationJob", err)
	}

	p, ok := identity.FromContext(ctx)
	if !ok {
		return access.ErrForbidden
	}

	record.Actor = p
	record.LibraryID = scopeID(ctx)

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM automation_jobs WHERE library_id=? AND expires_at>unixepoch()`, scopeID(ctx)).Scan(&count); err != nil {
		return operationError("CreateAutomationJob", err)
	}

	if count >= 1000 {
		return automation.ErrCapacity
	}

	data, err := json.Marshal(record)
	if err != nil {
		return operationError("CreateAutomationJob", err)
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO automation_jobs(id,library_id,actor_id,credential_id,kind,state,revision,created_at,expires_at,record_json) VALUES(?,?,?,?,?,?,?,?,?,?)`, record.Job.ID, record.LibraryID, p.UserID, p.CredentialID, record.Job.Kind, record.Job.State, record.Job.Revision, record.Job.CreatedAt.Unix(), record.Job.ExpiresAt.Unix(), string(data)); err != nil {
		return operationError("CreateAutomationJob", err)
	}

	if len(record.Targets) > 0 {
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO automation_targets(job_id,position,target_id,revision) VALUES(?,?,?,?)`)
		if err != nil {
			return operationError("CreateAutomationJob", err)
		}
		defer stmt.Close()

		for i, target := range record.Targets {
			if _, err := stmt.ExecContext(ctx, record.Job.ID, i, target.ID, target.Revision); err != nil {
				return operationError("CreateAutomationJob", err)
			}
		}

		if err := stmt.Close(); err != nil {
			return operationError("CreateAutomationJob", err)
		}
	}

	if err := recordIdempotency(ctx, tx, record.Job.ID); err != nil {
		return operationError("CreateAutomationJob", err)
	}

	return operationError("CreateAutomationJob", tx.Commit())
}

// AutomationTargets returns remaining bulk targets at position >= offset in order.
func (s *IntegrationStore) AutomationTargets(ctx context.Context, id string, offset int) ([]automation.Target, error) {
	if offset < 0 {
		return nil, automation.ErrInvalid
	}

	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, operationError("AutomationTargets", err)
	}

	var kind string

	err := s.db.QueryRowContext(ctx, `SELECT kind FROM automation_jobs WHERE id=? AND library_id=? AND actor_id=? AND expires_at>unixepoch()`, id, scopeID(ctx), currentUserID(ctx)).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, automation.ErrNotFound
	}

	if err != nil {
		return nil, operationError("AutomationTargets", err)
	}

	if err := authorizeTokenCapability(ctx, s.db, automationCapability(kind)); err != nil {
		return nil, operationError("AutomationTargets", err)
	}

	return queryPartialList(ctx, s.db, "AutomationTargets", `SELECT t.target_id,t.revision FROM automation_targets t JOIN automation_jobs a ON a.id=t.job_id WHERE t.job_id=? AND a.library_id=? AND a.actor_id=? AND a.expires_at>unixepoch() AND t.position>=? ORDER BY t.position`, func(row rowScanner) (automation.Target, error) {
		var target automation.Target
		if err := row.Scan(&target.ID, &target.Revision); err != nil {
			return automation.Target{}, operationError("AutomationTargets", err)
		}

		return target, nil
	}, id, scopeID(ctx), currentUserID(ctx), offset)
}

// AutomationJob rechecks current authority and creator scope, including downloads.
func (s *IntegrationStore) AutomationJob(ctx context.Context, id string) (automation.Record, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return automation.Record{}, operationError("AutomationJob", err)
	}

	var data, credential string

	err := s.db.QueryRowContext(ctx, `SELECT record_json,credential_id FROM automation_jobs WHERE id=? AND library_id=? AND actor_id=? AND expires_at>unixepoch()`, id, scopeID(ctx), currentUserID(ctx)).Scan(&data, &credential)
	if errors.Is(err, sql.ErrNoRows) {
		return automation.Record{}, automation.ErrNotFound
	}

	if err != nil {
		return automation.Record{}, operationError("AutomationJob", err)
	}

	var record automation.Record
	if err := json.Unmarshal([]byte(data), &record); err != nil {
		return record, operationError("AutomationJob", err)
	}

	record.Actor.CredentialID = credential
	if err := authorizeTokenCapability(ctx, s.db, automationCapability(record.Job.Kind)); err != nil {
		return automation.Record{}, operationError("AutomationJob", err)
	}

	return record, nil
}

// BeginAutomationItem records the in-flight item before executing its mutation.
func (s *IntegrationStore) BeginAutomationItem(ctx context.Context, record *automation.Record, id string) error {
	err := s.inAutomationTx(ctx, record.Job.Kind, automationRole(record.Job.Kind), "BeginAutomationItem", func(tx *sql.Tx) error {
		return updateAutomationRow(ctx, tx, `UPDATE automation_jobs SET revision=revision+1,record_json=json_set(record_json,'$.job.revision',revision+1,'$.in_flight_id',?) WHERE id=? AND library_id=? AND actor_id=? AND revision=? AND state='running' AND expires_at>unixepoch()`, id, record.Job.ID, scopeID(ctx), currentUserID(ctx), record.Job.Revision)
	})
	if err != nil {
		return err
	}

	record.Job.Revision++
	record.InFlightID = id

	return nil
}

// FinishAutomationItem clears the in-flight item, advances progress, and inserts the new result.
func (s *IntegrationStore) FinishAutomationItem(ctx context.Context, record *automation.Record, result automation.Result, bookRevision uint64) error {
	if record.InFlightID != result.ID {
		return automation.ErrState
	}

	position := record.Job.Finished
	nextFinished := position + 1

	nextFailed := record.Failed
	if result.Status == "failed" {
		nextFailed++
	}

	err := s.inAutomationTx(ctx, record.Job.Kind, automationRole(record.Job.Kind), "FinishAutomationItem", func(tx *sql.Tx) error {
		query := `UPDATE automation_jobs SET revision=revision+1,record_json=json_set(record_json,'$.job.revision',revision+1,'$.in_flight_id','','$.job.finished',?,'$.failed',?`
		args := []any{nextFinished, nextFailed}

		if record.Job.Kind == "bulk-book" {
			query += `,'$.input.book_revision',?`

			args = append(args, bookRevision)
		}

		query += `) WHERE id=? AND library_id=? AND actor_id=? AND revision=? AND state='running' AND expires_at>unixepoch()`

		args = append(args, record.Job.ID, scopeID(ctx), currentUserID(ctx), record.Job.Revision)

		if err := updateAutomationRow(ctx, tx, query, args...); err != nil {
			return err
		}

		return insertAutomationResult(ctx, tx, record.Job.ID, position, result)
	})
	if err != nil {
		return err
	}

	record.Job.Revision++
	record.InFlightID = ""
	record.Job.Finished = nextFinished
	record.Failed = nextFailed

	return nil
}

// SaveAutomationJob prevents a worker from overwriting cancellation or a commit.
func (s *IntegrationStore) SaveAutomationJob(ctx context.Context, record *automation.Record, results ...automation.Result) error {
	next := *record
	next.Job.Revision++

	err := s.inAutomationTx(ctx, record.Job.Kind, automationSaveRole(record), "SaveAutomationJob", func(tx *sql.Tx) error {
		if len(results) > next.Job.Finished {
			return automation.ErrState
		}

		data, err := json.Marshal(next)
		if err != nil {
			return fmt.Errorf("encode automation job: %w", err)
		}

		if err := updateAutomationRow(ctx, tx, `UPDATE automation_jobs SET state=?,revision=?,record_json=? WHERE id=? AND library_id=? AND actor_id=? AND revision=? AND expires_at>unixepoch()`, next.Job.State, next.Job.Revision, string(data), next.Job.ID, scopeID(ctx), currentUserID(ctx), record.Job.Revision); err != nil {
			return err
		}

		base := next.Job.Finished - len(results)
		for i, item := range results {
			if err := insertAutomationResult(ctx, tx, next.Job.ID, base+i, item); err != nil {
				return err
			}
		}

		if strings.HasPrefix(next.Job.Kind, "bulk-") && slices.Contains([]string{"completed", "completed-with-errors", "failed", "cancelled"}, next.Job.State) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM automation_targets WHERE job_id=?`, next.Job.ID); err != nil {
				return fmt.Errorf("delete automation targets: %w", err)
			}
		}

		if next.Job.Kind == "export" && (next.Job.State == "completed" || next.Job.State == "failed") {
			if err := appendDomainEvent(ctx, tx, "export."+next.Job.State, scopeID(ctx), "export_job", next.Job.ID, event.Payload{State: next.Job.State}); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	*record = next

	return nil
}

// PendingAutomationJobs is a bounded worker-only read, never an HTTP operation.
func (s *IntegrationStore) PendingAutomationJobs(ctx context.Context) ([]automation.Record, error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}

	return queryPartialList(ctx, s.db, "PendingAutomationJobs", `SELECT record_json,credential_id FROM automation_jobs WHERE state='pending' AND expires_at>unixepoch() ORDER BY created_at,id LIMIT 2`, func(row rowScanner) (automation.Record, error) {
		var data, credential string
		if err := row.Scan(&data, &credential); err != nil {
			return automation.Record{}, operationError("PendingAutomationJobs", err)
		}

		var record automation.Record
		if err := json.Unmarshal([]byte(data), &record); err != nil {
			return automation.Record{}, operationError("PendingAutomationJobs", err)
		}

		record.Actor.CredentialID = credential

		return record, nil
	})
}

// RecoverAutomationJobs leaves interrupted mutations explicit. Repeating them
// with guessed revisions would turn an uncertain result into a lost update.
func (s *IntegrationStore) RecoverAutomationJobs(ctx context.Context) error {
	if err := requireSystem(ctx); err != nil {
		return err
	}

	_, err := s.db.ExecContext(ctx, `UPDATE automation_jobs SET state='interrupted',revision=revision+1,record_json=json_set(record_json,'$.job.state','interrupted','$.job.code','process-interrupted','$.job.revision',revision+1) WHERE state='running' OR (state='committing' AND json_extract(record_json,'$.job.import_job_id') IS NULL)`)

	return operationError("RecoverAutomationJobs", err)
}

// ExpireAutomationJobs removes private payloads and returns opaque artifact IDs.
func (s *IntegrationStore) ExpireAutomationJobs(ctx context.Context) ([]string, error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}

	now := time.Now().Unix()

	var expired bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM automation_jobs WHERE expires_at<=?)`, now).Scan(&expired); err != nil {
		return nil, operationError("ExpireAutomationJobs", err)
	}

	if !expired {
		return []string{}, nil
	}

	return queryPartialList(ctx, s.db, "ExpireAutomationJobs", `DELETE FROM automation_jobs WHERE expires_at<=? RETURNING id`, scanColumn[string], now)
}

func automationCapability(kind string) string {
	switch kind {
	case "export", "bulk-read":
		return "recipes:read"
	case "import":
		return "imports:write"
	case "bulk-tags", "bulk-facets", "bulk-book":
		return "library:write"
	case "bulk-trash", "bulk-restore":
		return "recipes:write"
	default:
		return "unsupported"
	}
}

// FailAutomationJob records a delayed authorization refusal without granting the
// worker permission to read or mutate the protected resource.
func (s *IntegrationStore) FailAutomationJob(ctx context.Context, id string, revision uint64, code string) error {
	if err := requireSystem(ctx); err != nil {
		return err
	}

	return s.inTx(ctx, "refused job", func(tx *sql.Tx) error {
		var kind, libraryID, actorID string

		err := tx.QueryRowContext(ctx, `UPDATE automation_jobs SET state='failed',revision=revision+1,record_json=json_set(record_json,'$.job.state','failed','$.job.code',?,'$.job.revision',revision+1) WHERE id=? AND revision=? AND state IN ('pending','running') RETURNING kind,library_id,actor_id`, code, id, revision).Scan(&kind, &libraryID, &actorID)
		if errors.Is(err, sql.ErrNoRows) {
			return automation.ErrState
		}

		if err != nil {
			return operationError("record refused job", err)
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM automation_targets WHERE job_id=?`, id); err != nil {
			return operationError("delete refused job targets", err)
		}

		if kind == "export" {
			factContext := identity.WithPrincipal(ctx, identity.Principal{UserID: actorID})
			if err := appendDomainEvent(factContext, tx, "export.failed", libraryID, "export_job", id, event.Payload{State: "failed"}); err != nil {
				return err
			}
		}

		return nil
	})
}

func automationRole(kind string) access.Role {
	if kind == "export" || kind == "bulk-read" {
		return access.Viewer
	}

	return access.Editor
}

func automationSaveRole(record *automation.Record) access.Role {
	if record.Job.State == "cancelled" {
		return access.Viewer
	}

	return automationRole(record.Job.Kind)
}

func (s *IntegrationStore) inAutomationTx(ctx context.Context, kind string, role access.Role, operation string, write func(*sql.Tx) error) error {
	return s.inTx(ctx, operation, func(tx *sql.Tx) error {
		if err := s.authorizeScopeWith(ctx, tx, role); err != nil {
			return operationError(operation, err)
		}

		if err := authorizeTokenCapability(ctx, tx, automationCapability(kind)); err != nil {
			return operationError(operation, err)
		}

		return operationError(operation, write(tx))
	})
}

func updateAutomationRow(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return operationError("update automation job", err)
	}

	n, err := result.RowsAffected()
	if err != nil {
		return operationError("read automation update count", err)
	}

	if n != 1 {
		return automation.ErrState
	}

	return nil
}
