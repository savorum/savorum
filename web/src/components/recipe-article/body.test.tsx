import { cleanup, fireEvent, render } from "@solidjs/testing-library"
import { afterEach, expect, test, vi } from "vitest"

import type { Recipe } from "@/api/client"
import { RecipeArticle } from "@/components/recipe-article"

vi.mock("@tanstack/solid-router", () => ({
  useRouterState: () => () => "",
}))

afterEach(cleanup)

test("step and gallery images use responsive reader/card sources and fall back cleanly", () => {
  const stepDigest = "a".repeat(64)
  const galleryDigest = "b".repeat(64)
  const recipe: Recipe = {
    id: "scotcharoos",
    schema_version: 1,
    title: "Scotcharoos",
    assets: [
      {
        id: "step-1-photo",
        path: "assets/step-1.jpg",
        media_type: "image/jpeg",
        sha256: stepDigest,
        size: 1024,
        alt: "Melting butterscotch chips",
        caption: "Stir until smooth.",
      },
      {
        id: "gallery-photo",
        path: "assets/gallery.jpg",
        media_type: "image/jpeg",
        sha256: galleryDigest,
        size: 1024,
        alt: "Cut scotcharoos on a plate",
      },
    ],
    image_refs: ["gallery-photo"],
    ingredient_sections: [
      { id: "main", ingredients: [{ id: "chips", name: "butterscotch chips" }] },
    ],
    instruction_sections: [
      {
        id: "method",
        steps: [
          {
            id: "melt",
            text: "Melt the butterscotch chips.",
            image_refs: ["step-1-photo"],
          },
        ],
      },
    ],
  }

  const view = render(() => <RecipeArticle recipe={recipe} entryID="scotcharoos" />)

  const stepImg = view.getByAltText("Melting butterscotch chips") as HTMLImageElement
  expect(stepImg.getAttribute("src")).toBe(
    `/api/v1/recipes/scotcharoos/assets/sha256:${stepDigest}/derivatives/reader`,
  )
  expect(stepImg.getAttribute("srcset")).toBe(
    `/api/v1/recipes/scotcharoos/assets/sha256:${stepDigest}/derivatives/card 640w, /api/v1/recipes/scotcharoos/assets/sha256:${stepDigest}/derivatives/reader 1600w`,
  )
  expect(stepImg.getAttribute("sizes")).toBe("(min-width: 48rem) 44rem, 100vw")
  expect(view.getByText("Stir until smooth.")).toBeTruthy()

  fireEvent.error(stepImg)
  expect(stepImg.getAttribute("src")).toBe(
    `/api/v1/recipes/scotcharoos/assets/sha256:${stepDigest}`,
  )
  expect(stepImg.hasAttribute("srcset")).toBe(false)

  const galleryImg = view.getByAltText("Cut scotcharoos on a plate") as HTMLImageElement
  expect(galleryImg.getAttribute("src")).toBe(
    `/api/v1/recipes/scotcharoos/assets/sha256:${galleryDigest}/derivatives/reader`,
  )
  expect(galleryImg.getAttribute("srcset")).toBe(
    `/api/v1/recipes/scotcharoos/assets/sha256:${galleryDigest}/derivatives/card 640w, /api/v1/recipes/scotcharoos/assets/sha256:${galleryDigest}/derivatives/reader 1600w`,
  )
})
