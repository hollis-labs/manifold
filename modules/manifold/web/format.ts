import type { BadgeTone } from "@/components/ui/badge"
import type {
  App,
  Change,
  CheckStatus,
  CIRun,
  Drift,
  Instance,
  PlanStatus,
  ShapeStatus,
  StepStatus,
  ToolLevel,
} from "./types"

export function driftTone(status: Drift["status"]): BadgeTone {
  switch (status) {
    case "current":
      return "success"
    case "behind":
      return "warning"
    case "incoherent":
      return "destructive"
    default:
      return "neutral"
  }
}

/** "2 patches (2 releases)" for a behind drift, else "". */
export function behindText(d: Drift): string {
  if (d.status !== "behind") return ""
  const parts: string[] = []
  if (d.minors_behind) parts.push(plural(d.minors_behind, "minor"))
  if (d.patches_behind) parts.push(plural(d.patches_behind, "patch"))
  let out = parts.join(", ")
  if (d.releases_behind) out += `${out ? " " : ""}(${plural(d.releases_behind, "release")})`
  return out
}

export function ciText(ci?: CIRun): string {
  if (!ci) return "unknown"
  if (ci.none) return "no runs"
  return ci.conclusion || ci.status.replace("_", " ")
}

export function ciTone(ci?: CIRun): BadgeTone {
  if (!ci || ci.none) return "neutral"
  switch (ci.conclusion) {
    case "success":
      return "success"
    case "failure":
    case "timed_out":
    case "startup_failure":
      return "destructive"
    case "action_required":
      return "attention"
    case "":
    case undefined:
      return "info" // queued or in progress
    default:
      return "neutral"
  }
}

export function instanceTone(i: Instance): BadgeTone {
  switch (i.status) {
    case "ok":
      return i.at_head === false || i.version?.app_modified ? "warning" : "success"
    case "unauthorized":
      return "attention"
    case "stopped":
    case "signed-in":
      return "neutral"
    default:
      return "destructive"
  }
}

/** An app's shape (manifold check): ok, warn, incomplete or error. */
export function shapeTone(status?: ShapeStatus): BadgeTone {
  switch (status) {
    case "ok":
      return "success"
    case "incomplete":
    case "warn":
      return "warning"
    case "error":
      return "destructive"
    default:
      return "neutral"
  }
}

export function instanceText(i: Instance): string {
  if (i.status === "signed-in") return "sign-in on"
  if (i.status !== "ok") return i.status
  if (i.at_head === true) return "at head"
  if (i.at_head === false) return "not at head"
  return "ok"
}

/** The app's npm pins in brief: one version, or each distinct one. */
export function npmText(app: App): string {
  const vs = new Set<string>()
  for (const p of app.npm ?? []) vs.add(p.version ? (p.exact ? p.version : `~${p.version}`) : p.spec)
  return [...vs].sort().join(", ")
}

export function shortSHA(sha?: string): string {
  return sha ? sha.slice(0, 7) : ""
}

/** A pseudo-version's commit ("786189ce2e4c"), or the version as written. */
export function shortVersion(v?: string): string {
  if (!v) return ""
  const m = /-([0-9a-f]{12})$/.exec(v)
  return m ? m[1] : v
}

export function ago(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))
  if (s < 60) return "just now"
  if (s < 3600) return `${Math.round(s / 60)} min ago`
  if (s < 86400) return `${Math.round(s / 3600)} h ago`
  return `${Math.round(s / 86400)} d ago`
}

/** One change of a plan in words: "add module notes". */
export function changeText(c: Change): string {
  switch (c.kind) {
    case "set_line": {
      const parts = [c.surface && `Surface ${c.surface}`, c.substrate && `Substrate ${shortVersion(c.substrate)}`]
      return `move to the line (${parts.filter(Boolean).join(", ") || "current"})`
    }
    case "add_module":
      return `add module ${c.module}`
    case "remove_module":
      return `remove module ${c.module}`
    case "set_field":
      return c.value ? `set ${c.field} to ${c.value}` : `clear ${c.field}`
    default:
      return JSON.stringify(c)
  }
}

export function planTone(s: PlanStatus): BadgeTone {
  switch (s) {
    case "ready":
      return "success"
    case "applied":
      return "info"
    case "failed":
      return "destructive"
    case "running":
      return "attention"
    default:
      return "neutral"
  }
}

export function stepTone(s: StepStatus | CheckStatus): BadgeTone {
  switch (s) {
    case "ok":
      return "success"
    case "failed":
      return "destructive"
    case "running":
      return "attention"
    default:
      return "neutral"
  }
}

/** A tool's level: read is safe, act does something, write changes data. */
export function levelTone(level: ToolLevel): BadgeTone {
  switch (level) {
    case "read":
      return "neutral"
    case "act":
      return "info"
    case "write":
      return "warning"
    default:
      return "attention"
  }
}

/** "820 ms", "14.2 s", "2 min 5 s". */
export function tookText(ms?: number): string {
  if (ms === undefined) return ""
  if (ms < 1000) return `${ms} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`
  const s = Math.round(ms / 1000)
  return s % 60 ? `${Math.floor(s / 60)} min ${s % 60} s` : `${s / 60} min`
}

export function plural(n: number, word: string): string {
  return `${n} ${n === 1 ? word : word.endsWith("ch") ? `${word}es` : `${word}s`}`
}
