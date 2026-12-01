-- Lists, counts, and pages read a recipe's library, state, and sort keys from
-- these indexes instead of its full row.
CREATE INDEX library_recipes_state_updated_idx ON library_recipes(library_id, deleted_at, updated_at DESC, id);
CREATE INDEX library_recipes_state_title_idx ON library_recipes(library_id, deleted_at, title COLLATE NOCASE, id);
