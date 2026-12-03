import { createFileRoute } from "@tanstack/solid-router"

import { ShoppingPage, type ShoppingView } from "@/features/shopping/shopping-page"

import { m } from "../lib/messages.ts"

export const Route = createFileRoute("/shopping")({
  component: ShoppingRoute,
  validateSearch: (search: Record<string, unknown>): { view?: ShoppingView } =>
    search.view === "pantry" ? { view: "pantry" } : {},
  head: ({ match }) => ({
    meta: [
      {
        title: match.search.view === "pantry" ? m.pantry_page_title() : m.shopping_page_title(),
      },
    ],
  }),
})

function ShoppingRoute() {
  const search = Route.useSearch()
  return <ShoppingPage view={search().view ?? "list"} />
}
