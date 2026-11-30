import type { BadgeTone } from "@/components/ui/badge"
import type { App, CIRun, Drift, Instance } from "./types"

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
    default:
      return "destructive"
  }
}

export function instanceText(i: Instance): string {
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

function plural(n: number, word: string): string {
  return `${n} ${n === 1 ? word : word.endsWith("ch") ? `${word}es` : `${word}s`}`
}
