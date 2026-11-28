import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library"
import { type JSX, splitProps } from "solid-js"
import { afterEach, expect, test, vi } from "vitest"

import type { TranslationRendition } from "@/api/client"

import { TranslationLanguages } from "./translation-languages"

vi.mock("@tanstack/solid-router", () => ({
  Link: (props: { children?: JSX.Element; params?: { recipeId?: string }; to?: string }) => {
    const [local, rest] = splitProps(props, ["children", "params", "to"])
    return (
      <a href={`/recipes/${local.params?.recipeId ?? ""}`} {...rest}>
        {local.children}
      </a>
    )
  },
}))

afterEach(cleanup)

const rendition = (language: string, title: string): TranslationRendition => ({
  id: `recipe-${language}`,
  title,
  language,
  linked: true,
  relation: "translation",
})

test("names the recipe's language on a menu button", () => {
  render(() => (
    <TranslationLanguages language="en" title="Bread" renditions={[rendition("de", "Brot")]} />
  ))
  const trigger = screen.getByRole("button", { name: "Language English" })
  expect(trigger.getAttribute("aria-haspopup")).toBe("menu")
  expect(screen.queryByRole("link")).toBeNull()
})

test("lists every language with its title, linking to the other recipes", async () => {
  render(() => (
    <TranslationLanguages
      language="en"
      title="Bread"
      renditions={[rendition("it", "Pane"), rendition("de", "Brot"), rendition("es", "Pan")]}
    />
  ))
  fireEvent.click(screen.getByRole("button", { name: "Language English" }))

  const items = await screen.findAllByRole("menuitem")
  expect(items.map((item) => item.textContent)).toEqual([
    "EnglishBread",
    "DeutschBrot",
    "EspañolPan",
    "ItalianoPane",
  ])
  expect(items[0].getAttribute("aria-current")).toBe("page")
  expect(items[0].getAttribute("href")).toBeNull()
  expect(items[1].getAttribute("href")).toBe("/recipes/recipe-de")
  expect(items[1].getAttribute("hreflang")).toBe("de")
  expect(items[1].getAttribute("lang")).toBe("de")
  expect(items[1].hasAttribute("title")).toBe(false)
})

test("names the list when the recipe's own language is unknown", () => {
  render(() => <TranslationLanguages renditions={[rendition("de", "Brot")]} />)
  expect(screen.getByRole("button", { name: "Languages" })).toBeTruthy()
})

test("shows nothing without another language", () => {
  render(() => <TranslationLanguages language="en" title="Bread" renditions={[]} />)
  expect(screen.queryByRole("button")).toBeNull()
})
