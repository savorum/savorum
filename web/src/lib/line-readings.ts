import { createContext, createSignal, useContext } from "solid-js"

/**
 * Ingredient lines the server is still reading. An editor waits for them
 * before it saves, and counts them as unsaved work while they are out.
 */
export interface LineReadings {
  /** How many lines are being read. */
  readonly pending: () => number
  /** Tracks a reading until it settles, whichever way it ends. */
  readonly track: <T>(reading: Promise<T>) => Promise<T>
  /** Resolves once every line being read has been read or has failed. */
  readonly settled: () => Promise<void>
}

export function createLineReadings(): LineReadings {
  const pending = new Set<Promise<unknown>>()
  const [count, setCount] = createSignal(0)
  return {
    pending: count,
    track: (reading) => {
      pending.add(reading)
      setCount(pending.size)
      const done = () => {
        pending.delete(reading)
        setCount(pending.size)
      }
      reading.then(done, done)
      return reading
    },
    settled: async () => {
      while (pending.size > 0) await Promise.allSettled([...pending])
    },
  }
}

/** Readings for rows shown outside an editor. */
const shared = createLineReadings()

/** The readings of the editor that contains a row. */
export const LineReadingsContext = createContext<LineReadings>(shared)

export const useLineReadings = (): LineReadings => useContext(LineReadingsContext)

export const readingsPending = shared.pending
export const readingsSettled = shared.settled
