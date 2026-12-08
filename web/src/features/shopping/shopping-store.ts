import { createSignal, untrack } from "solid-js"

import { capabilities } from "@/api/capabilities"
import { ApiError, client, unwrap } from "@/api/client"
import type { components } from "@/api/schema"
import { cookingOwner } from "@/features/cooking/cooking-owner"
import { isPageActive, watchPageActivity } from "@/lib/page-activity"
import { uniqueID } from "@/lib/unique-id"

import { m } from "../../lib/messages.ts"
import {
  type QueuedChange,
  acknowledge,
  overlay,
  resolveConflict as settle,
} from "./shopping-queue.ts"

export type ShoppingList = components["schemas"]["ShoppingList"]
export type ShoppingItem = components["schemas"]["ShoppingItem"]
export type ShoppingChange = components["schemas"]["ShoppingChange"]
type Addition = components["schemas"]["GroceryAddition"]
type Pending = QueuedChange

const RESOLVABLE_STATUSES = new Set([403, 404, 409, 422])

const [selection, setSelection] = createSignal<{ owner: string; id: string }>()

export function selectedShoppingList(): string {
  const owner = JSON.stringify(cookingOwner())
  if (selection()?.owner === owner) return selection()!.id
  try {
    return localStorage.getItem(`savorum.shopping.v1:selection:${owner}`) ?? "groceries"
  } catch {
    return "groceries"
  }
}

export function selectShoppingList(id: string): void {
  const owner = JSON.stringify(cookingOwner())
  setSelection({ owner, id })
  try {
    localStorage.setItem(`savorum.shopping.v1:selection:${owner}`, id)
  } catch {
    /* List contents and queued edits have their own persistence checks. */
  }
}

export function shoppingScope(): string | undefined {
  const owner = cookingOwner()
  return owner ? JSON.stringify({ ...owner, list: selectedShoppingList() }) : undefined
}

export async function mealOnShoppingList(mealID: string): Promise<boolean> {
  const scope = shoppingScope()
  if (!scope) return false
  const owner = JSON.parse(scope) as { principal: string; library: string; list: string }
  const value = unwrap(
    await client.GET("/api/v1/shopping/lists/{list_id}", {
      headers: { "X-Savorum-Principal": owner.principal, "X-Savorum-Library": owner.library },
      params: { path: { list_id: owner.list } },
    }),
    m.shopping_load_failed(),
  )
  return (value.items ?? []).some(
    (item) => !item.deleted && (item.sources ?? []).some((source) => source.meal_id === mealID),
  )
}

export function createShoppingStore(scope: string) {
  const owner = JSON.parse(scope) as { principal: string; library: string; list: string }
  const headers = { "X-Savorum-Principal": owner.principal, "X-Savorum-Library": owner.library }
  const prefix = `savorum.shopping.v1:${scope}:`
  const snapshotKey = `${prefix}snapshot`
  const operationPrefix = `${prefix}operation:`
  const [list, setList] = createSignal<ShoppingList>()
  const [pending, setPending] = createSignal<Pending[]>([])
  const [error, setError] = createSignal<string>()
  const [conflict, setConflict] = createSignal<Pending>()
  const [syncing, setSyncing] = createSignal(false)
  let conflictItems: ShoppingItem[] | undefined
  let stopped = false
  let storageReadable = true

  function reload() {
    try {
      const snapshot = localStorage.getItem(snapshotKey)
      if (snapshot) setList(JSON.parse(snapshot) as ShoppingList)
      const operations: Pending[] = []
      for (let index = 0; index < localStorage.length; index++) {
        const key = localStorage.key(index)
        if (key?.startsWith(operationPrefix)) {
          const value = localStorage.getItem(key)
          if (value) operations.push(JSON.parse(value) as Pending)
        }
      }
      setPending(
        operations.sort((a, b) => a.created - b.created || a.change.id.localeCompare(b.change.id)),
      )
    } catch {
      storageReadable = false
      setError(m.shopping_storage_failed())
    }
  }

  function saveSnapshot(value: ShoppingList) {
    const existing = localStorage.getItem(snapshotKey)
    if (!existing || (JSON.parse(existing) as ShoppingList).revision <= value.revision)
      localStorage.setItem(snapshotKey, JSON.stringify(value))
    reload()
  }

  function items(): ShoppingItem[] {
    return overlay(list()?.items ?? [], pending())
  }

  function saveQueue(next: Pending[]) {
    const kept = new Set(next.map((entry) => entry.change.id))
    for (const entry of next)
      localStorage.setItem(`${operationPrefix}${entry.change.id}`, JSON.stringify(entry))
    for (const entry of pending())
      if (!kept.has(entry.change.id))
        localStorage.removeItem(`${operationPrefix}${entry.change.id}`)
    reload()
  }

  function enqueue(change: Omit<ShoppingChange, "id">) {
    if (!storageReadable || stopped || shoppingScope() !== scope) return false
    const operation: Pending = {
      change: { ...change, id: uniqueID() },
      created: Math.max(Date.now(), ...pending().map((entry) => entry.created + 1)),
    }
    try {
      localStorage.setItem(`${operationPrefix}${operation.change.id}`, JSON.stringify(operation))
      reload()
      void sync()
      return true
    } catch {
      setError(m.shopping_storage_failed())
      return false
    }
  }

  function enqueueAdditions(additions: Addition[]) {
    if (!storageReadable || stopped || shoppingScope() !== scope || !additions.length) return false
    if (
      additions.length > (capabilities()?.limits?.grocery_addition_items ?? 200) ||
      additions.some(
        (item) => !item.name.trim() || new TextEncoder().encode(item.name).length > 200,
      )
    ) {
      setError(m.shopping_save_failed())
      return false
    }
    const operation: Pending = {
      change: {
        id: uniqueID(),
        kind: "add",
        item_id: additions[0]!.id,
        base_revision: 0,
        name: additions[0]!.name,
      },
      additions: structuredClone(additions),
      created: Math.max(Date.now(), ...pending().map((item) => item.created + 1)),
    }
    try {
      localStorage.setItem(`${operationPrefix}${operation.change.id}`, JSON.stringify(operation))
      reload()
      void sync()
      return true
    } catch {
      setError(m.shopping_storage_failed())
      return false
    }
  }

  async function fetchList() {
    return unwrap(
      await client.GET("/api/v1/shopping/lists/{list_id}", {
        headers,
        params: { path: { list_id: owner.list } },
      }),
      m.shopping_load_failed(),
    )
  }

  async function sync() {
    if (!storageReadable || stopped || syncing() || shoppingScope() !== scope || conflict()) return
    setSyncing(true)
    try {
      const value = await fetchList()
      if (stopped || shoppingScope() !== scope) return
      saveSnapshot(value)
      while (pending().length && !stopped && shoppingScope() === scope) {
        const operation = pending()[0]!
        try {
          const updated = unwrap(
            operation.additions
              ? await client.POST("/api/v1/shopping/lists/{list_id}/items", {
                  body: { items: operation.additions },
                  headers,
                  params: {
                    path: { list_id: owner.list },
                    header: { "Idempotency-Key": operation.change.id },
                  },
                })
              : await client.POST("/api/v1/shopping/lists/{list_id}/changes", {
                  body: operation.change,
                  headers,
                  params: { path: { list_id: owner.list } },
                }),
            m.shopping_save_failed(),
          )
          if (stopped || shoppingScope() !== scope) return
          saveSnapshot(updated)
          saveQueue(acknowledge(pending(), operation.change.id, updated))
        } catch (cause) {
          if (
            cause instanceof ApiError &&
            RESOLVABLE_STATUSES.has(cause.status) &&
            !stopped &&
            shoppingScope() === scope
          ) {
            const draftItems = list()?.items ?? []
            try {
              const current = await fetchList()
              if (stopped || shoppingScope() !== scope) return
              saveSnapshot(current)
            } catch {
              /* Keep the last snapshot so the user can still discard a rejected change. */
            }
            if (stopped || shoppingScope() !== scope) return
            conflictItems = draftItems
            setConflict(operation)
          }
          throw cause
        }
      }
      setError(undefined)
    } catch (cause) {
      if (!stopped) setError(cause instanceof Error ? cause.message : m.shopping_save_failed())
    } finally {
      setSyncing(false)
    }
  }

  function resolveConflict(keepMine: boolean) {
    const operation = conflict()
    const current = list()
    if (!operation || !current || stopped || shoppingScope() !== scope) return
    try {
      saveQueue(settle(pending(), operation.change.id, current, keepMine, uniqueID, conflictItems))
    } catch {
      setError(m.shopping_storage_failed())
      return
    }
    conflictItems = undefined
    setConflict(undefined)
    void sync()
  }

  reload()
  const onStorage = (event: StorageEvent) => {
    if (event.key?.startsWith(prefix)) reload()
  }
  window.addEventListener("storage", onStorage)
  const stopActivity = watchPageActivity((active) => {
    untrack(() => {
      if (active || pending().length) void sync()
    })
  })
  const interval = window.setInterval(() => {
    if (isPageActive() || pending().length) void sync()
  }, 10000)
  untrack(() => {
    void sync()
  })
  return {
    list,
    items,
    pending,
    error,
    conflict,
    syncing,
    enqueue,
    enqueueAdditions,
    sync,
    resolveConflict,
    dispose() {
      stopped = true
      window.clearInterval(interval)
      window.removeEventListener("storage", onStorage)
      stopActivity()
    },
  }
}

export function forgetShopping(): void {
  setSelection(undefined)
  for (const key of Object.keys(localStorage))
    if (key.startsWith("savorum.shopping.v1:")) localStorage.removeItem(key)
}
