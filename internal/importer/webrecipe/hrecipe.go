package webrecipe

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func (d *document) hRecipe() (map[string]any, bool) {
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

func (d *document) readHRecipe(root *html.Node, legacy bool) (map[string]any, bool) {
	recipe := map[string]any{"@type": "Recipe"}

	name, ingredient, method, yield, photo := "p-name", "p-ingredient", "e-instructions", "p-yield", "u-photo"

	if legacy {
		name, ingredient, method, yield, photo = "fn", "ingredient", "instructions", "yield", "photo"
	}

	var ingredients, methods []any

	setText := func(key string, node *html.Node) {
		if value := textContent(node); value != "" {
			recipe[key] = value
		}
	}

	forEachElement(root, func(node *html.Node) {
		switch {
		case hasClass(node, name) && recipe["name"] == nil:
			setText("name", node)
		case hasClass(node, ingredient) && (!legacy || node.Data != "a"):
			if text := textContent(node); text != "" {
				ingredients = append(ingredients, text)
			}
		case hasClass(node, method) && attribute(node, "itemprop") != "about":
			methods = append(methods, hRecipeSteps(node))
		case hasClass(node, yield) || legacy && hasClass(node, "servings"):
			setText("recipeYield", node)
		case hasClass(node, "p-summary"):
			setText("description", node)
		case hasClass(node, "dt-duration"):
			recipe["totalTime"] = cmpOr(attribute(node, "datetime"), textContent(node))
		case hasClass(node, photo) && recipe["image"] == nil && (!legacy || node.Data == "img"):
			recipe["image"] = cmpOr(attribute(node, "src"), attribute(node, "href"), textContent(node))
		}
	})

	if len(ingredients) > 0 {
		recipe["recipeIngredient"] = ingredients
	}

	if len(methods) > 0 {
		recipe["recipeInstructions"] = methods
	}

	if legacy && len(ingredients) == 0 {
		return nil, false
	}

	if recipe["name"] == nil {
		if heading := d.heading; heading != "" {
			recipe["name"] = heading
		}
	}

	return recipe, recipe["name"] != nil && (len(ingredients) > 0 || recipe["recipeInstructions"] != nil)
}

func hRecipeSteps(node *html.Node) any {
	for _, tag := range []string{"li", "p"} {
		var steps []any

		for _, element := range elementsByTag(node, tag) {
			if text := collapseSpace(textContent(element)); text != "" {
				steps = append(steps, text)
			}
		}

		if len(steps) > 0 {
			return steps
		}
	}

	return collapseSpace(textContent(node))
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
