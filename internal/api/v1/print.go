package v1

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/savorum/savorum/internal/routecatalog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/meal"
	"github.com/savorum/savorum/internal/print"
	"github.com/savorum/savorum/internal/recipe"
	"github.com/savorum/savorum/internal/shopping"
	"github.com/savorum/savorum/internal/units"
)

// PrintService generates a printable document. Printing is a read of recipe
// data and never a write: nothing it does changes a recipe, a revision, or a
// reader's remembered preferences.
type PrintService interface {
	Render(ctx context.Context, request print.Request) (print.Artifact, error)
	// HeldFor returns a document generated earlier by this user in this library, which is what
	// lets the preview, the download, and printing share one set of bytes.
	HeldFor(ctx context.Context, id string) (print.Artifact, bool, error)
	Library() print.RecipeLibrary
	Books() print.BookLibrary
	RecipeLimit() int
}

// PrintOptions is the wire form of a print specification. Every field is
// optional; an omitted field takes the same default the print service would
// apply, so a client that sends nothing still receives a good document.
type PrintOptions struct {
	Size                 string `json:"size,omitempty" enum:"letter,a4,card-3x5,card-4x6,card-5x8" doc:"Physical output size"`
	Output               string `json:"output,omitempty" enum:"native,sheet-letter,sheet-a4" doc:"Whether cards become pages of their own size or are arranged on sheets for trimming"`
	Layout               string `json:"layout,omitempty" enum:"automatic,side-by-side,stacked" doc:"Full-page composition"`
	Image                string `json:"image,omitempty" enum:"automatic,include,omit" doc:"Whether the recipe photograph is printed"`
	Description          *bool  `json:"description,omitempty" doc:"Print the recipe's headnote"`
	Notes                *bool  `json:"notes,omitempty" doc:"Print the recipe's notes"`
	Source               *bool  `json:"source,omitempty" doc:"Print where the recipe came from"`
	Nutrition            *bool  `json:"nutrition,omitempty" doc:"Print the nutrition the recipe's source states; off by default"`
	Claims               *bool  `json:"claims,omitempty" doc:"Print the dietary and allergen statements the recipe's source makes"`
	FrontMatter          *bool  `json:"front_matter,omitempty" doc:"Include a title page, table of contents, and section headings when printing a full-page book; on by default"`
	Scale                string `json:"scale,omitempty" enum:"original,preferred,custom" doc:"Which batch to print"`
	CustomScale          string `json:"custom_scale,omitempty" pattern:"^([1-9][0-9]*|[1-9][0-9]*/[1-9][0-9]*)$" doc:"Exact batch factor, required when scale is custom"`
	Measurement          string `json:"measurement,omitempty" enum:"original,metric,us,au" doc:"Measures the recipe is written in for this print"`
	Locale               string `json:"locale,omitempty" maxLength:"35" doc:"Language tag the document is presented in"`
	MicrowaveOutputWatts int    `json:"microwave_output_watts,omitempty" minimum:"100" maximum:"5000" doc:"Explicit cooking-output basis for an adjusted print; omitted prints authored timings"`
}

// PrintMealPlanScope selects a date window of planned meals to print.
type PrintMealPlanScope struct {
	From               string `json:"from" format:"date" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Inclusive start date (YYYY-MM-DD)"`
	To                 string `json:"to" format:"date" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Inclusive end date (YYYY-MM-DD)"`
	IncludeUnscheduled bool   `json:"include_unscheduled,omitempty" doc:"Also include unscheduled meals"`
}

type printRequestBody struct {
	Recipes       []string            `json:"recipes,omitempty" doc:"Library entries to print, in the order they should appear. Capabilities report the most one document holds."`
	Book          string              `json:"book,omitempty" doc:"Book to print instead of a recipe selection"`
	ShoppingList  string              `json:"shopping_list,omitempty" doc:"Shopping list ID to print as a checklist"`
	IncludeBought bool                `json:"include_bought,omitempty" doc:"Include already-bought items when printing a shopping list"`
	MealPlan      *PrintMealPlanScope `json:"meal_plan,omitempty" doc:"Meal plan date range to print"`
	Options       PrintOptions        `json:"options,omitzero"`
}

type printLength struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit" enum:"in,mm,pt"`
}

type printDimensions struct {
	Width  printLength `json:"width"`
	Height printLength `json:"height"`
}

// PrintDocumentInfo describes a generated document. The bytes themselves are
// read from the URL it names, and the same bytes serve the preview, the
// download, and printing.
type PrintDocumentInfo struct {
	ID       string          `json:"id" doc:"Signature of the renderer, effective title, source identity and revision, authorization scope, recipe revisions, preferences, and print options"`
	URL      string          `json:"url" doc:"Where to read the generated PDF"`
	Filename string          `json:"filename" doc:"Suggested filename for a download"`
	Pages    int             `json:"pages" minimum:"0"`
	Bytes    int             `json:"bytes" minimum:"0"`
	Title    string          `json:"title"`
	Format   printFormat     `json:"format"`
	Warnings []string        `json:"warnings,omitempty" doc:"What degraded without invalidating the document, such as a photograph this library no longer holds"`
	Recipes  []printedRecipe `json:"recipes" doc:"Exactly which version of each recipe was printed"`
}

type printFormat struct {
	Size   string           `json:"size"`
	Family string           `json:"family"`
	Width  printLength      `json:"width"`
	Height printLength      `json:"height"`
	Card   *printDimensions `json:"card,omitempty" doc:"Exact card size when cards are arranged on sheets"`
}

type printedRecipe struct {
	EntryID  string `json:"entry_id"`
	Revision uint64 `json:"revision"`
	Title    string `json:"title"`
}

type createPrintOutput struct {
	Location string            `header:"Location"`
	Body     PrintDocumentInfo `json:"body"`
}

type readPrintInput struct {
	ID       string `path:"id" pattern:"^[a-f0-9]{64}$" doc:"Generated document identifier"`
	Download bool   `query:"download" doc:"Offer the document as a download rather than for viewing"`
}

type printDocumentHeaders struct {
	ContentType           string `header:"Content-Type"`
	ContentDisposition    string `header:"Content-Disposition"`
	ContentLength         int    `header:"Content-Length"`
	ETag                  string `header:"ETag"`
	CacheControl          string `header:"Cache-Control"`
	XContentTypeOptions   string `header:"X-Content-Type-Options"`
	ContentSecurityPolicy string `header:"Content-Security-Policy"`
}

type planShoppingPrinter interface {
	RenderShoppingList(ctx context.Context, input print.ShoppingListInput, options print.Options) (print.Artifact, error)
	RenderMealPlan(ctx context.Context, input print.MealPlanInput, options print.Options) (print.Artifact, error)
}

func registerPrint(api huma.API, printer PrintService) {
	registerPrintWithSources(api, printer, nil, nil)
}

func registerPrintWithSources(api huma.API, printer PrintService, shoppingSvc ShoppingService, mealSvc MealService) {
	huma.Register(api, huma.Operation{
		OperationID: "create-print-document", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead, viewerWrite()),
		Method:        http.MethodPost,
		Path:          "/api/v1/print/documents",
		Summary:       "Create a print document",
		Description:   "Freezes the revision of every named recipe, book, shopping list, or meal plan window, resolves the batch and measures asked for, and typesets the result. The document is generated on demand and is not stored as part of any recipe. Personal tokens also need library:read to print a book, shopping list, or meal plan.",
		Tags:          []string{"Print"},
		Errors:        []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusServiceUnavailable, http.StatusUnprocessableEntity},
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{printWriteDeadline(api)},
	}, func(ctx context.Context, input *struct{ Body printRequestBody }) (*createPrintOutput, error) {
		options, err := printOptions(input.Body.Options)
		if err != nil {
			return nil, err
		}

		artifact, handled, err := renderNonRecipePrint(ctx, printer, shoppingSvc, mealSvc, input.Body, options)
		if err != nil {
			return nil, err
		}

		if !handled {
			source, err := printSource(printer, input.Body)
			if err != nil {
				return nil, err
			}

			artifact, err = printer.Render(ctx, print.Request{Source: source, Options: options})
			if err != nil {
				return nil, mapPrintError(err)
			}
		}

		info := printInfo(artifact)

		return &createPrintOutput{Location: info.URL, Body: info}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-print-document", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead),
		Method:      http.MethodGet,
		Path:        "/api/v1/print/documents/{id}",
		Summary:     "Get a print document",
		Description: "Returns the exact bytes the preview showed when the generated document is still held for the same authorization scope. Downloading and printing read the same document rather than generating it a second time. The identifier signs the renderer, effective title, source identity and revision, authorization scope, recipe revisions, preferences, and print options, so it can only ever name these bytes. Personal tokens also need library:read to read a book, shopping list, or meal plan PDF.",
		Tags:        []string{"Print"},
		Errors:      []int{http.StatusNotFound},
		Responses:   binaryResponse("The generated document.", "application/pdf"),
	}, func(ctx context.Context, input *readPrintInput) (*huma.StreamResponse, error) {
		artifact, err := readPrintDocument(ctx, printer, input.ID)
		if err != nil {
			return nil, err
		}

		headers := printHeaders(artifact, input.Download)

		return &huma.StreamResponse{Body: func(stream huma.Context) {
			setPrintHeaders(stream, headers)
			_, _ = stream.BodyWriter().Write(artifact.PDF)
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "head-print-document", Metadata: routecatalog.ScopeOperation(routecatalog.ScopeRecipesRead), Method: http.MethodHead, Path: "/api/v1/print/documents/{id}",
		Summary: "Head a print document", Tags: []string{"Print"},
		Description: "Returns headers under the same authorization rules as reading the PDF.",
		Errors:      []int{http.StatusNotFound}, DefaultStatus: http.StatusOK,
	}, func(ctx context.Context, input *readPrintInput) (*printDocumentHeaders, error) {
		artifact, err := readPrintDocument(ctx, printer, input.ID)
		if err != nil {
			return nil, err
		}

		headers := printHeaders(artifact, input.Download)

		return &headers, nil
	})
}

func readPrintDocument(ctx context.Context, printer PrintService, id string) (print.Artifact, error) {
	artifact, found, err := printer.HeldFor(ctx, id)
	if err != nil {
		return print.Artifact{}, mapPrintError(err)
	}

	if !found || (artifact.LibraryDocument && !printLibraryScopeAllowed(ctx)) {
		return print.Artifact{}, problem(http.StatusNotFound, "print-document-not-found",
			"The generated document is no longer available. Generate it again.")
	}

	return artifact, nil
}

func printLibraryScopeAllowed(ctx context.Context) bool {
	token, ok := identity.PersonalTokenFromContext(ctx)
	return !ok || routecatalog.ScopeLibraryRead.Admits(token.Scopes)
}

func printWriteDeadline(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		_, writer := humago.Unwrap(ctx)
		// Leave time to return a bounded print timeout as an HTTP response.
		deadline := time.Now().Add(print.DefaultRequestTimeout + 5*time.Second)
		if err := http.NewResponseController(writer).SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
			_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "The print response deadline could not be configured")
			return
		}

		next(ctx)
	}
}

func printHeaders(artifact print.Artifact, download bool) printDocumentHeaders {
	disposition := "inline"
	if download {
		disposition = "attachment"
	}

	cacheControl := "private, max-age=3600, immutable"
	if artifact.LibraryDocument {
		cacheControl = "private, no-store"
	}

	return printDocumentHeaders{
		ContentType: "application/pdf", ContentDisposition: disposition + `; filename="` + documentFilename(artifact) + `"`,
		ContentLength: len(artifact.PDF), ETag: `"` + artifact.ID + `"`,
		CacheControl: cacheControl, XContentTypeOptions: "nosniff",
		ContentSecurityPolicy: "default-src 'none'; sandbox",
	}
}

func setPrintHeaders(stream huma.Context, headers printDocumentHeaders) {
	stream.SetHeader("Content-Type", headers.ContentType)
	stream.SetHeader("Content-Disposition", headers.ContentDisposition)
	stream.SetHeader("Content-Length", strconv.Itoa(headers.ContentLength))
	stream.SetHeader("ETag", headers.ETag)
	stream.SetHeader("Cache-Control", headers.CacheControl)
	stream.SetHeader("X-Content-Type-Options", headers.XContentTypeOptions)
	stream.SetHeader("Content-Security-Policy", headers.ContentSecurityPolicy)
}

func printSource(printer PrintService, body printRequestBody) (print.PrintSource, error) {
	book := strings.TrimSpace(body.Book)
	if book != "" && len(body.Recipes) > 0 {
		return nil, problem(http.StatusBadRequest, "print-source-ambiguous",
			"A print names either a book or a selection of recipes, not both")
	}

	if book != "" {
		return print.NewBookSource(printer.Library(), printer.Books(), book), nil
	}

	ids := make([]library.EntryID, 0, len(body.Recipes))
	for _, id := range body.Recipes {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}

		ids = append(ids, library.EntryID(trimmed))
	}

	if len(ids) == 0 {
		return nil, problem(http.StatusBadRequest, "print-source-empty",
			"A print names at least one recipe or a book")
	}

	if len(ids) == 1 {
		return print.NewRecipeSource(printer.Library(), ids[0]), nil
	}

	return print.NewSelectionSource(printer.Library(), ids), nil
}

func renderNonRecipePrint(
	ctx context.Context,
	printer PrintService,
	shoppingSvc ShoppingService,
	mealSvc MealService,
	body printRequestBody,
	options print.Options,
) (print.Artifact, bool, error) {
	shoppingID := strings.TrimSpace(body.ShoppingList)
	hasRecipes := len(body.Recipes) > 0
	hasBook := strings.TrimSpace(body.Book) != ""
	hasShopping := shoppingID != ""
	hasMealPlan := body.MealPlan != nil

	count := 0

	for _, present := range []bool{hasRecipes, hasBook, hasShopping, hasMealPlan} {
		if present {
			count++
		}
	}

	if count > 1 {
		return print.Artifact{}, false, problem(http.StatusBadRequest, "print-source-ambiguous",
			"A print names one source: recipes, a book, a shopping list, or a meal plan")
	}

	if (hasBook || hasShopping || hasMealPlan) && !printLibraryScopeAllowed(ctx) {
		return print.Artifact{}, false, problem(http.StatusForbidden, "token-scope-required",
			"This token does not include the library:read scope.")
	}

	if !hasShopping && !hasMealPlan {
		return print.Artifact{}, false, nil
	}

	ext, ok := printer.(planShoppingPrinter)
	if !ok {
		return print.Artifact{}, false, problem(http.StatusServiceUnavailable, "print-render-failed", "This print source is unavailable")
	}

	if hasShopping {
		return renderShoppingListPrint(ctx, ext, shoppingSvc, shoppingID, body.IncludeBought, options)
	}

	return renderMealPlanPrint(ctx, ext, mealSvc, body.MealPlan, options)
}

func renderShoppingListPrint(
	ctx context.Context,
	ext planShoppingPrinter,
	shoppingSvc ShoppingService,
	shoppingID string,
	includeBought bool,
	options print.Options,
) (print.Artifact, bool, error) {
	if shoppingSvc == nil {
		return print.Artifact{}, false, problem(http.StatusNotFound, "shopping-list-not-found", "Shopping lists are unavailable")
	}

	list, err := shoppingSvc.Get(shopping.WithList(ctx, shoppingID))
	if err != nil {
		return print.Artifact{}, false, mapShoppingError(err)
	}

	input := print.ShoppingListInput{
		ID:            list.ID,
		Name:          list.Name,
		Revision:      list.Revision,
		IncludeBought: includeBought,
	}

	for _, item := range list.Items {
		if item.Deleted || item.MergedInto != "" {
			continue
		}

		input.Items = append(input.Items, print.ShoppingListItemInput{
			Name:     item.Name,
			Buy:      item.Buy,
			Needed:   item.Needed,
			Note:     item.Note,
			Category: item.Category,
			Bought:   item.Bought,
			Sources:  uniqueShoppingSources(item.Sources),
		})
	}

	artifact, err := ext.RenderShoppingList(ctx, input, options)
	if err != nil {
		return print.Artifact{}, false, mapPrintError(err)
	}

	return artifact, true, nil
}

func uniqueShoppingSources(sources []shopping.ShoppingSource) []string {
	var labels []string

	seen := map[string]bool{}

	for _, src := range sources {
		label := strings.TrimSpace(src.Label)
		if label != "" && !seen[label] {
			seen[label] = true
			labels = append(labels, label)
		}
	}

	return labels
}

func renderMealPlanPrint(
	ctx context.Context,
	ext planShoppingPrinter,
	mealSvc MealService,
	scope *PrintMealPlanScope,
	options print.Options,
) (print.Artifact, bool, error) {
	if mealSvc == nil {
		return print.Artifact{}, false, problem(http.StatusNotFound, "meal-not-found", "Meal planning is unavailable")
	}

	fromDate, err := library.ParseDate(scope.From)
	if err != nil {
		return print.Artifact{}, false, problem(http.StatusUnprocessableEntity, "print-options-invalid", "Check the meal plan start date")
	}

	toDate, err := library.ParseDate(scope.To)
	if err != nil || toDate.String() < fromDate.String() {
		return print.Artifact{}, false, problem(http.StatusUnprocessableEntity, "print-options-invalid", "Check the meal plan date range")
	}

	const maxPrintMeals = 1000

	var meals []meal.Meal

	for offset := 0; ; {
		page, total, err := mealSvc.ListMeals(ctx, meal.ListOptions{
			DateFrom:    &fromDate,
			DateTo:      &toDate,
			Unscheduled: scope.IncludeUnscheduled,
			Limit:       meal.MaximumListLimit,
			Offset:      offset,
		})
		if err != nil {
			return print.Artifact{}, false, mapMealError(err, "meal")
		}

		if total > maxPrintMeals {
			return print.Artifact{}, false, problem(http.StatusUnprocessableEntity, "print-meal-limit", "Choose a shorter meal plan date range to print")
		}

		meals = append(meals, page...)
		if len(page) == 0 || len(meals) >= total {
			break
		}

		offset += len(page)
	}

	artifact, err := ext.RenderMealPlan(ctx, buildMealPlanPrintInput(fromDate.String(), toDate.String(), meals), options)
	if err != nil {
		return print.Artifact{}, false, mapPrintError(err)
	}

	return artifact, true, nil
}

func buildMealPlanPrintInput(fromStr, toStr string, meals []meal.Meal) print.MealPlanInput {
	dayOrder := []string{}
	byDay := map[string][]print.MealPlanEntryInput{}

	var unscheduled []print.MealPlanEntryInput

	for _, m := range meals {
		if m.Skipped {
			continue
		}

		dishes := make([]print.PrintMealDish, 0, len(m.Dishes))
		for _, dish := range m.Dishes {
			scale := ""
			if dish.Scale != nil && string(*dish.Scale) != "" && string(*dish.Scale) != "1" {
				scale = string(*dish.Scale)
			}

			dishes = append(dishes, print.PrintMealDish{
				Title: dish.DisplayName,
				Scale: scale,
				Notes: dish.Notes,
			})
		}

		entry := print.MealPlanEntryInput{
			MealType: string(m.MealType),
			Title:    strings.TrimSpace(m.Name),
			Notes:    strings.TrimSpace(m.Notes),
			Dishes:   dishes,
		}
		if m.Date == nil {
			unscheduled = append(unscheduled, entry)
			continue
		}

		key := m.Date.String()
		if _, exists := byDay[key]; !exists {
			dayOrder = append(dayOrder, key)
		}

		byDay[key] = append(byDay[key], entry)
	}

	days := make([]print.MealPlanDayInput, 0, len(dayOrder))
	for _, key := range dayOrder {
		days = append(days, print.MealPlanDayInput{Date: key, Meals: byDay[key]})
	}

	return print.MealPlanInput{
		From:        fromStr,
		To:          toStr,
		Days:        days,
		Unscheduled: unscheduled,
	}
}

func printOptions(wire PrintOptions) (print.Options, error) {
	options := print.DefaultOptions()
	if wire.Size != "" {
		options.Size = print.Size(wire.Size)
	}

	if wire.Output != "" {
		options.Output = print.Output(wire.Output)
	}

	if wire.Layout != "" {
		options.Layout = print.Layout(wire.Layout)
	}

	if wire.Image != "" {
		options.Image = print.ImageMode(wire.Image)
	}

	if wire.Description != nil {
		options.Content.Description = *wire.Description
	}

	if wire.Notes != nil {
		options.Content.Notes = *wire.Notes
	}

	if wire.Source != nil {
		options.Content.Source = *wire.Source
	}

	if wire.Nutrition != nil {
		options.Content.Nutrition = *wire.Nutrition
	}

	if wire.Claims != nil {
		options.Content.Claims = *wire.Claims
	}

	if wire.FrontMatter != nil {
		options.Content.FrontMatter = *wire.FrontMatter
	}

	if wire.Scale != "" {
		options.Scale = print.ScaleMode(wire.Scale)
	}

	if wire.CustomScale != "" {
		options.CustomScale = recipe.Rational(wire.CustomScale)
	}

	if wire.Measurement != "" {
		options.Measurement = units.MeasurementSystem(wire.Measurement)
	}

	if wire.Locale != "" {
		options.Locale = wire.Locale
	}

	options.MicrowaveOutputWatts = wire.MicrowaveOutputWatts

	normalized, err := options.Normalize()
	if err != nil {
		return print.Options{}, mapPrintError(err)
	}

	return normalized, nil
}

func printInfo(artifact print.Artifact) PrintDocumentInfo {
	info := PrintDocumentInfo{
		ID:       artifact.ID,
		URL:      "/api/v1/print/documents/" + artifact.ID,
		Filename: documentFilename(artifact),
		Pages:    artifact.Pages,
		Bytes:    len(artifact.PDF),
		Title:    artifact.Title,
		Warnings: artifact.Warnings,
		Format: printFormat{
			Size:   artifact.Format.Size,
			Family: artifact.Format.Family,
			Width:  printLength(artifact.Format.Width),
			Height: printLength(artifact.Format.Height),
		},
	}
	if artifact.Format.Card != nil {
		info.Format.Card = &printDimensions{
			Width:  printLength(artifact.Format.Card.Width),
			Height: printLength(artifact.Format.Card.Height),
		}
	}

	info.Recipes = make([]printedRecipe, 0, len(artifact.Recipes))
	for _, printed := range artifact.Recipes {
		info.Recipes = append(info.Recipes, printedRecipe(printed))
	}

	return info
}

// documentFilename names the download after the recipe rather than after the
// signature a reader has no use for.
func documentFilename(artifact print.Artifact) string {
	var name strings.Builder

	previousDash := false

	for _, character := range strings.ToLower(artifact.Title) {
		switch {
		case unicode.IsLetter(character) || unicode.IsDigit(character):
			name.WriteRune(character)

			previousDash = false
		case !previousDash && name.Len() > 0:
			name.WriteRune('-')

			previousDash = true
		}

		if name.Len() >= 60 {
			break
		}
	}

	stem := strings.Trim(name.String(), "-")
	if stem == "" {
		stem = "recipes"
	}

	return stem + ".pdf"
}

func mapPrintError(err error) error {
	if mapped := commonProblem(err); mapped != nil {
		return mapped
	}

	switch {
	case errors.Is(err, library.ErrNotFound):
		return problem(http.StatusNotFound, "recipe-not-found", "The recipe does not exist")
	case errors.Is(err, print.ErrNoRecipes):
		return problem(http.StatusBadRequest, "print-source-empty", "The print names no recipes")
	case errors.Is(err, print.ErrEmptyShoppingList):
		result := problem(http.StatusBadRequest, "print-source-empty", "The shopping list has no items to print")
		result.Params = map[string]any{"source": "shopping_list"}

		return result
	case errors.Is(err, print.ErrEmptyMealPlan):
		result := problem(http.StatusBadRequest, "print-source-empty", "The selected meal plan range has no meals to print")
		result.Params = map[string]any{"source": "meal_plan"}

		return result
	case errors.Is(err, print.ErrInvalidOptions):
		return problem(http.StatusUnprocessableEntity, "print-options-invalid", err.Error())
	case errors.Is(err, print.ErrTooLarge):
		return problem(http.StatusRequestEntityTooLarge, "print-too-large", err.Error())
	case errors.Is(err, print.ErrBusy):
		return problem(http.StatusServiceUnavailable, "print-busy", "The print renderer is busy. Try again shortly.")
	case errors.Is(err, print.ErrRequestTimeout):
		return problem(http.StatusServiceUnavailable, "print-request-timeout", "The print request exceeded its deadline")
	case errors.Is(err, print.ErrRenderTimeout):
		return problem(http.StatusServiceUnavailable, "print-timeout", "The document exceeded the print rendering deadline")
	case errors.Is(err, print.ErrArtifactInvariant):
		return problem(http.StatusInternalServerError, "print-artifact-invariant", "The document Savorum generated did not match itself when checked, so it was not returned")
	case errors.Is(err, print.ErrUnsupportedCharacters):
		return problem(http.StatusUnprocessableEntity, "print-unsupported-characters",
			"This recipe contains characters the print fonts cannot draw: "+
				strings.TrimPrefix(err.Error(), print.ErrUnsupportedCharacters.Error()+": "))
	case errors.Is(err, print.ErrRenderFailed):
		return problem(http.StatusUnprocessableEntity, "print-render-failed", "The document could not be generated")
	default:
		return problem(http.StatusInternalServerError, "internal-error", "The request could not be completed")
	}
}
