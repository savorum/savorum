ALTER TABLE assistant_clients ADD COLUMN approved INTEGER NOT NULL DEFAULT 0 CHECK(approved IN (0,1));
ALTER TABLE assistant_clients ADD COLUMN registration_key TEXT;

UPDATE assistant_clients SET approved=1
WHERE id IN (SELECT client_id FROM assistant_connections);

DELETE FROM assistant_clients WHERE approved=0 AND created_at<=unixepoch()-87000;

CREATE INDEX assistant_clients_pending_age ON assistant_clients(created_at) WHERE approved=0;
CREATE INDEX assistant_clients_pending_source ON assistant_clients(registration_key) WHERE approved=0;

ALTER TABLE credential_rate_limits ADD COLUMN bucket TEXT NOT NULL DEFAULT '';
CREATE INDEX credential_rate_limits_bucket ON credential_rate_limits(bucket);
CREATE INDEX credential_rate_limits_expiry ON credential_rate_limits(expires_at);
