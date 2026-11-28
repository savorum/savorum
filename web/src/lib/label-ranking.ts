export interface RankableLabel {
  name: string
  kind: string
  recipeCount: number
}

export function labelScore(label: RankableLabel, libraryTotal?: number): number {
  if (label.recipeCount <= 0) return 0
  let value = Math.log(1 + label.recipeCount)
  if (label.kind === "course" || label.kind === "cuisine" || label.kind === "dietary") value *= 1.3
  if (label.recipeCount === 1) value *= 0.5
  if (
    libraryTotal !== undefined &&
    libraryTotal >= 4 &&
    label.recipeCount * 10 >= libraryTotal * 9
  ) {
    value *= 0.25
  }
  return value
}

export function rankLabels<T extends RankableLabel>(labels: T[], libraryTotal?: number): T[] {
  return labels
    .map((label) => ({ label, score: labelScore(label, libraryTotal) }))
    .sort(
      (a, b) =>
        b.score - a.score ||
        a.label.name.localeCompare(b.label.name, undefined, { sensitivity: "base" }),
    )
    .map((entry) => entry.label)
}

export function topLabels<T extends RankableLabel & { color?: string }>(
  labels: T[],
  limit: number,
  libraryTotal?: number,
): T[] {
  return dedupeLabelsByName(
    rankLabels(
      labels.filter((label) => label.recipeCount > 0),
      libraryTotal,
    ),
  ).slice(0, limit)
}

/**
 * Collapses labels that share a case-insensitive display name (for example a
 * course facet and a method facet or tag with the same text), keeping the
 * highest-ranked entry and preserving a swatch colour if any duplicate has one.
 */
export function dedupeLabelsByName<T extends { name: string; color?: string }>(labels: T[]): T[] {
  const seen = new Map<string, number>()
  const result: T[] = []
  for (const label of labels) {
    const key = label.name.trim().toLocaleLowerCase()
    const existing = seen.get(key)
    if (existing === undefined) {
      seen.set(key, result.length)
      result.push(label)
    } else if (!result[existing].color && label.color) {
      result[existing] = { ...result[existing], color: label.color }
    }
  }
  return result
}
