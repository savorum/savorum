import { batch, createSignal, untrack } from "solid-js"
import { type SetStoreFunction, type Store, createStore, unwrap } from "solid-js/store"

/**
 * Structural equality for API documents. A property holding `undefined` counts
 * as absent and key order is ignored, as for the JSON that is sent.
 */
export function sameValue(a: unknown, b: unknown): boolean {
  if (a === b || (Number.isNaN(a) && Number.isNaN(b))) return true
  if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false
    return a.every((item, index) => sameValue(item, b[index]))
  }
  const left = a as Record<string, unknown>
  const right = b as Record<string, unknown>
  const keys = Object.keys(left).filter((key) => left[key] !== undefined)
  if (keys.length !== Object.keys(right).filter((key) => right[key] !== undefined).length)
    return false
  return keys.every((key) => sameValue(left[key], right[key]))
}

/** An editable copy of a document that knows which top-level fields differ from its baseline. */
export interface TrackedDraft<T extends object> {
  readonly value: Store<T>
  readonly set: SetStoreFunction<T>
  /** Top-level fields whose value differs from the baseline. */
  readonly changedFields: () => ReadonlySet<keyof T>
  readonly changed: () => boolean
  /** Counts writes, including writes that restore a baseline value. */
  readonly edits: () => number
  /** Measures the draft against a new baseline. */
  readonly rebase: (baseline: T) => void
}

/**
 * Field writes compare only the affected top-level fields against the baseline.
 */
export function createTrackedDraft<T extends object>(
  initial: T,
  baseline: T = initial,
): TrackedDraft<T> {
  const [value, setValue] = createStore<T>(structuredClone(unwrap(initial)))
  let base = baseline
  const [edits, setEdits] = createSignal(0)
  const [changedFields, setChangedFields] = createSignal<ReadonlySet<keyof T>>(new Set())

  const allFields = () =>
    new Set([...Object.keys(unwrap(value)), ...Object.keys(base)] as (keyof T)[])

  const measure = (fields: Iterable<keyof T>) => {
    const raw = unwrap(value)
    const current = untrack(changedFields)
    const next = new Set(current)
    for (const field of fields) {
      if (sameValue(raw[field], base[field])) next.delete(field)
      else next.add(field)
    }
    if (next.size !== current.size || [...next].some((field) => !current.has(field)))
      setChangedFields(next)
  }
  measure(allFields())

  const set = ((...args: unknown[]) => {
    const [first] = args
    // A path names the fields it writes; a whole-document update may write any of them.
    const fields =
      args.length > 1 && typeof first === "string"
        ? [first as keyof T]
        : args.length > 1 && Array.isArray(first)
          ? (first as (keyof T)[])
          : undefined
    batch(() => {
      ;(setValue as (...parts: unknown[]) => void)(...args)
      measure(fields ?? allFields())
      setEdits((count) => count + 1)
    })
  }) as SetStoreFunction<T>

  return {
    value,
    set,
    changedFields,
    changed: () => changedFields().size > 0,
    edits,
    rebase: (next) => {
      base = next
      measure(allFields())
    },
  }
}
