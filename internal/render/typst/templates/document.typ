#import "theme.typ": *
#import "card.typ": card-bodies
#import "page.typ": recipe-body, recipe-page-state, recipe-title-state
#import "sheet.typ": impose, length-of
#import "shopping.typ": shopping-body
#import "mealplan.typ": mealplan-body

// Everything here is arrangement; the content was decided before. Recipe
// content arrives as structured input, never as source, so it cannot be read
// as markup or code, or name a file, address, or package.

#let doc = sys.inputs
#let options = doc.options
#let format = doc.format
#let sizes = scale-for(format.size)
#let recipes = doc.at("recipes", default: ())
#let book = doc.at("book", default: none)
#let shopping-list = doc.at("shopping_list", default: none)
#let meal-plan = doc.at("meal_plan", default: none)

#let is-card = format.family == "card"
#let card-size = format.at("card", default: none)
#let is-imposed = is-card and card-size != none
#let has-book-front = not is-card and book != none and book.at("front_matter", default: false) and shopping-list == none and meal-plan == none

#let sheet-width = length-of(format.width)
#let sheet-height = length-of(format.height)
#let card-width = if is-imposed { length-of(card-size.width) } else { sheet-width }
#let card-height = if is-imposed { length-of(card-size.height) } else { sheet-height }

#let language = lang-of(doc.at("language", default: ""))
#let region = region-of(doc.at("language", default: ""))

#let cover-page-state = state("cover-page", false)

#set document(
  title: doc.at("title", default: labels.recipes),
  author: "Savorum",
  // No creation date, so output is reproducible.
  date: none,
)

#set text(
  font: serif,
  size: sizes.body,
  fill: ink,
  lang: language,
  region: region,
  dir: direction-of(doc.at("direction", default: "ltr")),
  // A card's narrow column hyphenates rather than overflow.
  hyphenate: is-card,
)
#set par(leading: sizes.leading, justify: false)

#set page(
  width: if is-imposed { sheet-width } else { card-width },
  height: if is-imposed { sheet-height } else { card-height },
  margin: if is-imposed { 0pt } else { sizes.margin },
  header: if is-card { none } else {
    context {
      if cover-page-state.get() { return }
      // A recipe that runs past its first page says which recipe it is, so a
      // loose second page is never anonymous.
      if recipe-title-state.get() != "" and here().page() > recipe-page-state.get() {
        text(font: sans, size: sizes.meta, fill: quiet)[
          #recipe-title-state.get() #h(1fr) #labels.continued
        ]
        v(-0.4em)
        hairline
      }
    }
  },
  footer: if is-card { none } else {
    context {
      if cover-page-state.get() { return }
      let total = counter(page).final().first()
      let folio = text(font: sans, size: sizes.meta, fill: quiet)[
        #local-number(counter(page).get().first()) / #local-number(total)
      ]
      if book != none and shopping-list == none and meal-plan == none {
        text(font: sans, size: sizes.meta, fill: quiet)[#book.title #h(1fr) #folio]
      } else if total > 1 {
        align(center, folio)
      }
    }
  },
)

// cards-for lays one recipe out at the exact card size. An automatic image is
// kept only when it does not cost the cook another card of working
// information.
#let cards-for(printed, inner-width, inner-height) = {
  let bodies = card-bodies(printed, sizes, options, inner-width, inner-height)
  if options.image == "automatic" and printed.at("image", default: none) != none {
    let plain = card-bodies(
      printed, sizes, (..options, image: "omit"), inner-width, inner-height,
    )
    if bodies.len() > plain.len() { bodies = plain }
  }
  bodies
}

#let section-starting-at(index) = {
  if book == none { return none }
  for sec in book.at("sections", default: ()) {
    if sec.start_index == index and sec.at("title", default: "") != "" {
      return sec
    }
  }
  none
}

// A cover that can fill the page is printed edge to edge as the title page;
// otherwise the title is typeset.
#let book-title-page() = {
  let cover = book.at("cover", default: none)
  if cover != none {
    page(margin: 0pt, header: none, footer: none, image(
      cover.name, width: 100%, height: 100%, fit: "cover", alt: book.title,
    ))
  } else {
    cover-page-state.update(true)
    v(1fr)
    align(center)[
      #block(width: 82%)[
        #text(font: serif, size: 32pt, weight: "semibold", fill: ink)[#book.title]
        #v(0.7em)
        #line(length: 48pt, stroke: 0.8pt + accent)
        #if book.at("description", default: "") != "" [
          #v(0.8em)
          #text(font: serif, size: 11.5pt, style: "italic", fill: quiet)[#book.description]
        ]
        #v(1.2em)
        #text(font: sans, size: sizes.meta, fill: quiet)[
          #local-number(recipes.len()) #labels.recipes
        ]
      ]
    ]
    v(1.3fr)
  }
}

#let book-toc-page() = {
  // Cleared on the next page, since the footer reads the state at the foot
  // of the title page.
  cover-page-state.update(false)
  recipe-title-state.update("")
  block(below: 1.6em)[
    #text(font: serif, size: sizes.title, weight: "semibold", fill: ink)[#labels.contents]
    #v(0.4em)
    #hairline
  ]

  let sections = book.at("sections", default: ())
  if sections.len() == 0 {
    for (index, printed) in recipes.enumerate() {
      let target = label("recipe-" + str(index))
      block(below: 1em)[
        #grid(
          columns: (1fr, auto),
          column-gutter: 8pt,
          [#text(font: serif, size: sizes.body, fill: ink)[#printed.title] #box(width: 1fr, repeat(text(fill: rule-colour)[ .]))],
          context {
            let locs = query(target)
            if locs.len() > 0 {
              text(font: sans, size: sizes.meta, fill: quiet)[#local-number(counter(page).at(locs.first().location()).first())]
            }
          },
        )
      ]
    }
  } else {
    for sec in sections {
      if sec.at("title", default: "") != "" {
        block(above: 2.2em, below: 0.8em, breakable: false, sticky: true)[
          #text(font: sans, size: sizes.column-title, weight: "semibold", fill: accent)[#sec.title]
        ]
      }
      let start = sec.start_index
      let stop = calc.min(recipes.len(), start + sec.recipe_count)
      for index in range(start, stop) {
        let printed = recipes.at(index)
        let target = label("recipe-" + str(index))
        block(below: 1em, inset: (left: if sec.at("title", default: "") != "" { 10pt } else { 0pt }))[
          #grid(
            columns: (1fr, auto),
            column-gutter: 8pt,
            [#text(font: serif, size: sizes.body, fill: ink)[#printed.title] #box(width: 1fr, repeat(text(fill: rule-colour)[ .]))],
            context {
              let locs = query(target)
              if locs.len() > 0 {
                text(font: sans, size: sizes.meta, fill: quiet)[#local-number(counter(page).at(locs.first().location()).first())]
              }
            },
          )
        ]
      }
    }
  }
}

#if shopping-list != none [
  #shopping-body(shopping-list, sizes)
] else if meal-plan != none [
  #mealplan-body(meal-plan, sizes, sheet-width - 2 * sizes.margin, sheet-height - 2 * sizes.margin)
] else [
  #context {
    if is-card {
      let inner-width = card-width - 2 * sizes.margin
      let inner-height = card-height - 2 * sizes.margin
      let cards = ()
      for printed in recipes {
        for body in cards-for(printed, inner-width, inner-height).map(body => in-recipe-text(printed, body)) {
          cards.push(if is-imposed {
            block(
              width: card-width,
              height: card-height,
              stroke: 0.3pt + rule-colour,
              inset: sizes.margin,
              body,
            )
          } else {
            body
          })
        }
      }
      if is-imposed {
        for (index, sheet) in impose(cards, doc.sheet, card-width, card-height).enumerate() {
          if index > 0 { pagebreak() }
          sheet
        }
      } else {
        for (index, card) in cards.enumerate() {
          if index > 0 { pagebreak() }
          card
        }
      }
    } else {
      let body-width = sheet-width - 2 * sizes.margin
      let available = sheet-height - 2 * sizes.margin
      if has-book-front {
        book-title-page()
        pagebreak(weak: true)
        book-toc-page()
      }
      for (index, printed) in recipes.enumerate() {
        if index > 0 or has-book-front {
          // Clear the running title so the next recipe is not marked continued.
          recipe-title-state.update("")
          pagebreak()
        }
        let sec = if has-book-front { section-starting-at(index) } else { none }
        if sec != none {
          block(below: 0.7em)[
            #text(font: sans, size: sizes.meta, weight: "semibold", fill: accent)[#sec.title]
            #if sec.at("description", default: "") != "" [
              #text(font: sans, size: sizes.meta, fill: quiet)[ · #sec.description]
            ]
            #v(0.2em)
            #hairline
          ]
        }
        [#metadata(index) #label("recipe-" + str(index))]
        in-recipe-text(printed, recipe-body(printed, sizes, options, body-width, available))
      }
    }
  }
]
