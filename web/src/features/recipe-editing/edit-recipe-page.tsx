import { Show, untrack } from "solid-js"
import { css, cx } from "styled-system/css"
import { pageShell } from "styled-system/recipes"

import type { Recipe } from "@/api/client"
import { RecipeEditor } from "@/components/recipe-editor"
import { Loading, ResourceState } from "@/components/status"
import { usePageTitle } from "@/lib/page-title"

import { m } from "../../lib/messages.ts"
import { createEditSession } from "./edit-session"
import { RecoveredDraft } from "./recovered-draft"
import { UnsavedRecipe } from "./unsaved-recipe"

const layout = pageShell({ width: "form" })

const styles = {
  title: cx(layout.title, css({ fontSize: { base: "3xl", md: "4xl" }, marginBottom: "7" })),
}

/** Each recipe opens in its own edit session, so moving to another recipe closes the last one. */
export function EditRecipePage(props: { recipeID: () => string; onReturn: () => void }) {
  return (
    <Show when={props.recipeID()} keyed>
      {(recipeID) => <RecipeEditSession recipeID={recipeID} onReturn={() => props.onReturn()} />}
    </Show>
  )
}

function RecipeEditSession(props: { recipeID: string; onReturn: () => void }) {
  const session = createEditSession(untrack(() => props.recipeID))
  usePageTitle(() =>
    session.entry.error || !session.entry.latest
      ? undefined
      : m.page_title_editing({ name: session.entry.latest.value.recipe.title }),
  )

  const submit = async (recipe: Recipe) => {
    if ((await session.save(recipe)) === "saved") props.onReturn()
  }

  return (
    <main class={layout.page}>
      <UnsavedRecipe dirty={session.dirty()} onDiscard={() => session.recovery.forget()} />
      <h1 class={styles.title} tabIndex={-1}>
        {" "}
        {m.edit_recipe_page_edit_recipe()}{" "}
      </h1>
      <RecoveredDraft
        recovery={session.recovery}
        onRestore={() => session.restore()}
        onDiscard={() => session.recovery.forget()}
      />
      <ResourceState
        resource={session.entry}
        loading={<Loading>{m.recipe_loading()}</Loading>}
        fallback={m.recipes_the_recipe_could_not_be_loaded()}
        onRetry={() => session.retry()}
      >
        {(loaded) => (
          <Show when={session.draft()} keyed>
            {(draft) => (
              <RecipeEditor
                draft={draft}
                readings={session.readings}
                onDirtyChange={session.setDirty}
                onDraftChange={(recipe) =>
                  recipe ? session.recovery.remember(recipe) : session.recovery.revert()
                }
                entryID={loaded().value.id}
                submitLabel={m.common_save_changes()}
                pending={session.pending()}
                error={session.error()}
                onSubmit={(recipe) => void submit(recipe)}
                onCancel={() => props.onReturn()}
                onReload={() => session.reload()}
              />
            )}
          </Show>
        )}
      </ResourceState>
    </main>
  )
}
