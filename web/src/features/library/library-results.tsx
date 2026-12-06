import { Link } from "@tanstack/solid-router"
import {
  Check,
  ChevronDown,
  ChevronUp,
  FileText,
  Link as LinkIcon,
  Pencil,
  Upload,
} from "lucide-solid"
import { For, Show, createEffect, createMemo, createSignal, untrack } from "solid-js"
import { css } from "styled-system/css"

import { capabilities } from "@/api/capabilities"
import { RecipeCard } from "@/components/recipe-card"
import { SkeletonCards } from "@/components/skeleton"
import { ResourceState } from "@/components/status"
import { Button } from "@/components/ui/button"
import { account } from "@/features/account/account-state"
import { emptyFilters } from "@/lib/library-query"

import { m } from "../../lib/messages.ts"
import type { LibraryQuery } from "./create-library-query"
import type { LibrarySelection } from "./create-library-selection"
import { type UpdateLibrarySearch, filterSearch } from "./library-search"

/** The ways to begin, offered where a library has nothing else to show. */
export interface StartChoices {
  busy: boolean
  onFiles: () => void
  onURL: () => void
  onText?: () => void
}

export function LibraryResults(props: {
  query: LibraryQuery
  selection: LibrarySelection
  update: UpdateLibrarySearch
  start: StartChoices
}) {
  const { page, refetch, entries, narrowed, vocabulary } = untrack(() => props.query)
  const { selecting, isSelected, toggleSelected } = untrack(() => props.selection)
  const labelRecipeCounts = createMemo(
    () =>
      new Map(
        [...vocabulary.tags(), ...vocabulary.facets()].map((label) => [
          label.id,
          label.recipe_count ?? 0,
        ]),
      ),
  )
  let region: HTMLElement | undefined
  createEffect(() => {
    const target = props.query.focusOffset()
    if (
      target === undefined ||
      page.state !== "ready" ||
      target < props.query.shownOffset() ||
      target >= props.query.shownOffset() + entries().length
    )
      return
    props.query.setFocusOffset(undefined)
    if (document.activeElement?.matches("input, textarea, [contenteditable=true]")) return
    if (target === props.query.shownOffset()) {
      region?.focus({ preventScroll: true })
      region?.scrollIntoView({ block: "start", behavior: "instant" })
    } else {
      const card =
        region?.querySelectorAll<HTMLElement>("li > a, li > button")[
          target - props.query.shownOffset()
        ]
      card?.focus({ preventScroll: true })
      card?.scrollIntoView({ block: "nearest", behavior: "instant" })
    }
  })
  return (
    <section
      ref={(element) => {
        region = element
      }}
      id="library-results"
      class={styles.results}
      tabIndex={-1}
      aria-label={m.library_page_recipes()}
      aria-busy={props.query.loading()}
    >
      <ResourceState
        resource={page}
        loading={
          <SkeletonCards
            class={styles.loading}
            aspect="4 / 3"
            label={m.library_results_loading_recipes()}
          />
        }
        fallback={m.recipes_the_recipe_library_could_not_be_loaded()}
        onRetry={() => void refetch()}
        isEmpty={() => entries().length === 0}
        empty={
          <Show when={narrowed()} fallback={<StartLibrary start={props.start} />}>
            <div class={styles.empty}>
              <p class={styles.emptyMessage}>{m.library_results_nothing_matches_that_search()}</p>
              <div class={styles.emptyAction}>
                <Button
                  variant="outline"
                  colorPalette="accent"
                  onClick={() =>
                    props.update({
                      q: undefined,
                      view: undefined,
                      sort: undefined,
                      ...filterSearch(emptyFilters),
                    })
                  }
                >
                  {m.library_results_show_all_recipes()}
                </Button>
              </div>
            </div>
          </Show>
        }
      >
        {() => (
          <>
            <ul class={styles.grid}>
              <For each={entries()}>
                {(entry, index) => (
                  <li>
                    <RecipeCard
                      recipe={entry}
                      labelRecipeCounts={labelRecipeCounts()}
                      libraryTotal={vocabulary.recipeTotal?.()}
                      priority={index() === 0}
                      selecting={selecting()}
                      selected={isSelected(entry.id)}
                      onSelect={toggleSelected}
                    />
                  </li>
                )}
              </For>
            </ul>
          </>
        )}
      </ResourceState>
    </section>
  )
}

interface MigrationSource {
  id: string
  /** Brand names stay in English; only the generic fallback is localized. */
  label: () => string
  format: string
  guide: () => string
  named: boolean
}

/** The apps a person is most likely bringing recipes from, in ask order. */
const migrationCatalog: readonly MigrationSource[] = [
  {
    id: "paprika",
    label: () => "Paprika",
    format: ".paprikarecipes",
    guide: () => m.library_results_start_guide_paprika(),
    named: true,
  },
  {
    id: "mela",
    label: () => "Mela",
    format: ".melarecipes",
    guide: () => m.library_results_start_guide_mela(),
    named: true,
  },
  {
    id: "mealie",
    label: () => "Mealie",
    format: "Mealie v3 .zip",
    guide: () => m.library_results_start_guide_mealie(),
    named: true,
  },
  {
    id: "tandoor",
    label: () => "Tandoor",
    format: "Tandoor .zip",
    guide: () => m.library_results_start_guide_tandoor(),
    named: true,
  },
  {
    id: "cookbookmanager-yaml",
    label: () => "CookBook Manager",
    format: "YAML / .zip",
    guide: () => m.library_results_start_guide_cookbookmanager(),
    named: true,
  },
  {
    id: "crouton",
    label: () => "Crouton",
    format: ".crumb / .zip",
    guide: () => m.library_results_start_guide_crouton(),
    named: true,
  },
  {
    id: "recipekeeper",
    label: () => "Recipe Keeper",
    format: "Recipe Keeper .zip",
    guide: () => m.library_results_start_guide_recipekeeper(),
    named: true,
  },
  {
    id: "cooklang",
    label: () => "Cooklang",
    format: ".cook / .zip",
    guide: () => m.library_results_start_guide_cooklang(),
    named: true,
  },
]

const otherMigrationSource: MigrationSource = {
  id: "other",
  label: () => m.library_results_start_other_app(),
  format: ".sref / .zip / PDF",
  guide: () => m.library_results_start_guide_other(),
  named: false,
}

/** Supported migration sources in ask order, followed by the generic archive option. */
function availableMigrationSources(): MigrationSource[] {
  const supported = new Set((capabilities()?.importers ?? []).map((importer) => importer.id))
  const known = migrationCatalog.filter((source) => supported.has(source.id))
  return known.length > 0 ? [...known, otherMigrationSource] : []
}

/** Per-account storage key so one person's selected source does not leak across accounts. */
function previousAppStorageKey(): string | undefined {
  const owner = account()
  if (!owner?.active_library_id || (owner.auth_enabled && !owner.user)) return
  return `savorum.previous-app:${JSON.stringify([owner.user?.id ?? "local", owner.active_library_id])}`
}

/** How many top apps show before the expandable "More apps" disclosure. */
const featuredMigrationCount = 4

/** An empty library leads with where recipes come from, then the other ways in. */
function StartLibrary(props: { start: StartChoices }) {
  const sources = createMemo(() => availableMigrationSources())
  const [selectedID, setSelectedID] = createSignal<string | undefined>(undefined)
  const [showAllApps, setShowAllApps] = createSignal(false)

  createEffect(() => {
    const key = previousAppStorageKey()
    if (!key) {
      setSelectedID(undefined)
      return
    }
    try {
      const saved = localStorage.getItem(key) ?? undefined
      setSelectedID(saved)
      if (saved) {
        const index = sources().findIndex((source) => source.id === saved)
        if (index >= featuredMigrationCount) setShowAllApps(true)
      }
    } catch {
      // Private windows can disable storage; keep selection in memory.
    }
  })

  const selectedSource = createMemo(() => sources().find((source) => source.id === selectedID()))
  const hasOverflowApps = createMemo(() => sources().length > featuredMigrationCount)
  const visibleSources = createMemo(() =>
    showAllApps() ? sources() : sources().slice(0, featuredMigrationCount),
  )

  const chooseSource = (id: string | undefined) => {
    const next = selectedID() === id ? undefined : id
    setSelectedID(next)
    const key = previousAppStorageKey()
    if (!key) return
    try {
      if (next) localStorage.setItem(key, next)
      else localStorage.removeItem(key)
    } catch {
      // Ignore storage failures in restricted contexts.
    }
  }

  const importLabel = () => {
    const chosen = selectedSource()
    return chosen?.named
      ? m.library_results_start_import_from({ app: chosen.label() })
      : m.library_results_start_import()
  }

  return (
    <section class={styles.start} aria-labelledby="library-start">
      <div class={styles.startInner}>
        <header class={styles.startHeader}>
          <h1 id="library-start" class={styles.startTitle}>
            {m.library_results_start_title()}
          </h1>
          <p class={styles.startSubtitle}>{m.library_results_start_subtitle()}</p>
        </header>

        <div class={styles.startMigration}>
          <Show when={sources().length > 0}>
            <div class={styles.startPromptRow}>
              <h2 id="library-moving-from" class={styles.startPrompt}>
                {m.library_results_start_moving_from()}
              </h2>
              <Show when={selectedSource()}>
                <button
                  type="button"
                  class={styles.startClear}
                  onClick={() => chooseSource(undefined)}
                >
                  {m.library_results_start_clear_app()}
                </button>
              </Show>
            </div>
            <div class={styles.startApps} role="group" aria-labelledby="library-moving-from">
              <For each={visibleSources()}>
                {(source) => {
                  const active = () => selectedSource()?.id === source.id
                  return (
                    <button
                      type="button"
                      class={styles.startAppChip}
                      aria-pressed={active()}
                      data-selected={active() ? "" : undefined}
                      onClick={() => chooseSource(source.id)}
                    >
                      <Show when={active()}>
                        <Check size={14} strokeWidth={2.25} aria-hidden="true" />
                      </Show>
                      <span>{source.label()}</span>
                    </button>
                  )
                }}
              </For>
              <Show when={hasOverflowApps()}>
                <button
                  type="button"
                  class={styles.startMoreApps}
                  aria-expanded={showAllApps()}
                  onClick={() => setShowAllApps((open) => !open)}
                >
                  <span>
                    {showAllApps()
                      ? m.library_results_start_fewer_apps()
                      : m.library_results_start_more_apps()}
                  </span>
                  <Show
                    when={showAllApps()}
                    fallback={<ChevronDown size={14} aria-hidden="true" />}
                  >
                    <ChevronUp size={14} aria-hidden="true" />
                  </Show>
                </button>
              </Show>
            </div>
            <Show when={selectedSource()}>
              {(source) => (
                <div class={styles.startGuide} role="region" aria-live="polite">
                  <div class={styles.startGuideHeader}>
                    <span class={styles.startGuideName}>{source().label()}</span>
                    <code class={styles.startGuideFormat}>{source().format}</code>
                  </div>
                  <p class={styles.startGuideBody}>{source().guide()}</p>
                </div>
              )}
            </Show>
          </Show>

          <div class={styles.startImport}>
            <Button
              class={styles.startFileButton}
              colorPalette="accent"
              size="lg"
              aria-describedby="library-drop-hint"
              loading={props.start.busy}
              onClick={props.start.onFiles}
            >
              <Upload size={17} aria-hidden="true" />
              {importLabel()}
            </Button>
            <p id="library-drop-hint" class={styles.startDropHint}>
              {m.library_results_start_drop_hint()}
            </p>
          </div>
        </div>

        <div class={styles.startSingle}>
          <p class={styles.startOr}>{m.library_results_start_or()}</p>
          <div class={styles.startSecondary}>
            <button
              type="button"
              class={styles.startSecondaryAction}
              disabled={props.start.busy}
              onClick={() => props.start.onURL()}
            >
              <LinkIcon size={16} aria-hidden="true" />
              <span>{m.library_results_start_website()}</span>
            </button>
            <Link class={styles.startSecondaryAction} to="/recipes/new">
              <Pencil size={16} aria-hidden="true" />
              <span>{m.library_results_start_write()}</span>
            </Link>
            <Show when={props.start.onText}>
              {(onText) => (
                <button
                  type="button"
                  class={styles.startSecondaryAction}
                  disabled={props.start.busy}
                  onClick={() => onText()()}
                >
                  <FileText size={16} aria-hidden="true" />
                  <span>{m.library_results_start_paste_text()}</span>
                </button>
              )}
            </Show>
          </div>
        </div>
      </div>
    </section>
  )
}

const styles = {
  results: css({ scrollMarginBlockStart: "5", outline: "none" }),
  loading: css({ marginTop: "7" }),
  grid: css({
    display: "grid",
    "& > li": { minWidth: "0" },
    gap: { base: "5", md: "7" },
    gridTemplateColumns: {
      base: "repeat(auto-fill, minmax(min(100%, 9.5rem), 1fr))",
      sm: "repeat(auto-fill, minmax(min(100%, 13rem), 1fr))",
    },
    listStyle: "none",
    margin: "0",
    marginTop: "7",
    padding: "0",
  }),
  empty: css({
    color: "fg.muted",
    fontFamily: "editorial",
    fontSize: "lg",
    paddingBlock: "16",
    textAlign: "center",
  }),
  emptyMessage: css({ margin: "0" }),
  emptyAction: css({ marginTop: "5" }),
  start: css({
    display: "grid",
    minHeight: { base: "auto", md: "calc(100dvh - 10rem)" },
    paddingBlock: { base: "4", md: "10" },
    placeItems: { base: "start center", md: "center" },
  }),
  startInner: css({
    display: "grid",
    gap: { base: "5", md: "6" },
    maxWidth: "42rem",
    width: "100%",
  }),
  startHeader: css({
    display: "grid",
    gap: "2",
  }),
  startTitle: css({
    color: "fg.default",
    fontFamily: "editorial",
    fontSize: { base: "3xl", md: "4xl" },
    fontWeight: "normal",
    letterSpacing: "-0.014em",
    lineHeight: "1.12",
    margin: "0",
    textWrap: "balance",
  }),
  startSubtitle: css({
    color: "fg.muted",
    fontSize: "md",
    lineHeight: "1.55",
    margin: "0",
    maxWidth: "54ch",
    textWrap: "pretty",
  }),
  startMigration: css({
    background: "bg.surface",
    border: "1px solid",
    borderColor: "border.subtle",
    borderRadius: "l2",
    display: "grid",
    gap: "4",
    padding: { base: "5", md: "7" },
  }),
  startPromptRow: css({
    alignItems: "baseline",
    display: "flex",
    gap: "3",
    justifyContent: "space-between",
  }),
  startPrompt: css({
    color: "fg.default",
    fontSize: "sm",
    fontWeight: "semibold",
    margin: "0",
  }),
  startClear: css({
    appearance: "none",
    background: "transparent",
    border: "0",
    borderRadius: "l1",
    color: "fg.muted",
    cursor: "pointer",
    fontSize: "xs",
    fontWeight: "medium",
    marginBlock: "-1",
    marginInlineEnd: "-1.5",
    minHeight: "8",
    paddingInline: "1.5",
    transition: "colors",
    _hover: { color: "fg.default" },
    focusVisibleRing: "outside",
  }),
  startApps: css({
    display: "flex",
    flexWrap: "wrap",
    gap: "2",
  }),
  startAppChip: css({
    alignItems: "center",
    appearance: "none",
    background: "bg.canvas",
    border: "1px solid",
    borderColor: "border.subtle",
    borderRadius: "l2",
    color: "fg.default",
    cursor: "pointer",
    display: "inline-flex",
    fontSize: "sm",
    fontWeight: "medium",
    gap: "1.5",
    minHeight: "9",
    paddingBlock: "1.5",
    paddingInline: "3",
    transition: "colors",
    transitionProperty: "background-color, border-color, color",
    "@media (pointer: coarse)": { minHeight: "11" },
    _hover: {
      background: "bg.subtle",
      borderColor: "border.emphasized",
    },
    "&[data-selected]": {
      background: "accent.subtle.bg",
      borderColor: "accent.solid.bg",
      boxShadow: "inset 0 0 0 1px token(colors.accent.solid.bg)",
      color: "accent.text",
      fontWeight: "semibold",
    },
    focusVisibleRing: "outside",
  }),
  startMoreApps: css({
    alignItems: "center",
    appearance: "none",
    background: "transparent",
    border: "1px dashed",
    borderColor: "border.default",
    borderRadius: "l2",
    color: "fg.muted",
    cursor: "pointer",
    display: "inline-flex",
    fontSize: "sm",
    fontWeight: "medium",
    gap: "1",
    minHeight: "9",
    paddingBlock: "1.5",
    paddingInline: "3",
    transition: "colors",
    transitionProperty: "background-color, border-color, color",
    "@media (pointer: coarse)": { minHeight: "11" },
    _hover: {
      background: "bg.subtle",
      borderColor: "border.emphasized",
      color: "fg.default",
    },
    focusVisibleRing: "outside",
  }),
  startGuide: css({
    background: "bg.canvas",
    border: "1px solid",
    borderColor: "border.subtle",
    borderRadius: "l2",
    display: "grid",
    gap: "1.5",
    paddingBlock: "3.5",
    paddingInline: "4",
  }),
  startGuideHeader: css({
    alignItems: "center",
    display: "flex",
    flexWrap: "wrap",
    gap: "2",
    justifyContent: "space-between",
  }),
  startGuideName: css({
    color: "fg.default",
    fontSize: "sm",
    fontWeight: "semibold",
  }),
  startGuideFormat: css({
    background: "bg.subtle",
    borderRadius: "l1",
    color: "fg.muted",
    fontFamily: "mono",
    fontSize: "xs",
    paddingBlock: "0.5",
    paddingInline: "2",
  }),
  startGuideBody: css({
    color: "fg.muted",
    fontSize: "sm",
    lineHeight: "1.55",
    margin: "0",
    maxWidth: "60ch",
    textWrap: "pretty",
  }),
  startImport: css({
    alignItems: { base: "stretch", sm: "center" },
    display: "flex",
    flexDirection: { base: "column", sm: "row" },
    flexWrap: "wrap",
    gap: { base: "3", sm: "4" },
    marginBlockStart: "1",
  }),
  startFileButton: css({
    minHeight: "11",
    width: { base: "100%", sm: "auto" },
  }),
  startDropHint: css({
    color: "fg.muted",
    flex: { base: "0 1 auto", sm: "1 1 15rem" },
    fontSize: "sm",
    lineHeight: "1.45",
    margin: "0",
    textWrap: "pretty",
  }),
  startSingle: css({
    display: "grid",
    gap: "2.5",
  }),
  startOr: css({
    color: "fg.muted",
    fontSize: "sm",
    fontWeight: "medium",
    margin: "0",
  }),
  startSecondary: css({
    display: "flex",
    flexWrap: "wrap",
    gap: "2.5",
  }),
  startSecondaryAction: css({
    alignItems: "center",
    appearance: "none",
    background: "transparent",
    border: "1px solid",
    borderColor: "border.subtle",
    borderRadius: "l2",
    color: "fg.default",
    cursor: "pointer",
    display: "inline-flex",
    fontSize: "sm",
    fontWeight: "medium",
    gap: "2",
    minHeight: "11",
    paddingBlock: "2",
    paddingInline: "3.5",
    textDecoration: "none",
    transition: "colors",
    transitionProperty: "background-color, border-color, color",
    "& svg": { color: "fg.muted", flexShrink: "0" },
    _hover: {
      background: "bg.surface",
      borderColor: "border.emphasized",
    },
    _disabled: { layerStyle: "disabled" },
    focusVisibleRing: "outside",
  }),
}
