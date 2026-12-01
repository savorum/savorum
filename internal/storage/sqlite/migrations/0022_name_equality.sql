-- Names compare by savorum_name, which folds Unicode case and composition. A
-- name that would then collide with another keeps its earlier form.
UPDATE tags SET normalized_name = savorum_name(name)
WHERE normalized_name <> savorum_name(name) AND NOT EXISTS (
    SELECT 1 FROM tags AS other
    WHERE other.library_id = tags.library_id AND other.id <> tags.id
      AND (other.normalized_name = savorum_name(tags.name) OR savorum_name(other.name) = savorum_name(tags.name))
);

UPDATE facets SET normalized_name = savorum_name(name)
WHERE normalized_name <> savorum_name(name) AND NOT EXISTS (
    SELECT 1 FROM facets AS other
    WHERE other.library_id = facets.library_id AND other.kind = facets.kind AND other.id <> facets.id
      AND (other.normalized_name = savorum_name(facets.name) OR savorum_name(other.name) = savorum_name(facets.name))
);

-- Name terms cover trashed recipes, so typo-tolerant search reads both states.
DROP VIEW recipe_name_term_content;

CREATE VIEW recipe_name_term_content AS
SELECT recipes.id AS entry_id, recipes.library_id, term.value AS term
FROM library_recipes AS recipes,
    json_each(savorum_name_terms(recipes.title || ' ' || COALESCE(
        (SELECT group_concat(value, ' ') FROM json_each(recipes.authors_json)), ''
    ))) AS term;

INSERT OR IGNORE INTO recipe_name_terms(library_id, term)
SELECT library_id, term FROM recipe_name_term_content;

INSERT OR IGNORE INTO recipe_name_term_entries(entry_id, library_id, term)
SELECT entry_id, library_id, term FROM recipe_name_term_content;
