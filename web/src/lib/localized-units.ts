import { presentationContext } from "./locale-format.ts"
import { type Rational, toNumber } from "./rational.ts"
import { singularVolumeFractions, unitLabelLoaders } from "./unit-locales.generated.ts"

type Label = { forms: Partial<Record<Intl.LDMLPluralRule, string>> }
const catalogs = new Map<string, Record<string, Label>>()
const pluralRules = new Map<string, Intl.PluralRules>()

export async function loadUnitLabels(locale: string): Promise<void> {
  if (catalogs.has(locale) || !(locale in unitLabelLoaders)) return
  const catalog = await unitLabelLoaders[locale as keyof typeof unitLabelLoaders]()
  catalogs.set(locale, catalog.default)
}

export function localizedUnitLabel(unit: string, amount?: Rational): string | undefined {
  const locale = presentationContext().locale
  const label = catalogs.get(locale)?.[unit]
  if (!label) return undefined
  if (
    amount &&
    amount.numerator > 0n &&
    amount.numerator < amount.denominator &&
    unit.startsWith("volume.") &&
    singularVolumeFractions.has(locale)
  ) {
    return label.forms.one ?? label.forms.other
  }
  let rules = pluralRules.get(locale)
  if (!rules) {
    rules = new Intl.PluralRules(locale, { maximumFractionDigits: 6 })
    pluralRules.set(locale, rules)
  }
  const category = amount ? rules.select(toNumber(amount)) : "other"
  return label.forms[category] ?? label.forms.other
}

export function localizedUnitForms(unit: string): string[] {
  return Object.values(catalogs.get(presentationContext().locale)?.[unit]?.forms ?? {})
}
