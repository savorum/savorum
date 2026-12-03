import { type JSX, Show } from "solid-js"
import { css, cx } from "styled-system/css"

const touch = { "@media (pointer: coarse)": { minHeight: "11", minWidth: "11" } }

/** Keeps a header action at touch size on coarse pointers. */
export const headerAction = css(touch)

const styles = {
  header: css({
    alignItems: "center",
    columnGap: "4",
    display: { base: "grid", md: "flex" },
    flexWrap: "wrap",
    gridTemplateColumns: "minmax(0, 1fr) auto",
    justifyContent: "space-between",
    rowGap: "3",
  }),
  heading: css({ alignItems: "baseline", display: "flex", gap: "3", minWidth: "0" }),
  subtitle: css({ color: "fg.muted", margin: "0", marginBlockStart: "1" }),
  controls: css({
    alignItems: "center",
    display: { base: "contents", md: "flex" },
    flexWrap: "wrap",
    gap: "3",
  }),
  secondary: css({
    display: "flex",
    flexWrap: "wrap",
    gap: "1",
    gridColumn: "1 / -1",
    gridRow: "2",
    marginInlineStart: { base: "-3", md: "0" },
    "&[data-alone]": { gridColumn: "2", gridRow: "1", marginInlineStart: "0" },
  }),
  primary: css({
    alignSelf: { base: "start", md: "auto" },
    gridColumn: "2",
    gridRow: "1",
  }),
}

/**
 * A page title with its help link, then quiet secondary actions and one
 * primary action. On narrow screens the primary action stays beside the title
 * and the secondary actions wrap to their own row, unless there is no primary.
 */
export function PageHeader(props: {
  title: JSX.Element
  help?: JSX.Element
  subtitle?: JSX.Element
  secondary?: JSX.Element
  primary?: JSX.Element
  class?: string
}) {
  return (
    <header class={cx(styles.header, props.class)}>
      <div>
        <div class={styles.heading}>
          {props.title}
          {props.help}
        </div>
        <Show when={props.subtitle !== undefined}>
          <p class={styles.subtitle} aria-live="polite">
            {props.subtitle}
          </p>
        </Show>
      </div>
      <div class={styles.controls}>
        <Show when={props.secondary}>
          <div class={styles.secondary} data-alone={props.primary === undefined || undefined}>
            {props.secondary}
          </div>
        </Show>
        <Show when={props.primary}>
          <div class={styles.primary}>{props.primary}</div>
        </Show>
      </div>
    </header>
  )
}
