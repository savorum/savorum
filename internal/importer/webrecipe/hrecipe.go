package webrecipe

import (
	"slices"
	"strings"

	"github.com/savorum/savorum/internal/jsonvalue"

	"golang.org/x/net/html"
)

func (d structuredExtractor) hRecipe() (jsonvalue.Object, bool) {
	if d.root == nil {
		return nil, false
	}

	var root *html.Node

	forEachElement(d.root, func(node *html.Node) {
		if root == nil && (hasClass(node, "h-recipe") || hasClass(node, "hrecipe")) {
			root = node
		}
	})

	if root == nil {
		return nil, false
	}

	if hasClass(root, "h-recipe") {
		if result, ok := d.readHRecipe(root, false); ok {
			return result, true
		}
	}

	if hasClass(root, "hrecipe") {
		return d.readHRecipe(root, true)
	}

	return nil, false
}

func (d structuredExtractor) readHRecipe(root *html.Node, legacy bool) (jsonvalue.Object, bool) {
	recipe := jsonvalue.Object{"@type": jsonvalue.FromString("Recipe")}

	name, ingredient, method, yield, photo := "p-name", "p-ingredient", "e-instructions", "p-yield", "u-photo"

	if legacy {
		name, ingredient, method, yield, photo = "fn", "ingredient", "instructions", "yield", "photo"
	}

	var ingredients, methods []*jsonvalue.Value

	setText := func(key string, node *html.Node) {
		if value := textContent(node); value != "" {
			recipe[key] = jsonvalue.FromString(value)
		}
	}

	forEachElement(root, func(node *html.Node) {
		switch {
		case hasClass(node, name) && recipe["name"] == nil:
			setText("name", node)
		case hasClass(node, ingredient) && (!legacy || node.Data != "a"):
			if text := textContent(node); text != "" {
				ingredients = append(ingredients, jsonvalue.FromString(text))
			}
		case hasClass(node, method) && attribute(node, "itemprop") != "about":
			methods = append(methods, hRecipeSteps(node))
		case hasClass(node, yield) || legacy && hasClass(node, "servings"):
			setText("recipeYield", node)
		case hasClass(node, "p-summary"):
			setText("description", node)
		case hasClass(node, "dt-duration"):
			recipe["totalTime"] = jsonvalue.FromString(cmpOr(attribute(node, "datetime"), textContent(node)))
		case hasClass(node, photo) && recipe["image"] == nil && (!legacy || node.Data == "img"):
			recipe["image"] = jsonvalue.FromString(cmpOr(attribute(node, "src"), attribute(node, "href"), textContent(node)))
		}
	})

	if len(ingredients) > 0 {
		recipe["recipeIngredient"] = jsonvalue.FromArray(ingredients)
	}

	if len(methods) > 0 {
		recipe["recipeInstructions"] = jsonvalue.FromArray(methods)
	}

	if legacy && len(ingredients) == 0 {
		return nil, false
	}

	if recipe["name"] == nil {
		if heading := d.heading; heading != "" {
			recipe["name"] = jsonvalue.FromString(heading)
		}
	}

	return recipe, recipe["name"] != nil && (len(ingredients) > 0 || recipe["recipeInstructions"] != nil)
}

func hRecipeSteps(node *html.Node) *jsonvalue.Value {
	for _, tag := range []string{"li", "p"} {
		var steps []*jsonvalue.Value

		for _, element := range elementsByTag(node, tag) {
			if text := collapseSpace(textContent(element)); text != "" {
				steps = append(steps, jsonvalue.FromString(text))
			}
		}

		if len(steps) > 0 {
			return jsonvalue.FromArray(steps)
		}
	}

	return jsonvalue.FromString(collapseSpace(textContent(node)))
}

func hasClass(node *html.Node, name string) bool {
	return slices.Contains(strings.Fields(attribute(node, "class")), name)
}

func cmpOr(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}

	return ""
}
