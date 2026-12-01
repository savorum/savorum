import type { RecipeSort } from "@/api/client"
import { capturedRecipeURL } from "@/lib/capture"
import { type LibraryFilters } from "@/lib/library-query"

import { m } from "../../lib/messages.ts"
import { libraryPageSize, libraryWindowSize } from "./library-pages"

export const sorts: RecipeSort[] = [
  "relevance",
  "created-desc",
  "updated-desc",
  "title-asc",
  "rating-desc",
  "times-cooked-desc",
  "cooked-desc",
  "cooked-asc",
  "active-time-asc",
  "total-time-asc",
  "random",
]

export function newShuffleSeed(previous?: number): number {
  const value = crypto.getRandomValues(new Uint32Array(1))[0]! & 0x7fffffff
  return value === previous ? (value + 1) % 0x80000000 : value
}

export const sortChoices = (text: string): RecipeSort[] =>
  text.trim() === "" ? sorts.filter((sort) => sort !== "relevance") : sorts

export function effectiveSort(requested: RecipeSort | undefined, text: string): RecipeSort {
  const searching = text.trim() !== ""
  const sort = requested ?? (searching ? "relevance" : "updated-desc")
  return sort === "relevance" && !searching ? "updated-desc" : sort
}

export const sortLabels: Record<RecipeSort, string> = {
  get "created-desc"() {
    return m.library_sort_added()
  },
  get "cooked-asc"() {
    return m.library_sort_longest_since_cooked()
  },
  get "active-time-asc"() {
    return m.library_sort_active_time()
  },
  get "times-cooked-desc"() {
    return m.library_sort_most_cooked()
  },
  get random() {
    return m.library_sort_shuffle()
  },
  get "total-time-asc"() {
    return m.timing_total_time()
  },
  get "cooked-desc"() {
    return m.library_sort_cooked()
  },
  get relevance() {
    return m.library_sort_relevance()
  },
  get "updated-desc"() {
    return m.library_sort_updated()
  },
  get "title-asc"() {
    return m.library_sort_title()
  },
  get "rating-desc"() {
    return m.library_sort_rating()
  },
}

export interface LibrarySearch extends Partial<LibraryFilters> {
  capture?: string
  /** A staged import review to reopen, so a large upload can be finished in passes. */
  preview?: string
  q?: string
  /** Saved-view text stays literal until edited. */
  qLiteral?: boolean
  sort?: RecipeSort
  seed?: number
  view?: string
  offset?: number
  shown?: number
}

const list = (value: unknown): string[] | undefined => {
  if (!Array.isArray(value)) return undefined
  const entries = value.filter((entry): entry is string => typeof entry === "string")
  return entries.length > 0 ? entries : undefined
}

export const validateLibrarySearch = (search: Record<string, unknown>): LibrarySearch => {
  const offset = Number(search.offset)
  const shown = Number(search.shown)
  const rating = Number(search.rating)
  const seed = search.seed === undefined ? NaN : Number(search.seed)
  return {
    q: typeof search.q === "string" && search.q !== "" ? search.q : undefined,
    qLiteral: search.qLiteral === true || search.qLiteral === "true" ? true : undefined,
    capture:
      typeof search.capture === "string"
        ? capturedRecipeURL(search.capture) || undefined
        : undefined,
    preview:
      typeof search.preview === "string" && search.preview !== "" ? search.preview : undefined,
    sort: sorts.find((candidate) => candidate === search.sort),
    seed: Number.isInteger(seed) && seed >= 0 && seed <= 0x7fffffff ? seed : undefined,
    view: typeof search.view === "string" && search.view !== "" ? search.view : undefined,
    offset:
      Number.isSafeInteger(offset) && offset > 0
        ? Math.floor(offset / libraryPageSize) * libraryPageSize || undefined
        : undefined,
    shown:
      Number.isSafeInteger(shown) &&
      shown > libraryPageSize &&
      shown <= libraryWindowSize &&
      shown % libraryPageSize === 0
        ? shown
        : undefined,
    tags: list(search.tags),
    cuisine: list(search.cuisine),
    course: list(search.course),
    dietary: list(search.dietary),
    method: list(search.method),
    book: list(search.book),
    source: list(search.source),
    author: list(search.author),
    ingredient: list(search.ingredient),
    favorite: search.favorite === true || search.favorite === "true" ? true : undefined,
    rating: Number.isInteger(rating) && rating >= 1 && rating <= 5 ? rating : undefined,
    unmade: search.unmade === true || search.unmade === "true" ? true : undefined,
    review: search.review === true || search.review === "true" ? true : undefined,
    imported:
      typeof search.imported === "string" && search.imported !== "" ? search.imported : undefined,
    stated: list(search.stated),
    free: list(search.free),
    time: list(search.time),
    active: list(search.active),
    lang: list(search.lang),
    made: list(search.made),
    negated: list(search.negated),
    qualifiers: list(search.qualifiers),
  }
}
/** Omits empty filter groups from the URL. */
export const filterSearch = (next: LibraryFilters): Partial<LibrarySearch> => ({
  tags: next.tags.length > 0 ? next.tags : undefined,
  cuisine: next.cuisine.length > 0 ? next.cuisine : undefined,
  course: next.course.length > 0 ? next.course : undefined,
  dietary: next.dietary.length > 0 ? next.dietary : undefined,
  method: next.method.length > 0 ? next.method : undefined,
  book: next.book.length > 0 ? next.book : undefined,
  source: next.source.length > 0 ? next.source : undefined,
  author: next.author?.length ? next.author : undefined,
  ingredient: next.ingredient?.length ? next.ingredient : undefined,
  favorite: next.favorite,
  rating: next.rating,
  unmade: next.unmade,
  review: next.review,
  imported: next.imported,
  stated: next.stated?.length ? next.stated : undefined,
  free: next.free?.length ? next.free : undefined,
  time: next.time?.length ? next.time : undefined,
  active: next.active?.length ? next.active : undefined,
  lang: next.lang?.length ? next.lang : undefined,
  made: next.made?.length ? next.made : undefined,
  negated: next.negated?.length ? next.negated : undefined,
  qualifiers: next.qualifiers?.length ? next.qualifiers : undefined,
})

export type UpdateLibrarySearch = (next: Partial<LibrarySearch>, replace?: boolean) => void

export function searchFilters(current: LibrarySearch): LibraryFilters {
  return {
    tags: current.tags ?? [],
    cuisine: current.cuisine ?? [],
    course: current.course ?? [],
    dietary: current.dietary ?? [],
    method: current.method ?? [],
    book: current.book ?? [],
    source: current.source ?? [],
    author: current.author,
    ingredient: current.ingredient,
    favorite: current.favorite,
    rating: current.rating,
    unmade: current.unmade,
    review: current.review,
    imported: current.imported,
    stated: current.stated,
    free: current.free,
    time: current.time,
    active: current.active,
    lang: current.lang,
    made: current.made,
    negated: current.negated,
    qualifiers: current.qualifiers,
  }
}
