# Import processing

Read this before you change how Savorum fetches or parses import input. Import
input is untrusted, and the security threat model relies on the rules below.
For how cooks import recipes, see
[Import recipes](https://docs.savorum.app/guide/import-recipes/).

## Outbound requests

- URL imports accept only HTTP and HTTPS URLs without embedded credentials.
- Webhook deliveries follow the same address checks and accept only HTTPS.
  They reach private networks only when listed in
  `--webhook-trusted-networks`.
- Every DNS result and redirect target is checked immediately before dialing.
  Loopback, private, link-local, reserved, and other non-public addresses are
  blocked.
- Page and image requests use a credential-free client. Authentication, proxy
  and cookie headers are stripped again on redirects, and redirects carry no
  `Referer`.
- Page requests prefer HTTP/2 and send `Accept`, `Accept-Encoding: gzip`, and
  `Accept-Language` in the order browsers do. Some sites refuse other orders, or
  a request that names no language. A gzipped page is decoded within the page
  byte limit.
- Every inbound and outbound stage has a finite time limit. Keep it that way
  when you add one.

## Source addresses

Saved provenance never keeps URL userinfo, query strings, or fragments. A
meaningful query parameter can't be told apart from a bearer credential, so all
of them go. Sites whose recipe identity depends on a query need a query-free
canonical or JSON-LD URL; otherwise Savorum records the query-free path and
uses it for duplicate matching.

## Page text

HTML character decoding follows the HTTP charset declaration or the page's
encoding metadata. Decoded HTML shares the page byte limit. The original page
bytes remain unchanged.

Recipe language uses the first valid declaration from the recipe, its metadata
graph, or the HTML page. Invalid declarations produce a review warning. A
stated English, or no stated language, is checked against the ingredient lines:
when another language's units name at least three measures and twice as many
as English does, the recipe takes that language.

JSON-LD decoding reads `<script type="application/ld+json">` and
`<meta name="application/ld+json">` blocks and escapes literal line breaks and
tabs inside strings while preserving their values. A capitalized property name,
such as `"Name"`, is read as its Schema.org form when that form is absent. A
page without JSON-LD Recipe data is read from Schema.org microdata, then from an
[h-recipe](https://microformats.org/wiki/h-recipe) or a legacy hRecipe card. A microdata
ingredient or instruction element that holds several lines gives one entry per
line, and a wholly bold ingredient line titles the lines after it.

Article extraction reads HTML landmarks, [h-entry and hentry](https://microformats.org/wiki/h-entry)
entries, and [Schema.org article bodies](https://schema.org/articleBody).
Ingredient and method sections must belong to the same recipe. Headings,
labelled panels, checkbox checklists, and list boundaries identify the fields. A
method heading can name the recipe. On a single-recipe page without section
headings, a title heading followed directly by a measured list and procedural
paragraphs can supply the recipe. If multiple articles contain recipes, the page
language can distinguish translated copies.

Ingredient groups preserve their headings and source order. Tables and grids
need identifiable rows and columns to associate names, amounts, and units.
Labelled equipment goes into the equipment field.

Steps keep their order and section titles. Numbered paragraphs and consecutive
cooking directions in an article naming the same recipe can supply a method.
Links within a direction stay with the step. Timing labels, serving controls,
and link-only footers fall outside the method. When the page leaves field
boundaries uncertain, Savorum keeps the source text for review.

Recipe records that share an identifier, or a name without an address,
describe one recipe; the one with the most ingredients and steps is read. When
a page's Recipe data names the recipe without its ingredients or method, and
one article names the same recipe, its content supplies the missing fields or
a draft for review. Names match when one contains the other, or when they open
with at least two words in common covering at least 60% of the shorter name.
Names written without spaces compare four or more characters. When the Recipe
data has ingredients but no method, a single labelled method can supply the
steps. An article with its own ingredient list must also match the recipe name.
Visible ingredient rows can supply missing measures and group headings when
they match the structured ingredients. Paired metric and imperial lists retain
both measures when their ingredient names agree in order. Visible steps can
expand a structured step title while keeping its tools, links, and images.
Recipe data may list its ingredients under the older `ingredients` property.

When structured recipe data supplies no notes, Savorum reads them from
WP Recipe Maker, Tasty Recipes, and Mediavine Create cards. Paragraphs and list
items become separate note entries, with the visible text of links.

The HTML reader skips oversized inline image and script data URLs. When other
attributes exceed the limit, a bounded scan can recover JSON-LD and the preview
warns that page details may be missing.

Exact durations and ranges retain their source wording. Ambiguous times remain
editable as text.

## Unlabeled measures

A cup or spoon is a different size in different countries. A page whose
language names no region, such as `lang="en"`, leaves those measures
unidentified, and review asks which convention they follow.

A web import answers that question from the page's address when the recipe is
in English or states no language, and the last label of its host has a usual
convention:

| Host ends in                      | Convention      |
| --------------------------------- | --------------- |
| `.com`, `.us`, `.gov`, `.edu`     | US customary    |
| `.au`                             | Australian      |
| `.uk`, `.ie`, `.nz`, `.ca`, `.za` | Metric culinary |

The answer is a resolution decision, not source evidence. The import job
records it with the basis `source-address`, and review says which convention
was used and offers to change it. A measure the convention does not cover, such
as a pint under metric culinary, is still asked about.

Every import also answers a measure whose written form has one meaning in the
registry and no regional convention, such as `g` on a page whose language tag
the registry does not list. That decision has the basis `sole-reading` and is
not asked about.

## Limits people hit

| Boundary                       |                                          Limit |
| ------------------------------ | ---------------------------------------------: |
| Imported recipe page           |                                          8 MiB |
| HTML token                     |         256 KiB, 512 KiB for recipe start tags |
| Imported remote image          |                                         16 MiB |
| PDF or image file              | 32 MiB, 8 PDF pages, 20 seconds per tool (45 seconds for `savorum-ocr`) |
| Document extractions at a time |     1 per process; overlapping work is refused |
| Import preview sessions        |              96 MiB each, 256 MiB per instance |
| Durable asset capacity         |                       10 GiB or 50,000 objects |
| Unreferenced asset capacity    |                                          2 GiB |
| Reserved filesystem headroom   |                                        512 MiB |

Oversized raw-text bodies are omitted from the HTML tree. Caption extraction
scans script data for matching post objects up to 256 KiB without decoding the
surrounding application state. The JSON nesting and extraction work limits apply.
Profile pages are read for `external_url` string values in the page bytes,
because their inline resources exceed the HTML attribute budget. Sitemaps are
read up to 50,000 entries.

The other budgets are constants next to the code that enforces them.

## Social post requests

A social post import can request more than the post itself:

- up to three links the post or its author's comments publish, including the
  links of a linked page that publishes no recipe. A link can also come from a
  script that sends the browser to one other site, or from a query that names
  a sibling path.
- the post's canonical page, when the requested page omits its comments
- when the post yields only a draft, the creator's profile page, then for up to
  two creator websites `robots.txt` and up to six sitemaps, and the one page
  whose address best matches the post

Comments count only when the post's author wrote them. A creator website is a
homepage the author linked, or a profile link whose host contains the account
name.

## Document tools

PDF and image imports run local extraction tools as bounded child processes with
CPU, file size, output, and wall-time limits (and Linux address space limits on
Poppler and Tesseract). Image imports accept PNG, JPEG, WebP, HEIC/HEIF, AVIF,
TIFF, and JPEG XL; formats outside PNG and JPEG are decoded into bounded PNG
inputs before OCR.

When `savorum-ocr` and its PaddleOCR ONNX models are installed (as in the
`documents` container image), languages covered by those models run through
`savorum-ocr` via ONNX Runtime, and any other installed language (such as
right-to-left scripts) routes to Tesseract. Hosts without `savorum-ocr` fall
back to Tesseract for all languages. All document tools emit word or box
geometry ordered by the shared layout engine. Savorum discovers installed
languages at runtime from `savorum-ocr -list-langs` and
`tesseract --list-langs`, exposes their union in `/api/v1/capabilities`, and
defaults to `eng` when no OCR language is specified. These per-process limits
are not an aggregate memory bound. Untrusted or cloud hosting needs a host or
container memory limit.

## Uploaded assets

Never delete content-addressed files directly. Run `savorum gc-assets`, which
rechecks database references in a transaction so current and retained
revisions stay protected.
