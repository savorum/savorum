package print

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/savorum/savorum/internal/units"
)

// ShoppingListInput is the frozen shopping-list state handed to the print service.
type ShoppingListInput struct {
	ID            string
	Name          string
	Revision      uint64
	IncludeBought bool
	Items         []ShoppingListItemInput
}

// ShoppingListItemInput is one item on a shopping list to render.
type ShoppingListItemInput struct {
	Name     string
	Buy      string
	Needed   string
	Note     string
	Category string
	Bought   bool
	Sources  []string
}

// MealPlanInput is the frozen meal-plan window handed to the print service.
type MealPlanInput struct {
	From        string
	To          string
	RangeLabel  string
	Days        []MealPlanDayInput
	Unscheduled []MealPlanEntryInput
}

// MealPlanDayInput holds one day of planned meals.
type MealPlanDayInput struct {
	Date      string
	DateLabel string
	Meals     []MealPlanEntryInput
}

// MealPlanEntryInput holds one planned meal.
type MealPlanEntryInput struct {
	MealType string
	Title    string
	Notes    string
	Dishes   []PrintMealDish
}

// RenderShoppingList renders a shopping list through the shared Typst pipeline.
func (s *Service) RenderShoppingList(ctx context.Context, input ShoppingListInput, options Options) (Artifact, error) {
	callerContext := ctx

	ctx, cancel := context.WithTimeout(ctx, s.workload.RequestTimeout)
	defer cancel()

	normalized, err := options.Normalize()
	if err != nil {
		return Artifact{}, err
	}

	if normalized.Size.Family() != FamilyFullPage {
		return Artifact{}, fmt.Errorf("%w: shopping lists print on full-page sizes", ErrInvalidOptions)
	}

	format, err := formatOf(normalized)
	if err != nil {
		return Artifact{}, err
	}

	locale := normalized.Locale
	labels := printMessages(locale)

	title := strings.TrimSpace(input.Name)
	if title == "" {
		title = labels["shopping_list"]
	}

	groups := buildShoppingGroups(input, labels["uncategorized"])
	if len(groups) == 0 {
		return Artifact{}, ErrEmptyShoppingList
	}

	doc := PrintDocument{
		Title:     title,
		Labels:    labels,
		Direction: labelDirection(locale),
		Language:  locale,
		Digits:    (presenter{locale: locale}).localizeNumber("0123456789"),
		Format:    format,
		Options:   normalized,
		Assets:    map[string][]byte{},
		ShoppingList: &PrintShoppingList{
			Title:  title,
			Groups: groups,
		},
	}

	return s.renderPrebuilt(callerContext, ctx, SourceIdentity{Kind: "shopping_list", ID: input.ID, Revision: input.Revision, Title: title}, normalized, doc)
}

// RenderMealPlan renders a meal plan window through the shared Typst pipeline.
func (s *Service) RenderMealPlan(ctx context.Context, input MealPlanInput, options Options) (Artifact, error) {
	callerContext := ctx

	ctx, cancel := context.WithTimeout(ctx, s.workload.RequestTimeout)
	defer cancel()

	normalized, err := options.Normalize()
	if err != nil {
		return Artifact{}, err
	}

	if normalized.Size.Family() != FamilyFullPage {
		return Artifact{}, fmt.Errorf("%w: meal plans print on full-page sizes", ErrInvalidOptions)
	}

	format, err := formatOf(normalized)
	if err != nil {
		return Artifact{}, err
	}

	locale := normalized.Locale
	labels := printMessages(locale)
	title := labels["meal_plan"]

	plan := buildPrintMealPlan(input, title, locale, labels)
	if len(plan.Days) == 0 && len(plan.Unscheduled) == 0 {
		return Artifact{}, ErrEmptyMealPlan
	}

	doc := PrintDocument{
		Title:     title,
		Labels:    labels,
		Direction: labelDirection(locale),
		Language:  locale,
		Digits:    (presenter{locale: locale}).localizeNumber("0123456789"),
		Format:    format,
		Options:   normalized,
		Assets:    map[string][]byte{},
		MealPlan:  &plan,
	}

	id := strings.TrimSpace(input.From) + ":" + strings.TrimSpace(input.To)

	return s.renderPrebuilt(callerContext, ctx, SourceIdentity{Kind: "meal_plan", ID: id, Title: title}, normalized, doc)
}

func (s *Service) renderPrebuilt(callerContext, ctx context.Context, source SourceIdentity, options Options, doc PrintDocument) (Artifact, error) {
	scope := s.requestScope(ctx)
	signature := prebuiltSignature(s.renderer.Version(), scope, source, options, doc)

	if cached, found, err := s.cache.get(signature, scope); err != nil {
		return Artifact{}, err
	} else if found {
		return cached, nil
	}

	copied := doc

	job, err := s.admit(renderRequest{
		signature: signature,
		scope:     scope,
		authority: captureRenderAuthority(ctx),
		title:     doc.Title,
		options:   options,
		prebuilt:  &copied,
	})
	if err != nil {
		return Artifact{}, err
	}

	artifact, err := s.await(ctx, job)

	return artifact, s.requestError(callerContext, ctx, err)
}

func prebuiltSignature(version, scope string, source SourceIdentity, options Options, doc PrintDocument) string {
	payload := struct {
		Version  string         `json:"version"`
		Scope    string         `json:"scope"`
		Source   SourceIdentity `json:"source"`
		Options  Options        `json:"options"`
		Document PrintDocument  `json:"document"`
	}{
		Version:  version + "+prebuilt-v1+" + printMessageVersion() + "+" + units.LocalizedLabelVersion(),
		Scope:    scope,
		Source:   source,
		Options:  options,
		Document: doc,
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		encoded = []byte(version + "-unencodable")
	}

	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:])
}

func buildShoppingGroups(input ShoppingListInput, fallbackGroup string) []PrintShoppingGroup {
	byCategory := map[string][]PrintShoppingItem{}
	order := []string{}

	for _, item := range input.Items {
		if item.Bought && !input.IncludeBought {
			continue
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}

		category := strings.TrimSpace(item.Category)
		if category == "" {
			category = fallbackGroup
		}

		amount := strings.TrimSpace(item.Buy)
		if amount == "" {
			amount = strings.TrimSpace(item.Needed)
		}

		if _, exists := byCategory[category]; !exists {
			order = append(order, category)
		}

		byCategory[category] = append(byCategory[category], PrintShoppingItem{
			Name:    name,
			Amount:  amount,
			Note:    strings.TrimSpace(item.Note),
			Bought:  item.Bought,
			Sources: item.Sources,
		})
	}

	sort.SliceStable(order, func(i, j int) bool {
		if order[i] == fallbackGroup {
			return false
		}

		if order[j] == fallbackGroup {
			return true
		}

		return strings.ToLower(order[i]) < strings.ToLower(order[j])
	})

	groups := make([]PrintShoppingGroup, 0, len(order))
	for _, cat := range order {
		groups = append(groups, PrintShoppingGroup{Title: cat, Items: byCategory[cat]})
	}

	return groups
}

func formatMealPlanDate(isoDate, locale string, labels map[string]string) string {
	return formatMealPlanDay(isoDate, labels["meal_date_format"], locale, labels)
}

// formatMealPlanDay fills a day template with the localized weekday, month,
// and day of month, or returns the ISO date when the template is incomplete.
func formatMealPlanDay(isoDate, template, locale string, labels map[string]string) string {
	parsed, err := time.Parse(time.DateOnly, strings.TrimSpace(isoDate))
	if err != nil {
		return strings.TrimSpace(isoDate)
	}

	weekday := labels[fmt.Sprintf("weekday_%d", parsed.Weekday())]
	month := labels[fmt.Sprintf("month_%d", parsed.Month())]

	if template == "" || month == "" || (weekday == "" && strings.Contains(template, "{weekday}")) {
		return parsed.Format(time.DateOnly)
	}

	day := (presenter{locale: locale}).localizeNumber(strconv.Itoa(parsed.Day()))
	replacer := strings.NewReplacer("{weekday}", weekday, "{month}", month, "{day}", day)

	return replacer.Replace(template)
}

func formatMealPlanRange(fromStr, toStr, locale string, labels map[string]string) string {
	template := labels["meal_range_date_format"]
	from := formatMealPlanDay(fromStr, template, locale, labels)
	to := formatMealPlanDay(toStr, template, locale, labels)

	if strings.TrimSpace(toStr) != "" && to != from {
		return from + " – " + to
	}

	return from
}

func formatMealPlanScale(raw, locale string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok {
		return trimmed
	}

	if rat.Cmp(big.NewRat(1, 1)) == 0 {
		return ""
	}

	return (presenter{locale: locale}).number(rat) + "×"
}

func buildPrintMealPlan(input MealPlanInput, title, locale string, labels map[string]string) PrintMealPlan {
	mapEntry := func(entry MealPlanEntryInput) PrintMealEntry {
		typeLabel := ""

		switch strings.ToLower(strings.TrimSpace(entry.MealType)) {
		case "breakfast":
			typeLabel = labels["meal_breakfast"]
		case "lunch":
			typeLabel = labels["meal_lunch"]
		case "dinner":
			typeLabel = labels["meal_dinner"]
		case "snack":
			typeLabel = labels["meal_snack"]
		}

		dishes := make([]PrintMealDish, len(entry.Dishes))
		for i, dish := range entry.Dishes {
			dish.Scale = formatMealPlanScale(dish.Scale, locale)
			dishes[i] = dish
		}

		return PrintMealEntry{
			TypeLabel: typeLabel,
			Title:     strings.TrimSpace(entry.Title),
			Notes:     strings.TrimSpace(entry.Notes),
			Dishes:    dishes,
		}
	}

	rangeLabel := strings.TrimSpace(input.RangeLabel)
	if rangeLabel == "" && strings.TrimSpace(input.From) != "" {
		rangeLabel = formatMealPlanRange(input.From, input.To, locale, labels)
	}

	out := PrintMealPlan{
		Title:      title,
		RangeLabel: rangeLabel,
	}

	for _, day := range input.Days {
		if len(day.Meals) == 0 {
			continue
		}

		entries := make([]PrintMealEntry, 0, len(day.Meals))
		for _, m := range mealsInDayOrder(day.Meals) {
			entries = append(entries, mapEntry(m))
		}

		dateLabel := strings.TrimSpace(day.DateLabel)
		if strings.TrimSpace(day.Date) != "" {
			dateLabel = formatMealPlanDate(day.Date, locale, labels)
		}

		out.Days = append(out.Days, PrintMealDay{DateLabel: dateLabel, Meals: entries})
	}

	for _, m := range input.Unscheduled {
		out.Unscheduled = append(out.Unscheduled, mapEntry(m))
	}

	return out
}

// mealsInDayOrder orders a day's meals as the plan shows them: breakfast,
// lunch, dinner, snack, then meals without a type.
func mealsInDayOrder(meals []MealPlanEntryInput) []MealPlanEntryInput {
	slot := func(mealType string) int {
		switch strings.ToLower(strings.TrimSpace(mealType)) {
		case "breakfast":
			return 0
		case "lunch":
			return 1
		case "dinner":
			return 2
		case "snack":
			return 3
		default:
			return 4
		}
	}

	ordered := slices.Clone(meals)
	slices.SortStableFunc(ordered, func(left, right MealPlanEntryInput) int {
		return slot(left.MealType) - slot(right.MealType)
	})

	return ordered
}
