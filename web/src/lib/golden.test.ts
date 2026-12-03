import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

import type { TimingAssertion } from "@/api/client"
import type { components } from "@/api/schema"

import { searchTokens } from "./library-query.ts"
import { estimateMicrowaveTime } from "./microwave.ts"
import { formatRational, parseRational } from "./rational.ts"
import { cookNumber, ingredientLine, showQuantity } from "./recipe-format.ts"
import { timerEligible, timingAddsInformation, timingsWorthStating } from "./timing.ts"
import { type MeasurementSystem, amountSeparator, convertAmount, unitLabel } from "./units.ts"

// The corpus in testdata/golden is shared with the server and the native
// clients; every case runs here without listing it.
function golden<T>(name: string): T {
  return JSON.parse(
    readFileSync(new URL(`../../../testdata/golden/${name}.json`, import.meta.url), "utf8"),
  ) as T
}

const rational = (text: string) => {
  const value = parseRational(text)
  assert.ok(value, `golden rational ${text}`)
  return value
}

interface UnitsCorpus {
  labels: { unit: string; amount?: string; expected: string }[]
  separators: { locale: string; expected: string }[]
  numbers: { amount: string; expected: string }[]
  presentations: {
    amount: string
    unit: string
    system: MeasurementSystem
    mode: "authored" | "scaled"
    expected: {
      amount: string
      unit: string
      approximate: boolean
      parts?: { amount: string; unit: string }[]
    }
  }[]
  quantities: {
    amount: components["schemas"]["Amount"]
    unit?: string
    scale: string
    system: MeasurementSystem
    expected: { text: string; approximate: boolean }
  }[]
}

const units = golden<UnitsCorpus>("units")

test("unit labels follow the shared corpus", () => {
  for (const { unit, amount, expected } of units.labels) {
    const label = unitLabel(unit, amount === undefined ? undefined : rational(amount))
    assert.equal(label, expected, `${unit} × ${amount}`)
  }
})

test("amounts are separated from units as the shared corpus separates them", () => {
  for (const { locale, expected } of units.separators) {
    assert.equal(amountSeparator(locale), expected, locale)
  }
})

test("numbers are written as the shared corpus writes them", () => {
  for (const { amount, expected } of units.numbers) {
    assert.equal(cookNumber(rational(amount)), expected, amount)
  }
})

test("unit presentation follows the shared corpus", () => {
  for (const { amount, unit, system, mode, expected } of units.presentations) {
    const authored = mode === "authored"
    const shown = convertAmount(
      rational(amount),
      unit,
      system,
      !authored || system !== "original",
      authored,
    )
    const label = `${amount} ${unit} in ${system}, ${mode}`
    assert.ok(shown, label)
    assert.deepEqual(
      {
        amount: formatRational(shown.amount),
        unit: shown.unit,
        approximate: shown.approximate,
        ...(shown.parts && {
          parts: shown.parts.map((part) => ({
            amount: formatRational(part.amount),
            unit: part.unit,
          })),
        }),
      },
      expected,
      label,
    )
  }
})

test("quantities read as the shared corpus reads them", () => {
  for (const { amount, unit, scale, system, expected } of units.quantities) {
    const shown = showQuantity({ kind: "simple", amount, unit }, { system, scale: rational(scale) })
    assert.deepEqual(
      { text: shown?.text, approximate: shown?.approximate },
      expected,
      `${JSON.stringify(amount)} ${unit} ×${scale} in ${system}`,
    )
  }
})

test("microwave estimates follow the shared corpus", () => {
  const { estimates } = golden<{
    estimates: {
      name: string
      assertion: Pick<TimingAssertion, "duration" | "microwave">
      target_watts: number
      expected: {
        applicable: boolean
        reason?: string
        source_watts?: number
        power_percent?: string
        authored_choice?: boolean
        estimated?: { value?: string; min?: string; max?: string; approximate?: boolean }
      }
    }[]
  }>("microwave")
  for (const { name, assertion, target_watts, expected } of estimates) {
    const got = estimateMicrowaveTime(
      { id: "heat", kind: "cook", ...assertion } as TimingAssertion,
      target_watts,
    )
    const estimated = got.applicable
      ? {
          estimated: Object.fromEntries(
            (["value", "min", "max", "approximate"] as const)
              .filter((key) => got.estimated?.[key])
              .map((key) => [key, got.estimated![key]]),
          ),
        }
      : {}
    assert.deepEqual(
      {
        applicable: got.applicable,
        ...(got.reason && { reason: got.reason }),
        ...(got.sourceWatts && { source_watts: got.sourceWatts }),
        ...(got.powerPercent && { power_percent: got.powerPercent }),
        ...(got.authoredChoice && { authored_choice: true }),
        ...estimated,
      },
      expected,
      name,
    )
  }
})

test("search queries read as the shared corpus reads them", () => {
  const { cases } = golden<{
    cases: { query: string; tokens: ReturnType<typeof searchTokens> }[]
  }>("searchgrammar")
  for (const { query, tokens } of cases) assert.deepEqual(searchTokens(query), tokens, query)
})

test("ingredient choices read as the shared corpus reads them", () => {
  const { lines } = golden<{
    lines: {
      label: string
      scale: string
      system: MeasurementSystem
      ingredient: components["schemas"]["Ingredient"]
      expected: unknown
    }[]
  }>("ingredient-choice")
  assert.ok(lines.length >= 100)
  for (const { label, scale, system, ingredient, expected } of lines) {
    const line = ingredientLine(ingredient, { scale: rational(scale), system })
    // JSON normalization drops properties whose in-memory value is undefined.
    const shown = JSON.parse(
      JSON.stringify({
        amount: line.amount,
        approximate: line.approximate,
        text: line.text,
        choice: line.choice,
      }),
    ) as unknown
    assert.deepEqual(shown, expected, `${label}, ×${scale} in ${system}`)
  }
})

test("step timing annotations follow the shared corpus", () => {
  const { annotations } = golden<{
    annotations: {
      text: string
      timing: Omit<TimingAssertion, "id">
      expected: { adds_information: boolean; states_fact: boolean }
    }[]
  }>("step-timing")
  assert.ok(annotations.length >= 200)
  for (const { text, timing, expected } of annotations) {
    const phase = { id: "phase", ...timing } as TimingAssertion
    const timed = timerEligible(phase, { stepAssociated: true }) ? [phase] : []
    assert.deepEqual(
      {
        adds_information: timingAddsInformation(text, phase),
        states_fact: timingsWorthStating([phase], timed, text).length > 0,
      },
      expected,
      `${text}; ${JSON.stringify(timing)}`,
    )
  }
})
