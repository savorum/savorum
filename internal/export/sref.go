package export

import (
	"context"
	"io"

	"github.com/savorum/savorum/internal/sref"
	"github.com/savorum/savorum/internal/sref/bundle"
)

// ErrInvalidBundle reports a collection that cannot be written as a bundle.
var ErrInvalidBundle = bundle.ErrInvalidBundle

func (s *Service) writeRecipe(ctx context.Context, snapshot RecipeSnapshot, destination io.Writer) error {
	contents, err := s.assets.resolve(ctx, snapshot)
	if err != nil {
		return err
	}

	return sref.WritePackageTo(destination, snapshot.Recipe, contents)
}

func (s *Service) writeBundle(ctx context.Context, snapshots []RecipeSnapshot, destination io.Writer) error {
	writer := bundle.NewWriter(destination)

	for _, snapshot := range snapshots {
		recipeID := string(snapshot.Recipe.ID)

		if err := ctx.Err(); err != nil {
			return err
		}
		// The member is streamed straight into the archive, so a bundle of
		// large recipes costs no more memory than a bundle of small ones.
		if err := writer.Add(recipeID, func(member io.Writer) error {
			return s.writeRecipe(ctx, snapshot, member)
		}); err != nil {
			return err
		}
	}

	return writer.Close()
}
