-- Every committed transaction that changes rows replaces the token, so an
-- unchanged token means the database content is unchanged.
CREATE TABLE change_marker (
    id    INTEGER PRIMARY KEY CHECK (id = 1),
    token TEXT NOT NULL
);

INSERT INTO change_marker(id, token) VALUES (1, lower(hex(randomblob(16))));
