package library

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// CreateTag validates and stores a reusable label under a new identity.
func (s *OrganizationService) CreateTag(ctx context.Context, tag Tag) (Tag, error) {
	id, err := s.newTypedID("t")
	if err != nil {
		return Tag{}, fmt.Errorf("generate tag ID: %w", err)
	}

	tag.ID = id
	if err := validateTag(&tag); err != nil {
		return Tag{}, err
	}

	now := s.now().UTC()

	tag.Revision, tag.CreatedAt, tag.UpdatedAt = 1, now, now
	if err := s.taxonomy.CreateTag(ctx, tag); err != nil {
		return Tag{}, fmt.Errorf("create tag: %w", err)
	}

	return tag, nil
}

// GetTag returns a reusable label by identity.
func (s *OrganizationService) GetTag(ctx context.Context, id string) (Tag, error) {
	tag, err := s.taxonomy.GetTag(ctx, strings.TrimSpace(id))
	return organizationResult(tag, err, "get tag")
}

// ListTags returns the library's reusable labels.
func (s *OrganizationService) ListTags(ctx context.Context) ([]Tag, error) {
	tags, err := s.taxonomy.ListTags(ctx)
	return organizationResult(tags, err, "list tags")
}

// ReplaceTag validates changes to a label against its expected revision.
func (s *OrganizationService) ReplaceTag(ctx context.Context, id string, expectedRevision uint64, tag Tag) (Tag, error) {
	if expectedRevision == 0 {
		return Tag{}, invalidOrganization("expected tag revision is required")
	}

	tag.ID, tag.UpdatedAt = strings.TrimSpace(id), s.now().UTC()
	if err := validateTag(&tag); err != nil {
		return Tag{}, err
	}

	result, err := s.taxonomy.ReplaceTag(ctx, expectedRevision, tag)

	return organizationResult(result, err, "replace tag")
}

// DeleteTag removes a label and its assignments after checking its expected revision.
func (s *OrganizationService) DeleteTag(ctx context.Context, id string, expectedRevision uint64) error {
	if expectedRevision == 0 {
		return invalidOrganization("expected tag revision is required")
	}

	if err := s.taxonomy.DeleteTag(ctx, strings.TrimSpace(id), expectedRevision, s.now().UTC()); err != nil {
		return fmt.Errorf("delete tag: %w", err)
	}

	return nil
}

// MergeTag moves a label's assignments to another label and removes the source.
func (s *OrganizationService) MergeTag(ctx context.Context, id string, expectedRevision uint64, targetID string) error {
	return s.mergeClassification(ctx, "tag", id, expectedRevision, targetID, s.taxonomy.MergeTag)
}

// CreateFacet validates and stores a classification value under a new identity.
func (s *OrganizationService) CreateFacet(ctx context.Context, facet Facet) (Facet, error) {
	id, err := s.newTypedID("f")
	if err != nil {
		return Facet{}, fmt.Errorf("generate facet ID: %w", err)
	}

	facet.ID = id
	if err := validateFacet(&facet); err != nil {
		return Facet{}, err
	}

	now := s.now().UTC()

	facet.Revision, facet.CreatedAt, facet.UpdatedAt = 1, now, now
	if err := s.taxonomy.CreateFacet(ctx, facet); err != nil {
		return Facet{}, fmt.Errorf("create facet: %w", err)
	}

	return facet, nil
}

// GetFacet returns a classification value by identity.
func (s *OrganizationService) GetFacet(ctx context.Context, id string) (Facet, error) {
	facet, err := s.taxonomy.GetFacet(ctx, strings.TrimSpace(id))
	return organizationResult(facet, err, "get facet")
}

// ListFacets returns classification values, optionally restricted to one category.
func (s *OrganizationService) ListFacets(ctx context.Context, kind FacetKind) ([]Facet, error) {
	if kind != "" && !validFacetKind(kind) {
		return nil, invalidOrganization("facet kind must be course, cuisine, method, or dietary")
	}

	facets, err := s.taxonomy.ListFacets(ctx, kind)

	return organizationResult(facets, err, "list facets")
}

// ReplaceFacet validates changes to a classification value against its expected revision.
func (s *OrganizationService) ReplaceFacet(ctx context.Context, id string, expectedRevision uint64, facet Facet) (Facet, error) {
	if expectedRevision == 0 {
		return Facet{}, invalidOrganization("expected facet revision is required")
	}

	facet.ID, facet.UpdatedAt = strings.TrimSpace(id), s.now().UTC()
	if err := validateFacet(&facet); err != nil {
		return Facet{}, err
	}

	result, err := s.taxonomy.ReplaceFacet(ctx, expectedRevision, facet)

	return organizationResult(result, err, "replace facet")
}

// DeleteFacet removes a classification value and its assignments at the expected revision.
func (s *OrganizationService) DeleteFacet(ctx context.Context, id string, expectedRevision uint64) error {
	if expectedRevision == 0 {
		return invalidOrganization("expected facet revision is required")
	}

	if err := s.taxonomy.DeleteFacet(ctx, strings.TrimSpace(id), expectedRevision, s.now().UTC()); err != nil {
		return fmt.Errorf("delete facet: %w", err)
	}

	return nil
}

// MergeFacet moves assignments to another classification value and removes the source.
func (s *OrganizationService) MergeFacet(ctx context.Context, id string, expectedRevision uint64, targetID string) error {
	return s.mergeClassification(ctx, "facet", id, expectedRevision, targetID, s.taxonomy.MergeFacet)
}

func validateTag(tag *Tag) error {
	tag.ID, tag.Name, tag.Color = strings.TrimSpace(tag.ID), strings.TrimSpace(tag.Name), strings.TrimSpace(tag.Color)
	if tag.ID == "" || tag.Name == "" || len([]rune(tag.Name)) > 100 {
		return invalidOrganization("tag ID and name are required")
	}

	if tag.Color != "" && !validColor(tag.Color) {
		return invalidOrganization("tag colors must be six-digit hexadecimal colors")
	}

	return nil
}

func validateFacet(facet *Facet) error {
	facet.ID, facet.Value = strings.TrimSpace(facet.ID), strings.TrimSpace(facet.Value)
	if facet.ID == "" || facet.Value == "" || len([]rune(facet.Value)) > 100 {
		return invalidOrganization("facet ID and value are required")
	}

	if !validFacetKind(facet.Kind) {
		return invalidOrganization("facet kind must be course, cuisine, method, or dietary")
	}

	return nil
}

func validFacetKind(kind FacetKind) bool {
	return kind == FacetCourse || kind == FacetCuisine || kind == FacetMethod || kind == FacetDietary
}

func (s *OrganizationService) mergeClassification(ctx context.Context, noun, id string, revision uint64, targetID string, merge func(context.Context, string, uint64, string, time.Time) error) error {
	if revision == 0 {
		return invalidOrganization("expected " + noun + " revision is required")
	}

	id, targetID = strings.TrimSpace(id), strings.TrimSpace(targetID)
	if id == "" || targetID == "" || id == targetID {
		return invalidOrganization(noun + " merge requires a different target " + noun)
	}

	if err := merge(ctx, id, revision, targetID, s.now().UTC()); err != nil {
		return fmt.Errorf("merge %s: %w", noun, err)
	}

	return nil
}
