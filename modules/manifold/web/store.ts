/**
 * One inventory for every Manifold window. It is drawn at once from the last copy this browser
 * kept, then from the server's cache (which answers from memory, never waiting for a build);
 * the server rebuilds a stale cache in the background and "manifold.changed" says when it
 * lands. Nothing here waits for GitHub.
 */
import { type ModuleAPI, useEvent } from "@hollis-labs/surface-page/sdk"
import { useCallback, useEffect, useState, useSyncExternalStore } from "react"
import type { App, CacheState, Snapshot } from "./types"

const KEY = "manifold.snapshot.v1"
/** While the server builds, re-read its cache this often in case an event is missed. */
const POLL_MS = 3000

function readKept(): Snapshot | null {
  try {
    const raw = globalThis.localStorage?.getItem(KEY)
    const snap = raw ? (JSON.parse(raw) as Snapshot) : null
    // A kept copy says nothing about the server now: it is not refreshing until the server says so.
    return snap?.inventory ? { ...snap, state: { ...snap.state, refreshing: false } } : null
  } catch {
    return null
  }
}

let current: Snapshot | null = readKept()
let fromServer = false
const listeners = new Set<() => void>()

function publish(next: Snapshot, server: boolean) {
  // The server's first answer can be an empty cache (a new process, no store yet): keep what
  // the browser has until a build lands.
  const inventory = next.inventory ?? current?.inventory ?? null
  current = { inventory, state: next.state }
  fromServer = fromServer || server
  if (next.inventory) {
    try {
      globalThis.localStorage?.setItem(KEY, JSON.stringify(current))
    } catch {
      // Storage full or off: the server's cache still serves.
    }
  }
  for (const fn of listeners) fn()
}

function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

let inflight: Promise<void> | null = null

/** Read the server's cache; concurrent callers share one request. */
function fetchSnapshot(api: ModuleAPI): Promise<void> {
  inflight ??= api
    .get<Snapshot>("apps")
    .then((s) => publish(s, true))
    .finally(() => {
      inflight = null
    })
  return inflight
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}

export function useSnapshot(api: ModuleAPI) {
  const snap = useSyncExternalStore(subscribe, () => current)
  const [error, setError] = useState("")
  const load = useCallback(
    () =>
      fetchSnapshot(api).then(
        () => setError(""),
        (e) => setError(errText(e)),
      ),
    [api],
  )
  const refresh = useCallback(async () => {
    try {
      const state = await api.post<CacheState>("refresh")
      publish({ inventory: current?.inventory ?? null, state }, true)
      setError("")
    } catch (e) {
      setError(errText(e))
    }
  }, [api])

  useEffect(() => void load(), [load])
  useEvent("manifold.changed", () => void load())
  const refreshing = snap?.state.refreshing ?? false
  useEffect(() => {
    if (!refreshing) return
    const id = setInterval(() => void load(), POLL_MS)
    return () => clearInterval(id)
  }, [refreshing, load])

  return {
    inv: snap?.inventory ?? null,
    state: snap?.state ?? null,
    /** True until the server has answered once: what is drawn is this browser's kept copy. */
    kept: !fromServer && !!snap?.inventory,
    error,
    load,
    refresh,
  }
}

/** An app by id, key or repository (owner/name or name, any case), preferring an app over a
 * framework example: the server's Find. */
export function findApp(apps: App[], ref: string): App | undefined {
  const r = ref.trim()
  if (!r) return undefined
  const lower = r.toLowerCase()
  const matches = (a: App) => {
    const repo = a.repo.toLowerCase()
    return r === a.id || r === a.key || lower === repo || lower === repo.slice(repo.lastIndexOf("/") + 1)
  }
  let found: App | undefined
  for (const a of apps) {
    if (matches(a) && (!found || (found.kind !== "app" && a.kind === "app"))) found = a
  }
  return found
}
