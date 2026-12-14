import { neededText, rowNote, shoppingSections } from "./shopping-display"
import type { ShoppingItem } from "./shopping-store"

export function canShareItem(item: ShoppingItem): boolean {
  return !item.bought && !item.deleted && !item.merged_into && !!item.name.trim()
}

function singleLine(text: string): string {
  return text.trim().replace(/\s+/gu, " ")
}

function itemLine(item: ShoppingItem): string {
  const amount =
    item.buy.trim() || neededText(item.needed.trim(), item.sources).replaceAll("≈ ", "")
  const note = singleLine(rowNote(item, ", "))
  const suffix = note && !(note.startsWith("(") && note.endsWith(")")) ? "(" + note + ")" : note
  return singleLine([amount, item.name.trim(), suffix].join(" "))
}

export function shoppingText(
  items: ShoppingItem[],
  otherLabel: string,
  includeHeadings = false,
): string {
  const rows = items.filter(canShareItem)
  const lines = new Map(rows.map((item) => [item.id, itemLine(item)]))
  const sections = shoppingSections(rows, otherLabel)
  const headings = includeHeadings && sections.some((section) => section.key)
  return sections
    .map(({ label, ids }) => {
      const body = ids.map((id) => lines.get(id)).join("\n")
      return headings ? singleLine(label) + "\n" + body : body
    })
    .join(headings ? "\n\n" : "\n")
}
