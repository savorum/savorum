import { createEffect, createResource, createSignal, on, onCleanup, untrack } from "solid-js"

import type { Recipe } from "@/api/client"
import { getRecipe, updateRecipe } from "@/api/recipes"
import { createLineReadings } from "@/lib/line-readings"
import { settled } from "@/lib/settled"
import { type TrackedDraft, createTrackedDraft } from "@/lib/tracked-draft"

import { createDraftRecovery } from "./create-draft-recovery"
import { checkRecipeEditingScope, recipeEditingScope } from "./editing-scope"

export class StaleSessionError extends Error {
  constructor() {
    super("edit session closed")
    this.name = "StaleSessionError"
  }
}

/** A `kept` save preserves edits made during the request and uses the response as their baseline. */
export type SaveOutcome = "saved" | "kept" | "failed"

/** Disposing the reactive owner aborts requests and discards late responses. */
export function createEditSession(recipeID: string) {
  const controller = new AbortController()
  const { signal } = controller
  onCleanup(() => controller.abort())

  const scope = recipeEditingScope()
  const readings = createLineReadings()
  const recovery = createDraftRecovery(() => recipeID)

  const accept = async <T>(request: Promise<T>): Promise<T> => {
    let value: T
    try {
      value = await request
    } catch (failure) {
      throw signal.aborted ? new StaleSessionError() : failure
    }
    if (signal.aborted) throw new StaleSessionError()
    return value
  }

  const [entry, { refetch }] = createResource(() => accept(getRecipe(recipeID, signal)))
  const [revision, setRevision] = createSignal<number>()
  const [draft, setDraft] = createSignal<TrackedDraft<Recipe>>()
  const [dirty, setDirty] = createSignal(false)
  const [pending, setPending] = createSignal(false)
  const [error, setError] = createSignal<unknown>()

  createEffect(
    on(
      () => settled(entry),
      (loaded) => {
        if (!loaded) return
        setRevision(loaded.revision)
        setDraft(createTrackedDraft(loaded.value.recipe))
        recovery.offer(loaded.value.recipe)
      },
    ),
  )

  const restore = () => {
    const recovered = recovery.restore()
    const loaded = untrack(() => settled(entry))
    if (recovered && loaded) setDraft(createTrackedDraft(recovered, loaded.value.recipe))
  }

  const reload = () => {
    recovery.forget()
    setDirty(false)
    setError(undefined)
    void refetch()
  }

  const save = async (recipe: Recipe): Promise<SaveOutcome> => {
    const sent = untrack(draft)
    const expected = untrack(revision)
    if (signal.aborted || untrack(pending) || !sent || expected === undefined) return "failed"
    const edits = sent.edits()
    setPending(true)
    setError(undefined)
    try {
      const libraryID = await accept(checkRecipeEditingScope(scope, signal))
      const saved = await accept(updateRecipe(recipeID, expected, recipe, { libraryID }, signal))
      setRevision(saved.revision)
      const current = untrack(draft)
      if (current !== sent || sent.edits() !== edits) {
        current?.rebase(saved.value.recipe)
        if (current?.changed()) return "kept"
      }
      setDirty(false)
      recovery.forget()
      return "saved"
    } catch (failure) {
      if (!(failure instanceof StaleSessionError)) setError(failure)
      return "failed"
    } finally {
      if (!signal.aborted) setPending(false)
    }
  }

  return {
    recipeID,
    scope,
    signal,
    readings,
    recovery,
    entry,
    revision,
    draft,
    dirty,
    setDirty,
    pending,
    error,
    restore,
    reload,
    save,
    retry: () => void refetch(),
  }
}

export type EditSession = ReturnType<typeof createEditSession>
