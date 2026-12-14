import { Check } from "lucide-solid"
import { For, Match, Show, Switch } from "solid-js"
import { css } from "styled-system/css"

import { Button } from "@/components/ui/button"
import { contentAttributes, isolate } from "@/lib/direction"
import { interfaceAttributes } from "@/lib/i18n"
import { formatList } from "@/lib/locale-format"
import { m } from "@/lib/messages"
import type { ProjectedStep } from "@/lib/recipe-format"

const styles = {
  amount: css({
    fontVariantNumeric: "lining-nums tabular-nums",
    fontWeight: "medium",
    textDecorationLine: "underline",
    textDecorationStyle: "dotted",
    textDecorationColor: "fg.muted",
    textDecorationSkipInk: "auto",
    textDecorationThickness: "1px",
    textUnderlineOffset: "0.2em",
  }),
  unscaled: css({
    background: "amber.subtle.bg",
    borderRadius: "l1",
    paddingInline: "0.15em",
    textDecorationLine: "underline",
    textDecorationStyle: "dashed",
    textDecorationColor: "amber.outline.border",
    textDecorationSkipInk: "auto",
    textDecorationThickness: "1.5px",
    textUnderlineOffset: "0.2em",
  }),
  kept: css({
    color: "fg.muted",
    display: "block",
    fontFamily: "body",
    fontSize: "xs",
    lineHeight: "1.45",
    marginTop: "1.5",
  }),
  toggle: css({
    color: "fg.muted",
    "@media (pointer: coarse)": { minHeight: "11" },
    _hover: { color: "fg.default" },
    "&[data-state=on]": { color: "accent.default" },
  }),
}

export function StepOriginalToggle(props: { pressed: boolean; onToggle: () => void }) {
  return (
    <Button
      {...interfaceAttributes()}
      class={styles.toggle}
      variant="plain"
      data-state={props.pressed ? "on" : "off"}
      size="xs"
      aria-pressed={props.pressed}
      onClick={props.onToggle}
    >
      <Show when={props.pressed}>
        <Check aria-hidden="true" size={13} />
      </Show>
      {m.step_details_authored_wording()}
    </Button>
  )
}

export function StepText(props: {
  class: string
  live?: boolean
  text: string
  language?: string
  showOriginal: boolean
  showUnscaledNote?: boolean
  projection?: ProjectedStep
}) {
  const projection = () => (props.showOriginal ? undefined : props.projection)
  return (
    <p
      class={props.class}
      aria-live={props.live ? "polite" : undefined}
      {...contentAttributes(props.language)}
    >
      <Show when={!projection()}>{props.text}</Show>
      <For each={projection()?.segments}>
        {(segment) => (
          <Switch fallback={segment.text}>
            <Match when={segment.kind === "amount" && segment}>
              {(scaled) => (
                <bdi
                  {...interfaceAttributes()}
                  class={styles.amount}
                  title={`${m.step_details_authored_wording()}: ${isolate(scaled().original)}`}
                >
                  {scaled().text}
                </bdi>
              )}
            </Match>
            <Match when={segment.kind === "unscaled" && segment}>
              {(unscaled) => (
                <span class={styles.unscaled} title={m.step_text_not_scaled()}>
                  {unscaled().text}
                </span>
              )}
            </Match>
          </Switch>
        )}
      </For>
      <Show when={props.showUnscaledNote && projection()?.kept.length}>
        <span role="note" class={styles.kept} {...interfaceAttributes()}>
          {m.step_text_not_scaled()} {m.common_dot_separator()}{" "}
          {formatList((projection()?.kept ?? []).map((text) => isolate(text)))}
        </span>
      </Show>
    </p>
  )
}
