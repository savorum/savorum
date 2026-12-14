import { createMemo, createSignal, Show } from "solid-js"
import { css } from "styled-system/css"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog } from "@/components/ui/dialog"
import { Textarea } from "@/components/ui/textarea"
import { m } from "@/lib/messages"

import type { ShoppingItem } from "./shopping-store"
import { shoppingText } from "./shopping-text"

export function ShoppingShareDialog(props: {
  items: ShoppingItem[]
  name: string
  close: () => void
}) {
  const [headings, setHeadings] = createSignal(false)
  const [copied, setCopied] = createSignal("")
  const text = createMemo(() => shoppingText(props.items, m.shopping_other_section(), headings()))
  let preview: HTMLTextAreaElement | undefined

  async function send(share: boolean) {
    const value = text()
    try {
      if (share) await navigator.share({ title: props.name, text: value })
      else {
        setCopied("")
        await navigator.clipboard.writeText(value)
        setCopied(value)
      }
    } catch (error) {
      if (error instanceof DOMException && error.name === "AbortError") return
      preview?.focus()
      preview?.select()
    }
  }

  return (
    <Dialog
      open
      title={m.shopping_share_text()}
      onClose={props.close}
      footer={
        <>
          <Button variant="plain" onClick={props.close}>
            {m.dialog_done()}
          </Button>
          <Button variant="outline" disabled={!text()} onClick={() => void send(false)}>
            <span aria-live="polite">
              {copied() && copied() === text() ? m.account_copied() : m.account_copy()}
            </span>
          </Button>
          <Show when={typeof navigator.share === "function"}>
            <Button colorPalette="accent" disabled={!text()} onClick={() => void send(true)}>
              {m.account_invitations_share()}
            </Button>
          </Show>
        </>
      }
    >
      <label class={css({ display: "flex", alignItems: "center", gap: "2", minHeight: "11" })}>
        <Checkbox
          checked={headings()}
          onChange={(event) => {
            setCopied("")
            setHeadings(event.currentTarget.checked)
          }}
        />
        {m.shopping_include_headings()}
      </label>
      <Textarea
        ref={(node) => {
          preview = node
        }}
        readOnly
        aria-label={props.name}
        rows={9}
        value={text()}
        onFocus={(event) => event.currentTarget.select()}
      />
    </Dialog>
  )
}
