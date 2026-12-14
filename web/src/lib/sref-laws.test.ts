import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { describe, it } from "node:test"

import { compare, formatRational, parseRational } from "./rational.ts"
import { convertAmount, convertExact, type MeasurementSystem, scaleRational } from "./units.ts"

interface GoldenPart {
  amount: string
  unit: string
}

interface GoldenLaws {
  rationals: Array<{ input: string; valid: boolean }>
  conversions: Array<{
    amount: string
    from: string
    to: string
    expected?: string
    approximate?: boolean
    error?: string
  }>
  triples: Array<{ amount: string; a: string; b: string; c: string }>
  scaling: Array<{ amount: string; s: string; u: string; expected: string }>
  presentations: Array<{
    amount: string
    unit: string
    system: MeasurementSystem
    mode: "authored" | "scaled"
    expected: { amount: string; unit: string; approximate: boolean; parts?: GoldenPart[] }
  }>
}

const laws: GoldenLaws = JSON.parse(
  readFileSync(new URL("../../../testdata/golden/sref-laws.json", import.meta.url), "utf8"),
)

void describe("SREF shared law golden corpus", () => {
  void it("matches exact conversions, exactness, and rejections", () => {
    for (const tc of laws.conversions) {
      const amt = parseRational(tc.amount)
      assert.ok(amt, `parse ${tc.amount}`)
      const result = convertExact(amt, tc.from, tc.to)
      if (tc.error) {
        assert.equal(
          result,
          undefined,
          `${tc.amount} ${tc.from} -> ${tc.to} should reject (${tc.error})`,
        )
        continue
      }
      assert.ok(result, `${tc.amount} ${tc.from} -> ${tc.to} should convert`)
      assert.equal(formatRational(result.amount), tc.expected)
      assert.equal(result.approximate, Boolean(tc.approximate))
    }
  })

  void it("satisfies invertibility, transitivity, and exactness monotonicity on triples", () => {
    for (const tc of laws.triples) {
      const amt = parseRational(tc.amount)!
      const ab = convertExact(amt, tc.a, tc.b)!
      const aba = convertExact(ab.amount, tc.b, tc.a)!
      assert.equal(compare(aba.amount, amt), 0, `invertibility ${tc.a} <-> ${tc.b}`)

      const bc = convertExact(ab.amount, tc.b, tc.c)!
      const ac = convertExact(amt, tc.a, tc.c)!
      assert.equal(compare(bc.amount, ac.amount), 0, `transitivity ${tc.a}->${tc.b}->${tc.c}`)
      if (ac.approximate) {
        assert.ok(
          ab.approximate || bc.approximate,
          `exactness monotonicity ${tc.a}->${tc.b}->${tc.c}`,
        )
      }
    }
  })

  void it("satisfies scaling identity and composition", () => {
    const one = parseRational("1")!
    for (const tc of laws.scaling) {
      const x = parseRational(tc.amount)!
      const s = parseRational(tc.s)!
      const u = parseRational(tc.u)!
      assert.equal(formatRational(scaleRational(x, one)), formatRational(x))
      const composed = scaleRational(scaleRational(x, s), u)
      const direct = scaleRational(x, scaleRational(s, u))
      assert.equal(formatRational(composed), tc.expected)
      assert.equal(formatRational(direct), tc.expected)
    }
  })

  void it("matches display presentation edge cases", () => {
    for (const tc of laws.presentations) {
      const amt = parseRational(tc.amount)!
      const shown = convertAmount(
        amt,
        tc.unit,
        tc.system,
        tc.mode === "scaled" || tc.system !== "original",
        tc.mode === "authored",
      )
      assert.ok(shown, `${tc.amount} ${tc.unit} (${tc.system}/${tc.mode})`)
      assert.equal(formatRational(shown.amount), tc.expected.amount)
      assert.equal(shown.unit, tc.expected.unit)
      assert.equal(shown.approximate, tc.expected.approximate)
    }
  })
})
