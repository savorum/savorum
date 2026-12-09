package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/automation"
	"github.com/savorum/savorum/internal/devtools/testfixture"
	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/idempotency"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/importjob"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/recipe"
)

type checkpointRepository struct {
	*Store

	saves, begins, finishes int
	afterFinish             func(position int)
	afterReview             func()
	beforeCancel            func()
}

func (r *checkpointRepository) SaveAutomationJob(ctx context.Context, record *automation.Record, results ...automation.Result) error {
	r.saves++
	if record.Job.State == "cancelled" && r.beforeCancel != nil {
		r.beforeCancel()
	}

	err := r.Store.SaveAutomationJob(ctx, record, results...)
	if err == nil && record.Job.State == "awaiting-review" && r.afterReview != nil {
		r.afterReview()
	}

	return err
}

func (r *checkpointRepository) BeginAutomationItem(ctx context.Context, record *automation.Record, id string) error {
	r.begins++
	return r.Store.BeginAutomationItem(ctx, record, id)
}

func (r *checkpointRepository) FinishAutomationItem(ctx context.Context, record *automation.Record, result automation.Result, bookRevision uint64) error {
	position := record.Job.Finished
	if err := r.Store.FinishAutomationItem(ctx, record, result, bookRevision); err != nil {
		return err
	}

	r.finishes++
	if r.afterFinish != nil {
		r.afterFinish(position)
	}

	return nil
}

type hookedLibrary struct {
	*library.Services

	calls map[library.EntryID]int
	trash func(context.Context, library.EntryID, uint64) (library.Entry, error)
}

func (l *hookedLibrary) Trash(ctx context.Context, id library.EntryID, revision uint64) (library.Entry, error) {
	l.calls[id]++
	if l.trash != nil {
		return l.trash(ctx, id, revision)
	}

	return l.Services.Trash(ctx, id, revision)
}

func checkpointRecipes(ctx context.Context, t *testing.T, recipes *library.Services, count int) []library.Entry {
	t.Helper()

	entries := make([]library.Entry, 0, count)

	for i := range count {
		document := testfixture.Document()
		document.ID = recipe.RecipeID(fmt.Sprintf("checkpoint-%d", i))

		entry, err := recipes.Create(ctx, document)
		if err != nil {
			t.Fatal(err)
		}

		entries = append(entries, entry)
	}

	return entries
}

func jobResults(ctx context.Context, t *testing.T, jobs *automation.Service, id string) []string {
	t.Helper()

	results, _, err := jobs.Results(ctx, id, 0, 200)
	if err != nil {
		t.Fatal(err)
	}

	summary := make([]string, 0, len(results))
	for _, result := range results {
		summary = append(summary, result.Status+":"+result.Code)
	}

	return summary
}

func targetCount(ctx context.Context, t *testing.T, s *Store, id string) int {
	t.Helper()

	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM automation_targets WHERE job_id=?`, id).Scan(&count); err != nil {
		t.Fatal(err)
	}

	return count
}

func active(ctx context.Context, t *testing.T, recipes *library.Services, id library.EntryID) bool {
	t.Helper()

	_, err := recipes.Get(ctx, id)
	if err != nil && !errors.Is(err, library.ErrNotFound) {
		t.Fatal(err)
	}

	return err == nil
}

func TestBulkCheckpointsKeepAConstantSize(t *testing.T) {
	s, ctx, recipes := integrationFixture(t)
	repository := &checkpointRepository{Store: s}

	jobs, err := automation.New(repository, recipes, nil, nil, nil, idempotency.New(s), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = jobs.Close() })

	const count = 1000

	targets := make([]automation.Target, 0, count)
	for i := range count {
		targets = append(targets, automation.Target{ID: fmt.Sprintf("missing-%03d", i), Revision: 1})
	}

	job, err := jobs.StartBulk(ctx, automation.BulkRequest{Action: "trash", Items: targets})
	if err != nil {
		t.Fatal(err)
	}

	sizes := map[int]int{}
	repository.afterFinish = func(position int) {
		var data string
		if err := s.db.QueryRowContext(ctx, `SELECT record_json FROM automation_jobs WHERE id=?`, job.Job.ID).Scan(&data); err != nil {
			t.Fatal(err)
		}

		if strings.Contains(data, "missing-") {
			t.Fatalf("checkpoint %d contains targets or results", position)
		}

		sizes[position] = len(data)
	}

	if err = jobs.ProcessPending(access.SystemContext(t.Context())); err != nil {
		t.Fatal(err)
	}

	done, err := jobs.Get(ctx, job.Job.ID)
	if err != nil || done.Job.State != "completed-with-errors" || done.Job.Finished != count || done.Job.Total != count {
		t.Fatalf("completed job: %+v %v", done.Job, err)
	}

	if repository.saves != 2 || repository.begins != count || repository.finishes != count {
		t.Fatalf("checkpoints: saves=%d begins=%d finishes=%d", repository.saves, repository.begins, repository.finishes)
	}

	first, last := sizes[0], sizes[count-1]
	if first == 0 || last-first > 16 || last >= 2048 {
		t.Fatalf("checkpoint sizes: first=%d last=%d", first, last)
	}

	t.Logf("record_json bytes: first checkpoint %d, last checkpoint %d", first, last)

	var rows, maxPosition int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*),max(position) FROM automation_results WHERE job_id=?`, job.Job.ID).Scan(&rows, &maxPosition); err != nil {
		t.Fatal(err)
	}

	if rows != count || maxPosition != count-1 {
		t.Fatalf("result rows: %d max position %d", rows, maxPosition)
	}

	if remaining := targetCount(ctx, t, s, job.Job.ID); remaining != 0 {
		t.Fatalf("retained targets: %d", remaining)
	}
}

func TestCancelImportWhileWorkerPublishesReview(t *testing.T) {
	store, ctx, recipes := integrationFixture(t)
	repo := &checkpointRepository{Store: store}
	exchanger := exchange.NewService(recipes.Reconciliation, nil)

	imports, err := importjob.NewService(store, exchanger)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(imports.Close)

	jobs, err := automation.New(repo, recipes, exchanger.Previews, imports, nil, idempotency.New(store), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = jobs.Close() })

	job, err := jobs.StartImport(ctx, automation.ImportInput{Kind: "text", Filename: "soup.txt", Data: []byte("Soup\n\nIngredients\n- 2 cups water\n\nInstructions\n1. Boil the water."), Policy: "preview-only", OnDuplicate: "reject"})
	if err != nil {
		t.Fatal(err)
	}

	var reviewed uint64

	repo.afterReview = func() {
		repo.afterReview = nil

		visible, err := jobs.Get(ctx, job.Job.ID)
		if err != nil {
			t.Fatal(err)
		}

		reviewed = visible.Job.Revision
	}
	repo.beforeCancel = func() {
		repo.beforeCancel = nil

		if err := jobs.ProcessPending(access.SystemContext(t.Context())); err != nil {
			t.Fatal(err)
		}
	}

	cancelled, err := jobs.Cancel(ctx, job.Job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if reviewed == 0 || cancelled.Job.State != "cancelled" || cancelled.Job.Revision != reviewed+1 {
		t.Fatalf("review revision %d, cancellation = %+v", reviewed, cancelled.Job)
	}
}

func TestBulkCancellationAroundAnItemMutation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		before       bool
		between      bool
		wantResults  []string
		wantCode     string
		wantBTrashed bool
	}{
		{name: "before mutation", before: true, wantResults: []string{"succeeded:", "failed:outcome-unknown"}, wantCode: "outcome-unknown", wantBTrashed: true},
		{name: "after mutation", wantResults: []string{"succeeded:", "failed:outcome-unknown"}, wantCode: "outcome-unknown", wantBTrashed: true},
		{name: "between items", between: true, wantResults: []string{"succeeded:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ctx, recipes := integrationFixture(t)
			entries := checkpointRecipes(ctx, t, recipes, 3)
			repository := &checkpointRepository{Store: s}
			hooked := &hookedLibrary{Services: recipes, calls: map[library.EntryID]int{}}

			jobs, err := automation.New(repository, hooked, nil, nil, nil, idempotency.New(s), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = jobs.Close() })

			items := make([]automation.Target, 0, len(entries))
			for _, entry := range entries {
				items = append(items, automation.Target{ID: string(entry.ID), Revision: entry.Revision})
			}

			job, err := jobs.StartBulk(ctx, automation.BulkRequest{Action: "trash", Items: items})
			if err != nil {
				t.Fatal(err)
			}

			cancel := func() {
				if _, err := jobs.Cancel(ctx, job.Job.ID); err != nil {
					t.Fatal(err)
				}
			}

			if tc.between {
				repository.afterFinish = func(position int) {
					if position == 0 {
						cancel()
					}
				}
			} else {
				hooked.trash = func(work context.Context, id library.EntryID, revision uint64) (library.Entry, error) {
					if id != entries[1].ID {
						return recipes.Trash(work, id, revision)
					}

					if tc.before {
						cancel()
					}

					entry, err := recipes.Trash(work, id, revision)

					if !tc.before {
						cancel()
					}

					return entry, err
				}
			}

			if err = jobs.ProcessPending(access.SystemContext(t.Context())); err != nil {
				t.Fatal(err)
			}

			cancelled, err := jobs.Get(ctx, job.Job.ID)
			if err != nil || cancelled.Job.State != "cancelled" || cancelled.Job.Code != tc.wantCode || cancelled.Job.Finished != len(tc.wantResults) {
				t.Fatalf("cancelled job: %+v %v", cancelled.Job, err)
			}

			if got := jobResults(ctx, t, jobs, job.Job.ID); strings.Join(got, ",") != strings.Join(tc.wantResults, ",") {
				t.Fatalf("results: %v", got)
			}

			if active(ctx, t, recipes, entries[1].ID) == tc.wantBTrashed || !active(ctx, t, recipes, entries[2].ID) {
				t.Fatal("unexpected mutations after cancellation")
			}

			if hooked.calls[entries[2].ID] != 0 || (!tc.between && hooked.calls[entries[1].ID] != 1) {
				t.Fatalf("trash calls: %v", hooked.calls)
			}

			if remaining := targetCount(ctx, t, s, job.Job.ID); remaining != 0 {
				t.Fatalf("retained targets: %d", remaining)
			}
		})
	}
}

func TestBulkRestartAroundAnItemMutation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		before       bool
		wantBTrashed bool
	}{
		{name: "before mutation", before: true},
		{name: "after mutation", wantBTrashed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ctx, recipes := integrationFixture(t)
			entries := checkpointRecipes(ctx, t, recipes, 3)
			hooked := &hookedLibrary{Services: recipes, calls: map[library.EntryID]int{}}

			jobs, err := automation.New(s, hooked, nil, nil, nil, idempotency.New(s), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}

			items := make([]automation.Target, 0, len(entries))
			for _, entry := range entries {
				items = append(items, automation.Target{ID: string(entry.ID), Revision: entry.Revision})
			}

			job, err := jobs.StartBulk(ctx, automation.BulkRequest{Action: "trash", Items: items})
			if err != nil {
				t.Fatal(err)
			}

			workerCtx, stop := context.WithCancel(access.SystemContext(t.Context()))
			defer stop()

			hooked.trash = func(work context.Context, id library.EntryID, revision uint64) (library.Entry, error) {
				if id != entries[1].ID {
					return recipes.Trash(work, id, revision)
				}

				if tc.before {
					stop()
					return library.Entry{}, workerCtx.Err()
				}

				entry, err := recipes.Trash(work, id, revision)

				stop()

				return entry, err
			}

			if err = jobs.ProcessPending(workerCtx); !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted worker: %v", err)
			}

			_ = jobs.Close()

			restarted := restartAutomation(t, s, hooked)
			resumeInterrupted(ctx, t, restarted, job.Job.ID)

			done, err := restarted.Get(ctx, job.Job.ID)
			if err != nil || done.Job.State != "completed-with-errors" || done.Job.Finished != 3 {
				t.Fatalf("resumed job: %+v %v", done.Job, err)
			}

			if got := strings.Join(jobResults(ctx, t, restarted, job.Job.ID), ","); got != "succeeded:,failed:outcome-unknown,succeeded:" {
				t.Fatalf("results: %s", got)
			}

			if active(ctx, t, recipes, entries[1].ID) == tc.wantBTrashed || active(ctx, t, recipes, entries[2].ID) {
				t.Fatal("unexpected recipe states after restart")
			}

			if hooked.calls[entries[1].ID] != 1 || hooked.calls[entries[2].ID] != 1 {
				t.Fatalf("trash calls: %v", hooked.calls)
			}

			if remaining := targetCount(ctx, t, s, job.Job.ID); remaining != 0 {
				t.Fatalf("retained targets: %d", remaining)
			}
		})
	}
}

func TestBulkRestartBetweenItemsKeepsTheBookRevision(t *testing.T) {
	s, ctx, recipes := integrationFixture(t)
	entries := checkpointRecipes(ctx, t, recipes, 3)

	book, err := recipes.CreateBook(ctx, library.Book{Title: "Checkpoint", Kind: library.BookPersonal})
	if err != nil {
		t.Fatal(err)
	}

	repository := &checkpointRepository{Store: s}

	jobs, err := automation.New(repository, recipes, nil, nil, nil, idempotency.New(s), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	items := make([]automation.Target, 0, len(entries))

	for _, entry := range entries {
		organization, err := recipes.GetOrganization(ctx, string(entry.ID))
		if err != nil {
			t.Fatal(err)
		}

		items = append(items, automation.Target{ID: string(entry.ID), Revision: organization.Revision})
	}

	job, err := jobs.StartBulk(ctx, automation.BulkRequest{Action: "book", Items: items, BookID: book.ID, BookRevision: book.Revision, Member: true})
	if err != nil {
		t.Fatal(err)
	}

	workerCtx, stop := context.WithCancel(access.SystemContext(t.Context()))
	defer stop()

	repository.afterFinish = func(position int) {
		if position == 0 {
			stop()
		}
	}

	if err = jobs.ProcessPending(workerCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted worker: %v", err)
	}

	_ = jobs.Close()

	restarted := restartAutomation(t, s, recipes)
	resumeInterrupted(ctx, t, restarted, job.Job.ID)

	done, err := restarted.Get(ctx, job.Job.ID)
	if err != nil || done.Job.State != "completed" || done.Job.Finished != 3 {
		t.Fatalf("resumed job: %+v %v", done.Job, err)
	}

	if got := strings.Join(jobResults(ctx, t, restarted, job.Job.ID), ","); got != "succeeded:,succeeded:,succeeded:" {
		t.Fatalf("results: %s", got)
	}

	current, err := recipes.GetBook(ctx, book.ID)
	if err != nil || len(current.Entries) != 3 || current.Revision != book.Revision+3 {
		t.Fatalf("book: %+v %v", current, err)
	}
}

func restartAutomation(t *testing.T, s *Store, service automation.Library) *automation.Service {
	t.Helper()

	if err := s.RecoverAutomationJobs(access.SystemContext(t.Context())); err != nil {
		t.Fatal(err)
	}

	jobs, err := automation.New(s, service, nil, nil, nil, idempotency.New(s), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = jobs.Close() })

	return jobs
}

func resumeInterrupted(ctx context.Context, t *testing.T, jobs *automation.Service, id string) {
	t.Helper()

	interrupted, err := jobs.Get(ctx, id)
	if err != nil || interrupted.Job.State != "interrupted" {
		t.Fatalf("interrupted job: %+v %v", interrupted.Job, err)
	}

	if _, err = jobs.Resume(ctx, id, interrupted.Job.Revision); err != nil {
		t.Fatal(err)
	}

	if err = jobs.ProcessPending(access.SystemContext(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func TestAutomationTargetsUpgradeMovesBulkInput(t *testing.T) {
	type migratedRecord struct {
		Job struct {
			Total int `json:"total"`
		} `json:"job"`
		Input   map[string]any `json:"input"`
		Results any            `json:"results"`
		Failed  int            `json:"failed"`
	}

	ctx := access.SystemContext(t.Context())
	path := filepath.Join(t.TempDir(), "old.db")

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	partial := Stores(&DB{&core{db: &writerDB{raw: db}, dsn: path, path: path}})

	if err := registerSearchFunctions(); err != nil {
		t.Fatal(err)
	}

	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}

	for i, m := range migrations[:23] {
		if err := partial.applyMigration(ctx, m, i == 0); err != nil {
			t.Fatal(err)
		}
	}

	record := `{"job":{"id":"legacy","revision":3,"kind":"bulk-book","state":"interrupted","finished":1,"total":0},"library_id":"legacy-library","actor":{"user_id":"legacy-user"},"input":{"action":"book","items":[{"id":"a","revision":1},{"id":"b","revision":2}],"book_id":"book","book_revision":4,"member":true},"in_flight_id":"","results":[{"id":"a","status":"failed","code":"not-found"}],"preview":null,"payloads":null}`

	finished := `{"job":{"id":"legacy-done","revision":6,"kind":"bulk-trash","state":"completed-with-errors","finished":2,"total":0},"library_id":"legacy-library","actor":{"user_id":"legacy-user"},"input":{"action":"trash","items":[{"id":"c","revision":1},{"id":"d","revision":2}]},"in_flight_id":"","results":[{"id":"c","status":"succeeded","revision":2},{"id":"d","status":"failed","code":"not-found"}],"preview":null,"payloads":null}`

	for _, q := range []string{
		`INSERT INTO users(id,display_name,created_at,updated_at) VALUES('legacy-user','Legacy',0,0)`,
		`INSERT INTO libraries(id,name,created_at) VALUES('legacy-library','Legacy','2026-01-01T00:00:00Z')`,
		`INSERT INTO library_memberships(library_id,user_id,role) VALUES('legacy-library','legacy-user','owner')`,
		`INSERT INTO automation_jobs(id,library_id,actor_id,kind,state,revision,created_at,expires_at,record_json) VALUES('legacy','legacy-library','legacy-user','bulk-book','interrupted',3,unixepoch(),unixepoch()+3600,'` + record + `')`,
		`INSERT INTO automation_results(job_id,position,result_json) VALUES('legacy',0,'{"result":{"id":"a","status":"failed","code":"not-found"}}')`,
		`INSERT INTO automation_jobs(id,library_id,actor_id,kind,state,revision,created_at,expires_at,record_json) VALUES('legacy-done','legacy-library','legacy-user','bulk-trash','completed-with-errors',6,unixepoch(),unixepoch()+3600,'` + finished + `')`,
		`INSERT INTO automation_results(job_id,position,result_json) VALUES('legacy-done',0,'{"result":{"id":"c","status":"succeeded","revision":2}}')`,
		`INSERT INTO automation_results(job_id,position,result_json) VALUES('legacy-done',1,'{"result":{"id":"d","status":"failed","code":"not-found"}}')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := OpenStores(ctx, path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	rows, err := s.db.QueryContext(ctx, `SELECT position,target_id,revision FROM automation_targets WHERE job_id='legacy' ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	var got []string

	for rows.Next() {
		var (
			position, revision int
			id                 string
		)

		if err := rows.Scan(&position, &id, &revision); err != nil {
			t.Fatal(err)
		}

		got = append(got, fmt.Sprintf("%d:%s:%d", position, id, revision))
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	if strings.Join(got, ",") != "0:a:1,1:b:2" {
		t.Fatalf("targets: %v", got)
	}

	var data string
	if err := s.db.QueryRowContext(ctx, `SELECT record_json FROM automation_jobs WHERE id='legacy'`).Scan(&data); err != nil {
		t.Fatal(err)
	}

	var migrated migratedRecord
	if err := json.Unmarshal([]byte(data), &migrated); err != nil {
		t.Fatal(err)
	}

	if _, ok := migrated.Input["items"]; ok || migrated.Results != nil || migrated.Failed != 1 || migrated.Job.Total != 2 || migrated.Input["book_revision"] != float64(4) {
		t.Fatalf("migrated record: %s", data)
	}

	var doneData string
	if err := s.db.QueryRowContext(ctx, `SELECT record_json FROM automation_jobs WHERE id='legacy-done'`).Scan(&doneData); err != nil {
		t.Fatal(err)
	}

	var done migratedRecord
	if err := json.Unmarshal([]byte(doneData), &done); err != nil {
		t.Fatal(err)
	}

	if _, ok := done.Input["items"]; ok || done.Results != nil || done.Failed != 1 || done.Job.Total != 2 {
		t.Fatalf("migrated terminal record: %s", doneData)
	}

	var doneTargets, doneResults int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM automation_targets WHERE job_id='legacy-done'`).Scan(&doneTargets); err != nil {
		t.Fatal(err)
	}

	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM automation_results WHERE job_id='legacy-done'`).Scan(&doneResults); err != nil {
		t.Fatal(err)
	}

	if doneTargets != 0 || doneResults != 2 {
		t.Fatalf("terminal job rows: targets=%d results=%d", doneTargets, doneResults)
	}

	actorCtx := access.WithLibrary(identity.WithPrincipal(ctx, identity.Principal{UserID: "legacy-user"}), "legacy-library")

	remaining, err := s.AutomationTargets(actorCtx, "legacy", 1)
	if err != nil || len(remaining) != 1 || remaining[0] != (automation.Target{ID: "b", Revision: 2}) {
		t.Fatalf("remaining targets: %+v %v", remaining, err)
	}
}

func TestLinkedImportCheckpointAdvancesCommonRevision(t *testing.T) {
	store, ctx, recipes := integrationFixture(t)
	exchanger := exchange.NewService(recipes.Reconciliation, nil)

	imports, err := importjob.NewService(store, exchanger)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(imports.Close)

	jobs, err := automation.New(store, recipes, exchanger.Previews, imports, nil, idempotency.New(store), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = jobs.Close() })

	const child = "existing-import"
	seedImportJob(ctx, t, store, child, []importjob.Item{pending("Soup", nil)})

	record := automation.Record{Job: automation.Job{ID: "job_existing", Kind: "import", State: "committing", Revision: 4, ImportJobID: child, ExpiresAt: time.Now().Add(time.Hour)}}
	if err := store.CreateAutomationJob(ctx, record); err != nil {
		t.Fatal(err)
	}

	before, err := jobs.Get(ctx, record.Job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.SaveImportJobItems(ctx, child, []importjob.Item{{Position: 0, State: importjob.ItemSkipped}}); err != nil {
		t.Fatal(err)
	}

	after, err := jobs.Get(ctx, record.Job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if after.Job.ImportJobID != child || after.Job.State != before.Job.State || after.Job.Finished != 1 || after.Job.Revision <= before.Job.Revision {
		t.Fatalf("linked import before = %+v, after = %+v", before.Job, after.Job)
	}
}
