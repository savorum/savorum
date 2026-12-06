import { type Accessor, createSignal, onCleanup } from "solid-js"

/**
 * Tracks a CSS media query reactively and cleans up its listener on disposal.
 */
export function createMediaQuery(query: string, fallback = true): Accessor<boolean> {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return () => fallback
  }
  const list = window.matchMedia(query)
  const [matches, setMatches] = createSignal(list.matches)
  const update = (event: MediaQueryListEvent) => setMatches(event.matches)
  list.addEventListener("change", update)
  onCleanup(() => list.removeEventListener("change", update))
  return matches
}
