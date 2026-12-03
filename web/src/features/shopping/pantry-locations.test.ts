import { describe, expect, it } from "vitest"

import { locationKey, pantryLocations } from "./pantry-locations"

describe("pantry locations", () => {
  it("lists each location once, in its first spelling", () => {
    expect(pantryLocations(["Fridge", " fridge ", undefined, "", "Chest freezer"], "en")).toEqual([
      "Chest freezer",
      "Fridge",
    ])
  })

  it("matches spellings that differ only in case and spacing", () => {
    expect(locationKey(" Chest Freezer")).toBe(locationKey("chest freezer"))
    expect(locationKey(undefined)).toBe("")
  })
})
