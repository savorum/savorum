import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library"
import { Show, createSignal } from "solid-js"
import { afterEach, expect, test, vi } from "vitest"

import type { Recipe } from "@/api/client"
import { getRecipe, updateRecipe } from "@/api/recipes"
import type { RecipeEditorProps } from "@/components/recipe-editor"
import { deferred } from "@/test/import-fixtures"

import { EditRecipePage } from "./edit-recipe-page"
const { recovery } = vi.hoisted(() => ({
  recovery: {
    offer: vi.fn(),
    restore: vi.fn(),
    forget: vi.fn(),
    remember: vi.fn(),
    revert: vi.fn(),
  },
}))
vi.mock("@/api/recipes")
vi.mock("./create-draft-recovery", () => ({ createDraftRecovery: () => recovery }))
vi.mock("./editing-scope", () => ({
  recipeEditingScope: () => ({}),
  checkRecipeEditingScope: async () => "default",
}))
vi.mock("./unsaved-recipe", () => ({ UnsavedRecipe: () => null }))
vi.mock("./recovered-draft", () => ({
  RecoveredDraft: (props: { onRestore: () => void }) => (
    <button onClick={() => props.onRestore()}>Restore</button>
  ),
}))
vi.mock("@/components/recipe-editor", () => ({
  RecipeEditor: (props: RecipeEditorProps) => (
    <>
      <span>{props.draft.value.title}</span>
      <Show when={props.error}>
        <p role="alert">Refused</p>
      </Show>
      <button onClick={() => props.onSubmit(props.draft.value)}>Save</button>
      <button onClick={() => props.draft.set("title", "Typed")}>Type</button>
      <button onClick={() => props.onReload?.()}>Reload</button>
    </>
  ),
}))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

type Loaded = Awaited<ReturnType<typeof getRecipe>>

function loaded(id: string, title: string, revision: number): Loaded {
  const recipe: Recipe = {
    id,
    schema_version: 1,
    title,
    ingredient_sections: [],
    instruction_sections: [],
  }
  return {
    value: { id, recipe, revision, created_at: "", updated_at: "", time_summary: {} },
    revision,
  } as Loaded
}

/** A request that fails the way `fetch` does when its signal is aborted. */
function abortable<T>(signal: AbortSignal | undefined, pending: Promise<T>): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")))
    pending.then(resolve, reject)
  })
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

test("reloading a conflicted recovered draft replaces its contents before adopting the revision", async () => {
  const original = loaded("entry", "Original", 1)
  vi.mocked(getRecipe).mockResolvedValue(original)
  recovery.restore.mockReturnValue({ ...original.value.recipe, title: "Recovered" })
  vi.mocked(updateRecipe).mockRejectedValueOnce(new Error("conflict"))
  render(() => <EditRecipePage recipeID={() => "entry"} onReturn={() => {}} />)
  await screen.findByText("Original")
  fireEvent.click(screen.getByText("Restore"))
  await screen.findByText("Recovered")
  fireEvent.click(screen.getByText("Save"))
  await waitFor(() => expect(updateRecipe).toHaveBeenCalledTimes(1))
  vi.mocked(getRecipe).mockResolvedValue(loaded("entry", "Concurrent", 2))
  fireEvent.click(screen.getByText("Reload"))
  await screen.findByText("Concurrent")
  fireEvent.click(screen.getByText("Save"))
  await waitFor(() =>
    expect(updateRecipe).toHaveBeenLastCalledWith(
      "entry",
      2,
      expect.objectContaining({ title: "Concurrent" }),
      { libraryID: "default" },
      expect.any(AbortSignal),
    ),
  )
})

test("opening another recipe aborts the last session's load and ignores its answer", async () => {
  const first = deferred<Loaded>()
  vi.mocked(getRecipe).mockImplementation((id, signal) =>
    id === "first" ? abortable(signal, first.promise) : Promise.resolve(loaded(id, "Second", 1)),
  )
  const [recipeID, setRecipeID] = createSignal("first")
  render(() => <EditRecipePage recipeID={recipeID} onReturn={() => {}} />)
  await waitFor(() => expect(getRecipe).toHaveBeenCalledWith("first", expect.any(AbortSignal)))
  const signal = vi.mocked(getRecipe).mock.calls[0]![1]!
  setRecipeID("second")
  expect(signal.aborted).toBe(true)
  await screen.findByText("Second")
  first.resolve(loaded("first", "First", 1))
  await settle()
  expect(screen.queryByText("First")).toBeNull()
  expect(screen.queryByRole("alert")).toBeNull()
})

test("a save answered after its session closed neither returns nor reports", async () => {
  const onReturn = vi.fn()
  const firstSave = deferred<Loaded>()
  vi.mocked(getRecipe).mockImplementation(async (id) =>
    loaded(id, id === "first" ? "First" : "Second", 3),
  )
  // The first answer arrives even though its request was aborted.
  vi.mocked(updateRecipe).mockImplementation(async (id, _revision, recipe) =>
    id === "first" ? firstSave.promise : loaded(id, recipe.title, 4),
  )
  const [recipeID, setRecipeID] = createSignal("first")
  render(() => <EditRecipePage recipeID={recipeID} onReturn={onReturn} />)
  await screen.findByText("First")
  fireEvent.click(screen.getByText("Save"))
  await waitFor(() => expect(updateRecipe).toHaveBeenCalledTimes(1))
  const signal = vi.mocked(updateRecipe).mock.calls[0]![4]!
  setRecipeID("second")
  expect(signal.aborted).toBe(true)
  await screen.findByText("Second")
  firstSave.resolve(loaded("first", "First", 4))
  await settle()
  expect(onReturn).not.toHaveBeenCalled()
  expect(screen.queryByRole("alert")).toBeNull()
  fireEvent.click(screen.getByText("Save"))
  await waitFor(() => expect(onReturn).toHaveBeenCalledTimes(1))
  expect(updateRecipe).toHaveBeenLastCalledWith(
    "second",
    3,
    expect.objectContaining({ title: "Second" }),
    { libraryID: "default" },
    expect.any(AbortSignal),
  )
})

test("edits made while a save is out stay in the form against the new revision", async () => {
  const onReturn = vi.fn()
  const save = deferred<Loaded>()
  vi.mocked(getRecipe).mockResolvedValue(loaded("entry", "Original", 1))
  vi.mocked(updateRecipe).mockReturnValueOnce(save.promise)
  render(() => <EditRecipePage recipeID={() => "entry"} onReturn={onReturn} />)
  await screen.findByText("Original")
  fireEvent.click(screen.getByText("Save"))
  await waitFor(() => expect(updateRecipe).toHaveBeenCalledTimes(1))
  fireEvent.click(screen.getByText("Type"))
  save.resolve(loaded("entry", "Original", 2))
  await settle()
  expect(onReturn).not.toHaveBeenCalled()
  expect(screen.getByText("Typed")).toBeTruthy()
  vi.mocked(updateRecipe).mockResolvedValueOnce(loaded("entry", "Typed", 3))
  fireEvent.click(screen.getByText("Save"))
  await waitFor(() => expect(onReturn).toHaveBeenCalledTimes(1))
  expect(updateRecipe).toHaveBeenLastCalledWith(
    "entry",
    2,
    expect.objectContaining({ title: "Typed" }),
    { libraryID: "default" },
    expect.any(AbortSignal),
  )
  expect(recovery.forget).toHaveBeenCalledTimes(1)
})
