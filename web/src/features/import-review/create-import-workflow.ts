import { type Accessor, createEffect, createSignal, onCleanup } from "solid-js"

import { capabilities } from "@/api/capabilities"
import {
  getImportJob,
  importJobFinished,
  listImportJobItems,
  startImportJob,
} from "@/api/import-jobs"
import {
  type ImportPreview,
  type ImportPreviewItem,
  cancelImportPreview,
  editImportPreviewText,
  previewExternalRecipes,
  previewRecipeURL,
  previewRecipeURLs,
  readImportPreview,
  updateImportPreviewStepIngredients,
} from "@/api/import-previews"
import type { ImportPhase } from "@/lib/import-progress"
import { defaultOCRLanguage } from "@/lib/languages"

import { m } from "../../lib/messages.ts"
import { createImportReview } from "./create-import-review"
import { createMeasurementResolution } from "./create-measurement-resolution"

export type SavedRecipeView = "read" | "edit"

export function clipboardImageFiles(data: DataTransfer | null | undefined): File[] {
  if (!data) return []
  const files: File[] = []
  if (data.items) {
    for (const item of Array.from(data.items)) {
      if (item.kind !== "file" || !item.type.startsWith("image/")) continue
      const file = item.getAsFile()
      if (file) files.push(normalizePastedImage(file))
    }
  }
  if (files.length === 0 && data.files) {
    for (const file of Array.from(data.files)) {
      if (file.type.startsWith("image/")) files.push(normalizePastedImage(file))
    }
  }
  return files
}

function normalizePastedImage(file: File): File {
  if (file.name && file.name.trim() !== "") return file
  const subtype =
    file.type
      .split("/")[1]
      ?.split(";")[0]
      ?.replace(/[^a-z0-9]/gi, "") || "png"
  return new File([file], `pasted-image.${subtype}`, { type: file.type })
}

const savePollInterval = 500
const ocrLanguageStorageKey = "savorum.ocrLanguage"

function readStoredOCRLanguage(): string {
  try {
    return globalThis.localStorage?.getItem(ocrLanguageStorageKey)?.trim() ?? ""
  } catch {
    return ""
  }
}

function writeStoredOCRLanguage(value: string) {
  try {
    if (value) globalThis.localStorage?.setItem(ocrLanguageStorageKey, value)
    else globalThis.localStorage?.removeItem(ocrLanguageStorageKey)
  } catch {
    // Storage may be unavailable in private browsing or test environments.
  }
}

export function createImportWorkflow(
  capture: Accessor<string | undefined>,
  onJob: (id: string, remainingPreviewID?: string) => Promise<void>,
  staged: Accessor<string | undefined> = () => undefined,
  onRecipe?: (entryID: string, view: SavedRecipeView) => Promise<void>,
) {
  const review = createImportReview()
  let disposed = false
  const [mutationBusy, setMutationBusy] = createSignal(false)
  // Mutations are exclusive across text edits, apply/undo, staging and job handoff.
  // A client cancellation never releases this lock before the request settles.
  const beginMutation = () => {
    if (disposed || mutationBusy()) return false
    setMutationBusy(true)
    return true
  }
  const endMutation = () => setMutationBusy(false)
  const measurement = createMeasurementResolution(review, {
    busy: mutationBusy,
    begin: beginMutation,
    end: endMutation,
  })
  const { importPreview, selectedImports, retainedSources, importChoices } = review
  const [importing, setImporting] = createSignal(false)
  const [previewing, setPreviewing] = createSignal(false)
  const [importPhase, setImportPhase] = createSignal<ImportPhase>({ kind: "idle" })
  const [importError, setImportError] = createSignal<unknown>()
  const [urlImportOpen, setURLImportOpen] = createSignal(false)
  const [textImportOpen, setTextImportOpen] = createSignal(false)
  const [editingTextItem, setEditingTextItem] = createSignal<ImportPreviewItem>()
  const [urlImport, setURLImport] = createSignal("")
  const [urlImportError, setURLImportError] = createSignal<unknown>()
  const [ocrLanguage, setOCRLanguageSignal] = createSignal(readStoredOCRLanguage())
  const [stagedFiles, setStagedFiles] = createSignal<readonly File[]>([])
  let previewController: AbortController | undefined

  const setOCRLanguage = (value: string) => {
    const trimmed = value.trim()
    setOCRLanguageSignal(trimmed)
    writeStoredOCRLanguage(trimmed)
  }

  const effectiveOCRLanguage = () => {
    const installed = capabilities()?.ocr_languages ?? []
    const chosen = ocrLanguage().trim()
    if (chosen && (installed.length === 0 || installed.includes(chosen))) return chosen
    return installed.length > 1 ? defaultOCRLanguage(installed) : ""
  }

  const prepareImportPreview = async (
    opening: ImportPhase,
    load: (signal: AbortSignal) => Promise<ImportPreview>,
  ) => {
    if (!beginMutation()) return false
    const controller = new AbortController()
    previewController = controller
    const finish = () => {
      if (previewController !== controller) return
      setPreviewing(false)
      setImportPhase({ kind: "idle" })
      previewController = undefined
    }
    setPreviewing(true)
    setImportPhase(opening)
    setImportError(undefined)
    try {
      const previous = importPreview()
      if (previous.id) {
        await cancelImportPreview(previous.id)
        // The old preview is no longer usable even if the subsequent upload fails.
        if (!disposed) review.closeSession()
      }
      if (controller.signal.aborted || disposed) return false
      const staged = await load(controller.signal)
      if (controller.signal.aborted || disposed) return false
      finish()
      review.startSession(staged)
      return true
    } catch (error) {
      if (!disposed && !controller.signal.aborted) setImportError(error)
      return false
    } finally {
      finish()
      endMutation()
    }
  }

  const stageImportFiles = (files: readonly File[]) => {
    const total = files.reduce((bytes, file) => bytes + file.size, 0)
    const selectedLanguage = effectiveOCRLanguage()
    setStagedFiles(files)
    return prepareImportPreview(
      { kind: "uploading", files: files.length, sent: 0, total },
      (signal) =>
        previewExternalRecipes(files, {
          signal,
          ...(selectedLanguage ? { ocrLanguage: selectedLanguage } : {}),
          onUpload: ({ sent, total: reported }) =>
            !signal.aborted &&
            !disposed &&
            setImportPhase({
              kind: "uploading",
              files: files.length,
              sent,
              total: reported || total,
            }),
          onReading: () =>
            !signal.aborted &&
            !disposed &&
            setImportPhase({ kind: "reading", files: files.length }),
        }),
    ).then(() => undefined)
  }

  const canRescanOCR = () =>
    stagedFiles().length > 0 &&
    (capabilities()?.ocr_languages?.length ?? 0) > 1 &&
    importPreview().items.some((item) => item.source.format_id === "document")

  const rescanOCR = (language: string) => {
    setOCRLanguage(language)
    const files = stagedFiles()
    if (files.length === 0) return Promise.resolve()
    return stageImportFiles(files)
  }

  const stageImportURL = async () => {
    const rawLines = urlImport()
      .split(/\s+/)
      .map((item) => item.trim())
      .filter(Boolean)
    const parsedURLs: string[] = []
    try {
      if (rawLines.length === 0) throw new Error()
      for (const entry of rawLines) {
        const parsed = new URL(entry)
        if (parsed.protocol !== "http:" && parsed.protocol !== "https:") throw new Error()
        parsedURLs.push(parsed.toString())
      }
    } catch {
      setURLImportError(
        new Error(m.create_import_workflow_enter_a_complete_http_or_https_recipe_url()),
      )
      return
    }
    setURLImportError(undefined)
    setStagedFiles([])
    const staged = await prepareImportPreview({ kind: "fetching", url: parsedURLs[0]! }, (signal) =>
      parsedURLs.length > 1
        ? previewRecipeURLs(parsedURLs, signal)
        : previewRecipeURL(parsedURLs[0]!, signal),
    )
    if (staged) {
      setURLImportOpen(false)
      setURLImport("")
    } else {
      setURLImportError(importError())
      setImportError(undefined)
    }
  }

  const fetchPastedURL = (url: string) => {
    setTextImportOpen(false)
    setURLImport(url)
    setURLImportOpen(true)
    void stageImportURL()
  }

  /** Reopens a review left staged; an expired one quietly does not reopen. */
  let handledStaged: string | undefined
  createEffect(() => {
    const previewID = staged()
    if (!previewID || previewID === handledStaged || typeof window === "undefined") return
    handledStaged = previewID
    if (importPreview().id === previewID || !beginMutation()) return
    void (async () => {
      try {
        const reopened = await readImportPreview(previewID)
        if (!disposed && reopened.items.length > 0) review.startSession(reopened)
      } catch {
        // The review is gone. The library it was staged against is unchanged.
      } finally {
        endMutation()
      }
    })()
  })

  let handledCapture: string | undefined
  createEffect(() => {
    const captured = capture()
    if (!captured || captured === handledCapture || typeof window === "undefined") return
    handledCapture = captured
    setURLImport(captured)
    void stageImportURL()
  })

  const savedEntry = async (jobID: string) => {
    let job = await getImportJob(jobID)
    while (!importJobFinished(job)) {
      await new Promise((resolve) => setTimeout(resolve, savePollInterval))
      if (disposed) return undefined
      job = await getImportJob(jobID)
    }
    const { items } = await listImportJobItems(jobID, { limit: 1 })
    const item = items[0]
    return item?.state === "imported" ? item.library_entry_id : undefined
  }

  const startSelectedImport = async (view?: SavedRecipeView) => {
    const preview = importPreview()
    if (!preview.id || selectedImports().length === 0 || !beginMutation()) return
    const isCurrent = review.captureSession()
    setImporting(true)
    setImportError(undefined)
    setImportPhase({ kind: "importing", finished: 0, total: selectedImports().length })
    try {
      const started = await startImportJob(preview.id, {
        resolutions: selectedImports().map((itemID) => ({
          item_id: itemID,
          ...(importChoices()[itemID] ?? { action: "separate" as const }),
        })),
        retainSourceItemIDs: retainedSources().filter((itemID) =>
          selectedImports().includes(itemID),
        ),
      })
      // Unselected recipes stay staged; the job links back to this review.
      if (!isCurrent()) return
      // Keep the preview visible until navigation to the saved recipe completes.
      const entryID =
        view && onRecipe && !started.remaining
          ? await savedEntry(started.job.id).catch(() => undefined)
          : undefined
      if (disposed) return
      review.acceptJobRemainder(started.remaining)
      if (entryID && view && onRecipe) await onRecipe(entryID, view)
      else await onJob(started.job.id, started.remaining ? preview.id : undefined)
    } catch (error) {
      if (!disposed) setImportError(error)
    } finally {
      endMutation()
      setImporting(false)
      setImportPhase({ kind: "idle" })
    }
  }

  const applyEditedText = async (files: readonly File[]) => {
    const item = editingTextItem()
    const preview = importPreview()
    if (!item || !preview.id || files.length !== 1 || !beginMutation()) return
    const isCurrent = review.captureSession()
    setImportError(undefined)
    try {
      const text = await files[0].text()
      const updated = await editImportPreviewText(preview.id, item.id, text)
      if (!isCurrent()) return
      review.refreshSession(updated)
      setEditingTextItem(undefined)
    } catch (error) {
      if (isCurrent()) setImportError(error)
    } finally {
      endMutation()
    }
  }

  const updateStepIngredients = async (
    itemID: string,
    stepID: string,
    ingredientRefs: readonly string[],
  ) => {
    const preview = importPreview()
    if (!preview.id || !beginMutation()) return
    const isCurrent = review.captureSession()
    setImportError(undefined)
    try {
      const updated = await updateImportPreviewStepIngredients(
        preview.id,
        itemID,
        stepID,
        ingredientRefs,
      )
      if (!isCurrent()) return
      review.refreshSession(updated)
    } catch (error) {
      if (isCurrent()) setImportError(error)
    } finally {
      endMutation()
    }
  }

  const closeImportPreview = async () => {
    if (previewing()) {
      previewController?.abort()
      return
    }
    if (!beginMutation()) return
    const isCurrent = review.captureSession()
    const staged = importPreview()
    setImportError(undefined)
    try {
      if (staged.id) await cancelImportPreview(staged.id)
      if (isCurrent()) {
        setStagedFiles([])
        review.closeSession()
      }
    } catch (error) {
      if (isCurrent()) setImportError(error)
    } finally {
      endMutation()
    }
  }

  const cancelStaging = () => previewController?.abort()
  review.onSessionChange(() => setEditingTextItem(undefined))
  onCleanup(() => {
    disposed = true
    cancelStaging()
  })

  return {
    review,
    measurement,
    importing,
    previewing,
    busy: mutationBusy,
    importPhase,
    importError,
    urlImportOpen,
    setURLImportOpen,
    textImportOpen,
    setTextImportOpen,
    editingTextItem,
    setEditingTextItem,
    urlImport,
    setURLImport,
    urlImportError,
    setURLImportError,
    ocrLanguage,
    effectiveOCRLanguage,
    setOCRLanguage,
    canRescanOCR,
    rescanOCR,
    stageImportFiles,
    stageImportURL,
    fetchPastedURL,
    startSelectedImport,
    applyEditedText,
    updateStepIngredients,
    closeImportPreview,
    cancelStaging,
  }
}
export type ImportWorkflow = ReturnType<typeof createImportWorkflow>
