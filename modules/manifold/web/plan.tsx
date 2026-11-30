/**
 * Plans: a change to an app run on a copy with the real tools, shown as its steps, checks,
 * files and diff, and applied as a pull request where that is allowed. With args.plan the view
 * shows that plan, live; without, the recent plans.
 */
import { Icon, type ViewProps, WindowBreadcrumbs } from "@hollis-labs/surface-page/sdk"
import { type MouseEvent, useEffect } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Identifier } from "@/components/ui/identifier"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { Markdown } from "@/components/ui/markdown"
import { MetaLine } from "@/components/ui/meta-line"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"
import type { ViewAction } from "@/components/ui/view-toolbar"
import { catalogAction, openPlan } from "./actions"
import { OutLink, Section } from "./detail"
import { ago, changeText, planTone, shortSHA, stepTone, tookText } from "./format"
import { planLive, usePlan, usePlans } from "./store"
import type { Plan, PlanStep } from "./types"

/** Text as a fenced code block that no backtick run inside it can close. */
function fence(text: string, lang: string): string {
  const longest = Math.max(0, ...(text.match(/`+/g) ?? []).map((r) => r.length))
  const ticks = "`".repeat(Math.max(3, longest + 1))
  return `${ticks}${lang}\n${text.replace(/\n$/, "")}\n${ticks}\n`
}

function wantsNewWindow(e: MouseEvent) {
  return e.metaKey || e.ctrlKey || e.shiftKey || e.button === 1
}

export function PlanStatusBadge({ status }: { status: Plan["status"] }) {
  return (
    <Badge size="xs" tone={planTone(status)} dot>
      {status}
    </Badge>
  )
}

function took(p: Plan): string {
  if (!p.started_at) return ""
  const end = p.finished_at ? Date.parse(p.finished_at) : Date.now()
  return tookText(Math.max(0, end - Date.parse(p.started_at)))
}

function Step({ s }: { s: PlanStep }) {
  return (
    <Collapsible render={<li />} defaultOpen={s.status === "failed" && !!s.output_tail}>
      <Item size="dense" variant="outline">
        <ItemContent className="min-w-0">
          <ItemTitle className="flex flex-wrap items-center gap-2">
            {s.name}
            <Badge size="xs" tone={stepTone(s.status)} dot>
              {s.status}
            </Badge>
            {s.status === "running" && <Spinner />}
            {s.took_ms !== undefined && (
              <Text variant="meta" tone="muted">
                {tookText(s.took_ms)}
              </Text>
            )}
          </ItemTitle>
          <ItemDescription className="wrap-break-word">
            <Identifier>{s.cmd}</Identifier>
          </ItemDescription>
        </ItemContent>
        {s.output_tail && (
          <ItemActions>
            <CollapsibleTrigger render={<Button variant="ghost" size="xs" />}>
              Output
              <Icon name="chevrons-up-down" size={12} />
            </CollapsibleTrigger>
          </ItemActions>
        )}
      </Item>
      {s.output_tail && (
        <CollapsibleContent>
          <Markdown className="pt-1">{fence(s.output_tail, "text")}</Markdown>
        </CollapsibleContent>
      )}
    </Collapsible>
  )
}

function ApplyBar({ plan, applying, onApply }: { plan: Plan; applying: boolean; onApply: () => void }) {
  const { apply } = plan
  if (apply.pr_url)
    return (
      <div className="flex flex-wrap items-center gap-2" role="status">
        <Icon name="git-pull-request" size={14} />
        <Text>Pull request opened</Text>
        <OutLink href={apply.pr_url}>{apply.pr_url.replace(/^https:\/\/github\.com\//, "")}</OutLink>
        {apply.branch && (
          <Text tone="muted">
            from <Identifier>{apply.branch}</Identifier>
          </Text>
        )}
      </div>
    )
  const reason = apply.reason || (planLive(plan) ? "The plan is still running." : "")
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        size="sm"
        variant={apply.allowed ? "default" : "outline"}
        onClick={onApply}
        disabled={!apply.allowed || applying}
        aria-busy={applying || undefined}
        aria-describedby={!apply.allowed && reason ? "manifold-apply-reason" : undefined}
      >
        {applying ? <Spinner /> : <Icon name="git-pull-request" size={14} />}
        Apply (open PR)
      </Button>
      {!apply.allowed && reason && (
        <Text tone="muted" id="manifold-apply-reason">
          {reason}
        </Text>
      )}
    </div>
  )
}

function Checks({ plan }: { plan: Plan }) {
  if (plan.checks.length === 0)
    return <Text tone="muted">{planLive(plan) ? "The checks run after the steps." : "No checks ran."}</Text>
  return (
    <ul className="flex min-w-0 flex-col gap-1">
      {plan.checks.map((c) => (
        <li key={c.name} className="flex min-w-0 flex-wrap items-center gap-2">
          <Badge size="xs" tone={stepTone(c.status)} dot>
            {c.status}
          </Badge>
          <Identifier>{c.name}</Identifier>
          {c.detail && <Text tone="muted">{c.detail}</Text>}
        </li>
      ))}
    </ul>
  )
}

function Files({ plan }: { plan: Plan }) {
  if (plan.files.length === 0)
    return <Text tone="muted">{planLive(plan) ? "No files yet." : "The plan changes no files."}</Text>
  return (
    <Table aria-label="Files changed">
      <TableHeader>
        <TableRow>
          <TableHead>File</TableHead>
          <TableHead>Added</TableHead>
          <TableHead>Removed</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {plan.files.map((f) => (
          <TableRow key={f.path}>
            <TableCell className="wrap-break-word whitespace-normal">
              <Identifier>{f.path}</Identifier>
            </TableCell>
            <TableCell>
              <span className="text-success">+{f.added}</span>
            </TableCell>
            <TableCell>
              <span className="text-destructive">−{f.removed}</span>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Diff({ plan }: { plan: Plan }) {
  if (!plan.diff)
    return <Text tone="muted">{planLive(plan) ? "The diff comes when the plan is ready." : "No diff."}</Text>
  return (
    <div className="flex min-w-0 flex-col gap-2">
      {plan.diff_truncated && (
        <Text tone="muted" role="note">
          The diff is cut short here; the files table above lists every file.
        </Text>
      )}
      <Markdown>{fence(plan.diff, "diff")}</Markdown>
    </div>
  )
}

function PlanBody({ plan, applying, onApply }: { plan: Plan; applying: boolean; onApply: () => void }) {
  const added = plan.files.reduce((n, f) => n + f.added, 0)
  const removed = plan.files.reduce((n, f) => n + f.removed, 0)
  return (
    <div className="@container flex min-w-0 flex-col gap-5 p-3">
      <KeyValueStrip
        density="compact"
        items={[
          { id: "app", label: "App", value: plan.app_id },
          {
            id: "repo",
            label: "Repo",
            value: plan.repo ? <OutLink href={`https://github.com/${plan.repo}`}>{plan.repo}</OutLink> : "-",
          },
          {
            id: "base",
            label: "Base",
            value: <Identifier title={plan.base_sha}>{shortSHA(plan.base_sha) || "-"}</Identifier>,
          },
          { id: "status", label: "Status", value: <PlanStatusBadge status={plan.status} /> },
        ]}
      />
      <ApplyBar plan={plan} applying={applying} onApply={onApply} />
      {plan.error && (
        <p role="alert" className="type-body text-destructive">
          {plan.error}
        </p>
      )}
      <div className="grid min-w-0 grid-cols-1 gap-5 @3xl:grid-cols-2">
        <Section title={`Changes (${plan.changes.length})`}>
          <ul className="flex list-disc flex-col gap-1 pl-4">
            {plan.changes.map((c) => (
              <li key={changeText(c)}>
                <Text>{changeText(c)}</Text>
              </li>
            ))}
          </ul>
        </Section>
        <Section title="Checks">
          <Checks plan={plan} />
        </Section>
      </div>
      <Section title={`Steps (${plan.steps.length})`}>
        {plan.steps.length === 0 ? (
          <span className="flex items-center gap-2">
            {planLive(plan) && <Spinner />}
            <Text tone="muted">{planLive(plan) ? "Waiting for a turn to run…" : "No steps ran."}</Text>
          </span>
        ) : (
          <ol className="flex min-w-0 flex-col gap-1">
            {plan.steps.map((s, i) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: steps are the plan's fixed order and never move
              <Step key={`${i}-${s.name}`} s={s} />
            ))}
          </ol>
        )}
      </Section>
      <Section
        title={`Files (${plan.files.length})`}
        trailing={
          plan.files.length > 0 && (
            <Text variant="meta">
              <span className="text-success">+{added}</span> <span className="text-destructive">−{removed}</span>
            </Text>
          )
        }
      >
        <Files plan={plan} />
      </Section>
      <Section title="Diff">
        <Diff plan={plan} />
      </Section>
    </div>
  )
}

function OnePlan({ id, win, desk, api }: ViewProps & { id: string }) {
  const { plan, error, load, apply, applying } = usePlan(api, id)

  useEffect(() => {
    desk.report(win.id, { kind: "data", ref: `manifold:plan/${id}`, status: plan?.status })
  }, [desk, win.id, id, plan?.status])
  const appId = plan?.app_id
  useEffect(() => {
    if (appId) void desk.setTitle(win.id, `Plan · ${appId}`)
  }, [desk, win.id, appId])

  const onApply = async () => {
    if (!plan) return
    const ok = await desk.confirm({
      title: "Open a pull request?",
      message: `This pushes a branch to ${plan.repo} with the diff shown here and opens a pull request against ${shortSHA(plan.base_sha)}.`,
      confirmLabel: "Open pull request",
    })
    if (ok) await apply()
  }
  const actions: ViewAction[] = [
    {
      id: "reload",
      label: "Reload",
      icon: <Icon name="refresh-cw" size={14} />,
      onSelect: () => void load(),
    },
  ]
  if (plan)
    actions.push({
      id: "app",
      label: "Open the app",
      icon: <Icon name="box" size={14} />,
      onSelect: () =>
        void desk.open("manifold.app", { key: plan.app_key, args: { app: plan.app_key }, title: plan.app_id }),
    })

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <ViewHeader
        icon={<Icon name="git-pull-request-draft" size={16} />}
        breadcrumbs={
          <WindowBreadcrumbs
            crumbs={[
              {
                id: "plans",
                label: "Plans",
                onSelect: () => void desk.setArgs(win.id, { ...win.args, plan: undefined }),
              },
              { id, label: id },
            ]}
          />
        }
        title={
          plan ? (
            <span className="flex flex-wrap items-center gap-2">
              Plan for {plan.app_id}
              <PlanStatusBadge status={plan.status} />
            </span>
          ) : (
            `Plan ${id}`
          )
        }
        description={plan ? `${plan.repo} · ${plan.path}` : undefined}
        actions={actions}
      >
        {plan && (
          <MetaLine
            items={[
              `base ${shortSHA(plan.base_sha) || "?"}`,
              `asked ${ago(plan.created_at)}`,
              ...(took(plan) ? [`${plan.finished_at ? "took" : "running for"} ${took(plan)}`] : []),
              `${plan.changes.length} ${plan.changes.length === 1 ? "change" : "changes"}`,
            ]}
          />
        )}
      </ViewHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {plan ? (
          <>
            {error && (
              <div className="px-3 pt-3">
                <Text tone="muted" role="alert">
                  {error}
                </Text>
              </div>
            )}
            <PlanBody plan={plan} applying={applying} onApply={() => void onApply()} />
          </>
        ) : error ? (
          <Empty>
            <EmptyHeader>
              <EmptyTitle>The plan could not be read</EmptyTitle>
              <EmptyDescription>{error}</EmptyDescription>
            </EmptyHeader>
            <EmptyContent>
              <Button variant="outline" size="sm" onClick={() => void load()}>
                Try again
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <div className="flex flex-1 items-center justify-center gap-2 p-6">
            <Spinner />
            <Text tone="muted">Reading the plan…</Text>
          </div>
        )}
      </div>
    </div>
  )
}

function changesText(p: Plan): string {
  return p.changes.map(changeText).join("; ")
}

function PlansTable({ plans, onSelect }: { plans: Plan[]; onSelect: (p: Plan, e: MouseEvent) => void }) {
  return (
    <Table aria-label="Recent plans">
      <TableHeader>
        <TableRow>
          <TableHead>Plan</TableHead>
          <TableHead>App</TableHead>
          <TableHead>Changes</TableHead>
          <TableHead>Status</TableHead>
          <TableHead>Files</TableHead>
          <TableHead>Asked</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {plans.map((p) => (
          <TableRow key={p.id} onClick={(e) => onSelect(p, e)} onAuxClick={(e) => onSelect(p, e)}>
            <TableCell>
              <Button
                variant="link"
                size="xs"
                onClick={(e) => {
                  e.stopPropagation()
                  onSelect(p, e)
                }}
              >
                {p.id}
              </Button>
            </TableCell>
            <TableCell>{p.app_id}</TableCell>
            <TableCell className="whitespace-normal">{changesText(p)}</TableCell>
            <TableCell>
              <PlanStatusBadge status={p.status} />
            </TableCell>
            <TableCell>{p.files.length}</TableCell>
            <TableCell>{ago(p.created_at)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function PlansItems({ plans, onSelect }: { plans: Plan[]; onSelect: (p: Plan, e: MouseEvent) => void }) {
  return (
    <ItemGroup density="dense">
      {plans.map((p) => (
        <Item key={p.id} as="button" size="dense" variant="outline" onClick={(e: MouseEvent) => onSelect(p, e)}>
          <ItemContent className="min-w-0">
            <ItemTitle className="flex flex-wrap items-center gap-2">
              {p.app_id}
              <PlanStatusBadge status={p.status} />
            </ItemTitle>
            <ItemDescription>{changesText(p)}</ItemDescription>
            <Text variant="meta" tone="muted">
              {p.id} · {ago(p.created_at)}
            </Text>
          </ItemContent>
          <ItemActions>
            <Icon name="chevron-right" size={14} />
          </ItemActions>
        </Item>
      ))}
    </ItemGroup>
  )
}

function PlansList({ win, desk, api }: ViewProps) {
  const { plans, error, load } = usePlans(api)
  useEffect(() => {
    desk.report(win.id, { kind: "data", ref: "manifold:plans" })
    void desk.setTitle(win.id, "Plans")
  }, [desk, win.id])
  const onSelect = (p: Plan, e: MouseEvent) => {
    if (wantsNewWindow(e)) openPlan(desk, p)
    else void desk.setArgs(win.id, { ...win.args, plan: p.id })
  }
  const live = plans?.filter(planLive).length ?? 0
  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <ViewHeader
        icon={<Icon name="list-checks" size={16} />}
        title="Plans"
        description="Changes to apps, run on a copy with their diffs and checks. Newest first."
        actions={[
          { id: "reload", label: "Reload", icon: <Icon name="refresh-cw" size={14} />, onSelect: () => void load() },
          catalogAction(desk),
        ]}
      >
        {plans && <MetaLine items={[`${plans.length} plans`, ...(live ? [`${live} running`] : [])]} />}
      </ViewHeader>
      <div className="@container min-h-0 flex-1 overflow-y-auto">
        {!plans ? (
          error ? (
            <Empty>
              <EmptyHeader>
                <EmptyTitle>The plans could not be read</EmptyTitle>
                <EmptyDescription>{error}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button variant="outline" size="sm" onClick={() => void load()}>
                  Try again
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="flex flex-1 items-center justify-center gap-2 p-6">
              <Spinner />
              <Text tone="muted">Reading the plans…</Text>
            </div>
          )
        ) : plans.length === 0 ? (
          <Empty>
            <EmptyHeader>
              <EmptyTitle>No plans yet</EmptyTitle>
              <EmptyDescription>Open an app and choose "Plan a change".</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <div className="flex min-w-0 flex-col gap-3 p-3">
            {error && (
              <Text tone="muted" role="alert">
                Could not reach the server: {error}
              </Text>
            )}
            <div className="hidden @3xl:block">
              <PlansTable plans={plans} onSelect={onSelect} />
            </div>
            <div className="@3xl:hidden">
              <PlansItems plans={plans} onSelect={onSelect} />
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

/** manifold.plan: one plan (args.plan), or the recent plans. */
export function PlanView(props: ViewProps) {
  const id = typeof props.win.args?.plan === "string" ? props.win.args.plan : ""
  return id ? <OnePlan key={id} id={id} {...props} /> : <PlansList {...props} />
}
