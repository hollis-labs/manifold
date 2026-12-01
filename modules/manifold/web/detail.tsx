/** One app in full: pins against the line, modules, deploy targets, CI and instances; and the
 * pieces every Manifold view shares (the line strip, loading and refresh states). */
import { Icon, ObjectActionsMenu } from "@hollis-labs/surface-page/sdk"
import type { ReactNode } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Identifier } from "@/components/ui/identifier"
import { Item, ItemContent, ItemDescription, ItemGroup, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { SectionLabel } from "@/components/ui/section-label"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import type { ViewAction } from "@/components/ui/view-toolbar"
import {
  ago,
  behindText,
  ciText,
  ciTone,
  driftTone,
  instanceText,
  instanceTone,
  shapeTone,
  shortSHA,
  shortVersion,
} from "./format"
import type { App, CacheState, Instance, Line } from "./types"

/** "npm surface-page" for "npm @hollis-labs/surface-page (package.json)"; a package.json other than
 * the root one keeps its path. */
function pinLabel(where: string): string {
  return where.replace("@hollis-labs/", "").replace(" (package.json)", "")
}

/** How one pin sits against the line's release. */
function PinFit({ version, exact, line }: { version: string; exact: boolean; line: string }) {
  if (!exact)
    return (
      <Badge size="xs" tone="warning">
        range
      </Badge>
    )
  if (!line) return <Text tone="muted">?</Text>
  return version === line ? (
    <Badge size="xs" tone="success">
      line
    </Badge>
  ) : (
    <Badge size="xs" tone="warning">
      {line}
    </Badge>
  )
}

export function Section({ title, trailing, children }: { title: string; trailing?: ReactNode; children: ReactNode }) {
  return (
    <section className="flex min-w-0 flex-col gap-2">
      <SectionLabel trailing={trailing}>{title}</SectionLabel>
      {children}
    </section>
  )
}

/** An outside link drawn as the registry's link button. */
export function OutLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Button
      variant="link"
      size="xs"
      nativeButton={false}
      render={<a href={href} target="_blank" rel="noreferrer noopener" />}
    >
      {children}
      <Icon name="external-link" size={12} />
    </Button>
  )
}

/** The app's drift. compact leaves the release count out of the text (it stays in the title), for
 * the Apps table. */
export function DriftBadge({ app, compact = false }: { app: App; compact?: boolean }) {
  const behind = behindText(app.drift)
  const shown = compact ? behind.replace(/ \(\d+ releases?\)$/, "") : behind
  return (
    <Badge
      size="xs"
      tone={driftTone(app.drift.status)}
      dot
      title={behind ? `${app.drift.status} · ${behind}` : undefined}
    >
      {app.drift.status}
      {shown && ` · ${shown}`}
    </Badge>
  )
}

/** The app's shape (manifold check): its status and how many findings, or "-" when it was not checked. */
export function ShapeBadge({ app }: { app: App }) {
  if (!app.shape) return <Text tone="muted">-</Text>
  const n = app.shape.findings.length
  return (
    <Badge
      size="xs"
      tone={shapeTone(app.shape.status)}
      dot
      title={app.shape.findings.map((f) => `${f.severity} ${f.id}: ${f.message}`).join("\n") || "every check passed"}
    >
      {app.shape.status}
      {n > 0 && ` · ${n}`}
    </Badge>
  )
}

/** Where an instance was found, in brief: "Cerberus manifold (deploy.yaml restarts resource manifold)". */
export function instanceSource(i: Instance): string {
  if (i.source === "cerberus") return `Cerberus ${i.resource ?? i.name}${i.matched_by ? ` (${i.matched_by})` : ""}`
  if (i.source === "instances.yaml")
    return i.resource ? `instances.yaml, over Cerberus ${i.resource}` : "instances.yaml"
  return ""
}

/** The app's conformance: each finding, then what passed and what the inventory does not run. */
function ShapeSection({ app }: { app: App }) {
  const shape = app.shape
  if (!shape) return null
  return (
    <Section title={`Shape · manifold check (${shape.findings.length} findings)`} trailing={<ShapeBadge app={app} />}>
      {shape.findings.length > 0 ? (
        <ItemGroup density="dense">
          {shape.findings.map((f) => (
            <Item key={`${f.id}-${f.message}`} size="dense" variant="outline">
              <ItemContent className="min-w-0">
                <ItemTitle className="flex flex-wrap items-center gap-2">
                  <Badge size="xs" tone={f.severity === "error" ? "destructive" : "warning"} dot>
                    {f.severity}
                  </Badge>
                  <Identifier>{f.id}</Identifier>
                </ItemTitle>
                <ItemDescription>{f.message}</ItemDescription>
              </ItemContent>
            </Item>
          ))}
        </ItemGroup>
      ) : (
        <Text tone="muted">Every check the inventory runs passed.</Text>
      )}
      {shape.passed.length > 0 && (
        <Text variant="meta" tone="muted">
          Passed: {shape.passed.join(", ")}
        </Text>
      )}
      {shape.not_run?.map((n) => (
        <Text key={n.id} variant="meta" tone="muted">
          Not run: {n.id}, {n.why}
        </Text>
      ))}
    </Section>
  )
}

/** The app's name, its drift and its object actions, for a view header. */
export function AppTitle({ app }: { app: App }) {
  return (
    <span className="flex flex-wrap items-center gap-2">
      {app.title || app.id}
      <DriftBadge app={app} />
      <ObjectActionsMenu
        object={{ kind: "manifold.app", id: app.key, title: app.id, subtitle: app.repo, url: app.repo_url }}
        size="icon-xs"
        variant="ghost"
      />
    </span>
  )
}

export function AppDetailBody({ app, line }: { app: App; line: Line }) {
  const facts = [
    {
      id: "repo",
      label: "Repo",
      value: <OutLink href={app.repo_url || `https://github.com/${app.repo}`}>{app.repo}</OutLink>,
    },
    {
      id: "head",
      label: "Head",
      value: (
        <Identifier>
          {app.default_branch}@{shortSHA(app.head_sha)}
        </Identifier>
      ),
    },
    { id: "manifest", label: "Manifest", value: <Identifier>{app.path}</Identifier> },
    { id: "kind", label: "Kind", value: app.kind },
    { id: "addr", label: "Addr", value: app.addr ? <Identifier>{app.addr}</Identifier> : "default" },
    { id: "auth", label: "Sign-in", value: app.auth || "off" },
    {
      id: "vis",
      label: "Visibility",
      value: `${app.private ? "private" : "public"}${app.archived ? ", archived" : ""}`,
    },
  ]
  const notes = [...(app.drift.notes ?? []), ...(app.errors ?? [])]
  return (
    <div className="@container flex min-w-0 flex-col gap-5 p-3">
      <KeyValueStrip density="compact" items={facts} />

      <div className="grid min-w-0 grid-cols-1 gap-5 @3xl:grid-cols-2">
        <Section title={`Version line · Surface ${line.surface || "?"}`} trailing={<DriftBadge app={app} />}>
          <Table aria-label="Surface and Substrate pins">
            <TableHeader>
              <TableRow>
                <TableHead>Pin</TableHead>
                <TableHead>Version</TableHead>
                <TableHead>Line</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {app.drift.pins.map((p) => (
                <TableRow key={p.where}>
                  <TableCell title={p.where}>{pinLabel(p.where)}</TableCell>
                  <TableCell>
                    <Identifier>{p.version}</Identifier>
                  </TableCell>
                  <TableCell>
                    <PinFit version={p.version} exact={p.exact} line={line.surface} />
                  </TableCell>
                </TableRow>
              ))}
              <TableRow>
                <TableCell title={app.go?.path}>substrate</TableCell>
                <TableCell>
                  <Identifier title={app.substrate.app}>{shortVersion(app.substrate.app) || "none"}</Identifier>
                </TableCell>
                <TableCell>
                  {app.substrate.status === "absent" ? (
                    <Text tone="muted">-</Text>
                  ) : (
                    <Badge
                      size="xs"
                      tone={app.substrate.status === "matches" ? "success" : "warning"}
                      title={line.substrate}
                    >
                      {app.substrate.status === "matches" ? "line" : `line ${shortVersion(line.substrate)}`}
                    </Badge>
                  )}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
          {app.drift.pins.length === 0 && (
            <Text variant="body" tone="muted">
              No Surface pin was found.
            </Text>
          )}
        </Section>

        <Section title={`Modules (${app.modules.length})`}>
          {app.modules.length === 0 ? (
            <Text tone="muted">surface.yaml lists no modules.</Text>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {app.modules.map((m) => (
                <Badge
                  key={m.id}
                  size="xs"
                  variant="outline"
                  tone={m.source === "local" ? "info" : m.source === "external" ? "attention" : undefined}
                  title={m.import || m.source}
                >
                  {m.id}
                  {m.source !== "surface" && ` · ${m.source}`}
                </Badge>
              ))}
            </div>
          )}
          <Text variant="meta" tone="muted">
            Plain ids are Surface's modules unless the repository has modules/&lt;id&gt;.
          </Text>
        </Section>

        <Section title="Deploy">
          {app.deploy ? (
            <div className="flex min-w-0 flex-col gap-1.5">
              <div className="flex flex-wrap gap-1.5">
                {app.deploy.targets.map((t) => (
                  <Badge key={t} size="xs" variant="outline">
                    {t}
                  </Badge>
                ))}
                {app.deploy.targets.length === 0 && <Text tone="muted">No targets.</Text>}
              </div>
              <Text variant="meta" tone="muted">
                {app.deploy.path}
                {app.deploy.schema && ` · ${app.deploy.schema}`}
              </Text>
            </div>
          ) : (
            <Text tone="muted">No deploy.yaml.</Text>
          )}
        </Section>

        <Section title="CI and pull requests">
          <div className="flex flex-wrap items-center gap-2">
            <Badge size="xs" tone={ciTone(app.ci)} dot>
              {ciText(app.ci)}
            </Badge>
            {app.ci?.workflow && <Text variant="chrome">{app.ci.workflow}</Text>}
            {app.ci?.head_sha && <Identifier>{shortSHA(app.ci.head_sha)}</Identifier>}
            {app.ci?.url && <OutLink href={app.ci.url}>run</OutLink>}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Text variant="chrome">
              {app.open_prs === undefined ? "Open pull requests unknown" : `${app.open_prs} open pull requests`}
            </Text>
            <OutLink href={`https://github.com/${app.repo}/pulls`}>pulls</OutLink>
          </div>
        </Section>
      </div>

      <ShapeSection app={app} />

      <Section title={`Instances (${app.instances?.length ?? 0})`}>
        {app.instances?.length ? (
          <ItemGroup density="dense">
            {app.instances.map((i) => (
              <Item key={`${i.name}-${i.url}`} size="dense" variant="outline">
                <ItemContent className="min-w-0">
                  <ItemTitle className="flex flex-wrap items-center gap-2">
                    {i.name}
                    <Badge size="xs" tone={instanceTone(i)} dot>
                      {instanceText(i)}
                    </Badge>
                    {i.version?.app_modified && (
                      <Badge size="xs" tone="warning">
                        modified
                      </Badge>
                    )}
                  </ItemTitle>
                  <ItemDescription className="flex flex-wrap gap-x-3">
                    {i.url && <Identifier>{i.url}</Identifier>}
                    {instanceSource(i) && <span>{instanceSource(i)}</span>}
                    {i.version ? (
                      <>
                        <span>rev {shortSHA(i.version.app_revision) || "?"}</span>
                        <span>Go {i.version.surface_go_version || "?"}</span>
                        <span>page {i.version.surface_web_version || i.version.assets_status}</span>
                        <span>theme {i.version.theme_sha256 ? i.version.theme_sha256.slice(0, 8) : "?"}</span>
                      </>
                    ) : (
                      <span>{i.error}</span>
                    )}
                  </ItemDescription>
                </ItemContent>
              </Item>
            ))}
          </ItemGroup>
        ) : (
          <Text tone="muted">
            No instances: no Cerberus resource matches this app, and the instances file lists none.
          </Text>
        )}
      </Section>

      {notes.length > 0 && (
        <Section title="Notes">
          <ul className="flex list-disc flex-col gap-1 pl-4">
            {notes.map((n) => (
              <li key={n}>
                <Text variant="body" tone="muted">
                  {n}
                </Text>
              </li>
            ))}
          </ul>
        </Section>
      )}
    </div>
  )
}

type StripItem = { id: string; label: ReactNode; value: ReactNode }

/** The current version line, for a KeyValueStrip. */
export function lineItems(line: Line, extra: StripItem[] = []): StripItem[] {
  const npm = [...new Set(Object.values(line.npm ?? {}))].join(", ")
  return [
    { id: "surface", label: "Surface", value: <Identifier>{line.surface || "unknown"}</Identifier> },
    {
      id: "substrate",
      label: "Substrate",
      value: <Identifier title={line.substrate}>{shortVersion(line.substrate) || "unknown"}</Identifier>,
    },
    { id: "npm", label: "npm latest", value: <Identifier>{npm || "unknown"}</Identifier> },
    ...extra,
  ]
}

/** Before a cache has anything: the first read, or why it failed. */
export function Loading({
  error,
  state,
  onRetry,
  reading = "Reading the orgs for the first time…",
  failedTitle = "The inventory could not be read",
}: {
  error: string
  state: CacheState | null
  onRetry: () => void
  reading?: string
  failedTitle?: string
}) {
  const failed = error || (!state?.refreshing && state?.error)
  if (!failed)
    return (
      <div className="flex flex-1 items-center justify-center gap-2 p-6">
        <Spinner />
        <Text tone="muted">{reading}</Text>
      </div>
    )
  return (
    <Empty>
      <EmptyHeader>
        <EmptyTitle>{failedTitle}</EmptyTitle>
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

/** Over data already drawn: a refresh that failed, or a server that did not answer. */
export function RefreshProblem({ error, state }: { error: string; state: CacheState | null }) {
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
export function freshness(at: string, state: CacheState | null, kept: boolean): string[] {
  const out = [`read ${ago(at)}`]
  if (state?.refreshing) out.push("refreshing…")
  else if (kept) out.push("checking for updates…")
  return out
}

export function refreshAction(state: CacheState | null, refresh: () => void): ViewAction {
  return {
    id: "refresh",
    label: state?.refreshing ? "Refreshing" : "Refresh",
    icon: <Icon name="refresh-cw" size={14} />,
    onSelect: refresh,
    pending: state?.refreshing ?? false,
    disabled: state?.refreshing ?? false,
  }
}
