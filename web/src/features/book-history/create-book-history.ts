import { createResource } from "solid-js"

import { getBook, getBookRevision, listBookRevisions, restoreBookRevision } from "@/api/books"
import { type RecipeReference } from "@/api/client"
import { listRecipeReferences } from "@/api/recipes"
import { createRevisionHistory } from "@/lib/create-revision-history"
import { settled } from "@/lib/settled"

import { m } from "../../lib/messages.ts"
export type CreateBookHistoryOptions = { bookId: () => string; onRestored: () => void }
export function createBookHistory(props: CreateBookHistoryOptions) {
  const {
    item: book,
    refetchItem: refetchBook,
    ...history
  } = createRevisionHistory({
    id: () => props.bookId(),
    getItem: getBook,
    listVersions: listBookRevisions,
    getRevision: getBookRevision,
    restoreRevision: restoreBookRevision,
    onRestored: () => props.onRestored(),
  })
  const [recipes] = createResource(() => listRecipeReferences())

  const recipeTitle = (entryID: string) =>
    (settled(recipes) ?? []).find((candidate: RecipeReference) => candidate.id === entryID)
      ?.title ?? m.common_untitled_recipe()

  return {
    book,
    refetchBook,
    ...history,
    recipeTitle,
  }
}
