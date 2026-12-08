package accounthttp

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/savorum/savorum/internal/identity"
)

func TestProblemWritesCanonicalKind(t *testing.T) {
	response := httptest.NewRecorder()

	problem(response, 403, problemCSRFRequired)

	var body huma.ErrorModel
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}

	if response.Code != 403 || body.Status != 403 {
		t.Fatalf("status: %d %d", response.Code, body.Status)
	}

	if body.Type != "urn:savorum:problem:csrf-required" {
		t.Fatalf("type: %q", body.Type)
	}

	if body.Detail != "csrf-required" {
		t.Fatalf("detail: %q", body.Detail)
	}
}

func TestUnspecifiedProblemUsesInternalError(t *testing.T) {
	response := httptest.NewRecorder()

	var kind problemKind
	problem(response, 500, kind)

	if got := problemType(t, response); got != "internal-error" {
		t.Fatalf("problem type = %q", got)
	}
}

func TestPasswordOverloadProblem(t *testing.T) {
	response := httptest.NewRecorder()
	operationError(response, fmt.Errorf("hash: %w", identity.ErrPasswordBusy))

	if response.Code != 503 || response.Header().Get("Retry-After") != "1" || problemType(t, response) != "authentication-rate-limited" {
		t.Fatalf("overload: %+v %s", response.Result(), response.Body.String())
	}
}
