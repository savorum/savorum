import { css, cva, cx } from "styled-system/css"
import { pageShell } from "styled-system/recipes"

import { m } from "@/lib/messages"

/**
 * Why a version exists, in the words a cook would use. Every cause the library
 * records must be named here.
 */
export const revisionCauseLabels: Record<string, () => string> = {
  api: () => m.recipe_history_page_saved(),
  manual_edit: () => m.recipe_history_page_edited(),
  import: () => m.recipe_history_page_imported(),
  restore: () => m.recipe_history_page_restored(),
  trash: () => m.recipe_history_page_moved_to_trash(),
  merge: () => m.recipe_history_page_combined_with_another_recipe(),
  reanalysis: () => m.recipe_history_page_measurements_read_again(),
  recipe_lifecycle: () => m.recipe_history_page_a_recipe_in_it_changed(),
}

export const revisionItem = cva({
  base: {
    background: "transparent",
    borderColor: "transparent",
    borderRadius: "l2",
    borderWidth: "1px",
    cursor: "pointer",
    display: "block",
    paddingBlock: "2.5",
    paddingInline: "3",
    textAlign: "start",
    width: "100%",
    _hover: { background: "bg.muted" },
    _focusVisible: { outline: "2px solid", outlineColor: "accent.default", outlineOffset: "2px" },
  },
  variants: {
    selected: { true: { background: "bg.muted", borderColor: "border.default" }, false: {} },
  },
})

export const revisionLayout = pageShell({ width: "wide" })

export const revisionHistoryStyles = {
  title: cx(revisionLayout.title, css({ marginBottom: "6" })),
  layout: css({
    display: "grid",
    gap: { base: "8", lg: "12" },
    gridTemplateColumns: { base: "1fr", lg: "minmax(15rem, 0.5fr) minmax(0, 1.5fr)" },
  }),
  list: css({ listStyle: "none", margin: "0", padding: "0" }),
  when: css({ color: "fg.default", display: "block", fontSize: "sm" }),
  what: css({ color: "fg.muted", display: "block", fontSize: "xs", marginTop: "0.5" }),
  current: css({
    color: "accent.default",
    display: "block",
    fontSize: "xs",
    fontWeight: "semibold",
    marginTop: "0.5",
  }),
  preview: css({ minWidth: "0" }),
  previewBar: css({
    alignItems: "center",
    display: "flex",
    gap: "3",
    justifyContent: "space-between",
    marginBottom: "2",
  }),
  previewLabel: css({ color: "fg.muted", fontSize: "sm" }),
  frame: css({
    borderColor: "border.default",
    borderRadius: "l2",
    borderWidth: "1px",
    overflow: "hidden",
  }),
  hint: css({ color: "fg.muted", fontSize: "sm", paddingBlock: "10" }),
}
