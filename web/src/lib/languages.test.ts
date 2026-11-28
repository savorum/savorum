import assert from "node:assert/strict"
import test from "node:test"

import { defaultOCRLanguage, ocrLanguageChoices, ocrLanguageLabel } from "./languages.ts"

test("ocrLanguageLabel formats Tesseract codes as human-readable names", () => {
  assert.equal(ocrLanguageLabel("eng"), "English")
  assert.match(ocrLanguageLabel("deu"), /Deutsch/)
  assert.match(ocrLanguageLabel("jpn"), /日本語/)
  assert.equal(
    ocrLanguageLabel("eng+deu"),
    `${ocrLanguageLabel("eng")} + ${ocrLanguageLabel("deu")}`,
  )
  assert.equal(ocrLanguageLabel("custom_model"), "custom_model")
})

test("defaultOCRLanguage matches interface locale and falls back safely", () => {
  const available = ["eng", "deu", "fra", "jpn", "chi_sim", "chi_tra", "por", "nor"]
  assert.equal(defaultOCRLanguage(available, "de-AT"), "deu")
  assert.equal(defaultOCRLanguage(available, "pt-BR"), "por")
  assert.equal(defaultOCRLanguage(available, "zh-Hant"), "chi_tra")
  assert.equal(defaultOCRLanguage(available, "zh-Hans"), "chi_sim")
  assert.equal(defaultOCRLanguage(available, "nb"), "nor")
  assert.equal(defaultOCRLanguage(available, "fi"), "eng")
  assert.equal(defaultOCRLanguage(["fra", "deu"], "fi"), "fra")
  assert.equal(defaultOCRLanguage([], "de"), "eng")
})

test("ocrLanguageChoices returns sorted value/label pairs", () => {
  const choices = ocrLanguageChoices(["jpn", "eng", "deu"])
  assert.equal(choices.length, 3)
  assert.deepEqual(
    choices.map((entry) => entry.value),
    ["eng", "deu", "jpn"],
  )
})
