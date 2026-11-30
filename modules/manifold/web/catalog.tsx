/**
 * The Catalog: what can go into a Manifold app. The version line, Surface's modules (their
 * views, commands, agent tools and settings) and the presets from Surface's packs and Folio.
 */
import { Icon, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { Fragment, type ReactNode, useEffect, useMemo, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Identifier } from "@/components/ui/identifier"
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { MetaLine } from "@/components/ui/meta-line"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"
import { plansAction } from "./actions"
import { freshness, Loading, lineItems, RefreshProblem, refreshAction, Section } from "./detail"
import { levelTone } from "./format"
import { useCatalog } from "./store"
import type { CatalogModule, Preset, PresetInput } from "./types"

const SOURCE_LABELS: Record<string, string> = { surface: "Surface packs", folio: "Folio" }

/** Presets by source: Surface's packs, then Folio, then anything else the server sends. */
function bySource(presets: Preset[]): { source: string; label: string; list: Preset[] }[] {
  const order = [...Object.keys(SOURCE_LABELS), ...new Set(presets.map((p) => p.source as string))]
  return [...new Set(order)]
    .map((source) => ({
      source,
      label: SOURCE_LABELS[source] ?? source,
      list: presets.filter((p) => p.source === source),
    }))
    .filter((g) => g.list.length > 0)
}

function matches(m: CatalogModule, q: string): boolean {
  if (!q) return true
  const hay = [m.id, m.title, m.about, m.package, ...m.tools.map((t) => t.name), ...m.views.map((v) => v.id)]
  return hay.some((s) => s?.toLowerCase().includes(q))
}

function counts(m: CatalogModule): string[] {
  const n = (k: number, word: string) => `${k} ${word}${k === 1 ? "" : "s"}`
  return [
    n(m.views.length, "view"),
    n(m.commands.length, "command"),
    n(m.tools.length, "tool"),
    n(m.settings.length, "setting"),
  ]
}

function DetailList({ title, empty, children }: { title: string; empty: boolean; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Text variant="label" tone="muted">
        {title}
      </Text>
      {empty ? <Text tone="muted">None.</Text> : <ul className="flex min-w-0 flex-col gap-1">{children}</ul>}
    </div>
  )
}

/** A module opened up: its views, commands, tools with their level, and settings. */
function ModuleDetail({ m }: { m: CatalogModule }) {
  return (
    <div className="@container flex min-w-0 flex-col gap-3 py-2">
      {m.about && <Text>{m.about}</Text>}
      <Text variant="meta" tone="muted">
        <Identifier>{m.package}</Identifier>
      </Text>
      <div className="grid min-w-0 grid-cols-1 gap-4 @2xl:grid-cols-2">
        <DetailList title="Views" empty={m.views.length === 0}>
          {m.views.map((v) => (
            <li key={v.id} className="flex min-w-0 flex-wrap items-center gap-1.5">
              <span>{v.title}</span>
              <Text tone="muted">
                <Identifier>{v.id}</Identifier>
              </Text>
              {v.menu && (
                <Badge size="xs" variant="outline">
                  menu
                </Badge>
              )}
              {v.multi && (
                <Badge size="xs" variant="outline">
                  multi
                </Badge>
              )}
            </li>
          ))}
        </DetailList>
        <DetailList title="Commands" empty={m.commands.length === 0}>
          {m.commands.map((c) => (
            <li key={c.id} className="flex min-w-0 flex-wrap items-center gap-1.5">
              <span>{c.title}</span>
              <Text tone="muted">
                <Identifier>{c.id}</Identifier>
              </Text>
            </li>
          ))}
        </DetailList>
        <DetailList title="Agent tools" empty={m.tools.length === 0}>
          {m.tools.map((t) => (
            <li key={t.name} className="flex min-w-0 flex-col">
              <span className="flex flex-wrap items-center gap-1.5">
                <Identifier>{t.name}</Identifier>
                <Badge size="xs" tone={levelTone(t.level)}>
                  {t.level}
                </Badge>
              </span>
              {t.description && <Text tone="muted">{t.description}</Text>}
            </li>
          ))}
        </DetailList>
        <DetailList title="Settings" empty={m.settings.length === 0}>
          {m.settings.map((s) => (
            <li key={s.key} className="flex min-w-0 flex-wrap items-center gap-1.5">
              <Identifier>{s.key}</Identifier>
              {s.title && <Text tone="muted">{s.title}</Text>}
            </li>
          ))}
        </DetailList>
      </div>
    </div>
  )
}

function ModulesTable({
  modules,
  selected,
  onSelect,
}: {
  modules: CatalogModule[]
  selected: string
  onSelect: (id: string) => void
}) {
  return (
    <Table aria-label="Surface modules">
      <TableHeader>
        <TableRow>
          <TableHead>Module</TableHead>
          <TableHead>Id</TableHead>
          <TableHead>Views</TableHead>
          <TableHead>Commands</TableHead>
          <TableHead>Tools</TableHead>
          <TableHead>Settings</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {modules.map((m) => {
          const open = m.id === selected
          return (
            <Fragment key={m.id}>
              <TableRow onClick={() => onSelect(m.id)} data-state={open ? "selected" : undefined}>
                <TableCell>
                  <Button
                    variant="link"
                    size="xs"
                    aria-expanded={open}
                    onClick={(e) => {
                      e.stopPropagation()
                      onSelect(m.id)
                    }}
                  >
                    <Icon name={open ? "chevron-down" : "chevron-right"} size={12} />
                    {m.title}
                  </Button>
                </TableCell>
                <TableCell>
                  <Identifier>{m.id}</Identifier>
                </TableCell>
                <TableCell>{m.views.length}</TableCell>
                <TableCell>{m.commands.length}</TableCell>
                <TableCell>
                  <span className="flex flex-wrap items-center gap-1">
                    {m.tools.length}
                    {m.tools.some((t) => t.level === "write") && (
                      <Badge size="xs" tone={levelTone("write")}>
                        write
                      </Badge>
                    )}
                  </span>
                </TableCell>
                <TableCell>{m.settings.length}</TableCell>
              </TableRow>
              {open && (
                <TableRow>
                  <TableCell colSpan={6}>
                    <ModuleDetail m={m} />
                  </TableCell>
                </TableRow>
              )}
            </Fragment>
          )
        })}
      </TableBody>
    </Table>
  )
}

/** The same modules as items, for a narrow window. */
function ModulesList({
  modules,
  selected,
  onSelect,
}: {
  modules: CatalogModule[]
  selected: string
  onSelect: (id: string) => void
}) {
  return (
    <ItemGroup density="dense">
      {modules.map((m) => {
        const open = m.id === selected
        return (
          <Fragment key={m.id}>
            <Item as="button" size="dense" variant="outline" selected={open} onClick={() => onSelect(m.id)}>
              <ItemContent className="min-w-0">
                <ItemTitle>{m.title}</ItemTitle>
                <ItemDescription>
                  <Identifier>{m.id}</Identifier> · {counts(m).join(" · ")}
                </ItemDescription>
              </ItemContent>
              <ItemActions>
                <Icon name={open ? "chevron-down" : "chevron-right"} size={14} />
              </ItemActions>
            </Item>
            {open && (
              <div className="px-2">
                <ModuleDetail m={m} />
              </div>
            )}
          </Fragment>
        )
      })}
    </ItemGroup>
  )
}

function defaultText(v: unknown): string {
  if (v === undefined || v === null || v === "") return "-"
  return typeof v === "string" ? v : JSON.stringify(v)
}

function InputsTable({ inputs }: { inputs: PresetInput[] }) {
  if (inputs.length === 0) return <Text tone="muted">No inputs.</Text>
  return (
    <Table aria-label="Inputs">
      <TableHeader>
        <TableRow>
          <TableHead>Input</TableHead>
          <TableHead>Type</TableHead>
          <TableHead>Required</TableHead>
          <TableHead>Default</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {inputs.map((i) => (
          <TableRow key={i.name}>
            <TableCell title={i.description}>
              <Identifier>{i.name}</Identifier>
            </TableCell>
            <TableCell title={i.enum?.join(" | ")}>
              {i.enum?.length ? `${i.type}: ${i.enum.join(" | ")}` : i.type}
            </TableCell>
            <TableCell>
              {i.required ? (
                <Badge size="xs" tone="attention">
                  required
                </Badge>
              ) : (
                <Text tone="muted">no</Text>
              )}
            </TableCell>
            <TableCell>
              <Identifier>{defaultText(i.default)}</Identifier>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function PresetItem({ p }: { p: Preset }) {
  return (
    <Item variant="outline" size="sm" role="listitem" className="items-start">
      <ItemContent className="min-w-0 gap-2">
        <ItemTitle className="flex flex-wrap items-center gap-2">
          {p.id}
          <Badge size="xs" variant="outline">
            {p.version}
          </Badge>
          {p.layer_only && (
            <Badge size="xs" tone="info" title="Adds to an app; does not make one on its own">
              layer only
            </Badge>
          )}
        </ItemTitle>
        {p.description && <Text>{p.description}</Text>}
        <MetaLine
          items={[
            <Identifier key="src">
              {p.repo}/{p.path}@{p.ref}
            </Identifier>,
            ...(p.composes.length ? [`composes ${p.composes.join(", ")}`] : []),
          ]}
        />
        <InputsTable inputs={p.inputs} />
      </ItemContent>
    </Item>
  )
}

export function CatalogView({ win, desk, api }: ViewProps) {
  const selected = typeof win.args?.module === "string" ? win.args.module : ""
  const { catalog, state, kept, error, load, refresh: refreshNow } = useCatalog(api)
  const [query, setQuery] = useState("")

  useEffect(() => {
    desk.report(win.id, { kind: "data", ref: selected ? `manifold:catalog/${selected}` : "manifold:catalog" })
  }, [desk, win.id, selected])

  const q = query.trim().toLowerCase()
  const modules = useMemo(
    () => (catalog?.surface_modules ?? []).filter((m) => matches(m, q)),
    [catalog?.surface_modules, q],
  )
  const onSelect = (id: string) => void desk.setArgs(win.id, { ...win.args, module: id === selected ? undefined : id })

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <ViewHeader
        icon={<Icon name="library" size={16} />}
        title="Catalog"
        description="What can go into a Manifold app: the version line, Surface's modules and the presets."
        actions={[refreshAction(state, () => void refreshNow()), plansAction(desk)]}
      >
        {catalog && (
          <MetaLine
            items={[
              `${catalog.surface_modules.length} Surface modules`,
              `${catalog.presets.length} presets`,
              ...freshness(catalog.generated_at, state, kept),
            ]}
          />
        )}
      </ViewHeader>
      <div className="@container min-h-0 flex-1 overflow-y-auto">
        {!catalog ? (
          <Loading
            error={error}
            state={state}
            onRetry={() => void (error ? load() : refreshNow())}
            reading="Reading the catalog for the first time…"
            failedTitle="The catalog could not be read"
          />
        ) : (
          <div className="flex min-w-0 flex-col gap-5 p-3">
            <Section title="Version line">
              <KeyValueStrip
                density="compact"
                items={lineItems(
                  catalog.line,
                  catalog.line.proxy_latest && catalog.line.proxy_latest !== catalog.line.surface
                    ? [
                        {
                          id: "proxy",
                          label: "Go proxy @latest",
                          value: <Identifier>{catalog.line.proxy_latest}</Identifier>,
                        },
                      ]
                    : [],
                )}
              />
            </Section>
            <RefreshProblem error={error} state={state} />

            <Section title={`Surface modules (${catalog.surface_modules.length})`}>
              <InputGroup className="@3xl:max-w-80">
                <InputGroupAddon>
                  <Icon name="search" size={14} />
                </InputGroupAddon>
                <InputGroupInput
                  type="search"
                  aria-label="Search modules"
                  placeholder="Search modules, tools, views"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </InputGroup>
              {modules.length === 0 ? (
                <Text tone="muted">{q ? `No module matches "${query.trim()}".` : "The catalog lists no modules."}</Text>
              ) : (
                <>
                  <div className="hidden @3xl:block">
                    <ModulesTable modules={modules} selected={selected} onSelect={onSelect} />
                  </div>
                  <div className="@3xl:hidden">
                    <ModulesList modules={modules} selected={selected} onSelect={onSelect} />
                  </div>
                </>
              )}
            </Section>

            <Section title={`Presets (${catalog.presets.length})`}>
              {catalog.presets.length === 0 ? (
                <Empty>
                  <EmptyHeader>
                    <EmptyTitle>No presets</EmptyTitle>
                    <EmptyDescription>Neither Surface's packs nor Folio offer a preset.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              ) : (
                bySource(catalog.presets).map(({ source, label, list }) => (
                  <div key={source} className="flex min-w-0 flex-col gap-2">
                    <Text variant="chrome">
                      {label} <Text tone="muted">({list.length})</Text>
                    </Text>
                    <ItemGroup className="grid grid-cols-1 gap-2 @5xl:grid-cols-2">
                      {list.map((p) => (
                        <PresetItem key={`${p.source}/${p.id}`} p={p} />
                      ))}
                    </ItemGroup>
                  </div>
                ))
              )}
            </Section>

            {catalog.errors?.length ? (
              <Section title="Notes">
                <ul className="flex list-disc flex-col gap-1 pl-4">
                  {catalog.errors.map((n) => (
                    <li key={n}>
                      <Text tone="muted">{n}</Text>
                    </li>
                  ))}
                </ul>
              </Section>
            ) : null}
          </div>
        )}
      </div>
    </div>
  )
}
