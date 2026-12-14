import { Info, Minus, Pin, Plus, RotateCcw } from "lucide-solid"
import { For, type JSX, Show, createMemo } from "solid-js"
import { css } from "styled-system/css"
import { recipePage } from "styled-system/recipes"

import type { Recipe, RecipeYield } from "@/api/client"
import { IconButton } from "@/components/ui/icon-button"
import { Input } from "@/components/ui/input"
import { Popover } from "@/components/ui/popover"
import { Select, type SelectOption } from "@/components/ui/select"
import { isolate } from "@/lib/direction"
import { formatList, formatNumber, normalizeNumericInput } from "@/lib/locale-format"
import { measurementSystem, setMeasurementSystem } from "@/lib/preferences"
import { type Rational, compare, divide, multiply, rational } from "@/lib/rational"
import { displayYield, otherYields } from "@/lib/recipe-facts"
import {
  cookNumber,
  ingredientsKeptAsWritten,
  ingredientsWithUnscaledAmounts,
  type Presentation,
  type ProjectedSteps,
  recipeMeasurementRegion,
  showQuantity,
  yieldAmount,
  madeYieldLine,
  yieldLine,
  yieldNoun,
} from "@/lib/recipe-format"
import type { MeasurementSystem, UnitConvention } from "@/lib/units"

import { m } from "../../lib/messages.ts"

const styles = {
  scale: css({ alignItems: "center", display: "flex", gap: "1" }),
  scaleValue: css({
    color: "fg.default",
    fontSize: "sm",
    fontVariantNumeric: "tabular-nums",
    minWidth: "3.5rem",
    textAlign: "center",
  }),
  yieldInput: css({
    fontVariantNumeric: "tabular-nums",
    textAlign: "center",
    width: "4.5rem",
    "@media (pointer: coarse)": { minHeight: "11" },
  }),
  yieldNoun: css({ color: "fg.default", fontSize: "sm" }),
  factor: css({
    color: "fg.muted",
    fontSize: "xs",
    fontVariantNumeric: "lining-nums tabular-nums",
    marginInlineEnd: "0.5",
  }),
  kept: css({
    color: "fg.muted",
    fontSize: "xs",
    lineHeight: "1.4",
    margin: "0",
    alignItems: "center",
    background: "transparent",
    borderRadius: "l1",
    cursor: "pointer",
    display: "inline-flex",
    gap: "1.5",
    minHeight: "6",
    textDecoration: "underline",
    textDecorationColor: "border.default",
    textUnderlineOffset: "0.2em",
    "@media (pointer: coarse)": { minHeight: "11" },
    _hover: { color: "fg.default" },
    _focusVisible: { outline: "2px solid", outlineColor: "accent.default", outlineOffset: "2px" },
  }),
  batchGroup: css({ alignItems: "center", flexDirection: "row", columnGap: "2", rowGap: "1.5" }),
  batchLine: css({ alignItems: "center", display: "flex", flexWrap: "wrap", gap: "1.5" }),
  // The chooser reads as the noun after the amount, in the sentence's own type.
  yieldChooser: css({ "& [data-part=trigger]": { color: "fg.default", fontSize: "sm" } }),
  alsoMakes: css({ color: "fg.muted", fontSize: "xs", margin: "0" }),
  secondaryBar: css({
    alignItems: "center",
    display: "flex",
    flexWrap: "wrap",
    columnGap: "2",
    rowGap: "1",
  }),
  inlineRule: css({
    background: "border.subtle",
    display: "inline-block",
    height: "0.875rem",
    width: "1px",
  }),
  measureGroup: css({
    alignItems: "center",
    columnGap: "1",
    display: "inline-flex",
    flexWrap: "wrap",
    // Pull the quiet select's inline padding back so its text aligns with the left rail when wrapped.
    marginInlineStart: "-1.5",
  }),
  remember: css({
    alignItems: "center",
    background: "transparent",
    borderRadius: "l1",
    borderWidth: "0",
    color: "fg.muted",
    cursor: "pointer",
    display: "inline-flex",
    justifyContent: "center",
    minHeight: { base: "9", sm: "8" },
    minWidth: { base: "9", sm: "8" },
    opacity: "0.8",
    padding: "1",
    transition: "color 150ms ease, opacity 150ms ease",
    "@media (pointer: coarse)": { minHeight: "10", minWidth: "9" },
    _hover: { color: "accent.default", opacity: "1" },
    _focusVisible: {
      opacity: "1",
      outline: "2px solid",
      outlineColor: "accent.default",
      outlineOffset: "2px",
    },
    '&[aria-pressed="true"]': { color: "accent.default", opacity: "1" },
  }),
  batchActions: css({
    alignItems: "center",
    display: "inline-flex",
    gap: "1.5",
  }),
}

/** Names a recipe's measurement convention, as in "Metric measures". */
export const measuresName: Record<UnitConvention, () => string> = {
  metric: () => m.recipe_article_metric_measures(),
  us: () => m.recipe_article_us_measures(),
  au: () => m.recipe_article_australian_measures(),
  imperial: () => m.recipe_article_imperial_measures(),
}

const conversions = ["metric", "us", "au"] as const

/**
 * The recipe's own measures, named for their convention and marked as written,
 * then each convention it can be converted to.
 */
function measurementOptions(written: UnitConvention | undefined): SelectOption[] {
  const original: SelectOption = written
    ? {
        value: "original",
        label: measuresName[written](),
        description: m.scale_controls_as_written(),
      }
    : { value: "original", label: m.scale_controls_as_written() }
  return [
    original,
    ...conversions
      .filter((system) => system !== written)
      .map((system) => ({ value: system, label: measuresName[system]() })),
  ]
}

/**
 * A yield without a single number to type, such as "10–12 servings", shown
 * scaled between the batch stepper's buttons with its noun after them.
 */
export function steppedYield(
  value: RecipeYield | undefined,
  presentation: Presentation,
): { amount: string; noun: string } | undefined {
  const quantity = value?.quantity
  if (quantity?.kind !== "simple" || quantity.unit) return undefined
  const shown = showQuantity(quantity, presentation)
  return shown ? { amount: shown.text, noun: yieldNoun(value) } : undefined
}

const scaleSteps: Rational[] = [
  rational(1n, 4n),
  rational(1n, 3n),
  rational(1n, 2n),
  rational(2n, 3n),
  rational(1n),
  rational(3n, 2n),
  rational(2n),
  rational(3n),
  rational(4n),
]

function parseYieldEntry(text: string): Rational | undefined {
  const trimmed = normalizeNumericInput(text).trim()
  const fraction = trimmed.match(/^(\d+)\s*\/\s*(\d+)$/)
  if (fraction) {
    const denominator = BigInt(fraction[2])
    return denominator > 0n ? rational(BigInt(fraction[1]), denominator) : undefined
  }
  const decimal = trimmed.match(/^(\d+)(?:[.](\d+))?$/)
  if (!decimal) return undefined
  const decimals = decimal[2] ?? ""
  const value = rational(BigInt(`${decimal[1]}${decimals}`), 10n ** BigInt(decimals.length))
  return value.numerator > 0n ? value : undefined
}

export function RecipeScaleControls(props: {
  class: string
  /** The controls keep the interface's direction inside recipe content. */
  interface?: { lang: string; dir: "ltr" | "rtl" }
  recipe: Recipe
  steps?: ProjectedSteps
  /** Position of the yield to scale by; the first numeric yield when absent. */
  yieldIndex?: number
  onYieldIndexChange?: (index: number) => void
  scale?: Rational
  onScaleChange?: (scale: Rational) => void
  rememberedYield?: Rational
  rememberedScale?: Rational
  onRemember?: (batch: { yield?: Rational; scale?: Rational } | undefined) => void
  /** The language chooser, shown beside the measurement chooser. */
  languages?: JSX.Element
}) {
  const layout = recipePage()
  const written = createMemo(() => recipeMeasurementRegion(props.recipe))
  const scale = () => props.scale ?? rational(1n)
  const scaleIndex = () => scaleSteps.findIndex((step) => compare(step, scale()) === 0)
  const scaled = () => compare(scale(), rational(1n)) !== 0
  const shown = createMemo(() => displayYield(props.recipe, props.yieldIndex))
  const writtenYield = createMemo(() => yieldAmount(shown().value))
  const scalableYields = createMemo(() =>
    (props.recipe.yields ?? [])
      .map((value, index) => ({ value, index }))
      .filter(({ value }) => yieldAmount(value) !== undefined),
  )
  const alsoMakes = createMemo(() =>
    otherYields(props.recipe, shown().index)
      .filter(
        (value) =>
          !(
            props.onYieldIndexChange &&
            scalableYields().length > 1 &&
            yieldAmount(value) !== undefined
          ),
      )
      .map((value) => madeYieldLine(value, { system: measurementSystem(), scale: scale() }))
      .filter(Boolean),
  )
  const wantedYield = createMemo(() => {
    const written = writtenYield()
    return written ? multiply(written, scale()) : undefined
  })
  const noun = () => yieldNoun(shown().value, wantedYield())
  const stepped = createMemo(() =>
    steppedYield(shown().value, {
      system: measurementSystem(),
      scale: scale(),
      language: props.recipe.language,
    }),
  )
  /** Each scalable yield named by its noun at the current scale, as the noun after the amount reads. */
  const yieldOptions = createMemo(() => {
    const nouns = scalableYields().map(({ value }) => {
      const written = yieldAmount(value)
      return yieldNoun(value, written ? multiply(written, scale()) : undefined)
    })
    const distinct = new Set(nouns).size === nouns.length
    return scalableYields().map(({ value, index }, position) => ({
      value: String(index),
      label: distinct
        ? nouns[position]
        : yieldLine(value, { system: measurementSystem(), scale: rational(1n) }),
    }))
  })

  const stepScale = (direction: number) => {
    const index = scaleIndex()
    const next = scaleSteps[(index === -1 ? 4 : index) + direction]
    if (next) props.onScaleChange?.(next)
  }
  const setYield = (wanted: Rational | undefined) => {
    const written = writtenYield()
    if (!written || !wanted || wanted.numerator <= 0n) return
    props.onScaleChange?.(divide(wanted, written))
  }
  const stepYield = (direction: number) => {
    const wanted = wantedYield()
    if (!wanted) return
    const next =
      wanted.denominator === 1n
        ? rational(wanted.numerator + BigInt(direction))
        : rational(wanted.numerator + BigInt(direction) * wanted.denominator, wanted.denominator)
    if (next.numerator > 0n) setYield(next)
  }

  const keptAsWritten = createMemo(() =>
    ingredientsKeptAsWritten(props.recipe, {
      system: measurementSystem(),
      scale: scale(),
      language: props.recipe.language,
    }),
  )
  const keptSteps = createMemo(() => {
    if (!scaled() || !props.steps?.size) return []
    const sections = props.recipe.instruction_sections ?? []
    const rows: string[] = []
    for (const [sectionIndex, section] of sections.entries()) {
      const part =
        sections.length > 1
          ? section.title
            ? isolate(section.title)
            : m.timers_part({ value1: formatNumber(sectionIndex + 1) })
          : ""
      for (const [index, step] of (section.steps ?? []).entries()) {
        const kept = props.steps.get(step.id)?.kept
        if (!kept?.length) continue
        rows.push(
          [
            part,
            m.cooking_step_step({ number: formatNumber(index + 1) }),
            formatList(kept.map((text) => isolate(text))),
          ]
            .filter(Boolean)
            .join(" · "),
        )
      }
    }
    return rows
  })
  const checkCount = () => keptAsWritten() + keptSteps().length
  const unscaledAmounts = createMemo(() =>
    ingredientsWithUnscaledAmounts(props.recipe, {
      system: measurementSystem(),
      scale: scale(),
      language: props.recipe.language,
    }),
  )

  const remembered = () => props.rememberedYield ?? props.rememberedScale
  const rememberedIsCurrent = () => {
    const wanted = wantedYield()
    if (props.rememberedYield && wanted) return compare(props.rememberedYield, wanted) === 0
    if (props.rememberedScale) return compare(props.rememberedScale, scale()) === 0
    return false
  }
  const rememberCurrent = () => {
    if (!scaled()) {
      props.onRemember?.(undefined)
      return
    }
    const wanted = wantedYield()
    props.onRemember?.(wanted ? { yield: wanted } : { scale: scale() })
  }

  return (
    <div class={props.class} {...props.interface}>
      {/* Only "Always start here" persists; the rest of this group is view state. */}
      <div class={`${layout.controlGroup} ${styles.batchGroup}`}>
        <div class={styles.batchLine}>
          <Show when={props.onScaleChange}>
            <Show
              when={wantedYield()}
              fallback={
                <div
                  class={styles.scale}
                  role="group"
                  aria-label={
                    stepped()
                      ? m.scale_yield_group({ yieldLabel: stepped()!.noun })
                      : m.scale_controls_batch_size()
                  }
                >
                  <Show when={stepped()}>
                    <span class={styles.yieldNoun}>{m.scale_controls_makes()}</span>
                  </Show>
                  <IconButton
                    aria-label={m.scale_controls_make_less()}
                    size="sm"
                    variant="outline"
                    disabled={scaleIndex() <= 0}
                    onClick={() => stepScale(-1)}
                  >
                    <Minus aria-hidden="true" size={14} />
                  </IconButton>
                  <span class={styles.scaleValue} aria-live="polite">
                    {stepped()?.amount ??
                      (scaled() ? `${cookNumber(scale())}×` : m.scale_controls_one_batch())}
                  </span>
                  <IconButton
                    aria-label={m.scale_controls_make_more()}
                    size="sm"
                    variant="outline"
                    disabled={scaleIndex() >= scaleSteps.length - 1}
                    onClick={() => stepScale(1)}
                  >
                    <Plus aria-hidden="true" size={14} />
                  </IconButton>
                  <Show when={stepped()}>
                    {(shownYield) => <span class={styles.yieldNoun}>{shownYield().noun}</span>}
                  </Show>
                </div>
              }
            >
              {(wanted) => (
                <div
                  class={styles.scale}
                  role="group"
                  aria-label={m.scale_yield_group({ yieldLabel: noun() })}
                >
                  <span class={styles.yieldNoun}>{m.scale_controls_makes()}</span>
                  <IconButton
                    aria-label={m.scale_controls_one_fewer({ value1: noun() })}
                    size="sm"
                    variant="outline"
                    disabled={compare(wanted(), rational(1n)) <= 0}
                    onClick={() => stepYield(-1)}
                  >
                    <Minus aria-hidden="true" size={14} />
                  </IconButton>
                  <Input
                    size="sm"
                    class={styles.yieldInput}
                    type="text"
                    inputmode="decimal"
                    aria-label={m.scale_controls_how_many({ value1: noun() })}
                    value={cookNumber(wanted())}
                    onChange={(event) => {
                      const typed = parseYieldEntry(event.currentTarget.value)
                      if (typed) setYield(typed)
                      else event.currentTarget.value = cookNumber(wanted())
                    }}
                  />
                  <IconButton
                    aria-label={m.scale_controls_one_more({ value1: noun() })}
                    size="sm"
                    variant="outline"
                    onClick={() => stepYield(1)}
                  >
                    <Plus aria-hidden="true" size={14} />
                  </IconButton>
                  <Show
                    when={props.onYieldIndexChange && scalableYields().length > 1}
                    fallback={<span class={styles.yieldNoun}>{noun()}</span>}
                  >
                    <Select
                      size="sm"
                      quiet
                      class={styles.yieldChooser}
                      aria-label={m.scale_controls_scale_by()}
                      value={String(shown().index)}
                      onValueChange={(value) => props.onYieldIndexChange?.(Number(value))}
                      items={yieldOptions()}
                    />
                  </Show>
                </div>
              )}
            </Show>
          </Show>
        </div>
        <Show when={alsoMakes().length > 0}>
          <p class={styles.alsoMakes}>
            {m.recipe_article_also_makes({ yields: alsoMakes().join(" · ") })}
          </p>
        </Show>

        <Show when={checkCount() > 0}>
          <span role="status">
            <Popover
              title={m.measurement_decisions_title()}
              trigger={(trigger) => (
                <button {...trigger()} type="button" class={styles.kept}>
                  <Info aria-hidden="true" size={14} />
                  {m.measurement_decisions_title()} ({formatNumber(checkCount())})
                </button>
              )}
            >
              <Show when={unscaledAmounts() > 0}>
                <p>{m.body_amount_as_written_hint()}</p>
              </Show>
              <Show when={keptAsWritten() > unscaledAmounts()}>
                <p>{m.body_wording_as_written_hint()}</p>
              </Show>
              <For each={keptSteps()}>{(step) => <p>{step}</p>}</For>
            </Popover>
          </span>
        </Show>
      </div>

      <div class={styles.secondaryBar}>
        <Show
          when={
            ((wantedYield() || stepped()) && scaled()) ||
            (scaled() && props.onScaleChange) ||
            (props.onRemember && (scaled() || remembered()))
          }
        >
          <span class={styles.batchActions}>
            <Show when={(wantedYield() || stepped()) && scaled()}>
              <span class={styles.factor} title={m.scale_controls_batch_size()}>
                {cookNumber(scale())}
                {m.common_times_symbol()}
              </span>
            </Show>
            <Show when={scaled() && props.onScaleChange}>
              <button
                type="button"
                class={styles.remember}
                aria-label={m.scale_controls_back_to_what_the_recipe_makes()}
                title={m.scale_controls_back_to_what_the_recipe_makes()}
                onClick={() => props.onScaleChange?.(rational(1n))}
              >
                <RotateCcw aria-hidden="true" size={13} strokeWidth={1.75} />
              </button>
            </Show>
            <Show when={props.onRemember && (scaled() || remembered())}>
              <Show
                when={!rememberedIsCurrent()}
                fallback={
                  <button
                    type="button"
                    class={styles.remember}
                    aria-pressed="true"
                    aria-label={m.scale_controls_back_to_what_the_recipe_makes()}
                    title={m.scale_controls_back_to_what_the_recipe_makes()}
                    onClick={() => props.onRemember?.(undefined)}
                  >
                    <Pin aria-hidden="true" size={13} strokeWidth={1.75} />
                  </button>
                }
              >
                <button
                  type="button"
                  class={styles.remember}
                  aria-pressed="false"
                  aria-label={
                    scaled()
                      ? m.scale_controls_always_start_here()
                      : m.scale_controls_back_to_what_the_recipe_makes()
                  }
                  title={
                    scaled()
                      ? m.scale_controls_always_start_here()
                      : m.scale_controls_back_to_what_the_recipe_makes()
                  }
                  onClick={rememberCurrent}
                >
                  <Pin aria-hidden="true" size={13} strokeWidth={1.75} />
                </button>
              </Show>
            </Show>
          </span>
          <span class={styles.inlineRule} aria-hidden="true" />
        </Show>

        <div class={styles.measureGroup}>
          <Select
            size="sm"
            quiet
            aria-label={m.scale_controls_measurements()}
            value={measurementSystem() === written() ? "original" : measurementSystem()}
            onValueChange={(value) => setMeasurementSystem(value as MeasurementSystem)}
            items={measurementOptions(written())}
          />
          {props.languages}
        </div>
      </div>
    </div>
  )
}
