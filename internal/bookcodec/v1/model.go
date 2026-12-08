// Package v1 defines the canonical JSON representation for book aggregate
// schema version 1.
package v1

import "github.com/savorum/savorum/internal/library"

// Document is the version-one book document representation.
type Document struct {
	SchemaVersion   int                   `json:"schema_version"`
	ID              string                `json:"id"`
	Kind            string                `json:"kind"`
	Title           string                `json:"title"`
	Subtitle        string                `json:"subtitle,omitempty"`
	Description     string                `json:"description,omitempty"`
	CoverAssetID    string                `json:"cover_asset_id,omitempty"`
	Author          string                `json:"author,omitempty"`
	Editor          string                `json:"editor,omitempty"`
	Edition         string                `json:"edition,omitempty"`
	ISBN            string                `json:"isbn,omitempty"`
	Publisher       string                `json:"publisher,omitempty"`
	PublicationDate string                `json:"publication_date,omitempty"`
	Sections        []library.BookSection `json:"sections"`
	Entries         []Entry               `json:"entries"`
}

// Entry stores book membership. Recipe state is derived on read.
type Entry struct {
	ID        string `json:"id"`
	SectionID string `json:"section_id,omitempty"`
	EntryID   string `json:"library_entry_id"`
	Position  int    `json:"position"`
	Note      string `json:"note,omitempty"`
}
