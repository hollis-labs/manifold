/**
 * Actions on an app: "Plan a change" asks for a plan (move to the line, add or remove modules,
 * set the title or address) and opens the Plan window on it.
 */
import { type Desk, Icon, type ModuleAPI } from "@hollis-labs/surface-page/sdk"
import { type ReactNode, useMemo, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
} from "@/components/ui/field"
import { Identifier } from "@/components/ui/identifier"
import { Input } from "@/components/ui/input"
import { Item, ItemContent, ItemMedia } from "@/components/ui/item"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import type { ViewAction } from "@/components/ui/view-toolbar"
import { npmText, shortVersion } from "./format"
import { createPlan, useCatalog } from "./store"
import type { App, Change, Line, Plan } from "./types"

/** Why most plans are a preview: the one place this is said. */
export const APPLY_SCOPE_NOTE =
  "Only hollis-labs/manifold can be applied for now. For any other app a plan is a preview: it runs and shows the diff and checks, but opens no pull request."

export function openPlan(desk: Desk, plan: Pick<Plan, "id" | "app_id">) {
  void desk.open("manifold.plan", { key: plan.id, args: { plan: plan.id }, title: `Plan · ${plan.app_id}` })
}

export function openPlans(desk: Desk) {
  void desk.open("manifold.plan", { title: "Plans" })
}

export function openCatalog(desk: Desk) {
  void desk.open("manifold.catalog")
}

export function catalogAction(desk: Desk): ViewAction {
  return {
    id: "catalog",
    label: "Catalog",
    icon: <Icon name="library" size={14} />,
    onSelect: () => openCatalog(desk),
  }
}

export function plansAction(desk: Desk): ViewAction {
  return {
    id: "plans",
    label: "Plans",
    icon: <Icon name="list-checks" size={14} />,
    onSelect: () => openPlans(desk),
  }
}

/** The app is on the line already: Surface current and Substrate matching or absent. */
function onLine(app: App): boolean {
  return app.drift.status === "current" && (app.substrate.status === "matches" || app.substrate.status === "absent")
}

/** The "Plan a change" header action and the dialog it opens. */
export function usePlanChange({ app, line, api, desk }: { app?: App; line?: Line; api: ModuleAPI; desk: Desk }) {
  const [open, setOpen] = useState(false)
  // A new form each time it opens.
  const [round, setRound] = useState(0)
  const action: ViewAction | undefined = app
    ? {
        id: "plan",
        label: "Plan a change",
        icon: <Icon name="git-pull-request-draft" size={14} />,
        onSelect: () => {
          setRound((r) => r + 1)
          setOpen(true)
        },
      }
    : undefined
  const dialog =
    app && line ? (
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent width="lg">
          <PlanChangeForm
            key={round}
            app={app}
            line={line}
            api={api}
            onPlanned={(plan) => {
              setOpen(false)
              openPlan(desk, plan)
            }}
          />
        </DialogContent>
      </Dialog>
    ) : null
  return { action, dialog }
}

function CheckRow({
  checked,
  onChange,
  disabled,
  children,
}: {
  checked: boolean
  onChange: (on: boolean) => void
  disabled?: boolean
  children: ReactNode
}) {
  return (
    <FieldLabel>
      <Checkbox checked={checked} onCheckedChange={(on) => onChange(on === true)} disabled={disabled} />
      {children}
    </FieldLabel>
  )
}

function toggle(set: Set<string>, id: string, on: boolean): Set<string> {
  const next = new Set(set)
  if (on) next.add(id)
  else next.delete(id)
  return next
}

function PlanChangeForm({
  app,
  line,
  api,
  onPlanned,
}: {
  app: App
  line: Line
  api: ModuleAPI
  onPlanned: (plan: Plan) => void
}) {
  const { catalog, error: catalogError } = useCatalog(api)
  const current = onLine(app)
  const hasSubstrate = app.substrate.status !== "absent"
  const [moveLine, setMoveLine] = useState(false)
  const [adds, setAdds] = useState<Set<string>>(new Set())
  const [removes, setRemoves] = useState<Set<string>>(new Set())
  const [title, setTitle] = useState(app.title ?? "")
  const [addr, setAddr] = useState(app.addr ?? "")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")

  const inApp = useMemo(() => new Set(app.modules.map((m) => m.id)), [app.modules])
  const addable = useMemo(
    () => (catalog?.surface_modules ?? []).filter((m) => !inApp.has(m.id)),
    [catalog?.surface_modules, inApp],
  )

  const changes: Change[] = []
  if (moveLine && !current)
    changes.push({
      kind: "set_line",
      surface: line.surface || undefined,
      substrate: hasSubstrate ? line.substrate || undefined : undefined,
    })
  for (const id of adds) changes.push({ kind: "add_module", module: id })
  for (const id of removes) changes.push({ kind: "remove_module", module: id })
  if (title.trim() !== (app.title ?? "")) changes.push({ kind: "set_field", field: "title", value: title.trim() })
  if (addr.trim() !== (app.addr ?? "")) changes.push({ kind: "set_field", field: "addr", value: addr.trim() })

  const submit = async () => {
    setPending(true)
    setError("")
    try {
      onPlanned(await createPlan(api, app.key, changes))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setPending(false)
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>Plan a change to {app.id}</DialogTitle>
        <DialogDescription>
          The plan runs on a copy of {app.repo} at its head and shows the diff and checks. Nothing is pushed until you
          apply it.
        </DialogDescription>
      </DialogHeader>
      <DialogBody>
        <Item variant="muted" size="xs" role="note">
          <ItemMedia variant="icon">
            <Icon name="info" size={14} />
          </ItemMedia>
          <ItemContent>
            <Text tone="muted">{APPLY_SCOPE_NOTE}</Text>
          </ItemContent>
        </Item>
        <FieldGroup className="@container">
          <FieldSet>
            <FieldLegend variant="label">Version line</FieldLegend>
            <Table aria-label="Pins now and on the line">
              <TableHeader>
                <TableRow>
                  <TableHead>Pin</TableHead>
                  <TableHead>This app</TableHead>
                  <TableHead>Line</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow>
                  <TableCell>Surface</TableCell>
                  <TableCell>
                    <Identifier>{app.go?.surface || npmText(app) || app.lock?.ref || "-"}</Identifier>
                  </TableCell>
                  <TableCell>
                    <Identifier>{line.surface || "?"}</Identifier>
                  </TableCell>
                </TableRow>
                {hasSubstrate && (
                  <TableRow>
                    <TableCell>Substrate</TableCell>
                    <TableCell>
                      <Identifier title={app.substrate.app}>{shortVersion(app.substrate.app) || "-"}</Identifier>
                    </TableCell>
                    <TableCell>
                      <Identifier title={line.substrate}>{shortVersion(line.substrate) || "?"}</Identifier>
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
            <Field orientation="horizontal" data-disabled={current ? "true" : undefined}>
              <CheckRow checked={moveLine && !current} onChange={setMoveLine} disabled={current}>
                Move to the current line
              </CheckRow>
              {current && (
                <Badge size="xs" tone="success">
                  already current
                </Badge>
              )}
            </Field>
          </FieldSet>

          <FieldSet>
            <FieldLegend variant="label">Add modules</FieldLegend>
            {!catalog ? (
              catalogError ? (
                <FieldDescription>The catalog could not be read: {catalogError}</FieldDescription>
              ) : (
                <span className="flex items-center gap-2">
                  <Spinner />
                  <Text tone="muted">Reading the catalog…</Text>
                </span>
              )
            ) : addable.length === 0 ? (
              <FieldDescription>Every module in the catalog is in this app already.</FieldDescription>
            ) : (
              <div className="grid grid-cols-1 gap-2 @md:grid-cols-2">
                {addable.map((m) => (
                  <CheckRow key={m.id} checked={adds.has(m.id)} onChange={(on) => setAdds((s) => toggle(s, m.id, on))}>
                    <span className="flex min-w-0 flex-col">
                      <span>{m.title}</span>
                      <Text variant="meta" tone="muted">
                        {m.id}
                      </Text>
                    </span>
                  </CheckRow>
                ))}
              </div>
            )}
          </FieldSet>

          <FieldSet>
            <FieldLegend variant="label">Remove modules</FieldLegend>
            {app.modules.length === 0 ? (
              <FieldDescription>surface.yaml lists no modules.</FieldDescription>
            ) : (
              <div className="grid grid-cols-1 gap-2 @md:grid-cols-2">
                {app.modules.map((m) => (
                  <CheckRow
                    key={m.id}
                    checked={removes.has(m.id)}
                    onChange={(on) => setRemoves((s) => toggle(s, m.id, on))}
                  >
                    <span className="flex min-w-0 flex-col">
                      <span>{m.id}</span>
                      <Text variant="meta" tone="muted">
                        {m.source}
                      </Text>
                    </span>
                  </CheckRow>
                ))}
              </div>
            )}
          </FieldSet>

          <FieldSet>
            <FieldLegend variant="label">Title and address</FieldLegend>
            <div className="grid grid-cols-1 gap-3 @md:grid-cols-2">
              <Field>
                <FieldLabel htmlFor="manifold-plan-title">Title</FieldLabel>
                <Input
                  id="manifold-plan-title"
                  value={title}
                  placeholder={app.id}
                  onChange={(e) => setTitle(e.target.value)}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="manifold-plan-addr">Address</FieldLabel>
                <Input
                  id="manifold-plan-addr"
                  value={addr}
                  placeholder="default"
                  onChange={(e) => setAddr(e.target.value)}
                />
              </Field>
            </div>
          </FieldSet>
        </FieldGroup>
        {error && <FieldError>{error}</FieldError>}
      </DialogBody>
      <DialogFooter>
        <DialogClose render={<Button variant="outline" />}>Cancel</DialogClose>
        <Button
          onClick={() => void submit()}
          disabled={changes.length === 0 || pending}
          aria-busy={pending || undefined}
        >
          {pending ? <Spinner /> : <Icon name="play" size={14} />}
          {changes.length === 0
            ? "Choose a change"
            : `Plan ${changes.length} ${changes.length === 1 ? "change" : "changes"}`}
        </Button>
      </DialogFooter>
    </>
  )
}
