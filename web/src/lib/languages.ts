import { languageName, nativeLanguageName } from "./direction.ts"
import { presentationContext } from "./locale-format.ts"

/** Recipe languages offered by name. Any other valid tag a recipe carries is kept and shown too. */
export const recipeLanguageTags = [
  "en",
  "en-AU",
  "en-CA",
  "en-GB",
  "en-US",
  "ar",
  "cs",
  "da",
  "de",
  "el",
  "es",
  "fa",
  "fi",
  "fr",
  "he",
  "hi",
  "hu",
  "id",
  "it",
  "ja",
  "ko",
  "nb",
  "nl",
  "pl",
  "pt",
  "pt-BR",
  "pt-PT",
  "ro",
  "ru",
  "sv",
  "th",
  "tr",
  "uk",
  "ur",
  "vi",
  "zh-Hans",
  "zh-Hant",
]

/** "French (Français)": the interface's name, then the language's own when they differ. */
export function recipeLanguageLabel(tag: string): string {
  const local = languageName(tag, presentationContext().locale)
  const native = nativeLanguageName(tag)
  return local.toLocaleLowerCase() === native.toLocaleLowerCase() ? native : `${local} (${native})`
}

/** Languages as picker choices, ordered by their names in the interface language. */
export function languageChoices(tags: readonly string[]): { value: string; label: string }[] {
  return tags
    .map((tag) => ({ value: tag, label: recipeLanguageLabel(tag) }))
    .sort((left, right) => left.label.localeCompare(right.label, presentationContext().locale))
}

/** Choices for a language picker, keeping a current tag the list does not name. */
export function recipeLanguageChoices(
  current: string | undefined,
): { value: string; label: string }[] {
  const tags =
    current && !recipeLanguageTags.includes(current)
      ? [...recipeLanguageTags, current]
      : recipeLanguageTags
  return languageChoices(tags)
}

/** Maps Tesseract 3-letter/script language codes to BCP 47 tags for display and matching. */
const tesseractToBCP47: Record<string, string> = {
  ara: "ar",
  bul: "bg",
  cat: "ca",
  ces: "cs",
  chi_sim: "zh-Hans",
  chi_tra: "zh-Hant",
  dan: "da",
  deu: "de",
  ell: "el",
  eng: "en",
  est: "et",
  fas: "fa",
  fin: "fi",
  fra: "fr",
  heb: "he",
  hin: "hi",
  hrv: "hr",
  hun: "hu",
  ind: "id",
  ita: "it",
  jpn: "ja",
  kor: "ko",
  lav: "lv",
  lit: "lt",
  nld: "nl",
  nor: "nb",
  pol: "pl",
  por: "pt",
  ron: "ro",
  rus: "ru",
  slk: "sk",
  slv: "sl",
  spa: "es",
  srp: "sr",
  swe: "sv",
  tha: "th",
  tur: "tr",
  ukr: "uk",
  urd: "ur",
  vie: "vi",
}

const bcp47ToTesseract: Record<string, string> = {
  ...Object.fromEntries(
    Object.entries(tesseractToBCP47).map(([code, tag]) => [tag.toLowerCase(), code]),
  ),
  nn: "nor",
  no: "nor",
  zh: "chi_sim",
  "zh-cn": "chi_sim",
  "zh-sg": "chi_sim",
  "zh-tw": "chi_tra",
  "zh-hk": "chi_tra",
  "zh-mo": "chi_tra",
}

/** Human-readable label for a Tesseract language code (or `+`-joined combination). */
export function ocrLanguageLabel(code: string): string {
  return code
    .split("+")
    .map((part) => {
      const trimmed = part.trim()
      const tag = tesseractToBCP47[trimmed.toLowerCase()]
      return tag ? recipeLanguageLabel(tag) : trimmed
    })
    .join(" + ")
}

/** Ordered picker choices for installed Tesseract language packs. */
export function ocrLanguageChoices(
  available: readonly string[],
): { value: string; label: string }[] {
  return available
    .map((code) => ({ value: code, label: ocrLanguageLabel(code) }))
    .sort((left, right) => left.label.localeCompare(right.label, presentationContext().locale))
}

/** Picks the installed OCR language matching the interface locale, falling back to English. */
export function defaultOCRLanguage(
  available: readonly string[],
  locale = presentationContext().locale,
): string {
  if (available.length === 0) return "eng"
  const normalized = locale.trim().toLowerCase().replaceAll("_", "-")
  const base = normalized.split("-")[0] ?? ""
  const preferred = bcp47ToTesseract[normalized] ?? bcp47ToTesseract[base]
  if (preferred && available.includes(preferred)) return preferred
  if (available.includes("eng")) return "eng"
  return available[0]!
}
