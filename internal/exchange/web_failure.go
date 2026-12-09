package exchange

import (
	"errors"

	"github.com/savorum/savorum/internal/importer/webrecipe"
	"github.com/savorum/savorum/internal/recipetext"
)

// WebFailureKind classifies failures when importing a recipe from a URL.
type WebFailureKind string

// Web import failure categories are shared by import and source refresh.
const (
	ImportURLRejected        WebFailureKind = "import-url-rejected"
	ImportURLBlocked         WebFailureKind = "import-url-blocked"
	ImportURLTimeout         WebFailureKind = "import-url-timeout"
	ImportURLTooLarge        WebFailureKind = "import-url-too-large"
	ImportURLUnsupportedType WebFailureKind = "import-url-unsupported-type"
	ImportNoRecipeFound      WebFailureKind = "import-no-recipe-found"
	ImportRecipeUnreadable   WebFailureKind = "import-recipe-unreadable"
	ImportRecipeTooComplex   WebFailureKind = "import-recipe-too-complex"
	ImportRecipeIncomplete   WebFailureKind = "import-recipe-incomplete"
	ImportInvalid            WebFailureKind = "import-invalid"
)

// WebFailure describes why a recipe URL could not be imported.
type WebFailure struct {
	Kind    WebFailureKind
	Message string
}

// ClassifyWebFailure recognizes a fetch or extraction failure in the error chain.
func ClassifyWebFailure(err error) (WebFailure, bool) {
	failure, ok := errors.AsType[*webrecipe.Failure](err)
	if !ok {
		return WebFailure{}, false
	}

	kind, ok := webFailures[failure.Code]
	if !ok {
		kind = ImportInvalid
	}

	return WebFailure{Kind: kind, Message: recipetext.Capitalize(failure.Message)}, true
}

var webFailures = map[webrecipe.FailureCode]WebFailureKind{
	webrecipe.FetchRejected:           ImportURLRejected,
	webrecipe.FetchBlocked:            ImportURLBlocked,
	webrecipe.FetchTimeout:            ImportURLTimeout,
	webrecipe.FetchTooLarge:           ImportURLTooLarge,
	webrecipe.UnsupportedContentType:  ImportURLUnsupportedType,
	webrecipe.NoRecipeStructuredData:  ImportNoRecipeFound,
	webrecipe.MalformedStructuredData: ImportRecipeUnreadable,
	webrecipe.ExtractionLimited:       ImportRecipeTooComplex,
	webrecipe.RecipeIncomplete:        ImportRecipeIncomplete,
	webrecipe.NormalizationFailed:     ImportRecipeUnreadable,
}
