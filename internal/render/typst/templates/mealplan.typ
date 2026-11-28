#import "theme.typ": *

#let meal-gap = 1.2em
#let day-gap = 1.1em
#let type-gutter = 12pt
#let date-gutter = 16pt

#let meal-block(body, width, page-height, gap) = block(
  breakable: measure(width: width, body).height > page-height,
  above: gap,
  below: gap,
  body,
)

// The meal type column fits the widest type label in the document's language.
#let meal-type-width(sizes) = calc.max(
  ..("meal_breakfast", "meal_lunch", "meal_dinner", "meal_snack").map(key => measure(
    text(font: sans, size: sizes.meta, weight: "semibold")[#labels.at(key, default: "")],
  ).width),
)

// Moves the smaller type label down so its baseline meets the first line beside it.
#let meal-type-offset(sizes) = (
  measure(text(font: serif, size: sizes.body)[H]).height
    - measure(text(font: sans, size: sizes.meta)[H]).height
)

#let meal-lines(entry, sizes) = {
  let title = entry.at("title", default: "")
  let notes = entry.at("notes", default: "")
  let lines = ()
  if title != "" {
    lines.push(text(font: serif, size: sizes.body, weight: "semibold")[#title])
  }
  for dish in entry.at("dishes", default: ()) {
    let scale = dish.at("scale", default: "")
    let note = dish.at("notes", default: "")
    lines.push([
      #text(font: serif, size: sizes.body)[#dish.title]#if scale != "" [
        #h(0.3em)#text(font: sans, size: sizes.meta, fill: quiet)[#isolated(scale)]
      ]#if note != "" [
        #text(font: sans, size: sizes.meta, fill: quiet)[ #sym.dot.c #note]
      ]
    ])
  }
  if notes != "" {
    lines.push(text(font: sans, size: sizes.meta, fill: quiet)[#notes])
  }
  lines.join(linebreak())
}

#let meal-entry(entry, sizes, widths, height) = meal-block(
  grid(
    columns: (widths.type, 1fr),
    column-gutter: type-gutter,
    pad(top: widths.type-offset, text(
      font: sans, size: sizes.meta, weight: "semibold", fill: accent,
    )[#entry.at("type_label", default: "")]),
    meal-lines(entry, sizes),
  ),
  widths.body - widths.date - date-gutter,
  height,
  meal-gap,
)

#let day-label(sizes, body, fill: ink) = text(
  font: sans, size: sizes.body, weight: "semibold", fill: fill,
)[#body]

// The date column fits the longest date, up to a limit past which dates wrap.
#let date-width(sizes, days) = calc.min(
  1.6in,
  calc.max(0pt, ..days.map(day => measure(day-label(sizes, day.date_label)).width)),
)

#let day-row(sizes, label, entries, widths, height, fill: ink) = meal-block(
  {
    block(sticky: true, below: 0.9em, hairline)
    grid(
      columns: (widths.date, 1fr),
      column-gutter: date-gutter,
      pad(top: widths.date-offset, day-label(sizes, label, fill: fill)),
      for entry in entries {
        meal-entry(entry, sizes, widths, height)
      },
    )
  },
  widths.body,
  height,
  day-gap,
)

#let mealplan-body(plan, sizes, width, height) = context {
  let days = plan.at("days", default: ())
  let unscheduled = plan.at("unscheduled", default: ())
  let labelled = days + if unscheduled.len() > 0 { ((date_label: labels.unscheduled),) }
  let widths = (
    body: width,
    date: date-width(sizes, labelled),
    date-offset: measure(text(font: serif, size: sizes.body)[H]).height
      - measure(day-label(sizes, [H])).height,
    type: meal-type-width(sizes),
    type-offset: meal-type-offset(sizes),
  )

  block(below: 1.4em, stack(
    spacing: 1.1em,
    text(font: serif, size: sizes.title, weight: "semibold", fill: ink)[#plan.title],
    ..if plan.at("range_label", default: "") != "" {
      (text(font: sans, size: sizes.subtitle, fill: quiet)[#plan.range_label],)
    },
  ))

  for day in days {
    day-row(sizes, day.date_label, day.at("meals", default: ()), widths, height)
  }
  if unscheduled.len() > 0 {
    day-row(sizes, labels.unscheduled, unscheduled, widths, height, fill: accent)
  }
}
