import { ChevronDown, ChevronUp } from "lucide-solid"
import { Show } from "solid-js"
import { css } from "styled-system/css"

import { RemoveGroup } from "@/components/recipe-editor/remove-group"
import { Button } from "@/components/ui/button"
import { IconButton } from "@/components/ui/icon-button"
import { Input } from "@/components/ui/input"

export const editorSectionStyles = {
  block: css({ display: "grid", gap: "4" }),
  nameGroup: css({ justifySelf: "start" }),
  blockTitle: css({
    color: "fg.default",
    fontFamily: "editorial",
    fontSize: "2xl",
    fontWeight: "semibold",
    margin: "0",
  }),
  section: css({ display: "grid", gap: "2", marginBottom: "5" }),
  sectionHeader: css({ alignItems: "center", display: "flex", flexWrap: "wrap", gap: "2" }),
  sectionTitle: css({ maxWidth: "20rem" }),
  groupActions: css({
    alignItems: "center",
    display: "flex",
    flex: "1",
    flexBasis: { base: "100%", sm: "0" },
    gap: "2",
    justifyContent: "flex-end",
    minWidth: "0",
  }),
  inline: css({ display: "flex", flexWrap: "wrap", gap: "2" }),
}

export function EditorSectionHeader(props: {
  headingID: string
  sectionID: string
  index: number
  count: number
  named: boolean
  title: string
  nameButtonLabel: string
  inputLabel: string
  inputPlaceholder: string
  moveUpLabel: string
  moveDownLabel: string
  removeLabel: string
  removeWarning: string
  hasContent: boolean
  onRevealName: () => void
  onTitleChange: (title: string) => void
  onFocusFirstItem: () => void
  onMove: (delta: -1 | 1) => void
  onRemove: () => void
  onAnnounce: (message: string) => void
}) {
  return (
    <Show
      when={props.named || props.count > 1}
      fallback={
        <Button
          id={`${props.headingID}-name-${props.sectionID}`}
          data-focus="primary"
          // Named by its own words and the list it belongs to, so the
          // button under Ingredients and the one under Instructions
          // are not two buttons of the same name.
          aria-labelledby={`${props.headingID}-name-${props.sectionID} ${props.headingID}`}
          size="xs"
          variant="plain"
          class={editorSectionStyles.nameGroup}
          onClick={props.onRevealName}
        >
          {props.nameButtonLabel}
        </Button>
      }
    >
      <div class={editorSectionStyles.sectionHeader}>
        <Input
          class={editorSectionStyles.sectionTitle}
          data-focus="primary"
          size="sm"
          aria-label={props.inputLabel}
          placeholder={props.inputPlaceholder}
          value={props.title}
          onKeyDown={(event) => {
            if (event.key !== "Enter" || event.isComposing || event.ctrlKey || event.metaKey) return
            event.preventDefault()
            props.onFocusFirstItem()
          }}
          onInput={(event) => props.onTitleChange(event.currentTarget.value)}
        />
        <div class={editorSectionStyles.groupActions}>
          <IconButton
            aria-label={props.moveUpLabel}
            size="xs"
            variant="plain"
            disabled={props.index === 0}
            onClick={() => props.onMove(-1)}
          >
            <ChevronUp aria-hidden="true" size={15} />
          </IconButton>
          <IconButton
            aria-label={props.moveDownLabel}
            size="xs"
            variant="plain"
            disabled={props.index === props.count - 1}
            onClick={() => props.onMove(1)}
          >
            <ChevronDown aria-hidden="true" size={15} />
          </IconButton>
          <RemoveGroup
            label={props.removeLabel}
            warning={props.removeWarning}
            hasContent={props.hasContent}
            onAnnounce={props.onAnnounce}
            onRemove={props.onRemove}
          />
        </div>
      </div>
    </Show>
  )
}
