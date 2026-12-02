/**
 * New app: what a new Manifold app would start with. Pick a preset, fill in its inputs, and the
 * server renders it with Folio in a temporary directory it removes afterwards: the files (by
 * directory, each with the preset layer that wrote it), the warnings and errors, and the commands
 * that would really create it. Preview only: nothing here creates a repository, a remote or a file.
 *
 * The preset, the inputs and the file shown are the window's args, so a reload draws the same form.
 */
import { ApiError, type Desk, Icon, type ModuleAPI, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { type FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Identifier } from "@/components/ui/identifier"
import { Input } from "@/components/ui/input"
import { Item, ItemContent, ItemGroup, ItemMedia, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { Markdown } from "@/components/ui/markdown"
import { MetaLine } from "@/components/ui/meta-line"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"
import type { ViewAction } from "@/components/ui/view-toolbar"
import { catalogAction } from "./actions"
import { Section } from "./detail"
import { fixtureNewAppPresets, fixtureNewAppPreview, fixturesOn } from "./fixtures"
import type { NewAppFile, NewAppInput, NewAppInputError, NewAppPreset, NewAppPreview, NewAppRequest } from "./types"

export function openNewApp(desk: Desk) {
  void desk.open("manifold.new")
}

export function newAppAction(desk: Desk): ViewAction {
  return {
    id: "new-app",
    label: "New app",
    icon: <Icon name="square-plus" size={14} />,
    onSelect: () => openNewApp(desk),
  }
}

/** The one place the window says what it does not do. */
const PREVIEW_ONLY_NOTE =
  "Preview only. The preset renders on the server in a temporary directory that is removed afterwards: nothing is created, no repository, no remote and nothing on GitHub. Creating the repository comes later."

/** How long the form waits after a keystroke before keeping the inputs in the window's args. */
const ARGS_DELAY_MS = 400

/** A form value: the text of a text, number or enum input, or a switch's state. */
type Value = string | boolean
type Values = Record<string, Value>

/** Text as a fenced code block that no backtick run inside it can close (as plan.tsx draws code). */
function fence(text: string, lang: string): string {
  const longest = Math.max(0, ...(text.match(/`+/g) ?? []).map((r) => r.length))
  const ticks = "`".repeat(Math.max(3, longest + 1))
  return `${ticks}${lang}\n${text.replace(/\n$/, "")}\n${ticks}\n`
}

function errText(e: unknown): string {
  if (e instanceof ApiError) {
    const body = e.body as { error?: unknown } | null
    if (body && typeof body.error === "string" && body.error) return body.error
  }
  return e instanceof Error ? e.message : String(e)
}

/** A failed preview: the input it names (a 400's field), or none, and what the server said. */
function previewError(e: unknown): { field: string; message: string } {
  if (e instanceof ApiError) {
    const body = e.body as Partial<NewAppInputError> | null
    if (e.status === 504)
      return { field: "", message: `The preview ran out of time: ${body?.error || "the server stopped waiting"}.` }
    if (e.status === 400 && body && typeof body.error === "string")
      return { field: typeof body.field === "string" ? body.field : "", message: body.error }
  }
  return { field: "", message: errText(e) }
}

function sizeText(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`
}

/** The highlight language for a file, by name; "text" for what Markdown does not colour. */
function language(path: string): string {
  const base = path.slice(path.lastIndexOf("/") + 1).toLowerCase()
  const ext = base.includes(".") ? base.slice(base.lastIndexOf(".") + 1) : ""
  const byExt: Record<string, string> = {
    go: "go",
    ts: "typescript",
    tsx: "tsx",
    js: "javascript",
    mjs: "javascript",
    json: "json",
    yaml: "yaml",
    yml: "yaml",
    md: "markdown",
    css: "css",
    html: "html",
    toml: "toml",
    sh: "bash",
  }
  return byExt[ext] ?? "text"
}

// --- presets ---------------------------------------------------------------------------------

/** The presets as last read: a window reopened draws them at once. */
let presetsKept: NewAppPreset[] | null = null

function usePresets(api: ModuleAPI) {
  const [presets, setPresets] = useState<NewAppPreset[] | null>(presetsKept)
  const [error, setError] = useState("")
  const load = useCallback(
    () =>
      (fixturesOn()
        ? Promise.resolve(fixtureNewAppPresets())
        : api.get<{ presets: NewAppPreset[] }>("newapp/presets")
      ).then(
        (r) => {
          presetsKept = r.presets ?? []
          setPresets(presetsKept)
          setError("")
        },
        (e) => setError(errText(e)),
      ),
    [api],
  )
  useEffect(() => void load(), [load])
  return { presets, error, load }
}

// --- the form's values -----------------------------------------------------------------------

function isBool(i: NewAppInput) {
  return i.type === "bool" || i.type === "boolean"
}

function defaultValue(i: NewAppInput): Value {
  if (isBool(i)) return i.default === true || i.default === "true"
  if (i.default === undefined || i.default === null) return ""
  return typeof i.default === "string" ? i.default : Array.isArray(i.default) ? i.default.join(", ") : String(i.default)
}

function defaults(p: NewAppPreset): Values {
  return Object.fromEntries(p.inputs.map((i) => [i.name, defaultValue(i)]))
}

/** The values kept in the window's args, for the inputs the preset declares. */
function fromArgs(p: NewAppPreset, raw: unknown): Values {
  const out = defaults(p)
  if (!raw || typeof raw !== "object") return out
  const given = raw as Record<string, unknown>
  for (const i of p.inputs) {
    const v = given[i.name]
    if (typeof v === "boolean" && isBool(i)) out[i.name] = v
    else if (typeof v === "string" && !isBool(i)) out[i.name] = v
  }
  return out
}

/** A new preset's values: its defaults, keeping what the person typed into an input of the same
 * name (repo_name, title) in the old one. */
function carryOver(from: NewAppPreset | undefined, values: Values, to: NewAppPreset): Values {
  const out = defaults(to)
  if (!from) return out
  const before = defaults(from)
  for (const i of to.inputs) {
    if (i.name in values && values[i.name] !== before[i.name] && typeof values[i.name] === typeof out[i.name])
      out[i.name] = values[i.name]
  }
  return out
}

/** The request's inputs: an empty text is left out, so the server fills in the default (or says the
 * input is required); a number goes as a number, a list as its comma-separated parts. */
function requestInputs(p: NewAppPreset, values: Values): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const i of p.inputs) {
    const v = values[i.name]
    if (v === undefined) continue
    if (isBool(i)) {
      out[i.name] = v === true
      continue
    }
    if (typeof v !== "string" || v === "") continue
    if (i.type === "number") {
      const n = Number(v)
      out[i.name] = v.trim() !== "" && Number.isFinite(n) ? n : v
    } else if (i.type.startsWith("list")) {
      out[i.name] = v
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean)
    } else out[i.name] = v
  }
  return out
}

function fieldId(winId: string, name: string) {
  return `manifold-new-${winId}-${name}`
}

// --- previews --------------------------------------------------------------------------------

/** The last preview of each window, with the request that made it: a window drawn again (a tab
 * switched back) shows it at once. */
const previews = new Map<string, { preview: NewAppPreview; sent: string }>()

function postPreview(api: ModuleAPI, req: NewAppRequest): Promise<NewAppPreview> {
  if (fixturesOn())
    return new Promise((ok, fail) => {
      try {
        ok(fixtureNewAppPreview(req))
      } catch (e) {
        fail(e)
      }
    })
  return api.post<NewAppPreview>("newapp/preview", req)
}

// --- pieces ----------------------------------------------------------------------------------

function PresetPicker({
  presets,
  selected,
  onSelect,
}: {
  presets: NewAppPreset[]
  selected: string
  onSelect: (p: NewAppPreset) => void
}) {
  return (
    <ItemGroup className="grid grid-cols-1 gap-2 @3xl:grid-cols-2" aria-label="Presets">
      {presets.map((p) => (
        <Item
          key={`${p.source}/${p.id}`}
          as="button"
          role="listitem"
          variant="outline"
          size="sm"
          selected={p.id === selected}
          className="items-start"
          onClick={() => onSelect(p)}
        >
          <ItemMedia variant="icon">
            <Icon name={p.desk ? "app-window" : "layout-template"} size={16} />
          </ItemMedia>
          <ItemContent className="min-w-0 gap-1.5">
            <ItemTitle className="flex flex-wrap items-center gap-2">
              {p.id}
              <Badge size="xs" variant="outline">
                {p.version}
              </Badge>
              {p.desk && (
                <Badge size="xs" tone="info" title="Has a Go server and an app manifest: Manifold lists it as an app">
                  desk
                </Badge>
              )}
              {p.id === selected && (
                <Badge size="xs" tone="success" dot>
                  chosen
                </Badge>
              )}
            </ItemTitle>
            {p.description && <Text tone="muted">{p.description}</Text>}
            <MetaLine
              items={[
                `from ${p.source === "surface" ? "Manifold presets" : p.source}`,
                plural(p.inputs.length, "input"),
              ]}
            />
          </ItemContent>
        </Item>
      ))}
    </ItemGroup>
  )
}

function InputField({
  winId,
  input,
  value,
  error,
  onChange,
}: {
  winId: string
  input: NewAppInput
  value: Value
  error: string
  onChange: (v: Value) => void
}) {
  const id = fieldId(winId, input.name)
  const describedBy = [`${id}-hint`, error ? `${id}-error` : ""].filter(Boolean).join(" ")
  const label = (
    <FieldLabel htmlFor={id}>
      <Identifier>{input.name}</Identifier>
      {input.required ? (
        <Badge size="xs" tone="attention">
          required
        </Badge>
      ) : (
        <Text variant="meta" tone="muted">
          optional
        </Text>
      )}
    </FieldLabel>
  )
  const hint = (
    <div id={`${id}-hint`} className="flex min-w-0 flex-col gap-0.5">
      {input.description && <FieldDescription>{input.description}</FieldDescription>}
      {input.pattern && (
        <FieldDescription className="wrap-break-word">
          Must match <Identifier>{input.pattern}</Identifier>
        </FieldDescription>
      )}
    </div>
  )
  const err = error && <FieldError id={`${id}-error`}>{error}</FieldError>

  if (isBool(input))
    return (
      <Field data-invalid={error ? true : undefined}>
        <span className="flex items-center gap-2">
          <Switch
            id={id}
            checked={value === true}
            onCheckedChange={(on) => onChange(on === true)}
            aria-invalid={error ? true : undefined}
            aria-describedby={describedBy}
          />
          {label}
        </span>
        {hint}
        {err}
      </Field>
    )

  const text = typeof value === "string" ? value : ""
  const placeholder = input.default !== undefined && input.default !== "" ? String(input.default) : undefined
  return (
    <Field data-invalid={error ? true : undefined}>
      {label}
      {input.enum?.length ? (
        <Select value={text} onValueChange={(v) => onChange(typeof v === "string" ? v : "")}>
          <SelectTrigger
            id={id}
            className="w-full"
            aria-invalid={error ? true : undefined}
            aria-describedby={describedBy}
          >
            <SelectValue placeholder="Choose" />
          </SelectTrigger>
          <SelectContent>
            {input.enum.map((e) => (
              <SelectItem key={e} value={e}>
                {e}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : (
        <Input
          id={id}
          type={input.type === "number" ? "number" : "text"}
          inputMode={input.type === "number" ? "decimal" : undefined}
          value={text}
          placeholder={placeholder}
          spellCheck={false}
          autoComplete="off"
          required={input.required}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
      {hint}
      {err}
    </Field>
  )
}

function LayerBadge({ layer }: { layer?: string }) {
  if (!layer) return null
  return (
    <Badge
      size="xs"
      variant="outline"
      tone={layer === "manifold" ? "info" : layer === "folio" ? "neutral" : undefined}
      title={
        layer === "manifold"
          ? "Added by Manifold"
          : layer === "folio"
            ? "Folio's record of the render"
            : `Written by the ${layer} preset`
      }
    >
      {layer}
    </Badge>
  )
}

/** The files by directory: the root's first, then each directory in order. */
function byDirectory(files: NewAppFile[]): { dir: string; files: NewAppFile[] }[] {
  const groups = new Map<string, NewAppFile[]>()
  for (const f of files) {
    const cut = f.path.lastIndexOf("/")
    const dir = cut < 0 ? "" : f.path.slice(0, cut)
    groups.set(dir, [...(groups.get(dir) ?? []), f])
  }
  return [...groups.entries()]
    .sort(([a], [b]) => (a === "" ? -1 : b === "" ? 1 : a < b ? -1 : a > b ? 1 : 0))
    .map(([dir, list]) => ({ dir, files: list }))
}

function FileTree({
  files,
  selected,
  onSelect,
}: {
  files: NewAppFile[]
  selected: string
  onSelect: (path: string) => void
}) {
  return (
    <nav aria-label="Files" className="flex min-w-0 flex-col gap-3">
      {byDirectory(files).map(({ dir, files: list }) => (
        <div key={dir || "."} className="flex min-w-0 flex-col gap-1">
          <span className="flex min-w-0 items-center gap-1.5">
            <Icon name="folder" size={12} aria-hidden="true" />
            <Text variant="label" tone="muted" className="wrap-break-word">
              {dir ? `${dir}/` : "./"}
            </Text>
          </span>
          <ItemGroup density="dense">
            {list.map((f) => (
              <Item
                key={f.path}
                as="button"
                role="listitem"
                size="dense"
                selected={f.path === selected}
                aria-label={f.path}
                onClick={() => onSelect(f.path)}
              >
                <ItemContent className="min-w-0">
                  <ItemTitle className="flex w-full min-w-0 flex-wrap items-center gap-1.5">
                    <span className="min-w-0 wrap-break-word">{f.path.slice(f.path.lastIndexOf("/") + 1)}</span>
                    <LayerBadge layer={f.layer} />
                    <Text variant="meta" tone="muted" className="ml-auto">
                      {sizeText(f.size)}
                    </Text>
                  </ItemTitle>
                </ItemContent>
              </Item>
            ))}
          </ItemGroup>
        </div>
      ))}
    </nav>
  )
}

function FileContent({ file }: { file?: NewAppFile }) {
  if (!file) return <Text tone="muted">Choose a file to see what it would hold.</Text>
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Icon name="file-text" size={14} aria-hidden="true" />
        <Identifier className="wrap-break-word">{file.path}</Identifier>
        <LayerBadge layer={file.layer} />
        <MetaLine items={[sizeText(file.size), ...(file.mode ? [file.mode] : [])]} />
      </div>
      {!file.text ? (
        <Text tone="muted">Not a text file, so it is not shown.</Text>
      ) : !file.content ? (
        <Text tone="muted">An empty file.</Text>
      ) : (
        <>
          {file.truncated && (
            <Text tone="muted" role="note">
              The file is longer than the preview carries: only its start is shown.
            </Text>
          )}
          <Markdown>{fence(file.content, language(file.path))}</Markdown>
        </>
      )}
    </div>
  )
}

/** A warning or error of the preview, as the server wrote it. Plain text, not Markdown: the desk's
 * Markdown turns paths into file chips, which would hide the path the text is about. */
function Notice({ kind, text }: { kind: "warning" | "error"; text: string }) {
  return (
    <Item variant="muted" size="xs" role={kind === "error" ? "alert" : "note"} className="items-start">
      <ItemMedia variant="icon">
        <Icon name={kind === "error" ? "circle-exclamation-point" : "triangle-exclamation-point"} size={14} />
      </ItemMedia>
      <ItemContent className="min-w-0">
        <span className="flex min-w-0 flex-wrap items-baseline gap-2">
          <Badge size="xs" tone={kind === "error" ? "destructive" : "warning"}>
            {kind}
          </Badge>
          <Text className="min-w-0 wrap-break-word">{text}</Text>
        </span>
      </ItemContent>
    </Item>
  )
}

/** A preview drawn: the summary, the notices, the files beside the one chosen, and the next steps. */
function PreviewBody({
  preview,
  stale,
  file,
  onFile,
  reveal,
}: {
  preview: NewAppPreview
  stale: boolean
  file: string
  onFile: (path: string) => void
  reveal: (el: HTMLElement | null) => void
}) {
  const shown = preview.files.find((f) => f.path === file)
  const treeRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const select = (path: string) => {
    onFile(path)
    // Stacked (a narrow window), the content is below the whole tree: bring it up.
    const tree = treeRef.current?.getBoundingClientRect()
    const content = contentRef.current?.getBoundingClientRect()
    if (tree && content && content.top >= tree.bottom) reveal(contentRef.current)
  }
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <KeyValueStrip
        density="compact"
        items={[
          {
            id: "preset",
            label: "Preset",
            value: (
              <Identifier>
                {preview.preset} {preview.version}
              </Identifier>
            ),
          },
          { id: "source", label: "From", value: preview.source === "surface" ? "Manifold presets" : preview.source },
          { id: "files", label: "Files", value: preview.tree_summary.files },
          { id: "bytes", label: "Size", value: sizeText(preview.tree_summary.bytes) },
          { id: "warnings", label: "Warnings", value: preview.warnings.length },
          { id: "errors", label: "Errors", value: preview.errors.length },
        ]}
      />
      {stale && (
        <Text tone="muted" role="note">
          The preset or the inputs changed since this preview. Choose Preview again to see them.
        </Text>
      )}
      {(preview.errors.length > 0 || preview.warnings.length > 0) && (
        <div className="flex min-w-0 flex-col gap-2">
          {preview.errors.map((e) => (
            <Notice key={e} kind="error" text={e} />
          ))}
          {preview.warnings.map((w) => (
            <Notice key={w} kind="warning" text={w} />
          ))}
        </div>
      )}
      {preview.files.length > 0 && (
        <div className="grid min-w-0 grid-cols-1 gap-4 @3xl:grid-cols-[minmax(15rem,20rem)_minmax(0,1fr)]">
          <div ref={treeRef} className="min-w-0">
            <Section title={`Files (${preview.files.length})`}>
              <FileTree files={preview.files} selected={file} onSelect={select} />
            </Section>
          </div>
          <div ref={contentRef} className="min-w-0 @3xl:sticky @3xl:top-0 @3xl:self-start">
            <Section title="Content">
              <FileContent file={shown} />
            </Section>
          </div>
        </div>
      )}
      {preview.next_steps.length > 0 && (
        <Section title="Next steps">
          <Text tone="muted">
            The commands that would create this app, for a person to run. Nothing here runs them.
          </Text>
          <Markdown>{fence(preview.next_steps.join("\n"), "bash")}</Markdown>
        </Section>
      )}
    </div>
  )
}

/** The file a preview shows first: the one asked for, else the app's manifest, else the first. */
function firstFile(p: NewAppPreview, asked: string): string {
  if (asked && p.files.some((f) => f.path === asked)) return asked
  return (p.files.find((f) => /(^|\/)(manifold|surface)\.yaml$/.test(f.path)) ?? p.files[0])?.path ?? ""
}

// --- the view --------------------------------------------------------------------------------

function argsKey(preset: string, values: Values): string {
  return JSON.stringify({ preset, values })
}

export function NewAppView({ win, desk, api }: ViewProps) {
  const { presets, error: presetsError, load } = usePresets(api)
  const argPreset = typeof win.args?.preset === "string" ? win.args.preset : ""
  const argFile = typeof win.args?.file === "string" ? win.args.file : ""

  const [presetId, setPresetId] = useState(argPreset)
  const [values, setValues] = useState<Values>({})
  const preset = useMemo(() => presets?.find((p) => p.id === presetId), [presets, presetId])

  // The args are the window's: read them once the presets are known, and again when someone else
  // (the agent, another tab) changes them; write them a moment after the form changes.
  const argsRef = useRef(win.args)
  argsRef.current = win.args
  const written = useRef("")
  const argInputs = win.args?.inputs
  useEffect(() => {
    if (!presets) return
    const p =
      presets.find((x) => x.id === argPreset) ??
      (!argPreset ? presets.find((x) => x.id === "manifold-desk") : undefined)
    const next = p ? fromArgs(p, argInputs) : {}
    const key = argsKey(p ? p.id : "", next)
    if (key === written.current) return
    written.current = key
    setPresetId(p ? p.id : "")
    setValues(next)
  }, [presets, argPreset, argInputs])
  useEffect(() => {
    if (!presets) return
    const key = argsKey(presetId, values)
    if (key === written.current) return
    const t = setTimeout(() => {
      written.current = key
      void desk.setArgs(win.id, { ...argsRef.current, preset: presetId || undefined, inputs: values })
    }, ARGS_DELAY_MS)
    return () => clearTimeout(t)
  }, [desk, win.id, presets, presetId, values])

  const [kept, setKept] = useState(() => previews.get(win.id) ?? null)
  const [pending, setPending] = useState(false)
  const [failure, setFailure] = useState<{ field: string; message: string } | null>(null)
  const resultRef = useRef<HTMLElement>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  /** Scroll the window's body (and nothing around it) so el's top is in view. */
  const reveal = useCallback((el: HTMLElement | null) => {
    const box = scrollRef.current
    if (!box || !el) return
    const top = el.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop
    box.scrollTo({ top: Math.max(0, top - 12) })
  }, [])

  const request: NewAppRequest | null = preset
    ? { preset: preset.id, source: preset.source, inputs: requestInputs(preset, values) }
    : null
  const sent = request ? JSON.stringify(request) : ""
  const file = kept ? firstFile(kept.preview, argFile) : ""

  useEffect(() => {
    desk.report(win.id, {
      kind: "data",
      ref: "manifold:new",
      preset: presetId || undefined,
      file: file || undefined,
      files: kept?.preview.tree_summary.files,
    })
  }, [desk, win.id, presetId, file, kept])

  const choose = (p: NewAppPreset) => {
    if (p.id === presetId) return
    setValues(carryOver(preset, values, p))
    setPresetId(p.id)
    setFailure(null)
  }
  const setValue = (name: string, v: Value) => {
    setValues((vs) => ({ ...vs, [name]: v }))
    if (failure?.field === name) setFailure(null)
  }
  const onFile = (path: string) => void desk.setArgs(win.id, { ...argsRef.current, file: path })

  // After a preview (or a 400 naming an input) is drawn: scroll it into view inside the window and
  // move focus to it, so the answer is where the eye and the keyboard are.
  const revealNext = useRef("")
  useEffect(() => {
    const what = revealNext.current
    if (!what || pending) return
    revealNext.current = ""
    if (what === "result") {
      reveal(resultRef.current)
      resultRef.current?.focus({ preventScroll: true })
      return
    }
    const el = document.getElementById(fieldId(win.id, what))
    reveal(el?.closest<HTMLElement>("[data-slot=field]") ?? el)
    el?.focus({ preventScroll: true })
  }, [pending, reveal, win.id])

  const submit = async (e?: FormEvent) => {
    e?.preventDefault()
    if (!request || pending) return
    setPending(true)
    setFailure(null)
    try {
      const preview = await postPreview(api, request)
      const next = { preview, sent }
      previews.set(win.id, next)
      setKept(next)
      // The result is below the form: the effect above brings it into view and focuses it.
      revealNext.current = "result"
    } catch (err) {
      const f = previewError(err)
      setFailure(f)
      if (f.field && preset?.inputs.some((i) => i.name === f.field)) revealNext.current = f.field
    } finally {
      setPending(false)
    }
  }

  const fieldError = (name: string) => (failure?.field === name ? failure.message : "")
  const formError = failure && !preset?.inputs.some((i) => i.name === failure.field) ? failure.message : ""

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <ViewHeader
        icon={<Icon name="square-plus" size={16} />}
        title="New app"
        description="Preview what a new Manifold app would start with: a preset, its inputs, and the files it would write."
        primaryAction={
          preset
            ? {
                id: "preview",
                label: pending ? "Rendering…" : "Preview",
                icon: <Icon name="scan-eye" size={14} />,
                onSelect: () => void submit(),
                pending,
                disabled: pending,
              }
            : undefined
        }
        actions={[
          {
            id: "reload",
            label: "Reload presets",
            icon: <Icon name="refresh-cw" size={14} />,
            onSelect: () => void load(),
          },
          catalogAction(desk),
        ]}
      >
        <MetaLine
          items={[
            presets ? plural(presets.length, "preset") : "reading the presets…",
            ...(preset ? [`${preset.id} ${preset.version}`] : []),
            ...(kept ? [`last preview ${plural(kept.preview.tree_summary.files, "file")}`] : []),
          ]}
        />
      </ViewHeader>
      <div ref={scrollRef} className="@container min-h-0 flex-1 overflow-y-auto">
        <div className="flex min-w-0 flex-col gap-5 p-3">
          <Item variant="muted" size="xs" role="note">
            <ItemMedia variant="icon">
              <Icon name="info" size={14} />
            </ItemMedia>
            <ItemContent>
              <Text>{PREVIEW_ONLY_NOTE}</Text>
            </ItemContent>
          </Item>

          <Section title="1 · Preset">
            {!presets ? (
              presetsError ? (
                <Empty>
                  <EmptyHeader>
                    <EmptyTitle>The presets could not be read</EmptyTitle>
                    <EmptyDescription>{presetsError}</EmptyDescription>
                  </EmptyHeader>
                  <EmptyContent>
                    <Button variant="outline" size="sm" onClick={() => void load()}>
                      Try again
                    </Button>
                  </EmptyContent>
                </Empty>
              ) : (
                <span className="flex items-center gap-2">
                  <Spinner />
                  <Text tone="muted">Reading the presets…</Text>
                </span>
              )
            ) : presets.length === 0 ? (
              <Text tone="muted">No preset can start a Manifold app.</Text>
            ) : (
              <>
                <Text tone="muted">Choose what the app starts from.</Text>
                <PresetPicker presets={presets} selected={presetId} onSelect={choose} />
              </>
            )}
          </Section>

          <Section title={preset ? `2 · Inputs for ${preset.id}` : "2 · Inputs"}>
            {!preset ? (
              <Text tone="muted">Choose a preset above; its inputs come here.</Text>
            ) : (
              <form className="flex min-w-0 flex-col gap-4" onSubmit={(e) => void submit(e)} noValidate>
                <FieldGroup className="grid grid-cols-1 gap-4 @3xl:grid-cols-2">
                  {preset.inputs.map((i) => (
                    <InputField
                      key={`${preset.id}/${i.name}`}
                      winId={win.id}
                      input={i}
                      value={values[i.name] ?? defaultValue(i)}
                      error={fieldError(i.name)}
                      onChange={(v) => setValue(i.name, v)}
                    />
                  ))}
                </FieldGroup>
                {preset.inputs.length === 0 && <Text tone="muted">This preset takes no inputs.</Text>}
                <div className="flex flex-wrap items-center gap-2">
                  <Button type="submit" disabled={pending} aria-busy={pending || undefined}>
                    {pending ? <Spinner /> : <Icon name="scan-eye" size={14} />}
                    {pending ? "Rendering…" : "Preview"}
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    onClick={() => {
                      setValues(defaults(preset))
                      setFailure(null)
                    }}
                  >
                    Reset to defaults
                  </Button>
                  <Text variant="meta" tone="muted">
                    Empty inputs take their defaults.
                  </Text>
                </div>
                {formError && <FieldError>{formError}</FieldError>}
              </form>
            )}
          </Section>

          {(kept || pending) && (
            <section
              ref={resultRef}
              tabIndex={-1}
              aria-label="Preview"
              className="flex min-w-0 scroll-mt-3 flex-col gap-2 outline-none"
            >
              <Section title={kept ? `3 · Preview of ${kept.preview.preset}` : "3 · Preview"}>
                <span role="status" className="sr-only">
                  {pending
                    ? "Rendering the preview"
                    : kept
                      ? `Preview ready: ${plural(kept.preview.tree_summary.files, "file")}`
                      : ""}
                </span>
                {kept ? (
                  <PreviewBody
                    preview={kept.preview}
                    stale={kept.sent !== sent}
                    file={file}
                    onFile={onFile}
                    reveal={reveal}
                  />
                ) : (
                  <span className="flex items-center gap-2">
                    <Spinner />
                    <Text tone="muted">Rendering the preset in a temporary directory…</Text>
                  </span>
                )}
              </Section>
            </section>
          )}
        </div>
      </div>
    </div>
  )
}
