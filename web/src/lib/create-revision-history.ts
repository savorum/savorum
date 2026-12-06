import { createResource, createSignal } from "solid-js"

export type RevisionHistoryConfig<TItem, TVersions, TPreview> = {
  id: () => string
  getItem: (id: string) => Promise<TItem>
  listVersions: (id: string) => Promise<TVersions>
  getRevision: (id: string, revision: number) => Promise<TPreview>
  restoreRevision: (id: string, revision: number, current: number) => Promise<unknown>
  onRestored: () => void
}

/**
 * Shared revision browsing and restore state for versioned resources (recipes and books).
 */
export function createRevisionHistory<TItem, TVersions, TPreview>(
  config: RevisionHistoryConfig<TItem, TVersions, TPreview>,
) {
  const [item, { refetch: refetchItem }] = createResource(
    () => config.id(),
    (id) => config.getItem(id),
  )
  const [versions, { refetch }] = createResource(
    () => config.id(),
    (id) => config.listVersions(id),
  )
  const [selected, setSelected] = createSignal<number | undefined>()
  const [preview] = createResource(
    () => (selected() ? { id: config.id(), revision: selected()! } : undefined),
    (request) => config.getRevision(request.id, request.revision),
  )
  const [confirm, setConfirm] = createSignal<number | undefined>()
  const [restoring, setRestoring] = createSignal(false)
  const [error, setError] = createSignal<unknown>()

  const restore = async (revision: number, current: number) => {
    setRestoring(true)
    setError(undefined)
    try {
      await config.restoreRevision(config.id(), revision, current)
      config.onRestored()
    } catch (failure) {
      setError(failure)
      setConfirm(undefined)
      void refetchItem()
      void refetch()
    } finally {
      setRestoring(false)
    }
  }

  return {
    item,
    refetchItem,
    versions,
    refetch,
    selected,
    setSelected,
    preview,
    confirm,
    setConfirm,
    restoring,
    error,
    restore,
  }
}
