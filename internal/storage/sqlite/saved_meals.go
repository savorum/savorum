package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/meal"
)

var _ meal.SavedMealPersistence = (*PlanningStore)(nil)

// CreateSavedMeal stores a reusable meal combination and its dishes.
func (s *PlanningStore) CreateSavedMeal(ctx context.Context, _ string, sm meal.SavedMeal) error {
	return s.inAuthorizedTx(ctx, access.Editor, "create saved meal", func(tx *sql.Tx) error {
		if err := recordCreation(ctx, tx, sm.ID); err != nil {
			return err
		}

		libraryID := scopeID(ctx)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO saved_meals (id, library_id, name, notes, revision, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sm.ID, libraryID, sm.Name, sm.Notes, sm.Revision,
			formatTime(sm.CreatedAt), formatTime(sm.UpdatedAt),
		); err != nil {
			return fmt.Errorf("insert saved meal: %w", err)
		}

		return insertSavedDishes(ctx, tx, sm)
	})
}

func insertSavedDishes(ctx context.Context, tx *sql.Tx, sm meal.SavedMeal) error {
	for _, d := range sm.Dishes {
		if err := checkDishReferences(ctx, tx, "saved_meal_dishes", "saved_meal_dish_plain_items", d.ID, d.EntryID, nil, d.PlainItems); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
				INSERT INTO saved_meal_dishes (id, saved_meal_id, entry_id, display_name, scale, position, notes, recipe_dish)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			d.ID, sm.ID, d.EntryID, d.DisplayName, d.Scale, d.Position, d.Notes, d.EntryID != nil,
		); err != nil {
			return fmt.Errorf("insert saved dish: %w", err)
		}

		for _, pi := range d.PlainItems {
			if _, err := tx.ExecContext(ctx, `
					INSERT INTO saved_meal_dish_plain_items (id, dish_id, name, quantity)
					VALUES (?, ?, ?, ?)`,
				pi.ID, d.ID, pi.Name, pi.Quantity,
			); err != nil {
				return fmt.Errorf("insert saved plain item: %w", err)
			}
		}
	}

	return nil
}

// GetSavedMeal retrieves a saved meal by ID with its dishes.
func (s *PlanningStore) GetSavedMeal(ctx context.Context, libraryID, id string) (meal.SavedMeal, error) {
	if err := s.scopedObject(ctx, "saved_meals", id, access.Viewer); err != nil {
		return meal.SavedMeal{}, err
	}

	return readSavedMeal(ctx, s.db, id)
}

func readSavedMeal(ctx context.Context, db dbQueryer, id string) (meal.SavedMeal, error) {
	sm, err := scanSavedMeal(db.QueryRowContext(ctx, `
  SELECT id, library_id, name, notes, revision, created_at, updated_at
  FROM saved_meals WHERE id = ? AND library_id = ?`, id, scopeID(ctx)))
	if errors.Is(err, sql.ErrNoRows) {
		return meal.SavedMeal{}, meal.ErrNotFound
	}

	if err != nil {
		return meal.SavedMeal{}, fmt.Errorf("get saved meal: %w", err)
	}

	dishes, err := querySavedDishesForMeals(ctx, db, []string{sm.ID})
	if err != nil {
		return meal.SavedMeal{}, err
	}

	sm.Dishes = dishes[sm.ID]

	return sm, nil
}

func scanSavedMeal(row rowScanner) (meal.SavedMeal, error) {
	var (
		sm                   meal.SavedMeal
		createdAt, updatedAt string
	)
	if err := row.Scan(&sm.ID, &sm.LibraryID, &sm.Name, &sm.Notes, &sm.Revision, &createdAt, &updatedAt); err != nil {
		return meal.SavedMeal{}, fmt.Errorf("scan saved meal: %w", err)
	}

	sm.CreatedAt, _ = parseTime(createdAt, "saved meal created_at")
	sm.UpdatedAt, _ = parseTime(updatedAt, "saved meal updated_at")

	return sm, nil
}

// ListSavedMeals returns saved meals in alphabetical order.
func (s *PlanningStore) ListSavedMeals(ctx context.Context, libraryID string, limit, offset int) ([]meal.SavedMeal, int, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, 0, err
	}

	scope := scopeID(ctx)

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM saved_meals WHERE library_id = ?`, scope).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count saved meals: %w", err)
	}

	meals, err := queryList(ctx, s.db, "saved meals", `
		SELECT id, library_id, name, notes, revision, created_at, updated_at
		FROM saved_meals WHERE library_id = ?
		ORDER BY name ASC, id ASC
		LIMIT ? OFFSET ?`, scanSavedMeal, scope, limit, offset)
	if err != nil {
		return nil, 0, err
	}

	if len(meals) > 0 {
		mealIDs := make([]string, len(meals))
		for i := range meals {
			mealIDs[i] = meals[i].ID
		}

		dishMap, err := querySavedDishesForMeals(ctx, s.db, mealIDs)
		if err != nil {
			return nil, 0, err
		}

		for i := range meals {
			meals[i].Dishes = dishMap[meals[i].ID]
		}
	}

	return meals, total, nil
}

// UpdateSavedMeal updates a saved meal and its dishes.
func (s *PlanningStore) UpdateSavedMeal(ctx context.Context, libraryID string, sm meal.SavedMeal, condition meal.Precondition[meal.SavedMeal]) error {
	if err := s.scopedObject(ctx, "saved_meals", sm.ID, access.Editor); err != nil {
		return err
	}

	return s.inTx(ctx, "update saved meal", func(tx *sql.Tx) error {
		expectedRevision, err := checkMealCondition(ctx, tx, sm.ID, condition, readSavedMeal, func(value meal.SavedMeal) uint64 { return value.Revision })
		if err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, `
		UPDATE saved_meals SET name = ?, notes = ?, revision = revision + 1, updated_at = ?
		WHERE id = ? AND library_id = ? AND revision = ?`,
			sm.Name, sm.Notes, formatTime(sm.UpdatedAt),
			sm.ID, scopeID(ctx), expectedRevision,
		)
		if err != nil {
			return fmt.Errorf("update saved meal: %w", err)
		}

		n, _ := result.RowsAffected()
		if n == 0 {
			return mealRevisionError(ctx, tx, "saved_meals", sm.ID, expectedRevision)
		}

		return replaceDishes(ctx, tx, "saved_meal_dishes", "saved_meal_id", sm.ID, func() error {
			return insertSavedDishes(ctx, tx, sm)
		})
	})
}

// DeleteSavedMeal deletes a saved meal and its dishes.
func (s *PlanningStore) DeleteSavedMeal(ctx context.Context, libraryID, id string, condition meal.Precondition[meal.SavedMeal]) error {
	if err := s.scopedObject(ctx, "saved_meals", id, access.Editor); err != nil {
		return err
	}

	return s.inTx(ctx, "delete saved meal", func(tx *sql.Tx) error {
		expectedRevision, err := checkMealCondition(ctx, tx, id, condition, readSavedMeal, func(value meal.SavedMeal) uint64 { return value.Revision })
		if err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, "DELETE FROM saved_meals WHERE id = ? AND library_id = ? AND revision = ?", id, scopeID(ctx), expectedRevision)
		if err != nil {
			return fmt.Errorf("delete saved meal: %w", err)
		}

		n, _ := result.RowsAffected()
		if n == 0 {
			return mealRevisionError(ctx, tx, "saved_meals", id, expectedRevision)
		}

		return nil
	})
}

func querySavedDishesForMeals(ctx context.Context, db dbQueryer, mealIDs []string) (map[string][]meal.SavedDish, error) {
	result := make(map[string][]meal.SavedDish, len(mealIDs))
	for _, id := range mealIDs {
		result[id] = []meal.SavedDish{}
	}

	filter := "(" + sqlPlaceholders(len(mealIDs)) + ")"

	err := readMealDishes(ctx, db, mealIDs,
		`
		SELECT id, saved_meal_id, entry_id, display_name, scale, position, notes, `+dishRecipeStatusSQL+`, `+dishRecipeImageSQL+`
		FROM saved_meal_dishes WHERE saved_meal_id IN `+filter+" ORDER BY saved_meal_id, position",
		"SELECT i.dish_id,i.id,i.name,i.quantity FROM saved_meal_dish_plain_items i JOIN saved_meal_dishes d ON d.id=i.dish_id WHERE d.saved_meal_id IN "+filter,
		func(row rowScanner, items map[string][]meal.PlainItem) error {
			dish, err := scanSavedDishRow(row)
			if err != nil {
				return err
			}

			dish.PlainItems = items[dish.ID]
			result[dish.SavedMealID] = append(result[dish.SavedMealID], dish)

			return nil
		})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func scanSavedDishRow(rows rowScanner) (meal.SavedDish, error) {
	var d meal.SavedDish

	if err := rows.Scan(&d.ID, &d.SavedMealID, &d.EntryID, &d.DisplayName, &d.Scale, &d.Position, &d.Notes, &d.RecipeStatus, &d.RecipeImage); err != nil {
		return meal.SavedDish{}, fmt.Errorf("scan saved dish: %w", err)
	}

	return d, nil
}
