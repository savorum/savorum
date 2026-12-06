import { useRouterState } from "@tanstack/solid-router"
import { Info, RotateCcw } from "lucide-solid"
import { For, Show, createEffect, createMemo, createSignal, on, onCleanup } from "solid-js"
import { css } from "styled-system/css"
import { recipePage } from "styled-system/recipes"

import { type Recipe, type TimingAssertion, assetURL, fallbackToOriginalImage } from "@/api/client"
import type { components } from "@/api/schema"
import { Disclosure } from "@/components/ui/disclosure"
import { Popover } from "@/components/ui/popover"
import { formatSourceDate } from "@/lib/date-format"
import { formatNumber } from "@/lib/locale-format"
import {
  type Presentation,
  type StepAmountMap,
  asWritten,
  ingredientLine,
  ingredientUnit,
  projectStepText,
  stepAnchorID,
  stepAmountsActive,
  showQuantity,
  visibleStepTitle,
} from "@/lib/recipe-format"
import { timerEligible, timingsWorthStating } from "@/lib/timing"
import { timingIsNamed, timingLine } from "@/lib/timing-summary"

import { m } from "../../lib/messages.ts"
import { DependencyNote, RecipeClaims, RecipeNutrition } from "./facts"
import { IngredientAmount } from "./ingredient-amount"
import { MicrowaveTiming } from "./microwave-timing"
import { StepTimer } from "./step-timer"

type Step = components["schemas"]["Step"]
type RecipeLayout = ReturnType<typeof recipePage>

const styles = {
  visuallyHidden: css({ srOnly: true }),
  authoredText: css({ overflowWrap: "anywhere", whiteSpace: "pre-wrap" }),
  note: css({
    color: "fg.muted",
    display: "block",
    fontSize: "xs",
    marginTop: "0.5",
    overflowWrap: "anywhere",
    whiteSpace: "pre-wrap",
  }),
  stepMeta: css({
    color: "fg.muted",
    display: "block",
    // Interface-formatted facts, such as a temperature, keep their own order.
    unicodeBidi: "plaintext",
    fontFamily: "body",
    fontSize: "sm",
    marginTop: "1",
  }),
  stepTitle: css({
    display: "block",
    fontFamily: "body",
    fontSize: "sm",
    fontWeight: "semibold",
    marginBottom: "0.5",
    marginTop: "0",
  }),
  timers: css({
    // Top-aligned, so a microwave adjustment does not stretch its neighbours.
    alignItems: "flex-start",
    display: "flex",
    flexWrap: "wrap",
    gap: "2",
    marginTop: "2",
  }),
  stepImages: css({
    display: "grid",
    gap: "3",
    gridTemplateColumns: "repeat(auto-fit, minmax(12rem, 1fr))",
    marginTop: "3",
    maxWidth: "44rem",
  }),
  stepImageFigure: css({ margin: "0" }),
  stepImage: css({
    aspectRatio: "4 / 3",
    borderRadius: "l2",
    display: "block",
    maxHeight: "18rem",
    objectFit: "cover",
    width: "100%",
  }),
  stepImageCaption: css({
    color: "fg.muted",
    fontSize: "xs",
    marginTop: "1.5",
  }),
  notes: css({
    color: "fg.muted",
    fontSize: "sm",
    lineHeight: "1.65",
    marginTop: "8",
    maxWidth: "46rem",
  }),
  notesTitle: css({
    color: "fg.muted",
    fontSize: "xs",
    fontWeight: "semibold",
    margin: "0",
    marginBottom: "2",
  }),
  notesList: css({
    margin: "0",
    overflowWrap: "anywhere",
    paddingInlineStart: "4",
    whiteSpace: "pre-wrap",
  }),
  optional: css({
    color: "fg.muted",
    fontSize: "xs",
    fontStyle: "italic",
    marginInlineStart: "1.5",
  }),
  asWritten: css({
    color: "fg.muted",
    fontSize: "xs",
    alignItems: "center",
    background: "transparent",
    borderRadius: "l1",
    cursor: "pointer",
    display: "inline-flex",
    marginInlineStart: "1",
    minHeight: "6",
    minWidth: "6",
    justifyContent: "center",
    verticalAlign: "middle",
    "@media (pointer: coarse)": { minHeight: "11", minWidth: "11" },
    _hover: { color: "fg.default" },
    _focusVisible: { outline: "2px solid", outlineColor: "accent.default", outlineOffset: "2px" },
  }),
  // Between the branches of a choice, in the column the names are in.
  choiceJoiner: css({
    color: "fg.muted",
    fontSize: "sm",
    fontStyle: "italic",
    gridColumn: "2",
  }),
  choiceNote: css({
    color: "fg.muted",
    display: "block",
    fontSize: "sm",
    gridColumn: "2",
    overflowWrap: "anywhere",
    whiteSpace: "pre-wrap",
  }),
  choiceTail: css({ gridColumn: "2", "&:empty": { display: "none" } }),
  alternative: css({ color: "fg.muted" }),
  variantList: css({ display: "grid", gap: "3", listStyle: "none", margin: "0", padding: "0" }),
  variant: css({ display: "grid", gap: "1" }),
  variantTitle: css({ fontWeight: "semibold" }),
  variantText: css({ margin: "0", whiteSpace: "pre-wrap" }),
  endMatter: css({
    columnGap: "6",
    display: "grid",
    gridTemplateColumns: "repeat(2, max-content) minmax(0, 1fr)",
    marginTop: "8",
    maxWidth: "46rem",
    "&:has([data-part=trigger])": { borderTopColor: "border.subtle", borderTopWidth: "1px" },
    "& > aside, & [data-scope=collapsible][data-part=root]": { display: "contents" },
    "& [data-scope=collapsible][data-part=trigger]": { gridRow: "1", width: "auto" },
    "& [data-scope=collapsible][data-part=content]": { gridColumn: "1 / -1" },
  }),
  authoredMetadata: css({
    color: "fg.muted",
    fontSize: "xs",
    lineHeight: "1.55",
  }),
  authoredMetadataList: css({
    display: "grid",
    gap: "1",
    gridTemplateColumns: "max-content minmax(0, 1fr)",
    margin: "0",
  }),
  authoredMetadataTerm: css({ fontWeight: "semibold" }),
  authoredMetadataValue: css({ margin: "0" }),
  equipmentList: css({ display: "grid", gap: "2", listStyle: "none", margin: "0", padding: "0" }),
  equipmentNote: css({
    color: "fg.muted",
    display: "block",
    fontSize: "xs",
    overflowWrap: "anywhere",
    whiteSpace: "pre-wrap",
  }),
  methodHeader: css({
    alignItems: "center",
    display: "flex",
    gap: "2",
  }),
  stepOriginalToggle: css({
    alignItems: "center",
    background: "transparent",
    borderRadius: "l1",
    borderWidth: "0",
    color: "fg.muted",
    cursor: "pointer",
    display: "inline-flex",
    justifyContent: "center",
    minHeight: "6",
    minWidth: "6",
    padding: "1",
    transition: "color 150ms ease",
    "@media (pointer: coarse)": { minHeight: "10", minWidth: "10" },
    _hover: { color: "fg.default" },
    _focusVisible: { outline: "2px solid", outlineColor: "accent.default", outlineOffset: "2px" },
    "&[aria-pressed=true]": {
      color: "accent.default",
    },
  }),
  scaledStepAmount: css({
    fontVariantNumeric: "lining-nums tabular-nums",
    fontWeight: "medium",
    textDecorationLine: "underline",
    textDecorationStyle: "dotted",
    textDecorationColor: "border.default",
    textDecorationThickness: "1px",
    textUnderlineOffset: "0.2em",
  }),
}

function authoredMetadata(recipe: Recipe) {
  const entries: { label: string; value: string }[] = []
  const add = (label: string, values?: string[] | null) => {
    if (values?.length) entries.push({ label, value: values.join(", ") })
  }
  add(m.recipe_fields_categories(), recipe.categories)
  add(m.body_cooking_methods(), recipe.cooking_methods)
  add(m.recipe_fields_keywords(), recipe.keywords)
  if (recipe.published)
    entries.push({
      get label() {
        return m.body_published()
      },
      get value() {
        return formatSourceDate(recipe.published!)
      },
    })
  if (recipe.modified)
    entries.push({
      get label() {
        return m.body_source_updated()
      },
      get value() {
        return formatSourceDate(recipe.modified!)
      },
    })
  return entries
}

export function RecipeArticleBody(props: {
  sectionIDs?: { ingredients: string; instructions: string }
  recipe: Recipe
  entryID?: string
  stepAmounts?: StepAmountMap
  layout: RecipeLayout
  presentation: Presentation
  /** "auto" when the recipe's language is unknown, so each authored text finds its own direction. */
  textDir?: "auto"
  content?: { lang?: string; dir?: "ltr" | "rtl" }
}) {
  const [showOriginalSteps, setShowOriginalSteps] = createSignal(false)
  const canToggleStepAmounts = createMemo(() =>
    stepAmountsActive(props.stepAmounts, props.presentation),
  )
  createEffect(
    on(
      () => [props.recipe.id, canToggleStepAmounts()] as const,
      () => {
        setShowOriginalSteps(false)
      },
    ),
  )
  const assetByID = (id: string) => props.recipe.assets?.find((asset) => asset.id === id)
  const methodSections = createMemo(() => props.recipe.instruction_sections ?? [])
  const methodIsSectioned = createMemo(() => methodSections().length > 1)
  const phasesByStep = createMemo(() => {
    const byID = new Map(
      (props.recipe.times?.assertions ?? []).map((assertion) => [assertion.id, assertion]),
    )
    const matches = new Map<string, TimingAssertion[]>()
    for (const section of props.recipe.instruction_sections ?? [])
      for (const step of section.steps ?? [])
        for (const ref of step.timing_refs ?? []) {
          const assertion = byID.get(ref)
          if (assertion) matches.set(step.id, [...(matches.get(step.id) ?? []), assertion])
        }
    return matches
  })
  const timeableFor = (stepID: string) =>
    (phasesByStep().get(stepID) ?? []).filter((assertion) =>
      timerEligible(assertion, { stepAssociated: true }),
    )
  const factsFor = (step: Step) =>
    timingsWorthStating(phasesByStep().get(step.id) ?? [], timeableFor(step.id), step.text ?? "")
      .map(timingLine)
      .filter(Boolean)
      .join(" · ")

  const routeHash = useRouterState({
    select: (state) => state.location.hash,
  })
  createEffect(() => {
    const anchor = routeHash()
    if (!anchor || typeof document === "undefined") return
    let attempts = 0
    let pending: ReturnType<typeof setTimeout> | undefined
    const settle = () => {
      const step = document.getElementById(anchor)
      if (step) {
        step.scrollIntoView({ block: "start" })
        return
      }
      if (attempts++ < 30) pending = setTimeout(settle, 32)
    }
    settle()
    onCleanup(() => clearTimeout(pending))
  })

  const details = createMemo(() => authoredMetadata(props.recipe))
  const system = createMemo(() => props.presentation.system)

  return (
    <div class={props.layout.body} {...props.content}>
      <aside class={props.layout.ingredients}>
        <Show when={(props.recipe.ingredient_sections ?? []).length > 0}>
          <h2 id={props.sectionIDs?.ingredients} tabIndex={-1} class={props.layout.columnTitle}>
            {m.body_ingredients()}
          </h2>
        </Show>
        <For each={props.recipe.ingredient_sections ?? []}>
          {(section) => (
            <section class={props.layout.ingredientSection}>
              <Show when={section.title}>
                <h3 class={props.layout.sectionTitle} dir={props.textDir}>
                  {section.title}
                </h3>
              </Show>
              <ul class={props.layout.ingredientList} role="list">
                <For each={section.ingredients ?? []}>
                  {(ingredient) => {
                    const [unit, setUnit] = createSignal<string>()
                    createEffect(on(system, () => setUnit(undefined), { defer: true }))
                    const line = () =>
                      ingredientLine(ingredient, { ...props.presentation, unit: unit() })
                    const choice = () => line().choice
                    // The amount column carries the amount when the branches share one.
                    const stacked = () => {
                      const shown = choice()
                      return shown && !shown.sharedAmount ? shown : undefined
                    }
                    const anchors = (
                      <For each={ingredient.alternatives ?? []}>
                        {(branch) => <span id={`ingredient-${branch.id}`} aria-hidden="true" />}
                      </For>
                    )
                    const extras = (
                      <>
                        <Show when={ingredient.recipe}>
                          {(dependency) => <DependencyNote dependency={dependency()} />}
                        </Show>
                        {/* Optionality belongs to the occurrence, not the ingredient. */}
                        <Show when={ingredient.optional}>
                          <span class={styles.optional}>{m.body_optional()}</span>
                        </Show>
                        <Show when={line().keptAmount || line().keptWording}>
                          <Popover
                            title={
                              line().keptAmount
                                ? m.body_amount_as_written()
                                : m.body_wording_as_written()
                            }
                            trigger={(trigger) => (
                              <button
                                {...trigger()}
                                type="button"
                                class={styles.asWritten}
                                aria-label={
                                  line().keptAmount
                                    ? m.body_amount_as_written_hint()
                                    : m.body_wording_as_written_hint()
                                }
                              >
                                <Info aria-hidden="true" size={14} />
                              </button>
                            )}
                          >
                            <p>
                              {line().keptAmount
                                ? m.body_amount_as_written_hint()
                                : m.body_wording_as_written_hint()}
                            </p>
                          </Popover>
                        </Show>
                      </>
                    )
                    return (
                      <li class={props.layout.ingredient} id={`ingredient-${ingredient.id}`}>
                        <Show
                          when={stacked()}
                          fallback={
                            <>
                              <span
                                class={props.layout.amount}
                                data-empty={line().amount ? undefined : "true"}
                              >
                                <IngredientAmount
                                  amount={`${line().approximate ? "≈ " : ""}${line().amount}`}
                                  options={line().amountOptions?.map((option, index) =>
                                    index === 0 && line().approximate ? `≈ ${option}` : option,
                                  )}
                                  name={ingredient.name || line().text}
                                  sourceUnit={ingredientUnit(ingredient)}
                                  selectedUnit={unit()}
                                  system={props.presentation.system}
                                  onUnit={setUnit}
                                />
                                <Show when={line().amount}> </Show>
                              </span>
                              <span class={styles.authoredText} dir={props.textDir}>
                                {anchors}
                                <Show when={choice()} fallback={line().text}>
                                  {(shown) => (
                                    <For each={shown().branches}>
                                      {(branch, index) => (
                                        <>
                                          <Show when={index() > 0}>
                                            {" "}
                                            <span class={styles.choiceJoiner}>
                                              {shown().joiner}
                                            </span>{" "}
                                          </Show>
                                          <span
                                            class={
                                              shown().preferred && index() > 0
                                                ? styles.alternative
                                                : undefined
                                            }
                                          >
                                            <Show when={shown().preferred && index() === 0}>
                                              <span class={styles.visuallyHidden}>
                                                {m.recipe_format_prefer()}
                                              </span>
                                            </Show>
                                            {branch.text}
                                          </span>
                                        </>
                                      )}
                                    </For>
                                  )}
                                </Show>
                                {extras}
                                <Show when={choice()?.note}>
                                  {(note) => <span class={styles.choiceNote}>{note()}</span>}
                                </Show>
                              </span>
                            </>
                          }
                        >
                          {(shown) => (
                            <>
                              <For each={shown().branches}>
                                {(branch, index) => (
                                  <>
                                    <Show when={index() > 0}>
                                      <span class={styles.choiceJoiner} dir={props.textDir}>
                                        {shown().joiner}
                                      </span>
                                    </Show>
                                    <span
                                      class={`${props.layout.amount} ${shown().preferred && index() > 0 ? styles.alternative : ""}`}
                                      data-empty={branch.amount ? undefined : "true"}
                                    >
                                      {branch.amount}
                                      <Show when={branch.amount}> </Show>
                                    </span>
                                    <span
                                      class={`${styles.authoredText} ${shown().preferred && index() > 0 ? styles.alternative : ""}`}
                                      dir={props.textDir}
                                    >
                                      <Show when={index() === 0}>{anchors}</Show>
                                      <Show when={shown().preferred && index() === 0}>
                                        <span class={styles.visuallyHidden}>
                                          {m.recipe_format_prefer()}
                                        </span>
                                      </Show>
                                      {branch.text}
                                    </span>
                                  </>
                                )}
                              </For>
                              <Show when={shown().note}>
                                {(note) => (
                                  <span class={styles.choiceNote} dir={props.textDir}>
                                    {note()}
                                  </span>
                                )}
                              </Show>
                              <span class={styles.choiceTail}>{extras}</span>
                            </>
                          )}
                        </Show>
                      </li>
                    )
                  }}
                </For>
              </ul>
            </section>
          )}
        </For>
        <Show when={props.recipe.equipment?.length}>
          <section class={props.layout.section} aria-label={m.body_equipment()}>
            <h2 class={props.layout.columnTitle}>{m.body_equipment()}</h2>
            <ul class={styles.equipmentList} role="list">
              <For each={props.recipe.equipment ?? []}>
                {(equipment) => {
                  // Equipment quantities are authored requirements and do not
                  // follow the reader's recipe-yield scaling control.
                  const amount = () => {
                    const shown = showQuantity(equipment.quantity, asWritten)
                    if (!shown) return ""
                    return shown.approximate
                      ? m.body_about_amount({ amount: shown.text })
                      : shown.text
                  }
                  return (
                    <li dir={props.textDir}>
                      <Show when={amount()}>{(value) => <>{value()} </>}</Show>
                      {equipment.name}
                      <Show when={equipment.note}>
                        <span class={styles.equipmentNote}>{equipment.note}</span>
                      </Show>
                    </li>
                  )
                }}
              </For>
            </ul>
          </section>
        </Show>
      </aside>

      <div class={props.layout.instructions}>
        <Show when={methodSections().length > 0}>
          <div class={styles.methodHeader}>
            <h2 id={props.sectionIDs?.instructions} tabIndex={-1} class={props.layout.columnTitle}>
              {m.body_method()}
            </h2>
            <Show when={canToggleStepAmounts()}>
              <button
                type="button"
                class={styles.stepOriginalToggle}
                aria-pressed={showOriginalSteps()}
                aria-label={m.scale_controls_as_written()}
                title={m.scale_controls_as_written()}
                onClick={() => setShowOriginalSteps((value) => !value)}
              >
                <RotateCcw aria-hidden="true" size={14} />
              </button>
            </Show>
          </div>
        </Show>
        <For each={methodSections()}>
          {(section, sectionIndex) => (
            <section class={props.layout.section}>
              <Show when={section.title}>
                <h3 class={props.layout.sectionTitle} dir={props.textDir}>
                  {section.title}
                </h3>
              </Show>
              <ol class={props.layout.steps} role="list">
                <For each={section.steps ?? []}>
                  {(step, index) => (
                    <li class={props.layout.step} id={stepAnchorID(step.id)}>
                      <span class={props.layout.stepNumber} aria-hidden="true">
                        {formatNumber(index() + 1)}
                      </span>
                      <div>
                        <Show when={visibleStepTitle(step.title, step.text)}>
                          {(title) => (
                            <h4 class={styles.stepTitle} dir={props.textDir}>
                              {title()}
                            </h4>
                          )}
                        </Show>
                        <Show when={step.text}>
                          <p
                            class={css({
                              margin: "0",
                              overflowWrap: "anywhere",
                              whiteSpace: "pre-wrap",
                            })}
                            dir={props.textDir}
                          >
                            <For
                              each={
                                showOriginalSteps()
                                  ? [{ kind: "text" as const, text: step.text ?? "" }]
                                  : projectStepText(
                                      step.text ?? "",
                                      props.stepAmounts?.[step.id],
                                      props.presentation,
                                    )
                              }
                            >
                              {(segment) =>
                                segment.kind === "amount" ? (
                                  <span
                                    class={styles.scaledStepAmount}
                                    title={`${m.scale_controls_as_written()}: ${segment.original}`}
                                  >
                                    {segment.text}
                                  </span>
                                ) : (
                                  segment.text
                                )
                              }
                            </For>
                          </p>
                        </Show>
                      </div>
                      <Show when={factsFor(step)}>
                        {(facts) => <span class={styles.stepMeta}>{facts()}</span>}
                      </Show>
                      <Show when={timeableFor(step.id).length > 0}>
                        {/* aria-label is ignored on a div without a role. */}
                        <div class={styles.timers} role="group" aria-label={m.body_timers()}>
                          <For each={timeableFor(step.id)}>
                            {(phase) =>
                              phase.microwave ? (
                                <MicrowaveTiming
                                  phase={phase}
                                  entryID={props.entryID}
                                  snapshot={props.recipe}
                                  scale={props.presentation.scale}
                                  recipeTitle={props.recipe.title}
                                  stepID={step.id}
                                  stepNumber={index() + 1}
                                  sectionTitle={methodIsSectioned() ? section.title : undefined}
                                  sectionNumber={
                                    methodIsSectioned() ? sectionIndex() + 1 : undefined
                                  }
                                  named={timeableFor(step.id).length > 1 && timingIsNamed(phase)}
                                />
                              ) : (
                                <StepTimer
                                  phase={phase}
                                  entryID={props.entryID}
                                  snapshot={props.recipe}
                                  scale={props.presentation.scale}
                                  recipeTitle={props.recipe.title}
                                  stepID={step.id}
                                  stepNumber={index() + 1}
                                  sectionTitle={methodIsSectioned() ? section.title : undefined}
                                  sectionNumber={
                                    methodIsSectioned() ? sectionIndex() + 1 : undefined
                                  }
                                  named={timeableFor(step.id).length > 1 && timingIsNamed(phase)}
                                />
                              )
                            }
                          </For>
                        </div>
                      </Show>
                      <Show when={step.image_refs?.length}>
                        <div class={styles.stepImages}>
                          <For each={step.image_refs ?? []}>
                            {(imageID) => {
                              const asset = assetByID(imageID)
                              if (!asset) return null
                              const reference = { recipeID: props.entryID ?? "unavailable" }
                              const assetID = `sha256:${asset.sha256}`
                              const cardURL = assetURL(assetID, reference, "card")
                              const readerURL = assetURL(assetID, reference, "reader")
                              const sizes =
                                (step.image_refs?.length ?? 0) > 1
                                  ? "(min-width: 48rem) 22rem, 100vw"
                                  : "(min-width: 48rem) 44rem, 100vw"
                              return (
                                <figure class={styles.stepImageFigure}>
                                  <img
                                    onError={(event) =>
                                      fallbackToOriginalImage(event.currentTarget)
                                    }
                                    class={styles.stepImage}
                                    src={readerURL}
                                    srcSet={`${cardURL} 640w, ${readerURL} 1600w`}
                                    sizes={sizes}
                                    alt={asset.alt ?? ""}
                                    loading="lazy"
                                    decoding="async"
                                  />
                                  <Show when={asset.caption}>
                                    <figcaption class={styles.stepImageCaption}>
                                      {asset.caption}
                                    </figcaption>
                                  </Show>
                                </figure>
                              )
                            }}
                          </For>
                        </div>
                      </Show>
                    </li>
                  )}
                </For>
              </ol>
            </section>
          )}
        </For>

        <Show when={props.recipe.variants?.length}>
          <aside class={styles.notes} aria-label={m.body_variations()}>
            <h2 class={styles.notesTitle}>{m.body_variations()}</h2>
            <ul class={styles.variantList} role="list">
              <For each={props.recipe.variants ?? []}>
                {(variant) => (
                  <li class={styles.variant} dir={props.textDir}>
                    <Show when={variant.title}>
                      <strong class={styles.variantTitle}>{variant.title}</strong>
                    </Show>
                    <p class={styles.variantText}>{variant.text}</p>
                  </li>
                )}
              </For>
            </ul>
          </aside>
        </Show>

        <RecipeClaims recipe={props.recipe} textDir={props.textDir} />

        <Show when={props.recipe.notes?.length}>
          <aside class={styles.notes}>
            <h2 class={styles.notesTitle}>{m.body_notes()}</h2>
            <ul class={styles.notesList}>
              <For each={props.recipe.notes ?? []}>
                {(note) => <li dir={props.textDir}>{note}</li>}
              </For>
            </ul>
          </aside>
        </Show>

        <Show when={(props.recipe.nutrition?.length ?? 0) > 0 || details().length > 0}>
          <div class={styles.endMatter}>
            <RecipeNutrition
              recipe={props.recipe}
              scale={props.presentation.scale}
              textDir={props.textDir}
            />
            <Show when={details().length > 0}>
              <aside class={styles.authoredMetadata} aria-label={m.body_recipe_details()}>
                <Disclosure label={m.recipe_from_source_page()}>
                  <dl class={styles.authoredMetadataList}>
                    <For each={details()}>
                      {(entry) => (
                        <>
                          <dt class={styles.authoredMetadataTerm}>{entry.label}</dt>
                          <dd class={styles.authoredMetadataValue} dir={props.textDir}>
                            {entry.value}
                          </dd>
                        </>
                      )}
                    </For>
                  </dl>
                </Disclosure>
              </aside>
            </Show>
          </div>
        </Show>
      </div>
    </div>
  )
}
