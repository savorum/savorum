# Changelog

Notable changes to Savorum Core. Each release publishes
`ghcr.io/savorum/savorum` and, with PDF and photo import,
`ghcr.io/savorum/savorum` with a `-documents` tag.

## 0.12.0

### Added

- Add plain-text shopping list copying and sharing with optional aisle headings.
- Add inline highlighting for unscaled step measurements when scaling a recipe, with an option to view original wording in the reader and cooking options.
- Add step measurement linking to recipe ingredients during import review so ambiguous step amounts scale reliably.

### Changed

- Require ML-DSA-65 signatures for managed sign-in and backup collection.
- Require TLS 1.3 for Connect and request P-384 certificates during automatic issuance.
- Add preference for ML-DSA before classical algorithms in new passkey registrations.
- Require Go 1.27.5 or later, Node 26.15.0, and pnpm 12.29.0 for source builds.

### Fixed

- Improve inline step scaling across languages by grounding amounts against the ingredient list, supporting written quantities and related measurement groups, and keeping fixed amounts such as pan sizes, per-serving portions, and cooking water unchanged.
- Fix fractional unit pluralization, localized thousands separators, and parsing of fractional and suffixed ingredient amounts.
- Fix unit conversion and display exactness for same-unit culinary measures and small amounts that avoid rounding to zero, and preserve Norwegian Bokmål unit resolution on web imports tagged `no`.

## 0.11.0

### Added

- Add scaling and unit conversion for mass and volume amounts in recipe steps in the reader, cooking mode, and print.
- Add ingredient highlights in cooking mode for steps without authored ingredient links.
- Add support for shared links that redirect or link to a recipe page.

### Changed

- Improve the empty library import options, recipe scaling controls, step timers, and print layout.
- Improve step timing suggestions for more cooking verbs and longer clauses.
- Improve first PDF generation time after a cold start.
- Preserve the job ID through automated import review and commit. The job ETag advances with progress.
- Add support for the response `ETag` in meal and saved-meal `If-Match` requests. Clients can also send the quoted body revision.
- Fix federation error responses to use kebab-case problem codes. Update clients that match these codes by name.

### Fixed

- Fix missing Mela, Crouton, Recipe Keeper, and Cooklang importers in the server.
- Preserve source order and author and timestamp metadata in Crouton and Cooklang imports, and report unreadable fields.
- Improve web imports from recipe cards, structured data, and labelled sections, including notes, ingredient groups, and referenced authors.
- Preserve step order, serving-sized nutrition statements, ingredient and yield references, author comments, and photo credits in web imports.
- Improve import of worded durations, duration ranges, mixed quantities, and localized quantity ranges. Ambiguous package sizes remain available for review.
- Preserve SREF extensions and future fields across variant reordering and keep them separate from recipe IDs.
- Fix SREF validation for required fields and enforce the import byte limit on standalone documents.
- Preserve unreadable photo records while fetching other photos.
- Fix import cancellation during review publication and enforce the documented schemas for preview commits and measurement plans.
- Fix invalid library, organization, and taxonomy requests returning HTTP 500. These requests return HTTP 422.
- Fix book revision conflicts to report the expected and current revisions.
- Fix inconsistent Norwegian OCR language selection and duplicate authored units in the ingredient unit menu.

### Security

- Require the library read scope for personal tokens that create or retrieve book PDFs.
- Require public HTTPS addresses for OIDC and SAML requests unless the provider allows a private network. For a private identity provider, add its CIDRs to the provider’s `private_networks` setting.
- Improve sign-in availability by isolating rate limits by operation and limiting pending OAuth registrations to 24 hours and a bounded count.
- Require script and style hashes for inline web content and enforce HTML parsing limits on Recipe Keeper archives.

## 0.10.0

### Changed

- Use RFC 3339 timestamps in account, token, invitation, and audit responses and in the audit `since` and `until` filters.
  Savorum for iOS 1.1.0 and earlier cannot show API tokens, invitations, assistant connections, or the audit log from this release. Python clients need aiosavorum 0.4.0 or later.
- Rename generic OpenAPI schemas. JSON payloads are unchanged.

### Fixed

- Fix missing fields, enums, patterns, and non-null lists in the OpenAPI document, and document account errors as `ErrorModel`.

## 0.9.0

### Added

- Report a database change marker with each hosting backup collection and on request, so Cloud can skip capturing an unchanged household.
- Add `--sqlite-readers` to serve reads, live updates, and backups from read-only database connections while one connection writes.

### Changed

- Write SREF 0.6.0 and read SREF 0.5.0 documents as an earlier release.
- Throttle browser session activity writes and skip idle webhook and automation maintenance writes.
- Track stored asset and original totals incrementally, reconciling them with the disk periodically.
- Back off integration workers when storage capacity is exhausted.
- Stop open live-update streams from keeping a Cloud household awake.
- Keep edits made while a recipe save is in progress open in the web editor.
- Keep writes running while a backup snapshot is taken; deleting an orphaned asset waits for the snapshot.
- Answer personal API token requests for unknown API routes or methods with 403.
- Accept a rational microwave power percent, such as `100/3`, and compute estimates with exact arithmetic.
- Separate amounts from their units with a narrow no-break space on web screens and in print, except in Chinese and Japanese: `325 g`, `180 °C`.
- Simplify the web grocery list and pantry, and add pantry location filters.
- Tidy print: preview status, empty meal plans, and book contents spacing.

### Fixed

- Fix unit labels using the singular for zero amounts.
- Fix temperatures that round to zero showing the unrounded value.
- Fix print showing `0` for amounts below one hundredth.
- Fix the web unit presentation marking an unconverted unit as approximate.
- Fix web friendly volumes choosing between equal candidates by floating-point score.
- Fix the web grocery list retrying a kept change at the end of the queue and leaving later changes on the old revision.
- Fix quarantine recovery purging assets that belong to a library other than the default one.
- Fix a re-uploaded asset keeping the grace period it had while orphaned.
- Fix shutdown closing the database before printing, backup streaming, workers, and the maintenance socket stopped.
- Fix archive preflight accepting a central directory whose records disagree with its declared size or count.
- Fix SREF package import accepting an asset size that disagrees with the recipe.
- Fix SREF import accepting unknown unit IDs in step ingredient quantities.
- Fix requests rewritten to a loopback address being treated as Connect tunnel requests.
- Fix PDF and photo import tools inheriting the server environment.
- Fix the web client accepting failed responses without an error body as success.
- Fix the web client skipping live updates for a local library without authentication.
- Fix managed sign-in rejecting grants when the server clock differs from Cloud's by up to 30 seconds.
- Fix Connect status reads waiting for relay credential calls during enrollment and disconnect.
- Fix the web recipe editor applying a load or save response for a recipe it had already left.

## 0.8.0

### Added

- Import Cooklang optional and referenced ingredients, preparation notes, recipe references, nested front matter, and photographs beside recipe files.

### Changed

- Compare tag and category names with Unicode case folding, so "Straße" and "STRASSE" are the same name.
- Speed up library searches, lists, counts, and favorite filters.
- Keep bulk job checkpoints a constant size by storing targets and item results separately from progress.

### Fixed

- Fix plain and encrypted backups to exFAT and FAT volumes on macOS failing with a capacity error.
- Fix plain and encrypted backups replacing a destination file created after the backup started, and encrypted backups showing a partial file while they ran.
- Fix asset collection starting an image's grace period before its last reference disappeared, such as a recipe source sharing a book cover or a source refresh dropping a source-only image.
- Fix source refresh rejecting either conflict choice when the conflicting item's ID contains a dot.
- Fix source refresh and revision history conflating extension integers beyond float64 precision.
- Fix revision history losing change descriptions when a revision is inserted while a page loads.
- Fix category, book, source, and free-from searches missing names with accented capital letters, such as `course:été` for a recipe in "Été".
- Fix `source:` and `lang:` searches reading `%` and `_` as wildcards.
- Fix misspelled title and author searches finding nothing in the trash.
- Fix `favorite:` searches in the trash matching recipes shown as not favorites.
- Fix the web search box running `missing:` filters as text, and saved searches dropping `favorite:false` and `review:clear`.
- Fix an empty `""` in a search turning the next filter into text.
- Fix recipe lists and `made:` searches ignoring imported cook counts.
- Fix Cooklang imports rejecting a `locale` such as `es_VE`.
- Fix Cooklang imports leaving unnamed timers as markup and splitting one paragraph into several steps.
- Fix Cooklang archives treating same-named recipes in different folders as duplicates.
- Fix RecipeKeeper imports showing an empty time as `PT0S`, dropping times under a minute, and identifying recipes by their position in the export.
- Fix Mela, Crouton, Mealie, and Cooklang archive imports reading macOS metadata files as recipes.

## 0.7.0

### Added

- Add import support for Mela, Cooklang, Crouton, and RecipeKeeper exports.
- Add HEIC/HEIF, WebP, AVIF, TIFF, and JPEG XL photo imports.
- Add bulk URL imports.
- Add an OCR language choice for PDF and photo imports, with re-scanning in a different language during review.
- Add pasting images from the clipboard on the Imports page.
- Add warnings for low-confidence OCR text.
- Add `time:`, `active:`, and `lang:` search qualifiers, cooking count and date forms of `made:`, and excluding any qualifier with a leading `-`.
- Add a pantry link to find recipes using an ingredient.
- Add a title page, table of contents, and section headings to full-page book prints, with a toggle in print options. A book cover made for the page size at 300 ppi prints edge to edge as the title page.
- Show the book's title in the footer of printed book pages.
- Add printing of shopping lists and meal plans.
- Add bulk facet assignment to the bulk API.
- Add endpoint and schema search to `savorum_help`, an MCP server card at `/.well-known/mcp/server-card.json`, and an MCP Registry manifest.

### Changed

- Bundle PaddleOCR via ONNX Runtime alongside Tesseract in the `documents` image, supporting 35 OCR languages with lower peak memory, automatic rotation recovery, and dark-mode screenshot inversion.
- Use server-side bulk endpoints for bulk tag and facet updates in the web library.
- Reject `on_duplicate` in URL preview requests; choose the duplicate policy when committing the preview.
- Reject JSON request bodies that repeat an object key, and leave the request body out of 400 `request-invalid` problems.

### Fixed

- Fix full-text and ingredient search missing partial words in Chinese, Japanese, Korean, and Thai.
- Fix recipe cards showing a tag and a category with the same name twice.

## 0.6.0

### Added

- Add best-before dates to pantry entries.
- Add library and role previews to invitation links.
- Link dish names in meal plans and shopping lists to their recipes.

### Changed

- Combine account creation and sign-in on the invitation page.
- Manage library members and invitation links in Library settings, opened from the library menu.
- Require Go 1.27.4 or later for source builds.

### Fixed

- Fix accepting an invitation leaving another library selected.
- Fix hosted member removal leaving access through other libraries or sign-in methods.
- Fix cooking, meal plan, library, and source check pages sometimes not finishing loading.

## 0.5.0

### Added

- Add library sorting by date added, longest since cooked, active time, and cooking count, plus shuffle with stable browsing and a reshuffle action.
- Add a web import offer when a URL is pasted into the text importer.
- Add choices to continue unfinished cooking sessions or start fresh when cooking recipes together.
- Add SREF 0.5.0 with unit registry 0.3.0 for import and export, supporting decagrams, hectograms, Japanese rice measures, Greek cups, and more count and container units.

### Changed

- Improve social recipe imports, including post and caption extraction, recipes split across author comments, discovery of full recipes on creator websites, and partial-recipe recovery.
- Improve multilingual web extraction across article layouts, ingredient tables and groups, h-recipe pages, and incomplete structured recipe data.
- Improve multilingual ingredient parsing, including written numbers and fractions, dozens and half-dozens, approximate amounts, package sizes, and quantities after ingredient names.
- Improve text imports with serving and timing recognition, UTF-16 support, and more flexible section and step parsing.
- Improve import review with full recipe previews, clearer source information and warnings, and options to open or edit after saving.
- Improve recipe comparison and merging, including photo previews, highlighted differences, duplicate guidance, and clearer choices about which recipe and contents to keep.
- Improve measurement prompts by resolving unambiguous units and applying site-based cup and spoon conventions where appropriate, with assumptions available to review before saving.
- Improve ingredient presentation on screen and in print, including counted ingredients and equivalent measures.

### Fixed

- Fix web imports affected by damaged recipe data, legacy encodings, incorrect language declarations, and request compatibility.
- Preserve more imported photos and publication dates, and exclude serving controls, duplicate yield text, and repeated ingredient notes from recipe content.
- Fix saved web pages without recipes importing their markup as recipe text.
- Fix import review refusing measurement choices for recipes with step photos.
- Fix SREF import accepting member names that differ only in letter case.
- Preserve the SREF and unit registry versions an imported document declares when exporting it, unless the recipe now needs a newer version.
- Fix SREF import reporting an unsupported format version, rather than an unsupported registry version, for an earlier document that names an incompatible registry.
- Fix SREF imports accepting units absent from the declared registry.
- Fix meal plans and saved meals keeping a recipe's old name after a rename, while preserving custom dish names.
- Fix shopping lists keeping an ingredient separate across compatible US and metric units, or repeating entries without quantities.
- Fix saving a recipe after removing ingredients or ingredient groups that steps use.
- Preserve successful photo attachments when another upload fails, and identify the files that could not be added.
- Fix scaling warnings for unscaled amounts, including written fractions, without flagging package sizes or numbered notes.
- Preserve stated measurement precision and avoid unwieldy cup and spoon conversions.
- Fix cooking-log times ignoring the account time zone.

## 0.4.3

- Fix new shopping lists returning `null` for empty `selections` and `requirements`.
- Fix refreshing a recipe from a web page without one recipe answering 500 instead of 422.
- Fix translation drafts without a title to use the source recipe's title.
- Improve the OpenAPI document with recipe merge, source refresh, and more error responses.

## 0.4.2

- Fix saving a time zone in container images.
- Fix popovers, such as the book and tag filters, opening in the wrong place the first time.
- Improve screen reader names for session revoke buttons and the add menu.

## 0.4.1

- Security: Fix excessive CPU use when parsing crafted RSA JSON Web Keys (CVE-2026-116587).
- Require OIDC RSA signing keys of 4096 bits or fewer.

## 0.4.0

- Add display name editing in Account.
- Add invitation controls in Account and People, and links to open invitations in the app.
- Add `recipe_count` to tag and facet lists and `facets` to recipe summaries in the API.
- Add label quick filters and show tags and categories on recipe cards in usage order.

## 0.3.1

- Fix native app sign-in through browser passkeys, passwords, and configured providers.

## 0.3.0

- Add keyboard shortcuts.
- Refine account and preferences layouts, user management, session lists, Connect setup, audit history, and recovery-code status.
- Improve recipe unit controls and printing, meal planning, shopping, and import recovery.
- Fix rare crashes caused by cancelled reads.
- Fix assistant JSON and idempotent writes.

## 0.2.4

- Add assistant connections through MCP and device authorization, with browser approval and an agent guide.
- Preserve inferred measurements across recipe edits.
- Fix lost edits and stale updates in recipes, shopping lists, and book ordering.
- Require Go 1.27.3 or later for source builds.

## 0.2.3

- Move ingredients and steps between groups.
- Confirm removal of nonempty groups.
- Fix recipe pages and long imports failing behind some proxies.
- Fetch photos deferred during import.
- Security: Fix import denial-of-service risks, preserve Connect login rate limits, and strengthen import authorization and credential creation.

## 0.2.2

- Improved library filter design.

## 0.2.1

- Improve Docker security and console usability.

## 0.2.0

- Add Savorum Connect setup and remote access.
- Improve recipe imports from captions and feeds.

## 0.1.1

Released 2026-10-14.

- Fix shutdown delays caused by open event streams.
- Require Go 1.27.2 or later for source builds.

## 0.1.0

Released 2026-10-13.

First release.
