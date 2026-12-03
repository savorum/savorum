import { Link } from "@tanstack/solid-router"
import { ArrowLeft } from "lucide-solid"
import { Match, Switch } from "solid-js"

import { buttonLink } from "@/components/ui/button-link"
import { directionalIcon } from "@/components/ui/directional"
import { PrintWorkspace } from "@/features/printing/print-workspace"
import { formatLocalDays } from "@/lib/date-format"
import { followingRange, parseDate } from "@/lib/plan-calendar"
import { measurementSystem } from "@/lib/preferences"
import {
  type PrintSearch,
  type PrintSettings,
  fullPageRequestOptions,
  settingsFromSearch,
  toRequestOptions,
} from "@/lib/print-options"

import { m } from "../../lib/messages.ts"

const backLinkStyle = { display: "inline-flex", "align-items": "center", gap: "0.5rem" } as const

/**
 * Shared print workspace for recipe selections, shopping lists, and meal-plan
 * date windows. Every source renders through the same preview, download, and
 * print pipeline.
 */
export function SelectionPrintPage(props: {
  search: () => PrintSearch
  onSettingsChange: (next: Partial<PrintSettings>) => void
  onIncludeBoughtChange?: (next: boolean) => void
}) {
  const recipes = () => props.search().recipes ?? []
  const shoppingList = () => props.search().shoppingList
  const includeBought = () => !!props.search().includeBought
  const planRange = () => {
    const from = props.search().planFrom
    const to = props.search().planTo
    return from && to ? { from, to } : undefined
  }
  const settings = (): PrintSettings => settingsFromSearch(props.search())

  // Each recipe keeps its own remembered batch, so no scale is passed here.
  const presentation = () => ({ measurement: measurementSystem() })

  return (
    <Switch
      fallback={
        <p style={{ padding: "2rem", "text-align": "center" }}>
          <Link to="/">{m.selection_print_page_choose_some_recipes_to_print()}</Link>
        </p>
      }
    >
      <Match when={shoppingList()}>
        {(listID) => (
          <PrintWorkspace
            mode="shopping"
            includeBought={includeBought()}
            onIncludeBoughtChange={props.onIncludeBoughtChange}
            title={m.shopping_list()}
            backTo={
              <Link to="/shopping" search={{}} style={backLinkStyle}>
                <ArrowLeft class={directionalIcon} aria-hidden="true" size={16} />{" "}
                {m.shopping_title()}
              </Link>
            }
            source={{ shopping_list: listID(), include_bought: includeBought() }}
            settings={settings()}
            onSettingsChange={props.onSettingsChange}
            presentation={presentation()}
            showScale={false}
            request={() => fullPageRequestOptions(settings())}
          />
        )}
      </Match>
      <Match when={planRange()}>
        {(range) => {
          const later = () => followingRange(range())
          return (
            <PrintWorkspace
              mode="meal-plan"
              title={m.plan_calendar_feed_default_name()}
              backTo={
                <Link
                  to="/plan"
                  search={{ view: props.search().planView, date: props.search().planDate }}
                  style={backLinkStyle}
                >
                  <ArrowLeft class={directionalIcon} aria-hidden="true" size={16} />{" "}
                  {m.plan_title()}
                </Link>
              }
              source={{ meal_plan: range() }}
              emptyState={{
                title: m.print_workspace_empty_plan_title(),
                description: m.print_workspace_empty_plan_body({
                  range: formatLocalDays(parseDate(range().from)!, parseDate(range().to)!, {
                    month: "long",
                    day: "numeric",
                    year: "numeric",
                  }),
                }),
                actions: (
                  <>
                    <Link
                      class={buttonLink({ colorPalette: "accent" })}
                      to="/plan"
                      search={{ view: props.search().planView, date: range().from }}
                    >
                      {m.print_workspace_plan_meals()}
                    </Link>
                    <Link
                      class={buttonLink({ variant: "outline" })}
                      to="/print"
                      search={{
                        ...props.search(),
                        planFrom: later().from,
                        planTo: later().to,
                        planDate: later().from,
                      }}
                      replace
                    >
                      {m.print_workspace_later_dates()}
                    </Link>
                  </>
                ),
              }}
              settings={settings()}
              onSettingsChange={props.onSettingsChange}
              presentation={presentation()}
              showScale={false}
              request={() => fullPageRequestOptions(settings())}
            />
          )
        }}
      </Match>
      <Match when={recipes().length > 0}>
        <PrintWorkspace
          title={m.selection_print_page_recipes({ count: recipes().length })}
          backTo={
            <Link to="/" style={backLinkStyle}>
              <ArrowLeft class={directionalIcon} aria-hidden="true" size={16} />{" "}
              {m.selection_print_page_recipes_heading()}{" "}
            </Link>
          }
          source={{ recipes: recipes() }}
          settings={settings()}
          onSettingsChange={props.onSettingsChange}
          presentation={presentation()}
          showScale={false}
          request={() => toRequestOptions(settings(), presentation())}
        />
      </Match>
    </Switch>
  )
}
