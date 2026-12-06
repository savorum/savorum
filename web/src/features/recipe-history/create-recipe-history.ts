import { createResource } from "solid-js"

import { listImportEvents } from "@/api/import-history"
import {
  getRecipe,
  getRevision,
  listRecipeSources,
  listRevisions,
  restoreRevision,
} from "@/api/recipes"
import { createRevisionHistory } from "@/lib/create-revision-history"

export type CreateRecipeHistoryOptions = { recipeId: () => string; onRestored: () => void }
export function createRecipeHistory(props: CreateRecipeHistoryOptions) {
  const {
    item: entry,
    refetchItem: refetchEntry,
    ...history
  } = createRevisionHistory({
    id: () => props.recipeId(),
    getItem: getRecipe,
    listVersions: listRevisions,
    getRevision,
    restoreRevision,
    onRestored: () => props.onRestored(),
  })
  const [importEvents, { refetch: refetchImportEvents }] = createResource(
    () => props.recipeId(),
    listImportEvents,
  )
  const [sources] = createResource(
    () =>
      history.selected() ? { id: props.recipeId(), revision: history.selected()! } : undefined,
    (request) => listRecipeSources(request.id, request.revision),
  )

  return {
    entry,
    refetchEntry,
    ...history,
    importEvents,
    refetchImportEvents,
    sources,
  }
}
