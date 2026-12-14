import { Check, X } from "lucide-solid"
import { For, Show, createMemo } from "solid-js"
import { css } from "styled-system/css"

import type { ImportPreviewItem, StepAmountReview } from "@/api/import-previews"
import { Select } from "@/components/ui/select"
import { contentAttributes, isolate } from "@/lib/direction"
import { formatList, formatNumber } from "@/lib/locale-format"
import { m } from "@/lib/messages"

interface RecipeIngredientOption {
  id: string
  label: string
}

function recipeIngredients(item: ImportPreviewItem): RecipeIngredientOption[] {
  const options: RecipeIngredientOption[] = []
  const seen = new Set<string>()
  const add = (id?: string, name?: string, sourceText?: string) => {
    if (!id || seen.has(id)) return
    const label = (name?.trim() || sourceText?.trim() || "").replace(/\s+/g, " ")
    if (!label) return
    seen.add(id)
    options.push({ id, label })
  }
  for (const section of item.document?.ingredient_sections ?? []) {
    for (const ingredient of section.ingredients ?? []) {
      add(ingredient.id, ingredient.name, ingredient.source_text)
      for (const branch of ingredient.alternatives ?? []) {
        add(branch.id, branch.name, branch.source_text)
      }
    }
  }
  return options
}

function StepRow(props: {
  review: StepAmountReview
  language?: string
  ingredients: readonly RecipeIngredientOption[]
  byID: ReadonlyMap<string, string>
  disabled: boolean
  onUpdate: (refs: string[]) => void
}) {
  const selected = () => props.review.ingredient_refs ?? []
  const remaining = createMemo(() => {
    const picked = new Set(selected())
    return props.ingredients
      .filter((option) => !picked.has(option.id))
      .map((option) => ({ value: option.id, label: option.label }))
  })
  const stepLabel = () =>
    [
      props.review.section_title ? isolate(props.review.section_title) : "",
      m.common_step_number({ value1: formatNumber(props.review.step_number) }),
      formatList(props.review.amounts.map((amount) => isolate(amount))),
    ]
      .filter(Boolean)
      .join(` ${m.common_dot_separator()} `)

  return (
    <li class={styles.row}>
      <div class={styles.rowHead}>
        <span class={styles.stepLabel}>{stepLabel()}</span>
        <Show when={props.review.resolved}>
          <span class={styles.resolved} aria-label={m.cooking_step_completed()}>
            <Check aria-hidden="true" size={14} />
          </span>
        </Show>
      </div>
      <p class={styles.stepText} {...contentAttributes(props.language)}>
        {props.review.text}
      </p>
      <div class={styles.controls}>
        <For each={selected()}>
          {(ref) => {
            const label = () => props.byID.get(ref) ?? ref
            return (
              <span class={styles.chip}>
                <span {...contentAttributes(props.language)}>{label()}</span>
                <button
                  type="button"
                  class={styles.chipRemove}
                  disabled={props.disabled}
                  aria-label={`${m.ingredient_row_remove()} ${label()}`}
                  onClick={() => props.onUpdate(selected().filter((id) => id !== ref))}
                >
                  <X aria-hidden="true" size={12} />
                </button>
              </span>
            )
          }}
        </For>
        <Show when={remaining().length > 0}>
          <Select
            size="sm"
            quiet
            class={styles.picker}
            disabled={props.disabled}
            aria-label={`${m.step_details_ingredients_used_in_this_step()} ${m.common_dot_separator()} ${m.common_step_number({ value1: formatNumber(props.review.step_number) })}`}
            placeholder={m.body_ingredients()}
            value=""
            onValueChange={(value) => {
              if (!value) return
              props.onUpdate([...selected(), value])
            }}
            items={remaining()}
          />
        </Show>
      </div>
    </li>
  )
}

/**
 * Lets a reviewer populate step.ingredient_uses for steps whose prose amounts
 * cannot be grounded without explicit ingredient links.
 */
export function StepIngredientReview(props: {
  item: ImportPreviewItem
  busy: boolean
  onUpdate: (stepID: string, ingredientRefs: string[]) => void
}) {
  const reviews = () => props.item.step_amount_reviews ?? []
  const ingredients = createMemo(() => recipeIngredients(props.item))
  const byID = createMemo(
    () => new Map(ingredients().map((option) => [option.id, option.label] as const)),
  )

  return (
    <Show when={reviews().length > 0 && ingredients().length > 0}>
      <section class={styles.panel} aria-label={m.step_details_ingredients_used_in_this_step()}>
        <h3 class={styles.title}>{m.step_details_ingredients_used_in_this_step()}</h3>
        <ul class={styles.list}>
          <For each={reviews()}>
            {(review) => (
              <StepRow
                review={review}
                language={props.item.document?.language}
                ingredients={ingredients()}
                byID={byID()}
                disabled={props.busy}
                onUpdate={(refs) => props.onUpdate(review.step_id, refs)}
              />
            )}
          </For>
        </ul>
      </section>
    </Show>
  )
}

const styles = {
  panel: css({
    background: "bg.subtle",
    borderColor: "border.default",
    borderRadius: "l2",
    borderWidth: "1px",
    display: "grid",
    gap: "3",
    padding: "4",
  }),
  title: css({
    color: "fg.default",
    fontFamily: "body",
    fontSize: "sm",
    fontWeight: "semibold",
    margin: "0",
  }),
  list: css({
    display: "grid",
    gap: "3",
    listStyle: "none",
    margin: "0",
    padding: "0",
  }),
  row: css({
    borderTopColor: "border.subtle",
    borderTopWidth: "1px",
    display: "grid",
    gap: "1.5",
    paddingTop: "3",
    _first: { borderTopWidth: "0", paddingTop: "0" },
  }),
  rowHead: css({
    alignItems: "center",
    display: "flex",
    gap: "2",
    justifyContent: "space-between",
  }),
  stepLabel: css({
    color: "fg.default",
    fontSize: "xs",
    fontVariantNumeric: "lining-nums tabular-nums",
    fontWeight: "semibold",
  }),
  resolved: css({
    alignItems: "center",
    color: "accent.default",
    display: "inline-flex",
  }),
  stepText: css({
    color: "fg.muted",
    fontSize: "xs",
    lineClamp: "2",
    lineHeight: "1.5",
    margin: "0",
    overflowWrap: "anywhere",
  }),
  controls: css({
    alignItems: "center",
    display: "flex",
    flexWrap: "wrap",
    gap: "1.5",
    marginTop: "0.5",
  }),
  chip: css({
    alignItems: "center",
    background: "bg.canvas",
    borderColor: "border.default",
    borderRadius: "l1",
    borderWidth: "1px",
    color: "fg.default",
    display: "inline-flex",
    fontSize: "xs",
    gap: "1",
    paddingBlock: "0.5",
    paddingInlineEnd: "1",
    paddingInlineStart: "2",
  }),
  chipRemove: css({
    alignItems: "center",
    background: "transparent",
    borderRadius: "l1",
    borderWidth: "0",
    color: "fg.muted",
    cursor: "pointer",
    display: "inline-flex",
    justifyContent: "center",
    minHeight: "5",
    minWidth: "5",
    padding: "0",
    "@media (pointer: coarse)": { minHeight: "9", minWidth: "9" },
    _hover: { color: "fg.default" },
    _focusVisible: { outline: "2px solid", outlineColor: "accent.default", outlineOffset: "2px" },
    _disabled: { cursor: "not-allowed", opacity: "0.5" },
  }),
  picker: css({
    minWidth: "9rem",
    width: "auto",
  }),
}
