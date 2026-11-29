import { cleanup, fireEvent, render, within } from "@solidjs/testing-library"
import { afterEach, expect, test } from "vitest"

import type { Recipe } from "@/api/client"
import { m } from "@/lib/messages"
import { rational } from "@/lib/rational"

import { RecipeScaleControls } from "./scale-controls"

afterEach(cleanup)

test.each([
  { amount: true, wording: false },
  { amount: false, wording: true },
  { amount: true, wording: true },
])("scaling guidance matches retained amounts ($amount) and wording ($wording)", async (kept) => {
  const ingredients: NonNullable<Recipe["ingredient_sections"]>[number]["ingredients"] = []
  if (kept.amount)
    ingredients.push({
      id: "saffron",
      name: "saffron",
      quantity: { kind: "opaque", text: "a generous pinch" },
    })
  if (kept.wording)
    ingredients.push({
      id: "bread",
      name: "bread",
      note: "about 4 slices",
      quantity: { kind: "simple", amount: { value: "150" }, unit: "mass.gram" },
    })
  const recipe: Recipe = {
    schema_version: 1,
    id: "soup",
    title: "Soup",
    ingredient_sections: [{ id: "main", ingredients }],
    instruction_sections: [],
  }
  const screen = render(() => <RecipeScaleControls class="" recipe={recipe} scale={rational(2n)} />)
  fireEvent.click(screen.getByRole("button", { name: /Measurements to check/ }))
  const panel = within(
    await within(document.body).findByRole("dialog", { name: "Measurements to check" }),
  )
  expect(Boolean(panel.queryByText(m.body_amount_as_written_hint()))).toBe(kept.amount)
  expect(Boolean(panel.queryByText(m.body_wording_as_written_hint()))).toBe(kept.wording)
})

test("the noun after the amount chooses which yield to scale by", async () => {
  const chosen: number[] = []
  const recipe: Recipe = {
    schema_version: 1,
    id: "shakshuka",
    title: "Shakshuka",
    yields: [
      { quantity: { kind: "simple", amount: { value: "4" } }, label: "servings" },
      { quantity: { kind: "simple", amount: { value: "1" } }, label: "skillet" },
    ],
    ingredient_sections: [],
    instruction_sections: [],
  }
  const screen = render(() => (
    <RecipeScaleControls
      class=""
      recipe={recipe}
      scale={rational(1n)}
      onScaleChange={() => {}}
      yieldIndex={0}
      onYieldIndexChange={(index) => chosen.push(index)}
    />
  ))
  expect(screen.queryByRole("group", { name: m.scale_controls_scale_by() })).toBeNull()
  const chooser = screen.getByRole("combobox", { name: m.scale_controls_scale_by() })
  expect(chooser.textContent).toContain("servings")

  fireEvent.click(chooser)
  const listbox = within(await within(document.body).findByRole("listbox"))
  expect(listbox.getAllByRole("option").map((option) => option.textContent)).toEqual([
    "servings",
    "skillet",
  ])
  fireEvent.click(listbox.getByRole("option", { name: "skillet" }))
  // Ark settles its machine on the next task.
  await new Promise((resolve) => setTimeout(resolve, 0))
  expect(chosen).toEqual([1])
})

test("the measurement chooser names the recipe's own measures as written", async () => {
  const recipe: Recipe = {
    schema_version: 1,
    id: "stock",
    title: "Stock",
    ingredient_sections: [
      {
        id: "main",
        ingredients: [
          {
            id: "water",
            name: "water",
            quantity: { kind: "simple", amount: { value: "500" }, unit: "volume.milliliter" },
          },
        ],
      },
    ],
    instruction_sections: [],
  }
  const screen = render(() => <RecipeScaleControls class="" recipe={recipe} />)
  const chooser = screen.getByRole("combobox", { name: m.scale_controls_measurements() })
  expect(chooser.textContent).toContain(m.recipe_article_metric_measures())

  fireEvent.click(chooser)
  const listbox = within(await within(document.body).findByRole("listbox"))
  expect(listbox.getAllByRole("option").map((option) => option.textContent)).toEqual([
    `${m.recipe_article_metric_measures()} ${m.scale_controls_as_written()}`,
    m.recipe_article_us_measures(),
    m.recipe_article_australian_measures(),
  ])
})

test("a yield range scales between the batch buttons with its noun after them", () => {
  const recipe: Recipe = {
    schema_version: 1,
    id: "panpepato",
    title: "Panpepato",
    yields: [{ quantity: { kind: "simple", amount: { min: "10", max: "12" } }, label: "servings" }],
    ingredient_sections: [],
    instruction_sections: [],
  }
  const screen = render(() => (
    <RecipeScaleControls
      class=""
      recipe={recipe}
      scale={rational(3n, 2n)}
      onScaleChange={() => {}}
    />
  ))
  const group = screen.getByRole("group", { name: m.scale_yield_group({ yieldLabel: "servings" }) })
  expect(group.textContent).toContain(m.scale_controls_makes())
  expect(group.textContent).toContain("15–18")
  expect(group.textContent?.trim().endsWith("servings")).toBe(true)
})
