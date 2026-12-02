import { expect, test } from "vitest"

import { ApiError, expectOk } from "./client"

test("a refusal without a problem body still fails", () => {
  const response = new Response(null, { status: 502 })

  expect(() => expectOk({ response }, "Could not save.")).toThrow(ApiError)
})

test("an empty success passes", () => {
  const response = new Response(null, { status: 204 })

  expect(() => expectOk({ response }, "Could not save.")).not.toThrow()
})
