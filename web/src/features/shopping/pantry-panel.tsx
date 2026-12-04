import { Link } from "@tanstack/solid-router"
import { Pencil, Search, Trash2 } from "lucide-solid"
import {
  createMemo,
  createResource,
  createSignal,
  createUniqueId,
  For,
  type JSX,
  Show,
  untrack,
} from "solid-js"
import { css, cx } from "styled-system/css"

import { client, expectOk, ifMatch, unwrap } from "@/api/client"
import { createLiveRefresh } from "@/api/live-events"
import type { components } from "@/api/schema"
import { ChangeError, errorMessage, Problem } from "@/components/status"
import { Button } from "@/components/ui/button"
import { buttonLink } from "@/components/ui/button-link"
import { Dialog } from "@/components/ui/dialog"
import { FormField } from "@/components/ui/field"
import { IconButton } from "@/components/ui/icon-button"
import { Input } from "@/components/ui/input"
import { Segmented } from "@/components/ui/segmented"
import { Tooltip } from "@/components/ui/tooltip"
import { createAsyncAction } from "@/lib/create-async-action"
import { calendarDate, formatDate } from "@/lib/date-format"
import { isolate } from "@/lib/direction"
import { interfaceAttributes } from "@/lib/i18n"
import { settled } from "@/lib/settled"
import { uniqueID } from "@/lib/unique-id"
import { amountWithUnit } from "@/lib/units"

import { m } from "../../lib/messages.ts"
import { freshness, orderByFreshness } from "./pantry-freshness"
import { locationKey, pantryLocations } from "./pantry-locations"

type Entry = components["schemas"]["PantryEntry"]
type Draft = components["schemas"]["PantryEntryInput"] & { id: string; revision: number }

export async function loadPantry() {
  return unwrap(await client.GET("/api/v1/pantry"), m.pantry_failed())
}

const styles = {
  body: css({ display: "grid", gap: "3" }),
  empty: css({ color: "fg.muted", margin: "0", paddingBlock: "4" }),
  row: css({
    alignItems: "center",
    borderBottomWidth: "1px",
    borderColor: "border.subtle",
    display: "flex",
    gap: "3",
    minHeight: "14",
    paddingBlock: "2",
  }),
  text: css({ display: "grid", flex: "1", gap: "0.5", minWidth: "0" }),
  name: css({ fontSize: "lg", overflowWrap: "anywhere" }),
  meta: css({ color: "fg.muted", fontSize: "sm", fontVariantNumeric: "tabular-nums" }),
  part: css({ whiteSpace: "nowrap" }),
  due: css({ color: "warning.fg", fontWeight: "medium" }),
  actions: css({ display: "flex", flexShrink: "0", gap: "1" }),
  iconLink: css({ paddingInline: "0" }),
  pair: css({ display: "grid", gap: "4", gridTemplateColumns: "1fr 1fr" }),
  stackedPair: css({
    display: "grid",
    gap: "4",
    gridTemplateColumns: { base: "1fr", sm: "1fr 1fr" },
  }),
  form: css({ display: "grid", gap: "4", paddingBlock: "4" }),
}

function bestBefore(value: string) {
  const date = formatDate(value)
  switch (freshness(value, calendarDate())) {
    case "past":
      return <span class={styles.due}>{m.pantry_past_best_before({ date })}</span>
    case "soon":
      return <span class={styles.due}>{m.pantry_use_soon({ date })}</span>
    default:
      return m.pantry_best_before_value({ date })
  }
}

function details(entry: Entry): JSX.Element[] {
  const amount = entry.amount ? amountWithUnit(entry.amount, entry.unit) : entry.unit
  const parts: JSX.Element[] = [amount, entry.location].filter(Boolean)
  if (entry.best_before) parts.push(bestBefore(entry.best_before))
  return parts.flatMap((part, index) => [
    index ? ` ${m.common_dot_separator()} ` : "",
    <span class={styles.part}>{part}</span>,
  ])
}

function withTooltip(
  label: string,
  control: NonNullable<Parameters<typeof Tooltip>[0]["trigger"]>,
) {
  return <Tooltip content={label} openDelay={250} closeDelay={100} trigger={control} />
}

// Filter values: everything, entries without a location, or one location.
const all = "all"
const none = "none"
const at = (location?: string) => (locationKey(location) ? `at:${locationKey(location)}` : none)

/** Lists the pantry. Adding opens the same dialog as editing an entry. */
export function PantryPanel(props: {
  canEdit: boolean
  adding: boolean
  onAddingChange: (adding: boolean) => void
}) {
  const [entries, { refetch }] = createResource(loadPantry)
  createLiveRefresh(["pantry."], () => refetch())
  const [editing, setEditing] = createSignal<Draft>()
  const { busy, error, run } = createAsyncAction()
  const ordered = () => orderByFreshness(settled(entries) ?? [], calendarDate())
  const locations = createMemo(() =>
    pantryLocations(
      ordered().map((entry) => entry.location),
      interfaceAttributes().lang,
    ),
  )
  const unplaced = () => ordered().some((entry) => !locationKey(entry.location))
  const [chosen, setChosen] = createSignal(all)
  // A filter whose last entry goes away falls back to everything.
  const place = () =>
    (chosen() === none && unplaced()) || locations().some((location) => at(location) === chosen())
      ? chosen()
      : all
  const visible = () =>
    place() === all ? ordered() : ordered().filter((entry) => at(entry.location) === place())
  const blank = createMemo(() =>
    props.adding
      ? {
          id: uniqueID(),
          revision: 0,
          name: "",
          location: untrack(() => locations().find((location) => at(location) === place())),
        }
      : undefined,
  )
  const close = () => {
    setEditing(undefined)
    props.onAddingChange(false)
  }
  function remove(entry: Entry) {
    if (busy()) return
    void run(async () => {
      expectOk(
        await client.DELETE("/api/v1/pantry/{id}", {
          params: { path: { id: entry.id }, header: { "If-Match": ifMatch(entry.revision) } },
        }),
        m.pantry_failed(),
      )
      await refetch()
    })
  }
  return (
    <section class={styles.body} aria-label={m.pantry_title()}>
      <ChangeError error={error()} fallback={m.pantry_failed()} onReload={() => void refetch()} />
      <Show when={entries.error}>
        <Problem message={errorMessage(entries.error, m.pantry_failed())} />
        <div>
          <Button variant="outline" onClick={() => void refetch()}>
            {m.pantry_retry()}
          </Button>
        </div>
      </Show>
      <Show when={entries.state === "ready" && !ordered().length}>
        <p class={styles.empty}>{m.pantry_empty()}</p>
      </Show>
      <Show when={locations().length}>
        <div>
          <Segmented
            label={m.pantry_location()}
            value={place()}
            options={[
              { value: all, label: m.pantry_location_all() },
              ...locations().map((location) => ({ value: at(location), label: location })),
              ...(unplaced() ? [{ value: none, label: m.pantry_location_none() }] : []),
            ]}
            onChange={setChosen}
          />
        </div>
      </Show>
      <div>
        <For each={visible()}>
          {(entry) => {
            const name = () => isolate(entry.name)
            return (
              <div class={styles.row}>
                <p class={styles.text}>
                  <span class={styles.name}>{entry.name}</span>
                  <Show when={details(entry).length}>
                    <span class={styles.meta}>{details(entry)}</span>
                  </Show>
                  <Show when={entry.note}>
                    <span class={styles.meta}>{entry.note}</span>
                  </Show>
                </p>
                <div class={styles.actions}>
                  <Show when={entry.name.trim()}>
                    {withTooltip(m.pantry_find_recipes(), (trigger) => (
                      <Link
                        {...trigger()}
                        class={cx(buttonLink({ variant: "plain" }), styles.iconLink)}
                        to="/"
                        search={{ ingredient: [entry.name.trim()] }}
                        aria-label={m.pantry_find_recipes_with({ name: name() })}
                      >
                        <Search aria-hidden="true" size={18} />
                      </Link>
                    ))}
                  </Show>
                  <Show when={props.canEdit}>
                    {withTooltip(m.pantry_edit(), (trigger) => (
                      <IconButton
                        {...trigger()}
                        variant="plain"
                        aria-label={m.pantry_edit_named({ name: name() })}
                        onClick={() =>
                          setEditing({
                            id: entry.id,
                            revision: entry.revision,
                            name: entry.name,
                            amount: entry.amount,
                            unit: entry.unit,
                            note: entry.note,
                            location: entry.location,
                            semantic_id: entry.semantic_id,
                            best_before: entry.best_before,
                          })
                        }
                      >
                        <Pencil aria-hidden="true" size={18} />
                      </IconButton>
                    ))}
                    {withTooltip(m.pantry_remove(), (trigger) => (
                      <IconButton
                        {...trigger()}
                        variant="plain"
                        disabled={busy()}
                        aria-label={m.pantry_remove_named({ name: name() })}
                        onClick={() => remove(entry)}
                      >
                        <Trash2 aria-hidden="true" size={18} />
                      </IconButton>
                    ))}
                  </Show>
                </div>
              </div>
            )
          }}
        </For>
      </div>
      <Show when={editing() ?? blank()} keyed>
        {(draft) => (
          <PantryEditor
            draft={draft}
            locations={locations()}
            onClose={close}
            onSaved={() => {
              close()
              void refetch()
            }}
            onReload={() => void refetch()}
          />
        )}
      </Show>
    </section>
  )
}

function PantryEditor(props: {
  draft: Draft
  locations: string[]
  onClose: () => void
  onSaved: () => void
  onReload: () => void
}) {
  const [draft, setDraft] = createSignal(untrack(() => props.draft))
  const { busy, error, run } = createAsyncAction()
  const formID = createUniqueId()
  const locationsID = createUniqueId()
  const field = (key: keyof components["schemas"]["PantryEntryInput"]) => ({
    value: draft()[key] ?? "",
    onInput: (event: { currentTarget: HTMLInputElement }) =>
      setDraft((current) => ({ ...current, [key]: event.currentTarget.value })),
  })
  function save() {
    if (busy()) return
    const { id, revision, best_before, ...rest } = draft()
    // The API rejects an empty date.
    const body = best_before ? { ...rest, best_before } : rest
    const onSaved = props.onSaved
    void run(async () => {
      unwrap(
        await client.PUT("/api/v1/pantry/{id}", {
          params: {
            path: { id },
            header: revision ? { "If-Match": ifMatch(revision) } : { "If-None-Match": "*" },
          },
          body,
        }),
        m.pantry_failed(),
      )
      onSaved()
    })
  }
  return (
    <Dialog
      open
      title={props.draft.revision ? m.shopping_edit() : m.shopping_add()}
      closeOnInteractOutside={!busy()}
      onClose={() => props.onClose()}
      contentClass={css({ maxWidth: "32rem" })}
      footer={
        <>
          <Button type="button" variant="plain" disabled={busy()} onClick={() => props.onClose()}>
            {m.pantry_cancel()}
          </Button>
          <Button
            type="submit"
            form={formID}
            colorPalette="accent"
            disabled={busy() || !draft().name.trim()}
          >
            {m.pantry_save()}
          </Button>
        </>
      }
    >
      <form
        id={formID}
        class={styles.form}
        onSubmit={(event) => {
          event.preventDefault()
          save()
        }}
      >
        <ChangeError error={error()} fallback={m.pantry_failed()} onReload={props.onReload} />
        <FormField label={m.shopping_item_name()} required>
          <Input required maxLength={200} {...field("name")} />
        </FormField>
        <div class={styles.pair}>
          <FormField label={m.pantry_amount()}>
            <Input maxLength={100} {...field("amount")} />
          </FormField>
          <FormField label={m.pantry_unit()}>
            <Input maxLength={100} {...field("unit")} />
          </FormField>
        </div>
        <div class={styles.stackedPair}>
          <FormField label={m.pantry_location()}>
            <Input maxLength={100} list={locationsID} {...field("location")} />
          </FormField>
          <FormField label={m.pantry_best_before()}>
            <Input type="date" {...field("best_before")} />
          </FormField>
        </div>
        <datalist id={locationsID}>
          <For each={props.locations}>{(value) => <option value={value} />}</For>
        </datalist>
        <FormField label={m.pantry_note()}>
          <Input maxLength={2000} {...field("note")} />
        </FormField>
      </form>
    </Dialog>
  )
}
