vi.mock("@/api/selections", () => ({
  suggestBooks: vi.fn(async () => ({ items: [], has_more: false, limit: 10, offset: 0 })),
  lookupBooks: vi.fn(async () => ({ items: [], unresolved_ids: [] })),
}))
vi.mock("@/api/capabilities", () => ({
  capabilities: () => ({
    importers: [
      { id: "paprika", name: "Paprika" },
      { id: "mela", name: "Mela" },
      { id: "mealie", name: "Mealie" },
      { id: "tandoor", name: "Tandoor Recipes" },
      { id: "cookbookmanager-yaml", name: "CookbookManager.com" },
      { id: "crouton", name: "Crouton" },
      { id: "recipekeeper", name: "RecipeKeeper" },
      { id: "sref", name: "SREF" },
    ],
  }),
}))
import { cleanup, fireEvent, render } from "@solidjs/testing-library"
import type { JSX } from "solid-js"
import { afterEach, expect, test, vi } from "vitest"

import { listBooks } from "@/api/books"
import type { RecipeSummary } from "@/api/client"
import { listFacets, listTags } from "@/api/organization"
import { listRecipes, listSavedViewRecipes } from "@/api/recipes"
import { listSavedViews } from "@/api/saved-views"
import { setAccount } from "@/features/account/account-state"

import { createLibraryQuery } from "./create-library-query"
import { createLibrarySelection } from "./create-library-selection"
import { LibraryResults, type StartChoices } from "./library-results"
import { type LibrarySearch } from "./library-search"

vi.mock("@tanstack/solid-router", () => ({
  Link: (props: { to: string; class?: string; children?: JSX.Element }) => (
    <a href={props.to} class={props.class}>
      {props.children}
    </a>
  ),
  useLocation: () => () => ({ href: "/", state: {} }),
}))
vi.mock("@/api/books")
vi.mock("@/api/organization")
vi.mock("@/api/recipes")
vi.mock("@/api/saved-views")

afterEach(() => {
  cleanup()
  localStorage.clear()
  setAccount(undefined)
})

type RecipePage = {
  items: RecipeSummary[]
  total: number
  limit: number
  offset: number
}

const emptyPage: RecipePage = { items: [], total: 0, limit: 36, offset: 0 }

function results(search: LibrarySearch, page?: Promise<RecipePage>) {
  const update = vi.fn()
  const start: StartChoices = {
    busy: false,
    onFiles: vi.fn(),
    onURL: vi.fn(),
    onText: vi.fn(),
  }
  vi.mocked(listRecipes).mockImplementation(() => page ?? Promise.resolve(emptyPage))
  vi.mocked(listSavedViewRecipes).mockResolvedValue(emptyPage)
  vi.mocked(listSavedViews).mockResolvedValue([])
  vi.mocked(listTags).mockResolvedValue([])
  vi.mocked(listFacets).mockResolvedValue([])
  vi.mocked(listBooks).mockResolvedValue([])

  const screen = render(() => {
    const query = createLibraryQuery(() => search, update)
    const selection = createLibrarySelection(query)
    return <LibraryResults query={query} selection={selection} update={update} start={start} />
  })
  return { ...screen, update, start }
}

test("an empty library guides migration from another app and offers single-recipe entry points", async () => {
  const screen = results({})
  expect(await screen.findByRole("heading", { level: 1, name: "Bring your recipes" })).toBeTruthy()
  expect(screen.getByRole("heading", { level: 2, name: "Moving from another app?" })).toBeTruthy()

  const appGroup = screen.getByRole("group", { name: "Moving from another app?" })
  const initialApps = appGroup.querySelectorAll("button[aria-pressed]")
  expect(initialApps).toHaveLength(4)
  const firstApp = initialApps[0] as HTMLButtonElement
  expect(firstApp.getAttribute("aria-pressed")).toBe("false")

  fireEvent.click(screen.getByRole("button", { name: "More apps" }))
  expect(appGroup.querySelectorAll("button[aria-pressed]").length).toBeGreaterThan(4)

  expect(screen.getByRole("button", { name: "Import existing recipes" })).toBeTruthy()
  const write = (await screen.findByRole("link", { name: "Write one" })) as HTMLAnchorElement
  expect(write.getAttribute("href")).toBe("/recipes/new")
  expect(screen.getByRole("button", { name: "Save from a website" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Paste recipe text" })).toBeTruthy()
  // No sample recipes, no tour, and nothing to configure before starting.
  expect(screen.queryByRole("button", { name: "Show all recipes" })).toBeNull()

  fireEvent.click(firstApp)
  expect(firstApp.getAttribute("aria-pressed")).toBe("true")
  const importFromApp = screen.getByRole("button", {
    name: `Import from ${firstApp.textContent?.trim()}`,
  })
  fireEvent.click(importFromApp)
  expect(screen.start.onFiles).toHaveBeenCalledTimes(1)

  fireEvent.click(screen.getByRole("button", { name: "Clear" }))
  expect(firstApp.getAttribute("aria-pressed")).toBe("false")
  expect(screen.getByRole("button", { name: "Import existing recipes" })).toBeTruthy()
})

test("a failed load clears after retry", async () => {
  const screen = results({}, Promise.reject(new Error("Savorum could not be reached.")))
  await screen.findByRole("alert")
  vi.mocked(listRecipes).mockResolvedValue(emptyPage)
  fireEvent.click(screen.getByRole("button", { name: "Try again" }))
  expect(await screen.findByText("Bring your recipes")).toBeTruthy()
  expect(screen.queryByRole("alert")).toBeNull()
})

test("a search that matches nothing offers the whole library rather than a beginning", async () => {
  const screen = results({ q: "zzz" })
  expect(await screen.findByText("Nothing matches that search.")).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Bring your recipes" })).toBeNull()
  fireEvent.click(await screen.findByRole("button", { name: "Show all recipes" }))
  expect(screen.update).toHaveBeenCalledWith(
    expect.objectContaining({ q: undefined, view: undefined, sort: undefined, tags: undefined }),
  )
})
