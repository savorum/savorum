import { onCleanup, onMount } from "solid-js"

import { sessionFetch } from "./session"

export interface LiveChange {
  type: string
  resource?: { type: string; id: string }
  payload?: { list_id?: string }
}
type Listener = (change?: LiveChange) => void
const listeners = new Set<Listener>()
export function publish(change?: LiveChange) {
  for (const listener of listeners) listener(change)
}

/** Subscribe without remounting forms, changing selections, or replacing drafts. */
export function createLiveRefresh(
  prefixes: string[],
  refresh: () => unknown,
  resourceID?: () => string,
): void {
  onMount(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const listener: Listener = (change) => {
      if (
        change &&
        (!prefixes.some((prefix) => change.type.startsWith(prefix)) ||
          (resourceID && change.resource?.id !== resourceID()))
      )
        return
      clearTimeout(timer)
      timer = setTimeout(() => {
        void Promise.resolve()
          .then(refresh)
          .catch(() => undefined)
      }, 200)
    }
    listeners.add(listener)
    onCleanup(() => {
      listeners.delete(listener)
      clearTimeout(timer)
    })
  })
}

/** Opens the library's server-sent change stream, resuming after `cursor` when one is given. */
export function openEventStream(
  libraryID: string,
  cursor: string,
  signal: AbortSignal,
): Promise<Response> {
  return sessionFetch("/api/v1/events", {
    headers: { "X-Savorum-Library": libraryID, ...(cursor ? { "Last-Event-ID": cursor } : {}) },
    signal,
  })
}
