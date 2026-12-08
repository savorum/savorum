import { afterEach, beforeEach, describe, expect, test, vi } from "vitest"

import { ApiError, client } from "@/api/client"
import { setAccount } from "@/features/account/account-state"

import {
  createShoppingStore,
  forgetShopping,
  selectedShoppingList,
  selectShoppingList,
  shoppingScope,
} from "./shopping-store"

describe("shopping-store", () => {
  beforeEach(() => {
    localStorage.clear()
    setAccount({
      auth_enabled: false,
      user: null,
      csrf_token: "csrf",
      libraries: [],
      active_library_id: "lib-shop",
    })
  })

  afterEach(() => {
    forgetShopping()
    localStorage.clear()
    setAccount(undefined)
    vi.restoreAllMocks()
  })

  test("selectShoppingList updates selection and scope", () => {
    expect(selectedShoppingList()).toBe("groceries")
    selectShoppingList("pantry")
    expect(selectedShoppingList()).toBe("pantry")
    expect(shoppingScope()).toContain("pantry")
  })

  test("enqueue and items apply optimistic additions, updates, and removals", () => {
    const scope = shoppingScope()!
    vi.spyOn(client, "GET").mockResolvedValue({
      data: { id: "groceries", revision: 1, items: [] },
    } as any)
    vi.spyOn(client, "POST").mockResolvedValue({
      data: { id: "groceries", revision: 2, items: [] },
    } as any)

    const store = createShoppingStore(scope)
    try {
      expect(store.items()).toEqual([])

      store.enqueue({
        item_id: "i1",
        kind: "add",
        base_revision: 0,
        name: "Bananas",
        buy: "1 bunch",
      })
      expect(store.items()).toHaveLength(1)
      expect(store.items()[0].name).toBe("Bananas")
      expect(store.items()[0].buy).toBe("1 bunch")
      expect(store.items()[0].bought).toBe(false)

      store.enqueue({ item_id: "i1", kind: "edit", base_revision: 0, bought: true })
      expect(store.items()[0].bought).toBe(true)

      store.enqueue({ item_id: "i1", kind: "remove", base_revision: 0 })
      expect(store.items()[0].deleted).toBe(true)

      store.enqueue({ item_id: "i1", kind: "restore", base_revision: 0 })
      expect(store.items()[0].deleted).toBe(false)
    } finally {
      store.dispose()
    }
  })

  test("sync handles 409 conflict and resolveConflict resolves it", async () => {
    const scope = shoppingScope()!
    vi.spyOn(client, "GET").mockResolvedValue({
      data: {
        id: "groceries",
        revision: 1,
        items: [
          {
            id: "i2",
            name: "Milk",
            buy: "1L",
            needed: "",
            note: "",
            category: "",
            bought: false,
            deleted: false,
            revision: 1,
            fields: {},
            sources: [],
          },
        ],
      },
    } as any)

    vi.spyOn(client, "POST").mockRejectedValue(new ApiError("conflict", 409, "conflict"))

    const store = createShoppingStore(scope)
    try {
      store.enqueue({ item_id: "i2", kind: "edit", base_revision: 0, bought: true })

      // Wait for async sync attempt to encounter 409
      await vi.waitFor(() => {
        expect(store.conflict()).toBeDefined()
      })

      expect(store.conflict()?.change.item_id).toBe("i2")

      // Discard mine
      store.resolveConflict(false)
      expect(store.conflict()).toBeUndefined()
    } finally {
      store.dispose()
    }
  })

  test("keep mine retries against the item revision fetched after the conflict", async () => {
    const scope = shoppingScope()!
    const item = {
      id: "i3",
      name: "Eggs",
      buy: "12",
      needed: "",
      note: "",
      category: "",
      bought: false,
      deleted: false,
      revision: 1,
      fields: {},
      sources: [],
    }
    const stale = { id: "groceries", revision: 1, items: [item] }
    const fresh = { ...stale, revision: 5, items: [{ ...item, name: "Duck eggs", revision: 4 }] }
    const reads = vi
      .spyOn(client, "GET")
      .mockResolvedValueOnce({ data: stale } as any)
      .mockResolvedValue({ data: fresh } as any)
    const writes = vi
      .spyOn(client, "POST")
      .mockRejectedValueOnce(new ApiError("conflict", 409, "conflict"))
      .mockResolvedValue({ data: fresh } as any)

    const store = createShoppingStore(scope)
    try {
      store.enqueue({ item_id: "i3", kind: "edit", base_revision: 1, buy: "6" })
      await vi.waitFor(() => {
        expect(store.conflict()).toBeDefined()
      })

      expect(reads).toHaveBeenCalledTimes(2)
      expect(store.list()?.revision).toBe(5)
      const rejectedID = store.conflict()?.change.id
      store.resolveConflict(true)
      expect(store.conflict()).toBeUndefined()
      await vi.waitFor(() => {
        expect(store.pending()).toHaveLength(0)
      })
      expect(writes.mock.calls[1]).toMatchObject([
        "/api/v1/shopping/lists/{list_id}/changes",
        { body: { item_id: "i3", kind: "edit", base_revision: 4, buy: "6" } },
      ])
      expect(writes.mock.calls[1]?.[1]).not.toMatchObject({ body: { id: rejectedID } })
    } finally {
      store.dispose()
    }
  })

  test("forgetShopping removes storage keys and resets selection", () => {
    selectShoppingList("bulk-order")
    localStorage.setItem("savorum.shopping.v1:test-key", "value")
    expect(selectedShoppingList()).toBe("bulk-order")

    forgetShopping()
    expect(selectedShoppingList()).toBe("groceries")
    expect(localStorage.getItem("savorum.shopping.v1:test-key")).toBeNull()
  })

  test.each([
    { status: 403, code: "forbidden", refreshFails: false },
    { status: 404, code: "not-found", refreshFails: false },
    { status: 404, code: "not-found", refreshFails: true },
    { status: 422, code: "invalid", refreshFails: false },
  ])(
    "sync treats $status (refreshFails=$refreshFails) as resolvable instead of retrying forever",
    async ({ status, code, refreshFails }) => {
      vi.useFakeTimers()
      const scope = shoppingScope()!
      const list = { id: "groceries", revision: 1, items: [] }
      const reads = vi
        .spyOn(client, "GET")
        .mockResolvedValueOnce({ data: list } as any)
        .mockResolvedValueOnce({ data: list } as any)
      if (refreshFails) {
        reads.mockRejectedValueOnce(new ApiError(code, status, code))
      }
      reads.mockResolvedValue({ data: list } as any)

      const writes = vi
        .spyOn(client, "POST")
        .mockRejectedValueOnce(new ApiError(code, status, code))
        .mockResolvedValue({ data: { id: "groceries", revision: 2, items: [] } } as any)

      const store = createShoppingStore(scope)
      try {
        await vi.advanceTimersByTimeAsync(1)
        store.enqueue({ item_id: "bad-item", kind: "edit", base_revision: 1, name: "Stale" })
        store.enqueue({ item_id: "next-item", kind: "add", base_revision: 0, name: "Apples" })
        await vi.advanceTimersByTimeAsync(1)

        expect(store.conflict()?.change.item_id).toBe("bad-item")
        expect(writes).toHaveBeenCalledTimes(1)

        // Subsequent poll ticks do not retry the rejected change while paused.
        await vi.advanceTimersByTimeAsync(30_000)
        expect(writes).toHaveBeenCalledTimes(1)

        // Discarding the rejected change unblocks the queued change behind it.
        store.resolveConflict(false)
        await vi.advanceTimersByTimeAsync(1)
        expect(store.conflict()).toBeUndefined()
        expect(store.pending()).toHaveLength(0)
        expect(writes).toHaveBeenCalledTimes(2)
      } finally {
        store.dispose()
        vi.useRealTimers()
      }
    },
  )

  test("sync keeps retrying transient 503 errors without flagging a conflict", async () => {
    vi.useFakeTimers()
    const scope = shoppingScope()!
    vi.spyOn(client, "GET").mockResolvedValue({
      data: { id: "groceries", revision: 1, items: [] },
    } as any)
    const writes = vi
      .spyOn(client, "POST")
      .mockRejectedValueOnce(new ApiError("unavailable", 503, "unavailable"))
      .mockResolvedValue({ data: { id: "groceries", revision: 2, items: [] } } as any)

    const store = createShoppingStore(scope)
    try {
      await vi.advanceTimersByTimeAsync(1)
      store.enqueue({ item_id: "retry-item", kind: "add", base_revision: 0, name: "Oats" })
      await vi.advanceTimersByTimeAsync(1)

      expect(store.conflict()).toBeUndefined()
      expect(store.pending()).toHaveLength(1)
      expect(writes).toHaveBeenCalledTimes(1)

      await vi.advanceTimersByTimeAsync(10_000)
      expect(writes).toHaveBeenCalledTimes(2)
      expect(store.pending()).toHaveLength(0)
    } finally {
      store.dispose()
      vi.useRealTimers()
    }
  })

  test("idle shopping retries pending edits, then pauses reads until input", async () => {
    vi.useFakeTimers()
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
    const reads = vi.spyOn(client, "GET").mockRejectedValue(new Error("Offline"))
    const writes = vi.spyOn(client, "POST").mockResolvedValue({
      data: { id: "groceries", revision: 2, items: [] },
    } as any)
    const store = createShoppingStore(shoppingScope()!)
    try {
      await vi.advanceTimersByTimeAsync(1)
      store.enqueue({ item_id: "idle-item", kind: "add", base_revision: 0, name: "Bread" })
      await vi.advanceTimersByTimeAsync(130_000)
      expect(store.pending()).toHaveLength(1)
      reads.mockResolvedValue({ data: { id: "groceries", revision: 1, items: [] } } as any)
      await vi.advanceTimersByTimeAsync(10_000)
      expect(writes).toHaveBeenCalledTimes(1)
      expect(store.pending()).toHaveLength(0)
      const completedReads = reads.mock.calls.length
      await vi.advanceTimersByTimeAsync(30_000)
      expect(reads).toHaveBeenCalledTimes(completedReads)
      window.dispatchEvent(new Event("keydown"))
      await vi.advanceTimersByTimeAsync(1)
      expect(reads).toHaveBeenCalledTimes(completedReads + 1)
    } finally {
      store.dispose()
      vi.useRealTimers()
    }
  })
})

test("atomic addition batches survive restart and retain dependencies for every item", async () => {
  localStorage.clear()
  setAccount({
    auth_enabled: false,
    user: null,
    csrf_token: "csrf",
    libraries: [],
    active_library_id: "batch-library",
  })
  const get = vi.spyOn(client, "GET").mockRejectedValue(new Error("Offline"))
  const post = vi.spyOn(client, "POST").mockResolvedValue({
    data: { id: "groceries", revision: 1, applied_revision: 1, items: [] },
  } as any)
  const scope = shoppingScope()!
  const first = createShoppingStore(scope)
  const additions = [
    { id: "milk", name: "Milk" },
    { id: "eggs", name: "Eggs" },
  ]
  expect(first.enqueueAdditions(additions)).toBe(true)
  additions[1]!.name = "Changed draft"
  const key = first.pending()[0]!.change.id
  first.enqueue({ kind: "edit", item_id: "eggs", base_revision: 0, buy: "1 dozen" })
  await vi.waitFor(() => expect(first.syncing()).toBe(false))
  first.dispose()
  get.mockResolvedValue({ data: { id: "groceries", revision: 0, items: [] } } as any)
  const recovered = createShoppingStore(scope)
  try {
    await vi.waitFor(() => expect(recovered.pending()).toHaveLength(0))
    const calls = post.mock.calls as unknown as [string, unknown][]
    const [path, request] = calls[0]!
    expect(path).toBe("/api/v1/shopping/lists/{list_id}/items")
    expect(request).toMatchObject({
      body: {
        items: [
          { id: "milk", name: "Milk" },
          { id: "eggs", name: "Eggs" },
        ],
      },
      params: { header: { "Idempotency-Key": key } },
    })
    expect(calls[1]![1]).toMatchObject({ body: { item_id: "eggs", base_revision: 1 } })
  } finally {
    recovered.dispose()
    forgetShopping()
    localStorage.clear()
    setAccount(undefined)
    vi.restoreAllMocks()
  }
})
