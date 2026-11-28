import { Link } from "@tanstack/solid-router"
import { Check, ChevronDown } from "lucide-solid"
import { For, Show } from "solid-js"
import { css } from "styled-system/css"

import type { TranslationRendition } from "@/api/client"
import {
  Menu,
  MenuIndicator,
  MenuItem,
  MenuItemDescription,
  MenuItemText,
} from "@/components/ui/menu"
import { quietTrigger } from "@/components/ui/select"
import { nativeLanguageName } from "@/lib/direction"
import { interfaceAttributes } from "@/lib/i18n"

import { m } from "../../lib/messages.ts"

const styles = {
  hidden: css({ srOnly: true }),
  current: css({ color: "accent.default", flexShrink: "0" }),
}

/**
 * Chooses which language to read a recipe in. Each translation is its own
 * recipe with its own address, so its entry is a link.
 */
export function TranslationLanguages(props: {
  language?: string
  title?: string
  renditions: TranslationRendition[]
}) {
  const current = () => (props.language ? nativeLanguageName(props.language) : undefined)
  const others = () => {
    const collator = new Intl.Collator(interfaceAttributes().lang)
    return [...props.renditions].sort((left, right) =>
      collator.compare(nativeLanguageName(left.language), nativeLanguageName(right.language)),
    )
  }
  return (
    <Show when={props.renditions.length > 0}>
      <Menu
        trigger={(triggerProps) => (
          <button {...triggerProps()} type="button" class={quietTrigger}>
            <Show when={current()} fallback={<span>{m.translations_languages()}</span>}>
              {(name) => (
                <>
                  <span class={styles.hidden}>{m.metadata_language()}</span>{" "}
                  <span lang={props.language}>{name()}</span>
                </>
              )}
            </Show>
            <MenuIndicator>
              <ChevronDown aria-hidden="true" size={16} />
            </MenuIndicator>
          </button>
        )}
      >
        <Show when={props.language}>
          {(language) => (
            <MenuItem value={language()} lang={language()} aria-current="page">
              <MenuItemText>
                {current()}
                <Show when={props.title}>
                  <MenuItemDescription>{props.title}</MenuItemDescription>
                </Show>
              </MenuItemText>
              <Check class={styles.current} aria-hidden="true" size={16} />
            </MenuItem>
          )}
        </Show>
        <For each={others()}>
          {(rendition) => (
            <MenuItem
              value={rendition.id}
              valueText={nativeLanguageName(rendition.language)}
              asChild={(itemProps) => (
                <Link
                  {...itemProps()}
                  to="/recipes/$recipeId"
                  params={{ recipeId: rendition.id }}
                  hreflang={rendition.language}
                  lang={rendition.language}
                >
                  <MenuItemText>
                    {nativeLanguageName(rendition.language)}
                    <Show when={rendition.title}>
                      <MenuItemDescription>{rendition.title}</MenuItemDescription>
                    </Show>
                  </MenuItemText>
                </Link>
              )}
            />
          )}
        </For>
      </Menu>
    </Show>
  )
}
