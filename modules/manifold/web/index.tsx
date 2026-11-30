/**
 * The manifold module's views: Apps (every Manifold app, its pins against the current Surface
 * line, CI, pull requests and instances) and App (one app in full). Read-only.
 */
import { Icon, type ModuleWeb, type ViewProps, WindowBreadcrumbs } from "@hollis-labs/surface-page/sdk"
import { type MouseEvent, useEffect, useMemo } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Identifier } from "@/components/ui/identifier"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { MetaLine } from "@/components/ui/meta-line"
import { SectionLabel } from "@/components/ui/section-label"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"
import { AppDetailBody, AppTitle, DriftBadge } from "./detail"
import { ago, ciText, ciTone, instanceText, instanceTone, npmText, shortVersion } from "./format"
import { findApp, useSnapshot } from "./store"
import type { App, CacheState, Inventory, Line } from "./types"

function lineItems(line: Line, inv?: Inventory) {
  const npm = [...new Set(Object.values(line.npm ?? {}))].join(", ")
  const items = [
    { id: "surface", label: "Surface", value: <Identifier>{line.surface || "unknown"}</Identifier> },
    {
      id: "substrate",
      label: "Substrate",
      value: <Identifier>{shortVersion(line.substrate) || "unknown"}</Identifier>,
    },
    { id: "npm", label: "npm latest", value: <Identifier>{npm || "unknown"}</Identifier> },
  ]
  if (inv) items.push({ id: "repos", label: "Repos", value: <>{inv.repos.length}</> })
  return items
}

function openApp(desk: ViewProps["desk"], app: App) {
  void desk.open("manifold.app", { key: app.key, args: { app: app.key }, title: app.id })
}

function wantsNewWindow(e: MouseEvent) {
  return e.metaKey || e.ctrlKey || e.shiftKey || e.button === 1
}

function Instances({ app }: { app: App }) {
  if (!app.instances?.length) return <Text tone="muted">-</Text>
  return (
    <span className="flex flex-wrap gap-1">
      {app.instances.map((i) => (
        <Badge key={`${i.name}-${i.url}`} size="xs" tone={instanceTone(i)} dot title={i.error || i.url}>
          {i.name} · {instanceText(i)}
        </Badge>
      ))}
    </span>
  )
}

function SurfacePins({ app }: { app: App }) {
  return (
    <span className="flex flex-wrap items-center gap-1">
      <Identifier>{app.go?.surface || "-"}</Identifier>
      <Text tone="muted">/</Text>
      <Identifier>{npmText(app) || "-"}</Identifier>
      <Text tone="muted">/</Text>
      <Identifier>{app.lock?.ref || "-"}</Identifier>
    </span>
  )
}

function AppsTable({ apps, onSelect }: { apps: App[]; onSelect: (app: App, e: MouseEvent) => void }) {
  return (
    <Table aria-label="Manifold apps">
      <TableHeader>
        <TableRow>
          <TableHead>App</TableHead>
          <TableHead>Repo</TableHead>
          <TableHead>Surface go / npm / lock</TableHead>
          <TableHead>Substrate</TableHead>
          <TableHead>Drift</TableHead>
          <TableHead>CI</TableHead>
          <TableHead>PRs</TableHead>
          <TableHead>Instances</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {apps.map((a) => (
          <TableRow key={a.key} onClick={(e) => onSelect(a, e)} onAuxClick={(e) => onSelect(a, e)}>
            <TableCell>
              <Button
                variant="link"
                size="xs"
                onClick={(e) => {
                  e.stopPropagation()
                  onSelect(a, e)
                }}
              >
                {a.id}
              </Button>
              {a.kind !== "app" && (
                <Badge size="xs" variant="outline">
                  example
                </Badge>
              )}
            </TableCell>
            <TableCell>
              <span className="flex items-center gap-1">
                {a.repo}
                {a.private && <Icon name="lock" size={11} aria-label="private" />}
                {a.archived && (
                  <Badge size="xs" tone="neutral">
                    archived
                  </Badge>
                )}
              </span>
            </TableCell>
            <TableCell>
              <SurfacePins app={a} />
            </TableCell>
            <TableCell>
              {a.substrate.status === "absent" ? (
                <Text tone="muted">-</Text>
              ) : (
                <Badge
                  size="xs"
                  tone={a.substrate.status === "matches" ? "success" : "warning"}
                  title={a.substrate.app}
                >
                  {a.substrate.status === "matches" ? "line" : shortVersion(a.substrate.app)}
                </Badge>
              )}
            </TableCell>
            <TableCell>
              <DriftBadge app={a} />
            </TableCell>
            <TableCell>
              <Badge size="xs" tone={ciTone(a.ci)} dot>
                {ciText(a.ci)}
              </Badge>
            </TableCell>
            <TableCell>{a.open_prs ?? "-"}</TableCell>
            <TableCell>
              <Instances app={a} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/** The same rows as items, for a narrow window. */
function AppsList({ apps, onSelect }: { apps: App[]; onSelect: (app: App, e: MouseEvent) => void }) {
  return (
    <ItemGroup density="dense">
      {apps.map((a) => (
        <Item key={a.key} as="button" size="dense" variant="outline" onClick={(e: MouseEvent) => onSelect(a, e)}>
          <ItemContent className="min-w-0">
            <ItemTitle className="flex flex-wrap items-center gap-2">
              {a.id}
              <DriftBadge app={a} />
              <Badge size="xs" tone={ciTone(a.ci)} dot>
                CI {ciText(a.ci)}
              </Badge>
            </ItemTitle>
            <ItemDescription className="flex flex-wrap gap-x-2">
              <span>{a.repo}</span>
              <span>Surface {a.go?.surface || npmText(a) || "-"}</span>
              {a.open_prs !== undefined && <span>{a.open_prs} PRs</span>}
              {a.instances?.map((i) => (
                <span key={`${i.name}-${i.url}`}>
                  {i.name} {instanceText(i)}
                </span>
              ))}
            </ItemDescription>
          </ItemContent>
          <ItemActions>
            <Icon name="chevron-right" size={14} />
          </ItemActions>
        </Item>
      ))}
    </ItemGroup>
  )
}

function Notes({ inv }: { inv: Inventory }) {
  const notes = [
    ...(inv.errors ?? []),
    ...(inv.line.errors ?? []),
    ...inv.repos.flatMap((r) => [
      ...(r.error ? [`${r.repo}: ${r.error}`] : []),
      ...(r.ignored ?? []).map((i) => `${r.repo}: ${i}`),
    ]),
    ...inv.instances
      .filter((i) => !i.matched)
      .map((i) => `instance ${i.name} (${i.app}): no such app in the inventory`),
  ]
  if (notes.length === 0) return null
  return (
    <section className="flex flex-col gap-2">
      <SectionLabel>Notes</SectionLabel>
      <ul className="flex list-disc flex-col gap-1 pl-4">
        {notes.map((n) => (
          <li key={n}>
            <Text tone="muted">{n}</Text>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Before any inventory: the first read, or why it failed. */
function Loading({ error, state, onRetry }: { error: string; state: CacheState | null; onRetry: () => void }) {
  const failed = error || (!state?.refreshing && state?.error)
  if (!failed)
    return (
      <div className="flex flex-1 items-center justify-center gap-2 p-6">
        <Spinner />
        <Text tone="muted">Reading the orgs for the first time…</Text>
      </div>
    )
  return (
    <Empty>
      <EmptyHeader>
        <EmptyTitle>The inventory could not be read</EmptyTitle>
        <EmptyDescription>{failed}</EmptyDescription>
      </EmptyHeader>
      <EmptyContent>
        <Button variant="outline" size="sm" onClick={onRetry}>
          Try again
        </Button>
      </EmptyContent>
    </Empty>
  )
}

/** Over an inventory already drawn: a refresh that failed, or a server that did not answer. */
function RefreshProblem({ error, state }: { error: string; state: CacheState | null }) {
  const text = error
    ? `Could not reach the server: ${error}`
    : state?.error && !state.refreshing
      ? `The last refresh failed, so this is the previous read: ${state.error}`
      : ""
  if (!text) return null
  return (
    <Text tone="muted" role="alert">
      {text}
    </Text>
  )
}

/** "read 3m ago", and "refreshing" while the server reads again. */
function freshness(inv: Inventory, state: CacheState | null, kept: boolean): string[] {
  const out = [`read ${ago(inv.generated_at)}`]
  if (state?.refreshing) out.push("refreshing…")
  else if (kept) out.push("checking for updates…")
  return out
}

function refreshAction(state: CacheState | null, refresh: () => void) {
  return {
    id: "refresh",
    label: state?.refreshing ? "Refreshing" : "Refresh",
    icon: <Icon name="refresh-cw" size={14} />,
    onSelect: refresh,
    pending: state?.refreshing ?? false,
    disabled: state?.refreshing ?? false,
  }
}

function AppsView({ win, desk, api }: ViewProps) {
  const selected = typeof win.args?.app === "string" ? win.args.app : ""
  const { inv, state, kept, error, load, refresh: refreshNow } = useSnapshot(api)
  const app = useMemo(() => (inv && selected ? findApp(inv.apps, selected) : undefined), [inv, selected])

  useEffect(() => {
    desk.report(win.id, { kind: "data", ref: selected ? `manifold:${selected}` : "manifold:apps" })
  }, [desk, win.id, selected])

  const onSelect = (a: App, e: MouseEvent) => {
    if (wantsNewWindow(e)) openApp(desk, a)
    else void desk.setArgs(win.id, { ...win.args, app: a.key })
  }
  const refresh = refreshAction(state, () => void refreshNow())

  if (selected && app && inv) {
    return (
      <div className="flex h-full min-h-0 flex-col bg-background">
        <ViewHeader
          icon={<Icon name="box" size={16} />}
          breadcrumbs={
            <WindowBreadcrumbs
              crumbs={[
                {
                  id: "apps",
                  label: "Apps",
                  onSelect: () => void desk.setArgs(win.id, { ...win.args, app: undefined }),
                },
                { id: app.key, label: app.id },
              ]}
            />
          }
          title={<AppTitle app={app} />}
          description={`${app.repo} · ${app.path}`}
          actions={[
            refresh,
            {
              id: "pop-out",
              label: "Open in new window",
              icon: <Icon name="app-window" size={14} />,
              onSelect: () => openApp(desk, app),
            },
          ]}
        />
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="px-3 pt-3">
            <RefreshProblem error={error} state={state} />
          </div>
          <AppDetailBody app={app} line={inv.line} />
        </div>
      </div>
    )
  }

  const apps = inv?.apps ?? []
  const counts = apps.reduce<Record<string, number>>((m, a) => {
    if (a.kind === "app") m[a.drift.status] = (m[a.drift.status] ?? 0) + 1
    return m
  }, {})
  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <ViewHeader
        icon={<Icon name="boxes" size={16} />}
        title="Apps"
        description={
          inv
            ? `Every Manifold app in ${inv.orgs.join(", ")}, against Surface ${inv.line.surface || "?"}.`
            : "Every Manifold app across the orgs."
        }
        actions={[refresh]}
      >
        {inv && (
          <MetaLine
            items={[
              `${apps.length} manifests`,
              ...(["current", "behind", "incoherent", "unknown"] as const)
                .filter((s) => counts[s])
                .map((s) => `${counts[s]} ${s}`),
              ...freshness(inv, state, kept),
              ...(inv.line.proxy_latest && inv.line.proxy_latest !== inv.line.surface
                ? [`Go proxy @latest still ${inv.line.proxy_latest}`]
                : []),
            ]}
          />
        )}
      </ViewHeader>
      <div className="@container min-h-0 flex-1 overflow-y-auto">
        {!inv ? (
          <Loading error={error} state={state} onRetry={() => void (error ? load() : refreshNow())} />
        ) : (
          <div className="flex min-w-0 flex-col gap-4 p-3">
            <KeyValueStrip density="compact" items={lineItems(inv.line, inv)} />
            <RefreshProblem error={error} state={state} />
            {apps.length === 0 ? (
              <Empty>
                <EmptyHeader>
                  <EmptyTitle>No Manifold apps found</EmptyTitle>
                  <EmptyDescription>No repository in {inv.orgs.join(", ")} has a surface.yaml.</EmptyDescription>
                </EmptyHeader>
              </Empty>
            ) : (
              <>
                <div className="hidden @3xl:block">
                  <AppsTable apps={apps} onSelect={onSelect} />
                </div>
                <div className="@3xl:hidden">
                  <AppsList apps={apps} onSelect={onSelect} />
                </div>
              </>
            )}
            <Notes inv={inv} />
          </div>
        )}
      </div>
    </div>
  )
}

/** One app in a window of its own (manifold.open with an app, or a modifier-click). It reads the
 * same inventory as the Apps window, so it draws at once too. */
function AppView({ win, desk, api }: ViewProps) {
  const ref = typeof win.args?.app === "string" ? win.args.app : (win.key ?? "")
  const { inv, state, error, load, refresh: refreshNow } = useSnapshot(api)
  const app = useMemo(() => (inv && ref ? findApp(inv.apps, ref) : undefined), [inv, ref])
  useEffect(() => {
    desk.report(win.id, { kind: "data", ref: `manifold:${ref}` })
    if (app) void desk.setTitle(win.id, app.id)
  }, [desk, win.id, ref, app])

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <ViewHeader
        icon={<Icon name="box" size={16} />}
        title={app ? <AppTitle app={app} /> : ref || "App"}
        description={app ? `${app.repo} · ${app.path}` : undefined}
        actions={[
          refreshAction(state, () => void refreshNow()),
          {
            id: "apps",
            label: "All apps",
            icon: <Icon name="boxes" size={14} />,
            onSelect: () => void desk.open("manifold"),
          },
        ]}
      >
        {inv && <MetaLine items={freshness(inv, state, false)} />}
      </ViewHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {app && inv ? (
          <>
            <div className="px-3 pt-3">
              <RefreshProblem error={error} state={state} />
            </div>
            <AppDetailBody app={app} line={inv.line} />
          </>
        ) : !ref || inv ? (
          <Empty>
            <EmptyHeader>
              <EmptyTitle>{ref ? `No Manifold app "${ref}"` : "No app named"}</EmptyTitle>
              <EmptyDescription>
                {ref
                  ? "No app, repository or key by that name in the last read of the orgs."
                  : "Open this window with an app id or repository."}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <Loading error={error} state={state} onRetry={() => void (error ? load() : refreshNow())} />
        )}
      </div>
    </div>
  )
}

export default { views: { "manifold/apps": AppsView, "manifold/app": AppView } } satisfies ModuleWeb
