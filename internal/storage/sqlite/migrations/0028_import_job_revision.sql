ALTER TABLE import_jobs ADD COLUMN job_revision INTEGER NOT NULL DEFAULT 1;

CREATE TRIGGER import_job_state_revision AFTER UPDATE OF state ON import_jobs
BEGIN
    UPDATE import_jobs SET job_revision = job_revision + 1 WHERE id = NEW.id;
END;
