package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/event"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/meal"
)

var _ meal.Persistence = (*PlanningStore)(nil)

var mealColumns = `id, library_id, name, date, meal_type, notes, revision, created_at, updated_at, skipped,
	created_by, ` + actorDisplayFor("meals.created_by") + `, updated_by, ` + actorDisplayFor("meals.updated_by")

// A purge clears entry_id, so recipe_dish tells a purged recipe from plain text.
const dishRecipeStatusSQL = `CASE
	WHEN entry_id IS NULL THEN CASE WHEN recipe_dish = 1 THEN 'removed' ELSE '' END
	WHEN (SELECT deleted_at FROM library_recipes WHERE library_recipes.id = entry_id) IS NOT NULL THEN 'trashed'
	ELSE 'available' END`

const dishRecipeImageSQL = `COALESCE((SELECT assets.id FROM library_recipes JOIN assets ON assets.id = library_recipes.primary_asset_id
	WHERE library_recipes.id = entry_id AND library_recipes.deleted_at IS NULL AND assets.storage_key IS NOT NULL), '')`

// CreateMeal persists a new meal and its dishes in one transaction.
func (s *PlanningStore) CreateMeal(ctx context.Context, _ string, m meal.Meal) error {
	return s.inAuthorizedTx(ctx, access.Editor, "create meal", func(tx *sql.Tx) error {
		if err := recordCreation(ctx, tx, m.ID); err != nil {
			return err
		}

		libraryID := scopeID(ctx)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO meals (id, library_id, name, date, meal_type, notes, revision, created_at, updated_at, skipped, created_by, updated_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.ID, libraryID, m.Name, m.Date, string(m.MealType), m.Notes, m.Revision,
			formatTime(m.CreatedAt), formatTime(m.UpdatedAt), m.Skipped, attributionActor(ctx), attributionActor(ctx),
		); err != nil {
			return fmt.Errorf("insert meal: %w", err)
		}

		if err := insertDishes(ctx, tx, m.Dishes); err != nil {
			return operationError("CreateMeal", err)
		}

		if err := appendDomainEvent(ctx, tx, "meal_plan.entry.created", scopeID(ctx), "meal", m.ID, event.Payload{Revision: m.Revision}); err != nil {
			return operationError("CreateMeal", err)
		}

		return nil
	})
}

// GetMeal retrieves a meal with its dishes.
func (s *PlanningStore) GetMeal(ctx context.Context, libraryID, id string) (meal.Meal, error) {
	if err := s.scopedObject(ctx, "meals", id, access.Viewer); err != nil {
		return meal.Meal{}, operationError("GetMeal", err)
	}

	return readMeal(ctx, s.db, id)
}

func readMeal(ctx context.Context, db dbQueryer, id string) (meal.Meal, error) {
	m, err := scanMeal(db.QueryRowContext(ctx, `
		SELECT `+mealColumns+`
		FROM meals WHERE id = ? AND library_id = ?`, id, scopeID(ctx)))
	if err != nil {
		return meal.Meal{}, fmt.Errorf("get meal: %w", err)
	}

	dishes, err := queryDishesForMeals(ctx, db, []string{m.ID})
	if err != nil {
		return meal.Meal{}, operationError("GetMeal", err)
	}

	m.Dishes = dishes[m.ID]
	if err := annotateMealShopping(ctx, db, &m); err != nil {
		return meal.Meal{}, operationError("GetMeal", err)
	}

	return m, nil
}

// ListMeals returns meals matching the given options.
func (s *PlanningStore) ListMeals(ctx context.Context, libraryID string, options meal.ListOptions) ([]meal.Meal, int, error) {
	if err := s.authorizeScope(ctx, access.Viewer); err != nil {
		return nil, 0, operationError("ListMeals", err)
	}

	scope := scopeID(ctx)

	var (
		conditions []string
		args       []any
	)

	conditions = append(conditions, "library_id = ?")
	args = append(args, scope)

	var dateClauses []string
	if options.DateFrom != nil {
		dateClauses = append(dateClauses, "date >= ?")
		args = append(args, options.DateFrom.String())
	}

	if options.DateTo != nil {
		dateClauses = append(dateClauses, "date <= ?")
		args = append(args, options.DateTo.String())
	}

	if len(dateClauses) > 0 {
		dateFilter := strings.Join(dateClauses, " AND ")
		if options.Unscheduled {
			dateFilter = "(date IS NULL OR (" + dateFilter + "))"
		}

		conditions = append(conditions, dateFilter)
	} else if !options.Unscheduled {
		conditions = append(conditions, "date IS NOT NULL")
	}

	where := "WHERE " + strings.Join(conditions, " AND ")

	// The query fragments are constants above; all caller values remain bound parameters.
	countQuery := "SELECT COUNT(*) FROM meals " + where

	var total int

	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count meals: %w", err)
	}

	query := "SELECT " + mealColumns + " FROM meals " + where + " ORDER BY COALESCE(date, '9999-12-31'), meal_type, created_at LIMIT ? OFFSET ?"

	queryArgs := make([]any, 0, len(args)+2)
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, options.Limit, options.Offset)

	meals, err := queryList(ctx, s.db, "meals", query, scanMeal, queryArgs...)
	if err != nil {
		return nil, 0, err
	}

	if len(meals) > 0 {
		mealIDs := make([]string, len(meals))
		for i := range meals {
			mealIDs[i] = meals[i].ID
		}

		dishMap, err := queryDishesForMeals(ctx, s.db, mealIDs)
		if err != nil {
			return nil, 0, operationError("ListMeals", err)
		}

		for i := range meals {
			meals[i].Dishes = dishMap[meals[i].ID]
		}

		shoppingLists, err := readShoppingLists(ctx, s.db, scopeID(ctx))
		if err != nil {
			return nil, 0, operationError("ListMeals", err)
		}

		for i := range meals {
			applyMealShopping(&meals[i], shoppingLists)
		}
	}

	return meals, total, nil
}

// UpdateMeal atomically replaces a meal aggregate with optimistic concurrency.
func (s *PlanningStore) UpdateMeal(ctx context.Context, libraryID string, m meal.Meal, condition meal.Precondition[meal.Meal]) error {
	if err := s.scopedObject(ctx, "meals", m.ID, access.Editor); err != nil {
		return operationError("UpdateMeal", err)
	}

	return s.inTx(ctx, "update meal", func(tx *sql.Tx) error {
		expectedRevision, err := checkMealCondition(ctx, tx, m.ID, condition, readMeal, func(value meal.Meal) uint64 { return value.Revision })
		if err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, `
		UPDATE meals SET name = ?, date = ?, meal_type = ?, notes = ?, revision = revision + 1, updated_at = ?, skipped = ?, updated_by = ?
		WHERE id = ? AND library_id = ? AND revision = ?`,
			m.Name, m.Date, string(m.MealType), m.Notes, formatTime(m.UpdatedAt), m.Skipped, attributionActor(ctx),
			m.ID, scopeID(ctx), expectedRevision,
		)
		if err != nil {
			return fmt.Errorf("update meal: %w", err)
		}

		n, _ := result.RowsAffected()
		if n == 0 {
			return mealRevisionError(ctx, tx, "meals", m.ID, expectedRevision)
		}

		if err := replaceDishes(ctx, tx, "meal_dishes", "meal_id", m.ID, func() error { return insertDishes(ctx, tx, m.Dishes) }); err != nil {
			return operationError("UpdateMeal", err)
		}

		if err := appendDomainEvent(ctx, tx, "meal_plan.entry.updated", scopeID(ctx), "meal", m.ID, event.Payload{Revision: expectedRevision + 1}); err != nil {
			return operationError("UpdateMeal", err)
		}

		return nil
	})
}

// DeleteMeal removes a meal and its dishes (cascaded by FK).
func (s *PlanningStore) DeleteMeal(ctx context.Context, libraryID, id string, condition meal.Precondition[meal.Meal]) error {
	if err := s.scopedObject(ctx, "meals", id, access.Editor); err != nil {
		return operationError("DeleteMeal", err)
	}

	return s.inTx(ctx, "DeleteMeal", func(tx *sql.Tx) error {
		expectedRevision, err := checkMealCondition(ctx, tx, id, condition, readMeal, func(value meal.Meal) uint64 { return value.Revision })
		if err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, "DELETE FROM meals WHERE id = ? AND library_id = ? AND revision = ?", id, scopeID(ctx), expectedRevision)
		if err != nil {
			return fmt.Errorf("delete meal: %w", err)
		}

		n, _ := result.RowsAffected()
		if n == 0 {
			return mealRevisionError(ctx, tx, "meals", id, expectedRevision)
		}

		if err := appendDomainEvent(ctx, tx, "meal_plan.entry.deleted", scopeID(ctx), "meal", id, event.Payload{}); err != nil {
			return operationError("DeleteMeal", err)
		}

		return nil
	})
}

// AddDish inserts a dish into an existing meal.
func (s *PlanningStore) AddDish(ctx context.Context, libraryID, mealID string, d meal.Dish) error {
	if err := s.scopedObject(ctx, "meals", mealID, access.Editor); err != nil {
		return operationError("AddDish", err)
	}

	return s.inTx(ctx, "add dish", func(tx *sql.Tx) error {
		if d.Position == 0 {
			var maxPos sql.NullInt64
			if err := tx.QueryRowContext(ctx, "SELECT MAX(position) FROM meal_dishes WHERE meal_id = ?", mealID).Scan(&maxPos); err != nil {
				return fmt.Errorf("max dish position: %w", err)
			}

			if maxPos.Valid {
				d.Position = int(maxPos.Int64) + 1
			}
		}

		if err := insertDish(ctx, tx, d); err != nil {
			return operationError("AddDish", err)
		}

		return touchMeal(ctx, tx, mealID, time.Now())
	})
}

// UpdateDish replaces a dish's metadata.
func (s *PlanningStore) UpdateDish(ctx context.Context, libraryID, mealID string, d meal.Dish) error {
	if err := s.scopedObject(ctx, "meals", mealID, access.Editor); err != nil {
		return operationError("UpdateDish", err)
	}

	return s.inTx(ctx, "update dish", func(tx *sql.Tx) error {
		if err := checkDishReferences(ctx, tx, "", "", "", d.EntryID, d.RecipeRevision, nil); err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, `
		UPDATE meal_dishes SET entry_id = ?, recipe_revision = ?, display_name = ?, scale = ?, position = ?, notes = ?, leftover_of = ?, recipe_dish = ?
		WHERE id = ? AND meal_id = ?`,
			d.EntryID, d.RecipeRevision, d.DisplayName, d.Scale, d.Position, d.Notes, d.LeftoverOf, d.EntryID != nil,
			d.ID, mealID,
		)
		if err != nil {
			return fmt.Errorf("update dish: %w", err)
		}

		n, _ := result.RowsAffected()
		if n == 0 {
			return meal.ErrNotFound
		}

		if _, err := tx.ExecContext(ctx, "DELETE FROM meal_dish_plain_items WHERE dish_id = ?", d.ID); err != nil {
			return fmt.Errorf("clear plain items: %w", err)
		}

		if err := checkDishReferences(ctx, tx, "", "meal_dish_plain_items", "", nil, nil, d.PlainItems); err != nil {
			return err
		}

		for _, pi := range d.PlainItems {
			if _, err := tx.ExecContext(ctx, `INSERT INTO meal_dish_plain_items (id, dish_id, name, quantity) VALUES (?, ?, ?, ?)`,
				pi.ID, d.ID, pi.Name, pi.Quantity); err != nil {
				return fmt.Errorf("insert plain item: %w", err)
			}
		}

		return touchMeal(ctx, tx, mealID, time.Now())
	})
}

// RemoveDish deletes a dish from a meal.
func (s *PlanningStore) RemoveDish(ctx context.Context, libraryID, mealID, dishID string) error {
	if err := s.scopedObject(ctx, "meals", mealID, access.Editor); err != nil {
		return operationError("RemoveDish", err)
	}

	return s.inTx(ctx, "RemoveDish", func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM meal_dishes WHERE id = ? AND meal_id = ?", dishID, mealID)
		if err != nil {
			return fmt.Errorf("remove dish: %w", err)
		}

		n, _ := result.RowsAffected()
		if n == 0 {
			return meal.ErrNotFound
		}

		return touchMeal(ctx, tx, mealID, time.Now())
	})
}

// ReorderDishes updates dish positions within a meal.
func (s *PlanningStore) ReorderDishes(ctx context.Context, libraryID, mealID string, dishIDs []string) error {
	if err := s.scopedObject(ctx, "meals", mealID, access.Editor); err != nil {
		return operationError("ReorderDishes", err)
	}

	return s.inTx(ctx, "reorder dishes", func(tx *sql.Tx) error {
		for i, id := range dishIDs {
			if _, err := tx.ExecContext(ctx, "UPDATE meal_dishes SET position = ? WHERE id = ? AND meal_id = ?", i, id, mealID); err != nil {
				return fmt.Errorf("reorder dish: %w", err)
			}
		}

		return touchMeal(ctx, tx, mealID, time.Now())
	})
}

func purgedDishes(ctx context.Context, tx *sql.Tx, table, parent, parentID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM "+table+" WHERE "+parent+" = ? AND entry_id IS NULL AND recipe_dish = 1", parentID) //nolint:gosec // table and parent are fixed by callers
	if err != nil {
		return nil, fmt.Errorf("read purged dishes: %w", err)
	}

	return scanRows(rows, "purged dishes", scanColumn[string])
}

// replaceDishes keeps recipe_dish on purged dishes, which clients cannot resend.
func replaceDishes(ctx context.Context, tx *sql.Tx, table, parent, parentID string, insert func() error) error {
	purged, err := purgedDishes(ctx, tx, table, parent, parentID)
	if err != nil {
		return operationError("replaceDishes", err)
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+parent+" = ?", parentID); err != nil { //nolint:gosec // table and parent are fixed by callers
		return fmt.Errorf("clear dishes: %w", err)
	}

	if err := insert(); err != nil {
		return operationError("replaceDishes", err)
	}

	for _, id := range purged {
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET recipe_dish = 1 WHERE id = ? AND "+parent+" = ? AND entry_id IS NULL", id, parentID); err != nil { //nolint:gosec // table and parent are fixed by callers
			return fmt.Errorf("keep purged dish: %w", err)
		}
	}

	return nil
}

func insertDishes(ctx context.Context, tx *sql.Tx, dishes []meal.Dish) error {
	for _, d := range dishes {
		if err := insertDish(ctx, tx, d); err != nil {
			return operationError("insertDishes", err)
		}
	}

	return nil
}

func insertDish(ctx context.Context, tx *sql.Tx, d meal.Dish) error {
	if err := checkDishReferences(ctx, tx, "meal_dishes", "meal_dish_plain_items", d.ID, d.EntryID, d.RecipeRevision, d.PlainItems); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO meal_dishes (id, meal_id, entry_id, recipe_revision, display_name, scale, position, notes, leftover_of, recipe_dish)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.MealID, d.EntryID, d.RecipeRevision, d.DisplayName, d.Scale, d.Position, d.Notes, d.LeftoverOf, d.EntryID != nil,
	); err != nil {
		return fmt.Errorf("insert dish: %w", err)
	}

	for _, pi := range d.PlainItems {
		if _, err := tx.ExecContext(ctx, `INSERT INTO meal_dish_plain_items (id, dish_id, name, quantity) VALUES (?, ?, ?, ?)`,
			pi.ID, d.ID, pi.Name, pi.Quantity); err != nil {
			return fmt.Errorf("insert plain item: %w", err)
		}
	}

	return nil
}

// checkDishReferences rejects a dish or shopping item ID another row already
// holds, and a recipe outside the scoped library, before the insert would fail
// on a key or library trigger. A dish ID is checked only when dishTable is set.
func checkDishReferences(ctx context.Context, tx *sql.Tx, dishTable, itemTable, dishID string, entryID *library.EntryID, pin *uint64, items []meal.PlainItem) error {
	if dishTable != "" {
		if taken, err := rowExists(ctx, tx, "SELECT 1 FROM "+dishTable+" WHERE id = ?", dishID); err != nil || taken {
			return claimError(err, "dish", dishID)
		}
	}

	for _, item := range items {
		if taken, err := rowExists(ctx, tx, "SELECT 1 FROM "+itemTable+" WHERE id = ?", item.ID); err != nil || taken {
			return claimError(err, "shopping item", item.ID)
		}
	}

	if entryID == nil {
		return nil
	}

	held, err := rowExists(ctx, tx, "SELECT 1 FROM library_recipes WHERE id = ? AND library_id = ?", string(*entryID), scopeID(ctx))
	if err != nil {
		return fmt.Errorf("check dish recipe: %w", err)
	}

	if !held {
		return meal.ErrUnknownRecipe
	}

	if pin == nil {
		return nil
	}

	retained, err := rowExists(ctx, tx, "SELECT 1 FROM recipe_revisions WHERE entry_id = ? AND revision = ?", string(*entryID), *pin)
	if err != nil {
		return fmt.Errorf("check dish recipe revision: %w", err)
	}

	if !retained {
		return fmt.Errorf("%w: the recipe has no revision %d", meal.ErrInvalidMeal, *pin)
	}

	return nil
}

func rowExists(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	var one int

	err := tx.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("check row: %w", err)
	}

	return true, nil
}

func claimError(err error, noun, id string) error {
	if err != nil {
		return fmt.Errorf("check %s identity: %w", noun, err)
	}

	return fmt.Errorf("%w: %s ID %q is already in use", meal.ErrInvalidMeal, noun, id)
}

func scanMeal(row rowScanner) (meal.Meal, error) {
	var (
		m meal.Meal

		mealType             string
		createdAt, updatedAt string
	)

	if err := row.Scan(&m.ID, &m.LibraryID, &m.Name, &m.Date, &mealType, &m.Notes, &m.Revision, &createdAt, &updatedAt, &m.Skipped, &m.CreatedBy, &m.CreatedByName, &m.UpdatedBy, &m.UpdatedByName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return meal.Meal{}, meal.ErrNotFound
		}

		return meal.Meal{}, fmt.Errorf("scan meal: %w", err)
	}

	m.MealType = meal.MealType(mealType)
	m.CreatedAt, _ = parseTime(createdAt, "meal created_at")
	m.UpdatedAt, _ = parseTime(updatedAt, "meal updated_at")

	return m, nil
}

func queryDishesForMeals(ctx context.Context, db dbQueryer, mealIDs []string) (map[string][]meal.Dish, error) {
	result := make(map[string][]meal.Dish, len(mealIDs))
	for _, id := range mealIDs {
		result[id] = []meal.Dish{}
	}

	filter := "(" + sqlPlaceholders(len(mealIDs)) + ")"

	err := readMealDishes(ctx, db, mealIDs,
		`
		SELECT id, meal_id, entry_id, recipe_revision, display_name, scale, position, notes, leftover_of, `+dishRecipeStatusSQL+`, `+dishRecipeImageSQL+`
		FROM meal_dishes WHERE meal_id IN `+filter+" ORDER BY meal_id, position",
		"SELECT i.dish_id,i.id,i.name,i.quantity FROM meal_dish_plain_items i JOIN meal_dishes d ON d.id=i.dish_id WHERE d.meal_id IN "+filter,
		func(row rowScanner, items map[string][]meal.PlainItem) error {
			dish, err := scanDishRow(row)
			if err != nil {
				return err
			}

			dish.PlainItems = items[dish.ID]
			result[dish.MealID] = append(result[dish.MealID], dish)

			return nil
		})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func scanDishRow(rows rowScanner) (meal.Dish, error) {
	var (
		d meal.Dish

		recipeRevision sql.NullInt64
	)

	if err := rows.Scan(&d.ID, &d.MealID, &d.EntryID, &recipeRevision, &d.DisplayName, &d.Scale, &d.Position, &d.Notes, &d.LeftoverOf, &d.RecipeStatus, &d.RecipeImage); err != nil {
		return meal.Dish{}, fmt.Errorf("scan dish: %w", err)
	}

	if recipeRevision.Valid {
		if recipeRevision.Int64 < 0 {
			return meal.Dish{}, fmt.Errorf("scan dish: recipe revision cannot be negative")
		}

		rev := uint64(recipeRevision.Int64)
		d.RecipeRevision = &rev
	}

	return d, nil
}

func readMealDishes(ctx context.Context, db dbQueryer, mealIDs []string, dishesQuery, itemsQuery string, read func(rowScanner, map[string][]meal.PlainItem) error) error {
	if len(mealIDs) == 0 {
		return nil
	}

	args := appendBindings(make([]any, 0, len(mealIDs)), mealIDs)
	items := make(map[string][]meal.PlainItem)

	err := visitQuery(ctx, db, "dish items", func(row rowScanner) error {
		var (
			dishID string
			item   meal.PlainItem
		)
		if err := row.Scan(&dishID, &item.ID, &item.Name, &item.Quantity); err != nil {
			return err
		}

		items[dishID] = append(items[dishID], item)

		return nil
	}, itemsQuery, args...)
	if err != nil {
		return err
	}

	return visitQuery(ctx, db, "dishes", func(row rowScanner) error { return read(row, items) }, dishesQuery, args...)
}

func mealRevisionError(ctx context.Context, db rowQueryer, table, id string, expected uint64) error {
	var current uint64
	if err := db.QueryRowContext(ctx, "SELECT revision FROM "+table+" WHERE id=? AND library_id=?", id, scopeID(ctx)).Scan(&current); err != nil {
		return meal.ErrNotFound
	}

	return &meal.PreconditionError{MealID: id, Expected: expected, Current: current}
}

func checkMealCondition[T any](ctx context.Context, tx *sql.Tx, id string, condition meal.Precondition[T], read func(context.Context, dbQueryer, string) (T, error), revision func(T) uint64) (uint64, error) {
	if condition.Matches == nil {
		return condition.Revision, nil
	}

	value, err := read(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, meal.ErrNotFound
	}

	if err != nil {
		return 0, err
	}

	if !condition.Matches(value) {
		return 0, meal.ErrPreconditionFailed
	}

	return revision(value), nil
}
