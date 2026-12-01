package recipequery

import "github.com/savorum/savorum/internal/library"

// Taxonomy and books are addressed by their stable identifier, so a rename
// never changes what a saved search means; a typed name also matches.
func (s Scope) organizationConditions(search library.SearchCriteria) []Fragment {
	var conditions []Fragment

	signed := func(positive, negative []string, condition func(string) Fragment) {
		for _, value := range positive {
			conditions = append(conditions, condition(value))
		}

		for _, value := range negative {
			conditions = append(conditions, not(condition(value)))
		}
	}

	signed(search.Tags, search.ExcludeTags, tagCondition)
	signed(search.Books, search.ExcludeBooks, bookCondition)
	signed(search.Sources, search.ExcludeSources, sourceCondition)
	signed(search.Authors, search.ExcludeAuthors, authorCondition)

	for _, kind := range []library.FacetKind{library.FacetCourse, library.FacetCuisine, library.FacetMethod, library.FacetDietary} {
		signed(search.Facets[kind], search.ExcludeFacets[kind], func(value string) Fragment {
			return s.facetCondition(kind, value)
		})
	}

	return conditions
}

func tagCondition(value string) Fragment {
	return SQL(`EXISTS (SELECT 1 FROM recipe_tags JOIN tags ON tags.id = recipe_tags.tag_id
		WHERE recipe_tags.entry_id = recipes.id AND (tags.id = ? OR tags.normalized_name = ?))`, value, library.NormalizeName(value))
}

// bookCondition is curated membership; provenance is reached through source:.
func bookCondition(value string) Fragment {
	return Concat(SQL(`EXISTS (SELECT 1 FROM book_entries JOIN books ON books.id = book_entries.book_id
		WHERE book_entries.entry_id = recipes.id AND books.deleted_at IS NULL AND (books.id = ? OR `, value),
		nameEquals("books.title", value), SQL("))"))
}

func sourceCondition(value string) Fragment {
	return Concat(SQL(`EXISTS (SELECT 1 FROM recipe_sources LEFT JOIN books ON books.id = recipe_sources.publication_book_id
		WHERE recipe_sources.entry_id = recipes.id AND (recipe_sources.publication_book_id = ? OR `, value),
		nameContains(`recipe_sources.url || ' ' || recipe_sources.original_title || ' ' || recipe_sources.attribution || ' ' || COALESCE(books.title, '')`, value),
		SQL("))"))
}

func authorCondition(value string) Fragment {
	return SQL(`EXISTS (SELECT 1 FROM recipe_author_entries AS author_entry
		JOIN recipe_author_names AS author_name ON author_name.library_id = author_entry.library_id AND author_name.name = author_entry.name
		WHERE author_entry.entry_id = recipes.id AND author_name.library_id = recipes.library_id AND author_name.normalized_name = ?)`,
		library.NormalizeName(value))
}

// portableFacetMembers names the document field holding authored values of a
// category kind. Authored values match without a local category.
var portableFacetMembers = map[library.FacetKind]string{
	library.FacetCourse:  "courses",
	library.FacetCuisine: "cuisines",
	library.FacetMethod:  "cooking_methods",
}

func (s Scope) facetCondition(kind library.FacetKind, value string) Fragment {
	local := SQL(`EXISTS (SELECT 1 FROM recipe_facets JOIN facets ON facets.id = recipe_facets.facet_id
		WHERE recipe_facets.entry_id = recipes.id AND facets.kind = ? AND (facets.id = ? OR facets.normalized_name = ?))`,
		kind, value, library.NormalizeName(value))

	member, portable := portableFacetMembers[kind]
	if !portable {
		return local
	}

	// A category identifier matches authored values by the category's name.
	authored := SQL(`EXISTS (SELECT 1 FROM json_each(recipes.document_json, '$.`+member+`') AS portable_value
		WHERE `+name("portable_value.value")+` = COALESCE(
			(SELECT normalized_name FROM facets WHERE library_id = ? AND kind = ? AND id = ?), ?))`,
		s.LibraryID, kind, value, library.NormalizeName(value))

	return or(local, authored)
}
