import assert from "node:assert/strict"
import test from "node:test"

import { createLineReadings } from "./line-readings.ts"

test("each editor waits only for its own readings", async () => {
  const first = createLineReadings()
  const second = createLineReadings()
  let finish = (_value: string) => {}
  const reading = first.track(new Promise<string>((resolve) => (finish = resolve)))
  assert.equal(first.pending(), 1)
  assert.equal(second.pending(), 0)
  await second.settled()
  finish("read")
  assert.equal(await reading, "read")
  await first.settled()
  assert.equal(first.pending(), 0)
})

test("a failed reading still settles", async () => {
  const readings = createLineReadings()
  await readings.track(Promise.reject(new Error("offline"))).catch(() => undefined)
  await readings.settled()
  assert.equal(readings.pending(), 0)
})
