//go:build !race

package app_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/savorum/savorum/internal/devtools/pdfinspect"
)

func TestPrintShoppingListAndMealPlanEndpoints(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	entry := h.recipe()

	h.send(http.MethodPost, "/api/v1/shopping/lists/groceries/changes", map[string]any{
		"id":            "chg-print-1",
		"kind":          "add",
		"item_id":       "item-print-1",
		"base_revision": 0,
		"name":          "Fresh Basil",
		"buy":           "1 bunch",
		"category":      "Produce",
	}, http.StatusOK)

	shopPrint := decode[struct {
		URL   string `json:"url"`
		Pages int    `json:"pages"`
	}](t, h.send(http.MethodPost, "/api/v1/print/documents", map[string]any{
		"shopping_list": "groceries",
		"options":       map[string]any{"size": "letter"},
	}, http.StatusCreated))

	if shopPrint.Pages < 1 {
		t.Fatalf("shopping print pages = %d", shopPrint.Pages)
	}

	pdfResp := h.send(http.MethodGet, shopPrint.URL, nil, http.StatusOK)

	shopText, err := pdfinspect.Text(pdfResp.Body.Bytes())
	if err != nil {
		t.Fatalf("inspect shopping PDF: %v", err)
	}

	if !strings.Contains(shopText, "Fresh Basil") {
		t.Fatalf("shopping PDF missing item: %s", shopText)
	}

	h.send(http.MethodPost, "/api/v1/meals", map[string]any{
		"name":      "Pasta Night",
		"date":      "2026-12-01",
		"meal_type": "dinner",
		"dishes":    []map[string]any{{"entry_id": entry, "display_name": "Tomato Pasta"}},
	}, http.StatusCreated)

	planPrint := decode[struct {
		URL   string `json:"url"`
		Pages int    `json:"pages"`
	}](t, h.send(http.MethodPost, "/api/v1/print/documents", map[string]any{
		"meal_plan": map[string]any{"from": "2026-11-30", "to": "2026-12-06"},
		"options":   map[string]any{"size": "letter"},
	}, http.StatusCreated))

	if planPrint.Pages < 1 {
		t.Fatalf("meal plan print pages = %d", planPrint.Pages)
	}

	planPDF := h.send(http.MethodGet, planPrint.URL, nil, http.StatusOK)

	planText, err := pdfinspect.Text(planPDF.Body.Bytes())
	if err != nil {
		t.Fatalf("inspect meal plan PDF: %v", err)
	}

	if !strings.Contains(planText, "Pasta Night") {
		t.Fatalf("meal plan PDF missing meal title: %s", planText)
	}
}

func TestPrintShoppingListAndMealPlanRequireLibraryReadScope(t *testing.T) {
	t.Parallel()

	a := newAccounts(t)
	admin := a.signIn("admin", adminPassword)

	admin.send(http.MethodPost, "/api/v1/shopping/lists/groceries/changes", map[string]any{
		"id":            "chg-scope-1",
		"kind":          "add",
		"item_id":       "item-scope-1",
		"base_revision": 0,
		"name":          "Olive Oil",
		"buy":           "1 bottle",
		"category":      "Pantry",
	})

	mealBody, err := json.Marshal(map[string]any{
		"name":      "Soup Night",
		"date":      "2026-12-01",
		"meal_type": "dinner",
		"dishes":    []map[string]any{{"display_name": "Tomato Soup"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	admin.raw(http.MethodPost, "/api/v1/meals", mealBody, "application/json", http.StatusCreated)

	mintToken := func(name string, scopes []string) string {
		t.Helper()

		resp := admin.send(http.MethodPost, "/api/v1/account/tokens", map[string]any{
			"name":        name,
			"days":        30,
			"nonexpiring": false,
			"scopes":      scopes,
			"libraries":   []string{},
		})

		return field[string](t, resp.Body.Bytes(), "secret")
	}

	callPrint := func(secret string, payload map[string]any) *httptest.ResponseRecorder {
		t.Helper()

		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, publicURL+"/api/v1/print/documents", bytes.NewReader(raw))
		req.Host = "savorum.test"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)

		rec := httptest.NewRecorder()
		a.handler.ServeHTTP(rec, req)

		return rec
	}

	recipesOnly := mintToken("Recipes Only", []string{"recipes:read"})

	for _, tc := range []struct {
		name    string
		payload map[string]any
	}{
		{"shopping_list", map[string]any{"shopping_list": "groceries", "options": map[string]any{"size": "letter"}}},
		{"meal_plan", map[string]any{"meal_plan": map[string]any{"from": "2026-11-30", "to": "2026-12-06"}, "options": map[string]any{"size": "letter"}}},
	} {
		rec := callPrint(recipesOnly, tc.payload)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s with recipes:read-only token status = %d, want 403; body = %s", tc.name, rec.Code, rec.Body.String())
		}

		if got := field[string](t, rec.Body.Bytes(), "code"); got != "token-scope-required" {
			t.Fatalf("%s problem code = %q, want token-scope-required", tc.name, got)
		}
	}

	withLibrary := mintToken("Recipes And Library", []string{"recipes:read", "library:read"})

	for _, tc := range []struct {
		name    string
		payload map[string]any
	}{
		{"shopping_list", map[string]any{"shopping_list": "groceries", "options": map[string]any{"size": "letter"}}},
		{"meal_plan", map[string]any{"meal_plan": map[string]any{"from": "2026-11-30", "to": "2026-12-06"}, "options": map[string]any{"size": "letter"}}},
	} {
		rec := callPrint(withLibrary, tc.payload)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s with recipes:read+library:read token status = %d, want 201; body = %s", tc.name, rec.Code, rec.Body.String())
		}
	}
}
