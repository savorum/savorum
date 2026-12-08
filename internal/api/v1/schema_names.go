package v1

import (
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/automation"
	"github.com/savorum/savorum/internal/configuration"
	"github.com/savorum/savorum/internal/connect"
	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/importjob"
	"github.com/savorum/savorum/internal/library"
	"github.com/savorum/savorum/internal/meal"
	"github.com/savorum/savorum/internal/pantry"
	"github.com/savorum/savorum/internal/print"
	"github.com/savorum/savorum/internal/shopping"
	"github.com/savorum/savorum/internal/webhook"
)

// schemaNames preserves public component names for shared types.
var schemaNames = map[reflect.Type]string{
	reflect.TypeFor[automation.Target]():                            "BulkRecipeTarget",
	reflect.TypeFor[configuration.ImportPolicy]():                   "InstanceConfigurationImportPolicy",
	reflect.TypeFor[configuration.PrintDefaults]():                  "InstanceConfigurationPrintDefaults",
	reflect.TypeFor[connect.Setup]():                                "RelaySetup",
	reflect.TypeFor[connect.Status]():                               "RelayStatus",
	reflect.TypeFor[exchange.AssumedConvention]():                   "AssumedMeasurementConvention",
	reflect.TypeFor[exchange.MeasurementConventionProfile]():        "MeasurementResolutionProfile",
	reflect.TypeFor[exchange.MeasurementResolutionInterpretation](): "MeasurementResolutionInterpretationInput",
	reflect.TypeFor[exchange.PreviewResolution]():                   "ImportPreviewResolutionInput",
	reflect.TypeFor[importjob.DiagnosticSummary]():                  "ImportJobDiagnosticSummary",
	reflect.TypeFor[library.AuthorCandidate]():                      "RecipeAuthorCandidate",
	reflect.TypeFor[library.AuthorCandidates]():                     "ListRecipeAuthorsOutputBody",
	reflect.TypeFor[library.BookListItem]():                         "BookSummary",
	reflect.TypeFor[library.BookMembershipChange]():                 "BookMembershipInput",
	reflect.TypeFor[library.BookSummary]():                          "LibraryBookSummary",
	reflect.TypeFor[library.PurgeTarget]():                          "EmptyTrashTarget",
	reflect.TypeFor[library.Rendition]():                            "TranslationRendition",
	reflect.TypeFor[library.RevisionSummary]():                      "RecipeRevisionSummary",
	reflect.TypeFor[library.TranslationSet]():                       "RecipeTranslations",
	reflect.TypeFor[meal.PlainItem]():                               "MealPlainItem",
	reflect.TypeFor[pantry.Entry]():                                 "PantryEntry",
	reflect.TypeFor[print.ArtifactRecipe]():                         "PrintedRecipe",
	reflect.TypeFor[print.Dimensions]():                             "PrintDimensions",
	reflect.TypeFor[print.Length]():                                 "PrintLength",
	reflect.TypeFor[shopping.Addition]():                            "GroceryAddition",
	reflect.TypeFor[webhook.Attempt]():                              "WebhookAttempt",
	reflect.TypeFor[webhook.Delivery]():                             "WebhookDelivery",
	reflect.TypeFor[webhook.Detail]():                               "WebhookDeliveryDetail",
	reflect.TypeFor[webhook.Grant]():                                "WebhookGrant",
	reflect.TypeFor[webhook.Input]():                                "WebhookSubscriptionInput",
	reflect.TypeFor[webhook.Subscription]():                         "WebhookSubscription",
}

func schemaName(t reflect.Type, hint string) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if name, ok := schemaNames[t]; ok {
		return name
	}

	name := huma.DefaultSchemaNamer(t, hint)
	switch {
	case strings.HasSuffix(name, "Wire"):
		return strings.TrimSuffix(name, "Wire")
	case t.Kind() == reflect.Struct && t.Name() == "":
		return strings.TrimSuffix(schemaPascalCase(name), "Struct")
	default:
		return name
	}
}

// schemaPascalCase joins Huma's operation-derived names, such as
// create-import-jobRequest, into Pascal case.
func schemaPascalCase(name string) string {
	parts := strings.Split(name, "-")
	for i, part := range parts {
		if part != "" {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}

	return strings.Join(parts, "")
}

// libraryRole documents access.Role without making the domain package depend on Huma.
type libraryRole string

func (libraryRole) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString, Enum: []any{string(access.Viewer), string(access.Editor), string(access.Owner)}}
}
