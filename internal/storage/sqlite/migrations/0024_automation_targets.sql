-- Bulk job targets live in their own table so item checkpoints rewrite only progress.
CREATE TABLE automation_targets (
    job_id    TEXT NOT NULL REFERENCES automation_jobs(id) ON DELETE CASCADE,
    position  INTEGER NOT NULL,
    target_id TEXT NOT NULL,
    revision  INTEGER NOT NULL,
    PRIMARY KEY(job_id,position)
);

-- Only jobs that can still run need their targets. Terminal jobs never resume,
-- and the worker deletes targets when a job reaches one of these states.
INSERT INTO automation_targets(job_id,position,target_id,revision)
SELECT a.id, CAST(e.key AS INTEGER), json_extract(e.value,'$.id'), coalesce(json_extract(e.value,'$.revision'),0)
FROM automation_jobs a, json_each(a.record_json,'$.input.items') e
WHERE a.kind LIKE 'bulk-%' AND a.state NOT IN ('completed','completed-with-errors','failed','cancelled') AND json_type(a.record_json,'$.input.items')='array';

UPDATE automation_jobs
SET record_json=json_remove(
    json_set(
        record_json,
        '$.job.total', CASE WHEN json_type(record_json,'$.input.items')='array' THEN json_array_length(record_json,'$.input.items') ELSE coalesce(json_extract(record_json,'$.job.total'),0) END,
        '$.failed', CASE WHEN json_type(record_json,'$.results')='array' THEN (SELECT count(*) FROM json_each(automation_jobs.record_json,'$.results') WHERE json_extract(value,'$.status')='failed') ELSE coalesce(json_extract(record_json,'$.failed'),0) END
    ),
    '$.input.items',
    '$.results'
)
WHERE kind LIKE 'bulk-%';

UPDATE automation_jobs SET record_json=json_remove(record_json,'$.results') WHERE kind NOT LIKE 'bulk-%';
