import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

import type { components } from "@/api/schema"

import { type QueuedChange, acknowledge, overlay, resolveConflict } from "./shopping-queue.ts"

type ShoppingList = components["schemas"]["ShoppingList"]
type ShoppingItem = components["schemas"]["ShoppingItem"]

interface Vector {
  name: string
  list: ShoppingList
  queue: Omit<QueuedChange, "created">[]
  step: {
    overlay?: object
    acknowledge?: { id: string; response: ShoppingList }
    resolve?: { id: string; keep_mine: boolean; new_ids: string[] }
  }
  expected: { items?: unknown; queue?: unknown }
}

const { vectors } = JSON.parse(
  readFileSync(new URL("../../../../testdata/golden/grocery-queue.json", import.meta.url), "utf8"),
) as { vectors: Vector[] }

const shown = (item: ShoppingItem) => ({
  id: item.id,
  name: item.name,
  buy: item.buy,
  needed: item.needed,
  note: item.note,
  category: item.category,
  bought: item.bought,
  deleted: item.deleted,
  revision: item.revision,
  sources: (item.sources ?? []).map((source) => source.id),
})

const queued = (entries: QueuedChange[]) =>
  JSON.parse(
    JSON.stringify(entries.map(({ change, additions }) => ({ change, additions }))),
  ) as unknown

test("the grocery queue follows the shared vectors", () => {
  assert.ok(vectors.length >= 20)
  for (const { name, list, queue, step, expected } of vectors) {
    const pending = queue.map((entry, created) => ({ ...entry, created }))
    if (step.acknowledge) {
      const { id, response } = step.acknowledge
      assert.deepEqual(queued(acknowledge(pending, id, response)), expected.queue, name)
    } else if (step.resolve) {
      const { id, keep_mine, new_ids } = step.resolve
      const ids = [...new_ids]
      const next = () => {
        const value = ids.shift()
        assert.ok(value, `${name}: more new IDs than the vector gives`)
        return value
      }
      assert.deepEqual(
        queued(resolveConflict(pending, id, list, keep_mine, next)),
        expected.queue,
        name,
      )
      assert.equal(ids.length, 0, `${name}: unused new IDs`)
    } else {
      assert.deepEqual(overlay(list.items ?? [], pending).map(shown), expected.items, name)
    }
  }
})
