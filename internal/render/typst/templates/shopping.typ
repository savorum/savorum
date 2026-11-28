#import "theme.typ": *

#let shopping-item-row(item, sizes) = {
  let mark = if item.at("bought", default: false) {
    box(
      width: 8.5pt,
      height: 8.5pt,
      stroke: 0.6pt + quiet,
      radius: 1pt,
      baseline: 1pt,
      align(center + horizon, text(font: sans, size: 7pt, fill: quiet)[✓]),
    )
  } else {
    box(width: 8.5pt, height: 8.5pt, stroke: 0.5pt + quiet, radius: 1.5pt, baseline: 1pt)
  }
  let name-fill = if item.at("bought", default: false) { quiet } else { ink }
  let amount = item.at("amount", default: "")
  let note = item.at("note", default: "")
  let sources = item.at("sources", default: ())

  block(breakable: false, above: 0.75em, below: 0.75em)[
    #grid(
      columns: (13pt, 1fr),
      column-gutter: 4pt,
      align: (top, top),
      mark,
      [
        #text(font: serif, size: sizes.body, fill: name-fill)[#item.name]
        #if amount != "" [ #text(font: sans, size: sizes.amount, fill: quiet)[· #amount] ]
        #if note != "" [
          \ #text(font: sans, size: sizes.meta, fill: quiet)[#note]
        ]
        #if sources.len() > 0 [
          \ #text(font: sans, size: sizes.meta, style: "italic", fill: quiet)[#sources.join(", ")]
        ]
      ],
    )
  ]
}

#let shopping-body(list, sizes) = {
  block(below: 2.1em, stack(
    spacing: 1.1em,
    text(font: serif, size: sizes.title, weight: "semibold", fill: ink)[#list.title],
    ..if list.at("subtitle", default: "") != "" {
      (text(font: sans, size: sizes.subtitle, fill: quiet)[#list.subtitle],)
    },
  ))

  columns(2, gutter: 24pt)[
    #for group in list.at("groups", default: ()) [
      // Sticky, so a group heading is never left alone at the foot of a column.
      #block(sticky: true, breakable: false, above: 1.6em, below: 0.85em, stack(
        spacing: 0.45em,
        text(font: sans, size: sizes.column-title, weight: "semibold", fill: accent)[#group.title],
        hairline,
      ))
      #for item in group.at("items", default: ()) [
        #shopping-item-row(item, sizes)
      ]
    ]
  ]
}
