import type { components } from "@/api/schema"

type ShoppingList = components["schemas"]["ShoppingList"]
type ShoppingItem = components["schemas"]["ShoppingItem"]
type ShoppingChange = components["schemas"]["ShoppingChange"]
type Addition = components["schemas"]["GroceryAddition"]

/**
 * Queue contract and shared vectors are in docs/reference/offline-grocery-queue.md.
 */
export interface QueuedChange {
  change: ShoppingChange
  additions?: Addition[]
  created: number
}

const arranging = (kind: ShoppingChange["kind"]) => ["move", "merge", "split"].includes(kind)

export function touchedItems(entry: QueuedChange): string[] {
  return (
    entry.additions?.map((item) => item.id) ?? [
      entry.change.item_id,
      ...(entry.change.merge_item_ids ?? []),
    ]
  )
}

const touches = (entry: QueuedChange, itemID: string) => touchedItems(entry).includes(itemID)

function blankItem(id: string): ShoppingItem {
  return {
    id,
    name: "",
    buy: "",
    needed: "",
    note: "",
    category: "",
    bought: false,
    deleted: false,
    revision: 0,
    fields: {},
    sources: [],
  }
}

function joined(left: string, right: string): string {
  return [left, right].filter(Boolean).join(" + ")
}

function applyChange(rows: ShoppingItem[], change: ShoppingChange): void {
  let item = rows.find((row) => row.id === change.item_id)
  if (!item && change.kind === "add") {
    item = blankItem(change.item_id)
    rows.push(item)
  }
  if (!item) return
  if (change.kind === "move") {
    rows.splice(rows.indexOf(item), 1)
    const anchor = rows.findIndex((row) => row.id === change.after_item_id)
    rows.splice(anchor + 1, 0, item)
  } else if (change.kind === "merge") {
    for (const id of change.merge_item_ids ?? []) {
      const merged = rows.find((row) => row.id === id)
      if (!merged) continue
      item.sources = [...(item.sources ?? []), ...(merged.sources ?? [])]
      item.buy = joined(item.buy, merged.buy)
      item.needed = joined(item.needed, merged.needed)
      item.note = [
        ...new Set(
          [...item.note.split("\n"), ...merged.note.split("\n")]
            .map((line) => line.trim())
            .filter(Boolean),
        ),
      ].join("\n")
      merged.deleted = true
    }
  } else if (change.kind === "remove" || change.kind === "restore") {
    item.deleted = change.kind === "remove"
  } else if (change.kind === "add" || change.kind === "edit") {
    if (change.name !== undefined) item.name = change.name
    if (change.buy !== undefined) item.buy = change.buy
    if (change.note !== undefined) item.note = change.note
    if (change.category !== undefined) item.category = change.category
    if (change.bought !== undefined) item.bought = change.bought
  }
}

function additionChange(change: ShoppingChange, item: Addition): ShoppingChange {
  return {
    id: change.id,
    kind: "add",
    item_id: item.id,
    name: item.name,
    buy: item.buy,
    note: item.note,
    category: item.category,
    base_revision: 0,
  }
}

export function overlay(
  items: readonly ShoppingItem[],
  queue: readonly QueuedChange[],
): ShoppingItem[] {
  const rows = structuredClone([...items])
  for (const entry of queue) {
    for (const change of entry.additions?.map((item) => additionChange(entry.change, item)) ?? [
      entry.change,
    ])
      applyChange(rows, change)
  }
  return rows
}

export function acknowledge(
  queue: readonly QueuedChange[],
  id: string,
  response: ShoppingList,
): QueuedChange[] {
  const accepted = queue.find((entry) => entry.change.id === id)
  const remaining = structuredClone(queue.filter((entry) => entry.change.id !== id))
  if (!accepted) return remaining
  for (const itemID of touchedItems(accepted)) {
    const revision =
      response.applied_revision ?? response.items?.find((item) => item.id === itemID)?.revision ?? 0
    for (const entry of remaining) {
      if (touches(entry, itemID)) {
        entry.change.base_revision = arranging(entry.change.kind) ? response.revision : revision
      }
    }
  }
  return remaining
}

function retry(
  entry: QueuedChange,
  list: ShoppingList,
  draft: ShoppingItem | undefined,
  newID: () => string,
): { entry?: QueuedChange; itemIDs: Map<string, string> } {
  const { change } = entry
  const row = list.items?.find((item) => item.id === change.item_id)
  const itemIDs = new Map<string, string>()
  if (entry.additions && entry.additions.length > 0) {
    const id = newID()
    const additions = entry.additions.map((item) => {
      const fresh = newID()
      itemIDs.set(item.id, fresh)
      return { ...item, id: fresh }
    })
    const first = additions[0]!
    return {
      entry: {
        ...entry,
        change: { ...change, id, item_id: first.id, name: first.name, base_revision: 0 },
        additions,
      },
      itemIDs,
    }
  }
  if (arranging(change.kind) || change.kind === "remove") {
    if (!row || row.deleted) return { itemIDs }
    const base = arranging(change.kind) ? list.revision : row.revision
    return { entry: { ...entry, change: { ...change, id: newID(), base_revision: base } }, itemIDs }
  }
  if (change.kind === "restore") {
    if (!row) return { itemIDs }
    return {
      entry: { ...entry, change: { ...change, id: newID(), base_revision: row.revision } },
      itemIDs,
    }
  }
  if (row && !row.deleted) {
    return {
      entry: {
        ...entry,
        change: { ...change, id: newID(), kind: "edit", base_revision: row.revision },
      },
      itemIDs,
    }
  }
  const id = newID()
  const itemID = newID()
  itemIDs.set(change.item_id, itemID)
  return {
    entry: {
      ...entry,
      change: {
        ...change,
        id,
        kind: "add",
        item_id: itemID,
        base_revision: 0,
        name: change.name ?? draft?.name,
        buy: change.buy ?? draft?.buy,
        note: change.note ?? draft?.note,
        category: change.category ?? draft?.category,
      },
    },
    itemIDs,
  }
}

export function resolveConflict(
  queue: readonly QueuedChange[],
  id: string,
  list: ShoppingList,
  keepMine: boolean,
  newID: () => string,
  draftItems: readonly ShoppingItem[] = list.items ?? [],
): QueuedChange[] {
  const index = queue.findIndex((entry) => entry.change.id === id)
  if (index < 0) return structuredClone([...queue])
  const conflicted = queue[index]!
  const draft = overlay(draftItems, queue).find((item) => item.id === conflicted.change.item_id)
  const replaced = keepMine
    ? retry(conflicted, list, draft, newID)
    : { itemIDs: new Map<string, string>() }
  const result = structuredClone([
    ...queue.slice(0, index),
    ...(replaced.entry ? [replaced.entry] : []),
    ...queue.slice(index + 1),
  ])
  const later = result.slice(index + (replaced.entry ? 1 : 0))
  for (const itemID of touchedItems(conflicted)) {
    const renamed = replaced.itemIDs.get(itemID)
    const row = list.items?.find((item) => item.id === itemID)
    for (const entry of later) {
      if (renamed && entry.change.after_item_id === itemID) entry.change.after_item_id = renamed
      if (!touches(entry, itemID)) continue
      if (renamed) {
        if (entry.change.item_id === itemID) entry.change.item_id = renamed
        if (entry.change.merge_item_ids)
          entry.change.merge_item_ids = entry.change.merge_item_ids.map((id) =>
            id === itemID ? renamed : id,
          )
        for (const addition of entry.additions ?? [])
          if (addition.id === itemID) addition.id = renamed
        entry.change.base_revision = 0
      } else {
        entry.change.base_revision = arranging(entry.change.kind)
          ? list.revision
          : (row?.revision ?? 0)
      }
    }
  }
  return result
}
