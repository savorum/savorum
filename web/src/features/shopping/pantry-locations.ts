/** One location, however it was capitalised or spaced. */
export const locationKey = (value?: string) => (value ?? "").trim().toLocaleLowerCase()

/** The distinct locations in use, each in its first spelling, in reading order. */
export function pantryLocations(values: (string | undefined)[], locale?: string): string[] {
  const seen = new Map<string, string>()
  for (const value of values) {
    const key = locationKey(value)
    if (key && !seen.has(key)) seen.set(key, value!.trim())
  }
  return [...seen.values()].sort((a, b) => a.localeCompare(b, locale))
}
