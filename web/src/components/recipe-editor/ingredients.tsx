import { Plus } from "lucide-solid"
import { For, Show, createSignal, createUniqueId, untrack } from "solid-js"
import type { JSX } from "solid-js"
import { produce, type SetStoreFunction } from "solid-js/store"
import { css } from "styled-system/css"

import type { Recipe } from "@/api/client"
import type { IngredientConvention } from "@/api/ingredient-lines"
import type { components } from "@/api/schema"
import { IngredientChoice } from "@/components/ingredient-choice"
import { IngredientReadingContext } from "@/components/ingredient-reading"
import { hasGroupContent } from "@/components/recipe-editor/group-content"
import { EditorSectionHeader, editorSectionStyles } from "@/components/recipe-editor/section-header"
import { Button } from "@/components/ui/button"
import { createGroupedReorder, reorderRow } from "@/components/ui/reorder"
import { isolate } from "@/lib/direction"
import { removeAt } from "@/lib/lists"
import { formatNumber } from "@/lib/locale-format"
import { emptyIngredient, forgetIngredientUses, moveItem, newID } from "@/lib/recipe-draft"
import type { MeasurementStyle } from "@/lib/unit-choices"

import { m } from "../../lib/messages.ts"

type Ingredient = components["schemas"]["Ingredient"]

const styles = {
  ...editorSectionStyles,
  blockHeader: css({
    alignItems: "end",
    display: "flex",
    flexWrap: "wrap",
    gap: "2",
    justifyContent: "space-between",
  }),
}

export function RecipeIngredientsEditor(props: {
  draft: Recipe
  setDraft: SetStoreFunction<Recipe>
  style: MeasurementStyle
  convention: IngredientConvention
  onAnnounce: (message: string) => void
  onFocus: (id: string, control?: string) => void
  /** The recipe-wide choice for newly typed or edited ingredient lines. */
  headerExtra?: JSX.Element
}) {
  const headingID = createUniqueId()
  const [named, setNamed] = createSignal(
    new Set(
      untrack(() => props.draft.ingredient_sections ?? [])
        .filter((section) => section.title)
        .map((section) => section.id),
    ),
  )
  const revealName = (id: string) => {
    setNamed((current) => new Set([...current, id]))
    props.onFocus(id)
  }
  // Parsing can finish after a row moves. Match its original ID because
  // converting an ingredient to a choice gives it a new ID.
  const replaceIngredient = (id: string, next: Ingredient) => {
    const sections = props.draft.ingredient_sections ?? []
    for (const [group, section] of sections.entries()) {
      if (!(section.ingredients ?? []).some((item) => item.id === id)) continue
      props.setDraft("ingredient_sections", group, "ingredients", (items) =>
        (items ?? []).map((item) => (item.id === id ? next : item)),
      )
      return
    }
  }
  /** What a typed line is read with: the recipe's language, and its measures. */
  const reading = () => ({
    language: props.draft.language,
    sourceLocale: props.draft.source_locale,
    convention: props.convention || undefined,
  })
  const reorder = createGroupedReorder({
    groups: () =>
      (props.draft.ingredient_sections ?? []).map((section) => section.ingredients ?? []),
    setGroup: (group, ingredients) =>
      props.setDraft("ingredient_sections", group, "ingredients", ingredients),
    onMoved: (ingredient, to) => {
      props.onAnnounce(
        m.editor_ingredient_moved({
          name: ingredient.name || m.editor_ingredient_fallback(),
          position: formatNumber(to.index + 1),
        }),
      )
      props.onFocus(ingredient.id, "primary")
    },
  })
  return (
    <IngredientReadingContext.Provider value={reading}>
      <div class={styles.block}>
        <div class={styles.blockHeader}>
          <h2 id={headingID} class={styles.blockTitle}>
            {m.ingredients_ingredients()}
          </h2>
          {props.headerExtra}
        </div>
        <p class={css({ color: "fg.muted", fontSize: "xs", margin: "0" })}>
          {m.editor_measurements_scope()}
        </p>
        <Show when={(props.draft.ingredient_sections ?? []).length === 0}>
          <p class={css({ color: "fg.muted", fontSize: "sm", margin: "0" })}>
            {m.ingredients_no_ingredient_list_you_can_save_this_record_without_one()}
          </p>
        </Show>
        <For each={props.draft.ingredient_sections ?? []}>
          {(section, sectionIndex) => (
            <div
              class={styles.section}
              data-editor-kind="ingredient"
              data-editor-id={section.id}
              {...reorder.group(sectionIndex, () => section.ingredients?.length ?? 0)}
            >
              <EditorSectionHeader
                headingID={headingID}
                sectionID={section.id}
                index={sectionIndex()}
                count={props.draft.ingredient_sections?.length ?? 0}
                named={named().has(section.id)}
                title={section.title ?? ""}
                nameButtonLabel={m.editor_name_group()}
                inputLabel={m.ingredients_group_name()}
                inputPlaceholder={m.ingredients_group_name_such_as_dough()}
                moveUpLabel={m.ingredients_move_group_up({
                  value1: formatNumber(sectionIndex() + 1),
                })}
                moveDownLabel={m.ingredients_move_group_down({
                  value1: formatNumber(sectionIndex() + 1),
                })}
                removeLabel={m.ingredients_remove_group()}
                removeWarning={m.editor_remove_ingredient_group_warning()}
                hasContent={hasGroupContent(section.ingredients)}
                onRevealName={() => revealName(section.id)}
                onTitleChange={(title) =>
                  props.setDraft("ingredient_sections", sectionIndex(), "title", title)
                }
                onFocusFirstItem={() => {
                  const first = section.ingredients?.[0]
                  if (first) props.onFocus(first.id)
                }}
                onMove={(delta) => {
                  const position = untrack(sectionIndex) + delta
                  props.setDraft("ingredient_sections", (sections) =>
                    moveItem(sections ?? [], untrack(sectionIndex), position),
                  )
                  props.onAnnounce(m.editor_group_moved({ position: formatNumber(position + 1) }))
                  props.onFocus(section.id)
                }}
                onRemove={() => {
                  const initialSection = untrack(sectionIndex)
                  const sections = props.draft.ingredient_sections ?? []
                  const survivor = sections[initialSection + 1] ?? sections[initialSection - 1]
                  props.setDraft(
                    produce((draft) => {
                      forgetIngredientUses(draft, section.ingredients ?? [])
                      draft.ingredient_sections = removeAt(
                        draft.ingredient_sections ?? [],
                        initialSection,
                      )
                    }),
                  )
                  props.onAnnounce(
                    m.editor_group_removed({ position: formatNumber(initialSection + 1) }),
                  )
                  if (survivor) props.onFocus(survivor.id)
                  else queueMicrotask(() => document.getElementById("add-group")?.focus())
                }}
                onAnnounce={props.onAnnounce}
              />
              {/* Ingredient IDs preserve pending readings across row moves. */}
              <For each={(section.ingredients ?? []).map((item) => item.id)}>
                {(id, ingredientIndex) => {
                  const initial = untrack(() =>
                    section.ingredients!.find((item) => item.id === id)!,
                  )
                  const ingredient = () =>
                    section.ingredients?.find((item) => item.id === id) ?? initial
                  return (
                    <div
                      class={reorderRow}
                      {...reorder.row(
                        () => ({ group: sectionIndex(), index: ingredientIndex() }),
                        () => ingredient().id,
                      )}
                    >
                      <IngredientChoice
                        dragHandleProps={reorder.handle(
                          () => ({ group: sectionIndex(), index: ingredientIndex() }),
                          () => ingredient().id,
                        )}
                        onAnnounce={props.onAnnounce}
                        onFocus={props.onFocus}
                        ingredient={ingredient()}
                        position={ingredientIndex() + 1}
                        style={props.style}
                        first={
                          !reorder.canMoveBy(
                            { group: sectionIndex(), index: ingredientIndex() },
                            -1,
                          )
                        }
                        last={
                          !reorder.canMoveBy({ group: sectionIndex(), index: ingredientIndex() }, 1)
                        }
                        removable={(section.ingredients?.length ?? 0) > 1}
                        // Replace rather than merge, since reverting removes fields.
                        onChange={(next) => replaceIngredient(id, next)}
                        onMove={(offset) =>
                          reorder.moveBy(
                            { group: untrack(sectionIndex), index: ingredientIndex() },
                            offset,
                          )
                        }
                        onRemove={() => {
                          const position = ingredientIndex()
                          const items = section.ingredients ?? []
                          const survivor =
                            items[ingredientIndex() + 1] ?? items[ingredientIndex() - 1]
                          const removedName = ingredient().name || m.editor_ingredient_fallback()
                          props.setDraft(
                            produce((draft) => {
                              forgetIngredientUses(draft, [ingredient()])
                              const group = draft.ingredient_sections![sectionIndex()]!
                              group.ingredients = removeAt(group.ingredients ?? [], position)
                            }),
                          )
                          props.onAnnounce(
                            m.editor_ingredient_removed({ name: isolate(removedName) }),
                          )
                          if (survivor) props.onFocus(survivor.id)
                        }}
                      />
                    </div>
                  )
                }}
              </For>
              <div class={styles.inline}>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    const item = emptyIngredient()
                    props.setDraft(
                      "ingredient_sections",
                      sectionIndex(),
                      "ingredients",
                      (current) => [...(current ?? []), item],
                    )
                    props.onAnnounce(m.ingredients_added_ingredient())
                    props.onFocus(item.id)
                  }}
                  title={m.editor_add_row_shortcut()}
                  aria-keyshortcuts="Control+Enter Meta+Enter"
                >
                  <Plus aria-hidden="true" size={14} />
                  {m.ingredients_ingredient()}
                </Button>
              </div>
            </div>
          )}
        </For>
        <div class={styles.inline}>
          <Button
            size="sm"
            variant="plain"
            id="add-group"
            onClick={() => {
              const section = { id: newID("s"), title: "", ingredients: [emptyIngredient()] }
              props.setDraft("ingredient_sections", (sections) => [...(sections ?? []), section])
              props.onAnnounce(m.ingredients_added_group())
              props.onFocus(
                (props.draft.ingredient_sections?.length ?? 0) === 1
                  ? section.ingredients[0].id
                  : section.id,
              )
            }}
          >
            <Plus aria-hidden="true" size={14} />{" "}
            {(props.draft.ingredient_sections?.length ?? 0) === 0
              ? m.ingredients_ingredient()
              : m.ingredients_ingredient_group()}
          </Button>
        </div>
      </div>
    </IngredientReadingContext.Provider>
  )
}
