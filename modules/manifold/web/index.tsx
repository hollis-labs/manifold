/**
 * The manifold module's views: Apps (every Manifold app, its pins against the current Surface
 * line, CI, pull requests and instances), App (one app in full), Catalog (what can go into an
 * app), Plan (a change to an app, run on a copy; or the recent plans) and New app (what a new
 * app would start with, from a preset: a preview, nothing created).
 */
import { Icon, type ModuleWeb, type ViewProps, WindowBreadcrumbs } from "@hollis-labs/surface-page/sdk"
import { type MouseEvent, useEffect, useMemo } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Identifier } from "@/components/ui/identifier"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { MetaLine } from "@/components/ui/meta-line"
import { SectionLabel } from "@/components/ui/section-label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"
import { catalogAction, plansAction, usePlanChange } from "./actions"
import { CatalogView } from "./catalog"
import {
  AppDetailBody,
  AppTitle,
  DriftBadge,
  freshness,
  instanceSource,
  Loading,
  lineItems,
  RefreshProblem,
  refreshAction,
  ShapeBadge,
} from "./detail"
import { ciText, ciTone, instanceText, instanceTone, npmText, shortVersion } from "./format"
import { NewAppView, newAppAction } from "./new"
import { PlanView } from "./plan"
import { findApp, useSnapshot } from "./store"
import type { App, Inventory } from "./types"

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
          <TableHead>Shape</TableHead>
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
              <DriftBadge app={a} compact />
            </TableCell>
            <TableCell>
              <ShapeBadge app={a} />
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
              {a.shape && <ShapeBadge app={a} />}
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
      .filter((i) => !i.matched && !i.no_manifest)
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

/** Repositories that look like Manifold apps and have no manifest, and running Cerberus apps with
 * none: visible, never silently skipped. */
function UnmanagedSection({ inv }: { inv: Inventory }) {
  // An inventory kept from before the detection has no list: say nothing rather than "none".
  if (!inv.unmanaged) return null
  const repos = inv.unmanaged
  const running = inv.instances.filter((i) => i.no_manifest)
  return (
    <section className="flex min-w-0 flex-col gap-2">
      <SectionLabel>{`Unmanaged (${repos.length} repositories, ${running.length} running)`}</SectionLabel>
      <Text variant="meta" tone="muted">
        {repos.length === 0 && running.length === 0
          ? "None: no repository with a Surface sign (Surface in go.mod and a main importing surface/app, a Surface preset's .folio.yaml, or @hollis-labs/surface-page) lacks a manifest, and no running Surface app lacks one."
          : "They look like Manifold apps but have no manifest, so they get no drift, no shape and no plans. Add cmd/<app>/manifold.yaml."}
      </Text>
      {repos.length > 0 && (
        <ItemGroup density="dense">
          {repos.map((u) => (
            <Item key={u.repo} size="dense" variant="outline">
              <ItemContent className="min-w-0">
                <ItemTitle className="flex flex-wrap items-center gap-2">
                  {u.repo}
                  {u.private && <Icon name="lock" size={11} aria-label="private" />}
                  {u.archived && (
                    <Badge size="xs" tone="neutral">
                      archived
                    </Badge>
                  )}
                  <Badge size="xs" tone="warning" dot>
                    no manifest
                  </Badge>
                </ItemTitle>
                {u.reasons.map((r) => (
                  <ItemDescription key={r}>{r}</ItemDescription>
                ))}
              </ItemContent>
            </Item>
          ))}
        </ItemGroup>
      )}
      {running.length > 0 && (
        <ItemGroup density="dense">
          {running.map((i) => (
            <Item key={`${i.name}-${i.url}`} size="dense" variant="outline">
              <ItemContent className="min-w-0">
                <ItemTitle className="flex flex-wrap items-center gap-2">
                  {i.name}
                  <Badge size="xs" tone="warning" dot>
                    no manifest
                  </Badge>
                  <Badge size="xs" tone={instanceTone(i)} dot>
                    {instanceText(i)}
                  </Badge>
                </ItemTitle>
                <ItemDescription className="flex flex-wrap gap-x-3">
                  <span>{instanceSource(i)}</span>
                  {i.unmanaged_repo && <span>runs {i.unmanaged_repo}</span>}
                </ItemDescription>
              </ItemContent>
            </Item>
          ))}
        </ItemGroup>
      )}
    </section>
  )
}

function AppsView({ win, desk, api }: ViewProps) {
  const selected = typeof win.args?.app === "string" ? win.args.app : ""
  const { inv, state, kept, error, load, refresh: refreshNow } = useSnapshot(api)
  const app = useMemo(() => (inv && selected ? findApp(inv.apps, selected) : undefined), [inv, selected])
  const change = usePlanChange({ app, line: inv?.line, api, desk })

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
          primaryAction={change.action}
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
        {change.dialog}
      </div>
    )
  }

  const apps = inv?.apps ?? []
  const counts = apps.reduce<Record<string, number>>((m, a) => {
    if (a.kind === "app") m[a.drift.status] = (m[a.drift.status] ?? 0) + 1
    return m
  }, {})
  const shapes = apps.reduce<Record<string, number>>((m, a) => {
    if (a.shape) m[a.shape.status] = (m[a.shape.status] ?? 0) + 1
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
        primaryAction={newAppAction(desk)}
        actions={[refresh, catalogAction(desk), plansAction(desk)]}
      >
        {inv && (
          <MetaLine
            items={[
              `${apps.length} manifests`,
              ...(["current", "behind", "incoherent", "unknown"] as const)
                .filter((s) => counts[s])
                .map((s) => `${counts[s]} ${s}`),
              ...(["error", "incomplete", "warn"] as const)
                .filter((s) => shapes[s])
                .map((s) => `shape: ${shapes[s]} ${s}`),
              ...(inv.unmanaged?.length ? [`${inv.unmanaged.length} unmanaged`] : []),
              ...freshness(inv.generated_at, state, kept),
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
            <KeyValueStrip
              density="compact"
              items={lineItems(inv.line, [{ id: "repos", label: "Repos", value: <>{inv.repos.length}</> }])}
            />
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
            <UnmanagedSection inv={inv} />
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
  const change = usePlanChange({ app, line: inv?.line, api, desk })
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
        primaryAction={change.action}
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
        {inv && <MetaLine items={freshness(inv.generated_at, state, false)} />}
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
      {change.dialog}
    </div>
  )
}

export default {
  views: {
    "manifold/apps": AppsView,
    "manifold/app": AppView,
    "manifold/catalog": CatalogView,
    "manifold/plan": PlanView,
    "manifold/new": NewAppView,
  },
} satisfies ModuleWeb
