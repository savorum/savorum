import { expect, test } from "vitest"

import vectors from "../../../../testdata/golden/shopping-text.json"
import type { ShoppingItem } from "./shopping-store"
import { shoppingText } from "./shopping-text"

type FixtureItem = Partial<Omit<ShoppingItem, "sources">> & {
  name: string
  sources?: { note: string; unit?: string }[]
}

for (const vector of vectors) {
  test(vector.name, () => {
    const items: ShoppingItem[] = vector.items.map(({ sources, ...item }: FixtureItem, index) => ({
      id: String(index),
      buy: "",
      needed: "",
      category: "",
      note: "",
      bought: false,
      deleted: false,
      revision: 1,
      fields: {},
      ...item,
      sources:
        sources?.map((source) => ({
          id: "s",
          name: item.name,
          label: "Recipe",
          quantity: "",
          ...source,
        })) ?? [],
    }))
    expect(shoppingText(items, "Other")).toBe(vector.plain)
    expect(shoppingText(items, "Other", true)).toBe(vector.headed)
  })
}
