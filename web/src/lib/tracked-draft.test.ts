import assert from "node:assert/strict"
import test from "node:test"

import { createTrackedDraft, sameValue } from "./tracked-draft.ts"

interface Document {
  title: string
  note?: string
  sections: { id: string; items: string[] }[]
}

const saved = (): Document => ({
  title: "Bread",
  sections: [{ id: "a", items: ["flour", "water"] }],
})

test("documents compare by structure, as the JSON that is sent", () => {
  assert.equal(sameValue({ a: 1, b: [1, { c: 2 }] }, { b: [1, { c: 2 }], a: 1 }), true)
  assert.equal(sameValue({ a: 1, b: undefined }, { a: 1 }), true)
  assert.equal(sameValue({ a: [1, 2] }, { a: [2, 1] }), false)
  assert.equal(sameValue({ a: [] }, { a: {} }), false)
  assert.equal(sameValue({ a: null }, { a: undefined }), false)
  assert.equal(sameValue(Number.NaN, Number.NaN), true)
})

test("a write marks only the field it touched, and writing it back clears it", () => {
  const draft = createTrackedDraft(saved())
  assert.equal(draft.changed(), false)
  draft.set("title", "Rye bread")
  assert.deepEqual([...draft.changedFields()], ["title"])
  draft.set("sections", 0, "items", 1, "rye")
  assert.deepEqual([...draft.changedFields()].sort(), ["sections", "title"])
  draft.set("title", "Bread")
  draft.set("sections", 0, "items", 1, "water")
  assert.equal(draft.changed(), false)
  assert.equal(draft.edits(), 4)
})

test("a field added and cleared again is not a change", () => {
  const draft = createTrackedDraft(saved())
  draft.set("note", "Overnight")
  assert.equal(draft.changed(), true)
  draft.set("note", undefined)
  assert.equal(draft.changed(), false)
})

test("a whole-document update measures every field", () => {
  const draft = createTrackedDraft(saved())
  draft.set((current) => ({ ...current, title: "Rye", note: "Overnight" }))
  assert.deepEqual([...draft.changedFields()].sort(), ["note", "title"])
})

test("a recovered draft is changed from the start and leaves its baseline alone", () => {
  const baseline = saved()
  const draft = createTrackedDraft({ ...saved(), title: "Recovered" }, baseline)
  assert.deepEqual([...draft.changedFields()], ["title"])
  draft.set("sections", 0, "items", 0, "rye flour")
  assert.equal(baseline.sections[0]!.items[0], "flour")
})

test("rebasing measures the draft against what was saved", () => {
  const draft = createTrackedDraft(saved())
  draft.set("title", "Rye")
  draft.set("note", "Overnight")
  draft.rebase({ ...saved(), title: "Rye" })
  assert.deepEqual([...draft.changedFields()], ["note"])
})
